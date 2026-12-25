package player

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestBeepCacheWaitsPastFLACMetadata(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A STREAMINFO block followed by a large final PADDING block.
		const metadataEnd = 330647
		data := make([]byte, metadataEnd+128*1024)
		copy(data, "fLaC")
		data[7] = 34
		binary.BigEndian.PutUint32(data[42:], 0x81000000|(metadataEnd-46))
		r, err := os.CreateTemp(t.TempDir(), "cache")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, err := r.WriteAt(data[:2048], 0); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- waitForBeepCache(r, make(chan struct{})) }()
		synctest.Wait()
		select {
		case err := <-result:
			t.Fatalf("started inside the padding block: %v", err)
		default:
		}
		if _, err := r.WriteAt(data[2048:], 2048); err != nil {
			t.Fatal(err)
		}
		// The writer is still open. Do not require the entire song.
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if pos, err := r.Seek(0, io.SeekCurrent); err != nil || pos != 0 {
			t.Fatal("cache probe moved the decoder cursor")
		}
	})
}

func TestBeepCacheShortRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := bytes.NewReader([]byte("fLaC"))
		copied := make(chan struct{})
		start := time.Now()
		if err := waitForBeepCache(r, copied); err != context.DeadlineExceeded {
			t.Fatalf("stalled writer: %v", err)
		}
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Fatalf("startup timeout = %v", elapsed)
		}
		close(copied)
		if err := waitForBeepCache(r, copied); err != nil {
			t.Fatalf("completed input should reach the decoder: %v", err)
		}
	})
}
