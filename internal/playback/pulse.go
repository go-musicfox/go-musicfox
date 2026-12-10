package playback

// PulseShockCount bounds concurrent beat shockwaves.
const PulseShockCount = 6

type pulseShock struct {
	started  float64
	strength float64
}

// PulseState stores recent onset shockwaves on the effect timeline. The
// timeline freezes while paused, so waves keep their position.
type PulseState struct {
	shocks [PulseShockCount]pulseShock
	next   int
	songID int64
}

// EnsureSong discards shockwaves when the playing song changes.
func (p *PulseState) EnsureSong(songID int64) {
	if p.songID != songID {
		*p = PulseState{songID: songID}
	}
}

// Spawn records a shockwave starting at the current effect time.
func (p *PulseState) Spawn(started, strength float64) {
	p.shocks[p.next] = pulseShock{started: started, strength: Clamp(strength, 0, 1)}
	p.next = (p.next + 1) % PulseShockCount
}

// Shock returns one pool entry; strength zero means the slot is empty.
func (p *PulseState) Shock(index int) (started, strength float64) {
	if index < 0 || index >= PulseShockCount {
		return 0, 0
	}
	shock := p.shocks[index]
	return shock.started, shock.strength
}

// Reset drops all shockwaves while keeping no song association.
func (p *PulseState) Reset() { *p = PulseState{} }
