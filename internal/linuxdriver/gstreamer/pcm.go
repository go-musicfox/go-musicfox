package gstreamer

import (
	"encoding/binary"
	"math"
)

// DeinterleaveF32LE decodes packed little-endian 32-bit float PCM bytes into
// left and right float32 slices. It reuses dstL and dstR backing arrays when
// their capacity is sufficient to avoid per-buffer heap allocations on the
// GStreamer streaming thread.
//
// For mono input (channels == 1), the single channel is duplicated to both L
// and R so downstream stereo analyzers behave consistently. For channels >= 2,
// channels 0 and 1 are extracted as L and R.
func DeinterleaveF32LE(raw []byte, channels int, dstL, dstR []float32) ([]float32, []float32) {
	if channels <= 0 || len(raw) < 4*channels {
		return dstL[:0], dstR[:0]
	}
	frameBytes := 4 * channels
	frames := len(raw) / frameBytes
	if frames == 0 {
		return dstL[:0], dstR[:0]
	}

	if cap(dstL) < frames {
		dstL = make([]float32, frames)
	} else {
		dstL = dstL[:frames]
	}
	if cap(dstR) < frames {
		dstR = make([]float32, frames)
	} else {
		dstR = dstR[:frames]
	}

	if channels == 1 {
		for i := range frames {
			sample := math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
			dstL[i] = sample
			dstR[i] = sample
		}
		return dstL, dstR
	}

	for i := range frames {
		off := i * frameBytes
		dstL[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[off:]))
		dstR[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[off+4:]))
	}
	return dstL, dstR
}
