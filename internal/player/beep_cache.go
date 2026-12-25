package player

import (
	"context"
	"encoding/binary"
	"io"
	"time"
)

// A growing file returns EOF even when its writer has more data. Keep the
// decoder at offset zero and share one startup deadline across all reads.
func waitForBeepCache(r io.ReaderAt, copied <-chan struct{}) error {
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	var header [4]byte
	read := func(offset int64) error {
		for {
			_, err := r.ReadAt(header[:], offset)
			if err != io.EOF {
				return err
			}
			select {
			case <-copied:
				// The last write can race with ReadAt. Let the decoder
				// handle the complete file, including short inputs.
				return io.EOF
			case <-timeout.C:
				return context.DeadlineExceeded
			case <-ticker.C:
			}
		}
	}

	// Check the signature rather than the advertised format. libFLAC
	// needs every metadata block, including any embedded cover, up front.
	var offset int64
	required := int64(512)
	err := read(0)
	if err == nil && string(header[:]) == "fLaC" {
		offset = 4
		for {
			if err = read(offset); err != nil {
				break
			}
			offset += 4 + int64(binary.BigEndian.Uint32(header[:])&0xffffff)
			if header[0]&0x80 != 0 {
				// Leave some audio buffered after the metadata.
				required = offset + 64*1024
				break
			}
		}
	}
	if err == nil {
		err = read(required - int64(len(header)))
	}
	if err == io.EOF {
		return nil
	}
	return err
}
