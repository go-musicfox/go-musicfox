package playback

import (
	"math"
	"testing"
	"time"
)

func TestEnergyFollowsAudioAndDecays(t *testing.T) {
	const interval = time.Second / 30
	now := time.Unix(100, 0)
	var e Energy
	var levels [12]float64
	e.Advance(levels[:], now, 1, interval)
	if e.Level != 0 || e.Envelope != 0 {
		t.Fatal("silence produced artificial breathing")
	}
	for i := range levels {
		levels[i] = 0.8
	}
	e.Advance(levels[:], now.Add(interval), 1, interval)
	attack := e.Level
	if attack <= 0 || attack >= 0.8 {
		t.Fatalf("energy attack not smoothed: %v", attack)
	}
	// The second filter keeps brightness moving continuously while the envelope releases.
	var silence [12]float64
	for i := 2; i < 180; i++ {
		e.Advance(silence[:], now.Add(time.Duration(i)*interval), 1, interval)
	}
	if e.Level != 0 || e.Envelope != 0 {
		t.Fatalf("silence never settled: level %v, envelope %v", e.Level, e.Envelope)
	}
	levels[0] = math.NaN()
	levels[1] = math.Inf(1)
	e.Advance(levels[:], now.Add(6*time.Second), 2, interval)
	if math.IsNaN(e.Level) || math.IsInf(e.Level, 0) || e.Level <= 0 {
		t.Fatal("invalid PCM contaminated visible level or discarded valid audio")
	}
	e.Advance(silence[:], now.Add(7*time.Second), 3, interval)
	if e.Level != 0 || e.Envelope != 0 {
		t.Fatal("track change retained previous energy")
	}
	if e.Clock != interval.Seconds()*0.45 {
		t.Fatal("track change retained the previous animation clock")
	}
}

func TestEnergyIgnoresInvalidPCMAndHighFrequencyLevels(t *testing.T) {
	const interval = time.Second / 30
	now := time.Unix(100, 0)
	levels := []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1, -0.5, 0, 0, 0, 0, 0, 0, 0, 1}
	var e Energy
	e.Advance(levels, now, 1, interval)
	if e.Level != 0 || e.Envelope != 0 {
		t.Fatal("invalid or high-frequency PCM produced breathing without bass energy")
	}
	levels[0] = 2
	levels[1] = 1
	var bounded Energy
	boundedLevels := append([]float64(nil), levels...)
	boundedLevels[0] = 1
	e.Advance(levels, now.Add(interval), 2, interval)
	bounded.Advance(boundedLevels, now.Add(interval), 2, interval)
	if e.Level != bounded.Level || e.Envelope != bounded.Envelope {
		t.Fatal("PCM above the normalized range was not clamped")
	}
}
