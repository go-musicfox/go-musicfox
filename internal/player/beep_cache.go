package player

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-musicfox/go-musicfox/utils/iox"
)

// Return a completion channel only if the copy is still in progress.
// The listener owns playback state, even when the copy outlives its track.
func bufferBeepCache(ctx context.Context, client *http.Client, rawURL string, r, w *os.File) (<-chan error, error) {
	var src io.ReadCloser
	var total int64
	if path, local := strings.CutPrefix(rawURL, "file://"); local {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		src = file
		if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
			total = info.Size()
		}
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		src, total = resp.Body, resp.ContentLength
	}

	copied := make(chan error, 1)
	go func() {
		_, err := iox.CopyClose(ctx, w, src)
		copied <- err
	}()
	complete, err := waitForBeepCache(ctx, r, copied, total)
	if err != nil || complete {
		return nil, err
	}
	// A fast local copy can finish before the first poll.
	select {
	case err := <-copied:
		return nil, err
	default:
		return copied, nil
	}
}

// Probe with ReadAt so the decoder still starts at byte zero. The bool reports
// whether the copy completed during startup, including for short files.
func waitForBeepCache(ctx context.Context, r *os.File, copied <-chan error, total int64) (bool, error) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	lastGrowth := time.Now()
	var size int64
	var complete bool

	// A single picture can take longer than the idle timeout to download.
	wait := func(end int64) error {
		for size < end && !complete {
			info, err := r.Stat()
			if err != nil {
				return err
			}
			if info.Size() > size {
				size = info.Size()
				lastGrowth = time.Now()
			}
			if size >= end {
				break
			}
			if time.Since(lastGrowth) >= 5*time.Second {
				return context.DeadlineExceeded
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case err := <-copied:
				complete = true
				return err
			case <-ticker.C:
			}
		}
		return nil
	}

	read := func(buf []byte, offset int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := wait(offset + int64(len(buf))); err != nil {
			return err
		}
		_, err := r.ReadAt(buf, offset)
		return err
	}
	end, err := beepCacheTarget(read, total)
	if err == io.EOF && complete {
		// Leave short, completed inputs to the decoder.
		return true, nil
	}
	if err == nil {
		err = wait(end)
	}
	return complete, err
}

// Only inspect metadata headers. Reserve some audio after the metadata rather
// than counting an embedded picture towards the decoder's startup buffer.
func beepCacheTarget(read func([]byte, int64) error, total int64) (int64, error) {
	const audio = 2 * 1024
	var header [10]byte
	if err := read(header[:4], 0); err != nil {
		return 0, err
	}
	switch {
	case string(header[:3]) == "ID3":
		if err := read(header[4:], 4); err != nil {
			return 0, err
		}
		var size int64
		for _, b := range header[6:] {
			if b&0x80 != 0 {
				return 0, errors.New("invalid ID3v2 tag size")
			}
			size = size<<7 | int64(b)
		}
		offset := 10 + size
		if header[3] == 4 && header[5]&0x10 != 0 {
			offset += 10 // ID3v2.4 footer
		}
		if total > 0 && offset > total {
			return 0, io.ErrUnexpectedEOF
		}
		return offset + audio, nil
	case string(header[:4]) == "fLaC":
		offset := int64(4)
		for {
			if err := read(header[:4], offset); err != nil {
				return 0, err
			}
			if header[0]&0x7f == 127 {
				return 0, errors.New("invalid FLAC metadata block type")
			}
			offset += 4 + int64(binary.BigEndian.Uint32(header[:4])&0xffffff)
			if total > 0 && offset > total {
				return 0, io.ErrUnexpectedEOF
			}
			if header[0]&0x80 != 0 {
				return offset + 64*1024, nil
			}
		}
	default:
		return audio, nil
	}
}
