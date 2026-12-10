package playback

import (
	"math"
	"time"
)

const (
	onsetFluxHistory = 16
	onsetRefractory  = 180 * time.Millisecond
)

// Energy filters audio energy while keeping brightness and motion continuous.
type Energy struct {
	Level    float64
	Envelope float64
	// Centroid is the normalized spectral centroid (0 bass .. 1 treble).
	Centroid float64
	// Pan is the smoothed channel balance (-1 right .. 1 left).
	Pan float64
	// Elapsed tracks effect time in seconds and freezes while paused.
	Elapsed float64
	// Punch decays quickly after an onset and drives the impact flash.
	Punch float64
	// Onset is true for the frame that detected a beat.
	Onset         bool
	OnsetStrength float64
	Interval      time.Duration
	Last          time.Time
	SongID        int64
	Clock         float64

	bassPrev    float64
	fluxHistory [onsetFluxHistory]float64
	fluxIndex   int
	fluxCount   int
	lastOnset   time.Time
}

// Advance samples the first twelve combined spectrum levels. The initial interval
// applies before the first timestamp, including after a song change.
func (e *Energy) Advance(levels []float64, now time.Time, songID int64, initialInterval time.Duration) {
	e.AdvanceStereo(levels, nil, nil, now, songID, initialInterval)
}

// AdvanceStereo also derives the spectral centroid and channel balance. Nil
// channel slices leave the pan unchanged, which keeps mono sources centered.
func (e *Energy) AdvanceStereo(levels, levelsL, levelsR []float64, now time.Time, songID int64, initialInterval time.Duration) {
	if e.SongID != songID {
		*e = Energy{SongID: songID, Centroid: 0.5}
	}
	e.Onset = false
	e.OnsetStrength = 0
	var sum float64
	for _, v := range levels[:12] {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		v = Clamp(v, 0, 1)
		sum += v * v
	}
	target := math.Sqrt(sum / 12)
	dt := initialInterval.Seconds()
	if !e.Last.IsZero() {
		dt = Clamp(now.Sub(e.Last).Seconds(), 0, 1)
	}
	e.Last = now
	e.Interval = time.Duration(dt * float64(time.Second))
	e.Elapsed += dt
	e.Punch *= math.Exp(-dt / 0.12)
	e.Clock += dt * (0.45 + 0.75*e.Level)
	tau := 0.45
	if target > e.Envelope {
		tau = 0.16
	}
	e.Envelope += (target - e.Envelope) * (1 - math.Exp(-dt/tau))
	e.Level += (e.Envelope - e.Level) * (1 - math.Exp(-dt/0.12))
	if e.Level < 0.001 && e.Envelope < 0.001 {
		e.Level, e.Envelope = 0, 0
	}
	e.updateCentroid(levels, dt)
	e.updatePan(levelsL, levelsR, dt)
	e.detectOnset(target, now)
}

func (e *Energy) detectOnset(target float64, now time.Time) {
	flux := max(0, target-e.bassPrev)
	e.bassPrev = target
	var sum float64
	for i := 0; i < e.fluxCount; i++ {
		sum += e.fluxHistory[i]
	}
	mean := 0.0
	if e.fluxCount > 0 {
		mean = sum / float64(e.fluxCount)
	}
	threshold := mean*1.6 + 0.012
	ready := e.fluxCount >= 4
	e.fluxHistory[e.fluxIndex] = flux
	e.fluxIndex = (e.fluxIndex + 1) % len(e.fluxHistory)
	if e.fluxCount < len(e.fluxHistory) {
		e.fluxCount++
	}
	if !ready || target < 0.06 || flux <= threshold {
		return
	}
	if !e.lastOnset.IsZero() && now.Sub(e.lastOnset) < onsetRefractory {
		return
	}
	e.Onset = true
	e.OnsetStrength = Clamp(0.35+(flux-threshold)*3, 0.35, 1)
	e.Punch = 1
	e.lastOnset = now
}

func (e *Energy) updateCentroid(levels []float64, dt float64) {
	if len(levels) < 2 || dt <= 0 {
		return
	}
	var weighted, total float64
	for band, raw := range levels {
		if math.IsNaN(raw) || math.IsInf(raw, 0) {
			continue
		}
		level := Clamp(raw, 0, 1)
		weighted += float64(band) * level
		total += level
	}
	if total <= 0.01 {
		return
	}
	target := weighted / total / float64(len(levels)-1)
	e.Centroid += (target - e.Centroid) * (1 - math.Exp(-dt/0.35))
}

func (e *Energy) updatePan(levelsL, levelsR []float64, dt float64) {
	if len(levelsL) == 0 || len(levelsR) == 0 || dt <= 0 {
		return
	}
	var sumL, sumR float64
	for band := range min(len(levelsL), len(levelsR)) {
		l, r := levelsL[band], levelsR[band]
		if math.IsNaN(l) || math.IsInf(l, 0) {
			l = 0
		}
		if math.IsNaN(r) || math.IsInf(r, 0) {
			r = 0
		}
		sumL += Clamp(l, 0, 1)
		sumR += Clamp(r, 0, 1)
	}
	target := 0.0
	if sumL+sumR > 1e-6 {
		target = (sumL - sumR) / (sumL + sumR)
	}
	e.Pan += (target - e.Pan) * (1 - math.Exp(-dt/0.25))
}
