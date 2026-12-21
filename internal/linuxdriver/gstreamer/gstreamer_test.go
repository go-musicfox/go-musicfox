package gstreamer

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func packF32LE(vals ...float32) []byte {
	out := make([]byte, len(vals)*4)
	for i, v := range vals {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

func TestDeinterleaveF32LEStereo(t *testing.T) {
	raw := packF32LE(0.25, -0.25, 0.5, -0.5, 1.0, -1.0)
	var dstL, dstR []float32
	dstL, dstR = DeinterleaveF32LE(raw, 2, dstL, dstR)

	wantL := []float32{0.25, 0.5, 1.0}
	wantR := []float32{-0.25, -0.5, -1.0}
	if len(dstL) != len(wantL) || len(dstR) != len(wantR) {
		t.Fatalf("lengths = (%d, %d), want (%d, %d)", len(dstL), len(dstR), len(wantL), len(wantR))
	}
	for i := range wantL {
		if dstL[i] != wantL[i] || dstR[i] != wantR[i] {
			t.Fatalf("frame %d = (%v, %v), want (%v, %v)", i, dstL[i], dstR[i], wantL[i], wantR[i])
		}
	}

	// Reusing buffers with smaller frame count should not reallocate.
	ptrL := &dstL[0]
	ptrR := &dstR[0]
	dstL, dstR = DeinterleaveF32LE(packF32LE(0.1, 0.2), 2, dstL, dstR)
	if len(dstL) != 1 || dstL[0] != 0.1 || dstR[0] != 0.2 {
		t.Fatalf("reused frame = (%v, %v), want (0.1, 0.2)", dstL, dstR)
	}
	if &dstL[0] != ptrL || &dstR[0] != ptrR {
		t.Fatal("expected backing slices to be reused")
	}
}

func TestDeinterleaveF32LEMonoAndMultichannel(t *testing.T) {
	mono := packF32LE(0.75, -0.5)
	l, r := DeinterleaveF32LE(mono, 1, nil, nil)
	if len(l) != 2 || l[0] != 0.75 || r[0] != 0.75 || l[1] != -0.5 || r[1] != -0.5 {
		t.Fatalf("mono = (%v, %v), want duplicated channels", l, r)
	}

	// 4-channel stream extracts first two channels.
	quad := packF32LE(1, 2, 3, 4, 5, 6, 7, 8)
	l, r = DeinterleaveF32LE(quad, 4, l, r)
	if len(l) != 2 || l[0] != 1 || r[0] != 2 || l[1] != 5 || r[1] != 6 {
		t.Fatalf("quad = (%v, %v), want ([1 5], [2 6])", l, r)
	}

	// Invalid / short inputs return empty slices cleanly.
	l, r = DeinterleaveF32LE([]byte{1, 2}, 2, l, r)
	if len(l) != 0 || len(r) != 0 {
		t.Fatalf("short input = (%d, %d), want (0, 0)", len(l), len(r))
	}
	l, r = DeinterleaveF32LE(mono, 0, l, r)
	if len(l) != 0 || len(r) != 0 {
		t.Fatalf("zero channels = (%d, %d), want (0, 0)", len(l), len(r))
	}
}

func TestProbeResultSummary(t *testing.T) {
	ready := ProbeResult{
		Ready:          true,
		SpectrumReady:  true,
		Version:        Version{Major: 1, Minor: 24, Micro: 2},
		PlaybinFactory: "playbin3",
		AudioSink:      "autoaudiosink",
	}
	if got := ready.Summary(); !strings.Contains(got, "1.24.2") || !strings.Contains(got, "playbin3") {
		t.Fatalf("unexpected ready summary: %q", got)
	}

	missing := ProbeResult{
		Ready:   false,
		Missing: []string{"flacdec", "souphttpsrc"},
		Err:     ErrUnavailable,
	}
	if got := missing.Summary(); !strings.Contains(got, "flacdec") || !strings.Contains(got, "souphttpsrc") {
		t.Fatalf("unexpected missing summary: %q", got)
	}
}

func TestUnsupportedPlatformStubReportsUnavailable(t *testing.T) {
	if runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" || runtime.GOARCH == "loong64" || runtime.GOARCH == "ppc64le" || runtime.GOARCH == "riscv64") {
		t.Skip("64-bit Linux runtime uses real GStreamer probe")
	}
	if Available() {
		t.Fatal("Available() = true on unsupported platform")
	}
	if _, err := NewPipeline(PipelineOptions{}); err == nil {
		t.Fatal("NewPipeline() succeeded on unsupported platform, want ErrUnsupported")
	}
}

func TestOpenStreamSourceLocalFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.bin")
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	src, err := OpenStreamSource(context.Background(), path, nil)
	if err != nil {
		t.Fatalf("OpenStreamSource(file) error = %v", err)
	}
	defer func() { _ = src.Close() }()

	if !src.Seekable() || src.Size() != int64(len(payload)) {
		t.Fatalf("Seekable=%v Size=%d, want true/%d", src.Seekable(), src.Size(), len(payload))
	}
	if pos, err := src.Seek(10, io.SeekStart); err != nil || pos != 10 {
		t.Fatalf("Seek(10) = (%d, %v), want (10, nil)", pos, err)
	}
	got, err := io.ReadAll(src)
	if err != nil {
		t.Fatalf("ReadAll error = %v", err)
	}
	if string(got) != "abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("ReadAll = %q, want %q", string(got), "abcdefghijklmnopqrstuvwxyz")
	}
}

