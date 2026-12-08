package playback

import (
	"math"
	"time"
)

// Energy filters audio energy while keeping brightness and motion continuous.
type Energy struct {
	Level    float64
	Envelope float64
	Last     time.Time
	SongID   int64
	Clock    float64
}

// Advance samples the first twelve combined spectrum levels. The initial interval
// applies before the first timestamp, including after a song change.
func (e *Energy) Advance(levels []float64, now time.Time, songID int64, initialInterval time.Duration) {
	if e.SongID != songID {
		*e = Energy{SongID: songID}
	}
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
}
