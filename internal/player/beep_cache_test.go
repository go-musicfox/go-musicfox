package player

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestBeepCacheWaitsPastMetadata(t *testing.T) {
	// A STREAMINFO block followed by a large final PADDING block.
	const metadataEnd = 330647
	flac := make([]byte, 46)
	copy(flac, "fLaC")
	flac[7] = 34
	binary.BigEndian.PutUint32(flac[42:], 0x81000000|(metadataEnd-46))

	for _, tc := range []struct {
		name          string
		header        []byte
		offset, audio int
	}{
		{"FLAC", flac, metadataEnd, 64 * 1024},
		{"ID3v2.3", []byte("ID3\x03\x00\x00\x00\x10\x00\x00"), 10 + 256*1024, 2048},
		{"ID3v2.4 footer", []byte("ID3\x04\x00\x10\x00\x00\x07\x76"), 1024 + 10, 2048},
		{"untagged MP3", []byte{0xff, 0xfb, 0xe0, 0x04}, 0, 2048},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, err := os.CreateTemp(t.TempDir(), "cache")
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				if _, err := r.Write(tc.header); err != nil {
					t.Fatal(err)
				}
				result := make(chan error, 1)
				go func() {
					_, err := waitForBeepCache(t.Context(), r, nil, 0)
					result <- err
				}()
				// Keep growing for longer than the idle timeout, including
				// writes entirely inside a single large metadata block.
				for _, size := range []int{max(512, tc.offset/2), tc.offset + tc.audio - 1} {
					time.Sleep(3 * time.Second)
					if err := r.Truncate(int64(size)); err != nil {
						t.Fatal(err)
					}
					time.Sleep(100 * time.Millisecond)
					select {
					case err := <-result:
						t.Fatalf("stopped waiting at %d: %v", size, err)
					default:
					}
				}
				if err := r.Truncate(int64(tc.offset + tc.audio)); err != nil {
					t.Fatal(err)
				}
				if err := <-result; err != nil {
					t.Fatal(err)
				}
				if pos, err := r.Seek(0, io.SeekCurrent); err != nil || pos != int64(len(tc.header)) {
					t.Fatal("cache probe moved the decoder cursor")
				}
			})
		})
	}
}

func TestBeepCacheShortRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, err := os.CreateTemp(t.TempDir(), "cache")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, err := r.WriteString("fLaC"); err != nil {
			t.Fatal(err)
		}
		copied := make(chan error, 1)
		start := time.Now()
		if _, err := waitForBeepCache(t.Context(), r, copied, 0); err != context.DeadlineExceeded {
			t.Fatalf("stalled writer: %v", err)
		}
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Fatalf("startup timeout = %v", elapsed)
		}
		copied <- nil
		if complete, err := waitForBeepCache(t.Context(), r, copied, 0); err != nil || !complete {
			t.Fatalf("completed input should reach the decoder: %v", err)
		}
		copied <- io.ErrUnexpectedEOF
		if _, err := waitForBeepCache(t.Context(), r, copied, 0); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("copy failure: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := waitForBeepCache(ctx, r, nil, 0); err != context.Canceled {
			t.Fatalf("canceled startup: %v", err)
		}
	})
}

func TestBeepCacheInvalidMetadata(t *testing.T) {
	for _, header := range []string{
		"fLaC\xff\x00\x00\x00",
		"fLaC\x81\xff\xff\xff",
		"ID3\x03\x00\x00\x00\x80\x00\x00",
		"ID3\x03\x00\x00\x00\x00\x10\x00",
	} {
		r := bytes.NewReader([]byte(header))
		read := func(buf []byte, offset int64) error {
			_, err := r.ReadAt(buf, offset)
			return err
		}
		if _, err := beepCacheTarget(read, 1024); err == nil {
			t.Errorf("accepted invalid metadata %x", header)
		}
	}
}
