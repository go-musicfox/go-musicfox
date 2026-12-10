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

func TestEnergyDerivesCentroidAndPan(t *testing.T) {
	const interval = time.Second / 30
	now := time.Unix(200, 0)
	levels := make([]float64, 64)
	left := make([]float64, 64)
	right := make([]float64, 64)
	levels[0] = 0.8

	for band := 56; band < 64; band++ {
		levels[band] = 0.9
	}
	var high Energy
	for frame := range 90 {
		high.AdvanceStereo(levels, nil, nil, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	if high.Centroid < 0.7 {
		t.Fatalf("high-frequency centroid = %v, want treble bias", high.Centroid)
	}

	for band := range 64 {
		levels[band] = 0
	}
	for band := range 8 {
		levels[band] = 0.9
	}
	var low Energy
	for frame := range 90 {
		low.AdvanceStereo(levels, nil, nil, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	if low.Centroid > 0.3 {
		t.Fatalf("low-frequency centroid = %v, want bass bias", low.Centroid)
	}

	for band := range 64 {
		left[band], right[band] = 0.9, 0.1
	}
	var leftPan Energy
	for frame := range 90 {
		leftPan.AdvanceStereo(levels, left, right, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	if leftPan.Pan < 0.5 {
		t.Fatalf("left-heavy pan = %v, want positive", leftPan.Pan)
	}
	for band := range 64 {
		left[band], right[band] = 0.1, 0.9
	}
	var rightPan Energy
	for frame := range 90 {
		rightPan.AdvanceStereo(levels, left, right, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	if rightPan.Pan > -0.5 {
		t.Fatalf("right-heavy pan = %v, want negative", rightPan.Pan)
	}

	for band := range 64 {
		left[band], right[band] = 0.5, 0.5
	}
	var centered Energy
	centered.AdvanceStereo(levels, left, right, now, 1, interval)
	if math.Abs(centered.Pan) > 1e-6 {
		t.Fatalf("balanced channels produced pan %v", centered.Pan)
	}

	var reset Energy
	reset.AdvanceStereo(levels, left, right, now, 1, interval)
	reset.AdvanceStereo(make([]float64, 64), nil, nil, now.Add(3*time.Second), 2, interval)
	if reset.Centroid != 0.5 || reset.Pan != 0 || reset.SongID != 2 {
		t.Fatalf("song change did not reset derived signals: %+v", reset)
	}
}

func TestEnergyIgnoresInvalidDerivedSamples(t *testing.T) {
	levels := make([]float64, 64)
	for band := range levels {
		levels[band] = 0.4
	}
	levels[0], levels[1] = math.NaN(), math.Inf(1)
	left := append([]float64(nil), levels...)
	right := append([]float64(nil), levels...)
	left[2], right[3] = math.Inf(-1), math.NaN()
	var e Energy
	e.AdvanceStereo(levels, left, right, time.Unix(300, 0), 1, time.Second/30)
	if math.IsNaN(e.Centroid) || math.IsInf(e.Centroid, 0) || math.IsNaN(e.Pan) || math.IsInf(e.Pan, 0) {
		t.Fatalf("invalid samples contaminated derived signals: %+v", e)
	}
}

func TestEnergyDetectsOnsetsAndPunch(t *testing.T) {
	const interval = time.Second / 30
	now := time.Unix(400, 0)
	levels := make([]float64, 64)
	var e Energy
	for frame := range 5 {
		e.Advance(levels, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	for band := range 12 {
		levels[band] = 0.9
	}
	e.Advance(levels, now.Add(5*interval), 1, interval)
	if !e.Onset {
		t.Fatal("bass attack did not produce an onset")
	}
	if e.OnsetStrength < 0.35 || e.OnsetStrength > 1 {
		t.Fatalf("onset strength = %v, want 0.35..1", e.OnsetStrength)
	}
	if e.Punch < 0.9 {
		t.Fatalf("punch = %v, want a full impact", e.Punch)
	}
	if e.Elapsed <= 0 {
		t.Fatal("effect clock did not advance")
	}
	for frame := 6; frame < 12; frame++ {
		e.Advance(levels, now.Add(time.Duration(frame)*interval), 1, interval)
		if e.Onset {
			t.Fatal("sustained bass retriggered the onset")
		}
	}
	silence := make([]float64, 64)
	for frame := 12; frame < 60; frame++ {
		e.Advance(silence, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	if e.Punch > 0.02 {
		t.Fatalf("punch = %v, want it to decay", e.Punch)
	}
	e.Advance(silence, now.Add(6*time.Second), 2, interval)
	if e.Onset || e.Punch != 0 || e.bassPrev != 0 || !e.lastOnset.IsZero() {
		t.Fatalf("song change kept onset state: %+v", e)
	}
	if e.Elapsed > interval.Seconds()+1e-9 {
		t.Fatalf("song change kept effect time %v", e.Elapsed)
	}
}

func TestEnergyOnsetRefractory(t *testing.T) {
	const interval = time.Second / 30
	now := time.Unix(500, 0)
	levels := make([]float64, 64)
	var e Energy
	for frame := range 5 {
		e.Advance(levels, now.Add(time.Duration(frame)*interval), 1, interval)
	}
	for band := range 12 {
		levels[band] = 0.9
	}
	e.Advance(levels, now.Add(5*interval), 1, interval)
	if !e.Onset {
		t.Fatal("first onset was missed")
	}
	silence := make([]float64, 64)
	e.Advance(silence, now.Add(6*interval), 1, interval)
	e.Advance(levels, now.Add(8*interval), 1, interval)
	if e.Onset {
		t.Fatal("onset inside the refractory window fired")
	}
	e.Advance(silence, now.Add(9*interval), 1, interval)
	e.Advance(levels, now.Add(14*interval), 1, interval)
	if !e.Onset {
		t.Fatal("onset after the refractory window was missed")
	}
}
