package gstreamer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// smallForwardSkipLimit avoids opening a new HTTP connection when seeking
	// a tiny distance forward.
	smallForwardSkipLimit = 32 * 1024
)

var defaultHTTPClient = newDefaultHTTPClient()

func newDefaultHTTPClient() *http.Client {
	// Clone http.DefaultTransport so ProxyFromEnvironment, dialer timeouts,
	// TLS handshake timeouts, and HTTP/2 settings match Go's standard client.
	var transport *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = dt.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	transport.ResponseHeaderTimeout = 15 * time.Second
	transport.IdleConnTimeout = 60 * time.Second
	return &http.Client{
		Timeout:   0, // streaming bodies must not hit a whole-request timeout
		Transport: transport,
	}
}

// OpenStreamSource opens a local file or HTTP(S) URL as a GStreamer appsrc
// StreamSource. Local paths and file:// URIs open directly via os.Open;
// HTTP(S) URLs use a range-seekable Go HTTP reader.
func OpenStreamSource(ctx context.Context, rawURL string, client *http.Client) (StreamSource, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("gstreamer: empty stream URL")
	}

	if strings.HasPrefix(trimmed, "file://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("gstreamer: invalid file URI %q: %w", trimmed, err)
		}
		return openFileStreamSource(u.Path)
	}

	if !strings.Contains(trimmed, "://") {
		return openFileStreamSource(trimmed)
	}

	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		if client == nil {
			client = defaultHTTPClient
		}
		return openHTTPStreamSource(ctx, trimmed, client)
	}

	return nil, fmt.Errorf("gstreamer: unsupported appsrc URL scheme: %q", trimmed)
}

type fileStreamSource struct {
	mu   sync.Mutex
	file *os.File
	size int64
}

func openFileStreamSource(path string) (StreamSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &fileStreamSource{
		file: f,
		size: info.Size(),
	}, nil
}

func (f *fileStreamSource) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.file.Read(p)
}

func (f *fileStreamSource) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.file.Seek(offset, whence)
}

func (f *fileStreamSource) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.file.Close()
}

func (f *fileStreamSource) Size() int64 {
	return f.size
}

func (f *fileStreamSource) Seekable() bool {
	return true
}

type httpStreamSource struct {
	mu          sync.Mutex
	url         string
	client      *http.Client
	closeCtx    context.Context
	closeCancel context.CancelFunc
	cancel      context.CancelFunc
	body        io.ReadCloser
	gen         uint64
	pos         int64
	size        int64
	seekable    bool
	closed      bool
}

func openHTTPStreamSource(ctx context.Context, rawURL string, client *http.Client) (*httpStreamSource, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	closeCtx, closeCancel := context.WithCancel(ctx)
	s := &httpStreamSource{
		url:         rawURL,
		client:      client,
		closeCtx:    closeCtx,
		closeCancel: closeCancel,
		size:        -1,
	}
	if err := s.openAtLocked(0, true); err != nil {
		closeCancel()
		return nil, err
	}
	return s, nil
}

func (s *httpStreamSource) openAtLocked(offset int64, initial bool) error {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.body != nil {
		_ = s.body.Close()
		s.body = nil
	}

	reqCtx, cancel := context.WithCancel(s.closeCtx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.url, nil)
	if err != nil {
		cancel()
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return err
	}

	if offset > 0 && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		cancel()
		return fmt.Errorf("gstreamer: HTTP server does not support range seek (status %d)", resp.StatusCode)
	}
	if offset == 0 && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		cancel()
		return fmt.Errorf("gstreamer: HTTP stream request failed (status %d)", resp.StatusCode)
	}

	if initial {
		if resp.ContentLength > 0 {
			s.size = resp.ContentLength
		}
		if resp.StatusCode == http.StatusPartialContent {
			if total := parseContentRangeTotal(resp.Header.Get("Content-Range")); total > 0 {
				s.size = total
			}
			s.seekable = true
		} else if strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes") && s.size > 0 {
			s.seekable = true
		}
	}

	s.cancel = cancel
	s.body = resp.Body
	s.pos = offset
	s.gen++
	return nil
}

func parseContentRangeTotal(header string) int64 {
	// Format: "bytes 0-100/12345" or "bytes */12345"
	idx := strings.LastIndexByte(header, '/')
	if idx < 0 || idx+1 >= len(header) {
		return -1
	}
	totalStr := strings.TrimSpace(header[idx+1:])
	if totalStr == "*" {
		return -1
	}
	n, err := strconv.ParseInt(totalStr, 10, 64)
	if err != nil || n <= 0 {
		return -1
	}
	return n
}

func (s *httpStreamSource) Read(p []byte) (int, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, io.EOF
		}
		body := s.body
		gen := s.gen
		s.mu.Unlock()

		if body == nil {
			return 0, io.EOF
		}
		n, err := body.Read(p)
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, io.EOF
		}
		if s.gen != gen {
			// A concurrent Seek replaced the active HTTP response; retry on the new stream.
			s.mu.Unlock()
			continue
		}
		if n > 0 {
			s.pos += int64(n)
		}
		s.mu.Unlock()
		return n, err
	}
}

func (s *httpStreamSource) Seek(offset int64, whence int) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, errors.New("gstreamer: stream source closed")
	}

	var target int64
	switch whence {
	case io.SeekStart:
		target = offset
	case io.SeekCurrent:
		target = s.pos + offset
	case io.SeekEnd:
		if s.size < 0 {
			return 0, errors.New("gstreamer: unknown stream size for SeekEnd")
		}
		target = s.size + offset
	default:
		return 0, errors.New("gstreamer: invalid seek whence")
	}

	if target < 0 {
		return 0, errors.New("gstreamer: negative seek position")
	}
	if s.size >= 0 && target > s.size {
		target = s.size
	}
	if target == s.pos {
		return target, nil
	}

	// Short forward seek can avoid reconnecting.
	if target > s.pos && target-s.pos <= smallForwardSkipLimit && s.body != nil {
		skipped, err := io.CopyN(io.Discard, s.body, target-s.pos)
		s.pos += skipped
		if err == nil {
			return s.pos, nil
		}
	}

	if !s.seekable {
		return 0, errors.New("gstreamer: HTTP stream is not seekable")
	}
	if err := s.openAtLocked(target, false); err != nil {
		return 0, err
	}
	return s.pos, nil
}

func (s *httpStreamSource) Close() error {
	// Cancel closeCtx before locking so any in-flight HTTP request or
	// smallForwardSkip io.CopyN unblocks immediately.
	if s.closeCancel != nil {
		s.closeCancel()
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	body := s.body
	s.cancel = nil
	s.body = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if body != nil {
		return body.Close()
	}
	return nil
}

func (s *httpStreamSource) Size() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

func (s *httpStreamSource) Seekable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seekable
}
