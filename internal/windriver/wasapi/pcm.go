// Package wasapi provides pure-Go Windows WASAPI process loopback audio capture
// and stereo PCM helper routines for real-time spectrum analysis.
package wasapi

import "time"

const (
	// DefaultSampleRate is the default capture sample rate requested from the
	// WASAPI process loopback virtual device. 48 kHz matches Windows' native
	// shared-mode mixer rate on most hardware and avoids extra resampling.
	DefaultSampleRate uint32 = 48000

	// DefaultChannels is stereo (left + right).
	DefaultChannels uint16 = 2

	// DefaultActivateTimeout bounds ActivateAudioInterfaceAsync waiting so an
	// unresponsive audio service cannot stall player startup.
	DefaultActivateTimeout = 2 * time.Second

	// MaxCompensationGain caps post-volume loopback compensation (+20 dB) so
	// very low player volume settings do not over-amplify quantization noise.
	MaxCompensationGain float32 = 10.0
)

// Handler receives decoded stereo float32 PCM frames. samplesL and samplesR
// are only valid for the duration of the callback and must be copied by the
// receiver if retained.
type Handler func(sampleRate float64, samplesL, samplesR []float32)

// Options configures a Windows WASAPI process loopback capture session.
type Options struct {
	// ProcessID is the target process whose audio (and child process tree)
	// should be captured. Zero defaults to the current process ID.
	ProcessID uint32

	// SampleRate is the requested capture sample rate in Hz. Zero defaults to
	// DefaultSampleRate.
	SampleRate uint32

	// Handler receives captured PCM frames. May be replaced later via
	// SetHandler (e.g. on track transitions).
	Handler Handler

	// GainFn optionally returns a linear gain factor applied to captured
	// samples before invoking Handler (used to compensate for post-volume
	// loopback attenuation). Nil implies unity gain (1.0).
	GainFn func() float32

	// ActivateTimeout bounds each asynchronous WASAPI activation call. Zero
	// defaults to DefaultActivateTimeout.
	ActivateTimeout time.Duration
}

// VolumeCompensationGain returns a linear gain multiplier that compensates for
// post-volume loopback attenuation given a 0..100 player volume percentage.
// Muted playback (<= 0) returns 0; full volume (>= 100) returns 1; very low
// non-zero volumes are clamped to MaxCompensationGain.
func VolumeCompensationGain(volumePercent int) float32 {
	if volumePercent <= 0 {
		return 0
	}
	if volumePercent >= 100 {
		return 1
	}
	gain := 100.0 / float32(volumePercent)
	if gain > MaxCompensationGain {
		return MaxCompensationGain
	}
	return gain
}

// DeinterleaveFloat32Stereo splits interleaved stereo float32 samples
// ([L0, R0, L1, R1, ...]) into separate left and right channel slices, reusing
// dstL and dstR when their capacities suffice. When gain != 1, samples are
// scaled by gain and clamped to [-1, 1]; when gain <= 0, outputs are zeroed.
func DeinterleaveFloat32Stereo(interleaved []float32, frames int, gain float32, dstL, dstR []float32) (outL, outR []float32) {
	if frames <= 0 || len(interleaved) < frames*2 {
		return dstL[:0], dstR[:0]
	}
	outL = ensureFloat32Cap(dstL, frames)
	outR = ensureFloat32Cap(dstR, frames)

	if gain <= 0 {
		clear(outL)
		clear(outR)
		return outL, outR
	}

	if gain == 1 {
		for i := range frames {
			outL[i] = interleaved[i*2]
			outR[i] = interleaved[i*2+1]
		}
		return outL, outR
	}

	for i := range frames {
		outL[i] = clampSample(interleaved[i*2] * gain)
		outR[i] = clampSample(interleaved[i*2+1] * gain)
	}
	return outL, outR
}

// FillSilence returns zero-filled stereo slices of length frames, reusing dstL
// and dstR when their capacities suffice.
func FillSilence(frames int, dstL, dstR []float32) (outL, outR []float32) {
	if frames <= 0 {
		return dstL[:0], dstR[:0]
	}
	outL = ensureFloat32Cap(dstL, frames)
	outR = ensureFloat32Cap(dstR, frames)
	clear(outL)
	clear(outR)
	return outL, outR
}

func ensureFloat32Cap(buf []float32, n int) []float32 {
	if cap(buf) < n {
		return make([]float32, n)
	}
	return buf[:n]
}

func clampSample(v float32) float32 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}