func TestOpenStreamSourceHTTPRangeSeek(t *testing.T) {
	// Build a 128 KiB payload so seeking back/forward exercises HTTP Range requests.
	payload := bytes.Repeat([]byte("ABCDEFGH01234567"), 8*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "audio.flac", time.Unix(0, 0), bytes.NewReader(payload))
	}))
	defer srv.Close()

	src, err := OpenStreamSource(context.Background(), srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("OpenStreamSource(http) error = %v", err)
	}
	defer func() { _ = src.Close() }()

	if !src.Seekable() || src.Size() != int64(len(payload)) {
		t.Fatalf("Seekable=%v Size=%d, want true/%d", src.Seekable(), src.Size(), len(payload))
	}

	buf := make([]byte, 16)
	if _, err := io.ReadFull(src, buf); err != nil {
		t.Fatalf("initial read error = %v", err)
	}
	if string(buf) != "ABCDEFGH01234567" {
		t.Fatalf("initial read = %q", string(buf))
	}

	// Seek beyond smallForwardSkipLimit to trigger an HTTP Range GET.
	if pos, err := src.Seek(64*1024+4, io.SeekStart); err != nil || pos != 64*1024+4 {
		t.Fatalf("Seek(64KiB+4) = (%d, %v)", pos, err)
	}
	if _, err := io.ReadFull(src, buf[:8]); err != nil {
		t.Fatalf("range read error = %v", err)
	}
	if string(buf[:8]) != "EFGH0123" {
		t.Fatalf("range read = %q, want %q", string(buf[:8]), "EFGH0123")
	}

	// Seek backward via Range request.
	if pos, err := src.Seek(2, io.SeekStart); err != nil || pos != 2 {
		t.Fatalf("Seek(2) = (%d, %v)", pos, err)
	}
	if _, err := io.ReadFull(src, buf[:6]); err != nil {
		t.Fatalf("backward read error = %v", err)
	}
	if string(buf[:6]) != "CDEFGH" {
		t.Fatalf("backward read = %q, want %q", string(buf[:6]), "CDEFGH")
	}
}

func TestOpenStreamSourceHTTPConcurrentSeekAndClose(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789ABCDEF"), 16*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "audio.flac", time.Unix(0, 0), bytes.NewReader(payload))
	}))
	defer srv.Close()

	src, err := OpenStreamSource(context.Background(), srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("OpenStreamSource() error = %v", err)
	}
	defer func() { _ = src.Close() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for range 20 {
			_, _ = src.Read(buf)
		}
	}()

	for i := range 10 {
		off := int64((i * 8192) % len(payload))
		if _, err := src.Seek(off, io.SeekStart); err != nil {
			t.Fatalf("concurrent Seek(%d) error = %v", off, err)
		}
	}

	if err := src.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	<-done
}
