package player

import (
	"math"
	"strings"

	"github.com/gopxl/beep"
)

const (
	gstMaxLinearVolume = 10.0
	mpvMaxVolume       = 130.0
)

// EffectiveLoudnessGain normalizes a per-track linear gain multiplier so
// unset, non-positive, or non-finite values resolve to unity (1.0).
func EffectiveLoudnessGain(gain float64) float64 {
	if gain <= 0 || math.IsNaN(gain) || math.IsInf(gain, 0) {
		return 1.0
	}
	return gain
}

// applyLinearGain wraps streamer with constant per-sample linear scaling when
// gain differs from unity.
func applyLinearGain(s beep.Streamer, gain float64) beep.Streamer {
	g := EffectiveLoudnessGain(gain)
	if s == nil || math.Abs(g-1.0) <= 1e-6 {
		return s
	}
	return &linearGainStreamer{streamer: s, gain: g}
}

type linearGainStreamer struct {
	streamer beep.Streamer
	gain     float64
}

func (s *linearGainStreamer) Stream(samples [][2]float64) (int, bool) {
	n, ok := s.streamer.Stream(samples)
	g := s.gain
	for i := 0; i < n; i++ {
		samples[i][0] *= g
		samples[i][1] *= g
	}
	return n, ok
}

func (s *linearGainStreamer) Err() error {
	return s.streamer.Err()
}

// linearEffectiveVolume combines a 0..100 user volume with a per-track linear
// loudness multiplier and clamps the result to [0, maxLinear].
func linearEffectiveVolume(userVolume int, gain, maxLinear float64) float64 {
	v := (float64(userVolume) / 100.0) * EffectiveLoudnessGain(gain)
	if v < 0 {
		return 0
	}
	if v > maxLinear {
		return maxLinear
	}
	return v
}

// SupportsLoudness reports whether p applies per-track URLMusic.LoudnessGain.
func SupportsLoudness(p Player) bool {
	switch p.(type) {
	case nil, *mpdPlayer, *dlnaPlayer:
		return false
	default:
		return true
	}
}

// normalizeWinMediaURI converts raw "file://C:\..." local paths into valid
// "file:///C:/..." URIs for WinRT foundation.UriCreateUri.
func normalizeWinMediaURI(raw string) string {
	path, ok := strings.CutPrefix(raw, "file://")
	if !ok {
		return raw
	}
	path = strings.ReplaceAll(path, `\`, "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "file://" + path
}

// mpvEffectiveVolume converts a 0..100 user volume and linear amplitude gain
// into mpv's cubic volume scale (amplitude = (volume/100)^3).
func mpvEffectiveVolume(userVolume int, gain float64) float64 {
	if userVolume <= 0 {
		return 0
	}
	v := float64(userVolume) * math.Cbrt(EffectiveLoudnessGain(gain))
	if v > mpvMaxVolume {
		return mpvMaxVolume
	}
	return v
}
