package playback

import "testing"

func TestPulseStateSpawnsAndWraps(t *testing.T) {
	var state PulseState
	state.EnsureSong(1)
	state.Spawn(1.25, 0.6)
	started, strength := state.Shock(0)
	if started != 1.25 || strength != 0.6 {
		t.Fatalf("shock = (%v, %v), want (1.25, 0.6)", started, strength)
	}
	if _, empty := state.Shock(1); empty != 0 {
		t.Fatal("unused slot reported a strength")
	}
	for i := range PulseShockCount + 2 {
		state.Spawn(float64(i), 2)
	}
	for i := range PulseShockCount {
		if _, strength := state.Shock(i); strength != 1 {
			t.Fatalf("slot %d strength = %v, want clamped 1", i, strength)
		}
	}
	for _, index := range []int{-1, PulseShockCount} {
		if _, strength := state.Shock(index); strength != 0 {
			t.Fatalf("out-of-range slot %d reported a strength", index)
		}
	}
}

func TestPulseStateResetsOnSongChange(t *testing.T) {
	var state PulseState
	state.EnsureSong(1)
	state.Spawn(0.5, 1)
	state.EnsureSong(2)
	for i := range PulseShockCount {
		if _, strength := state.Shock(i); strength != 0 {
			t.Fatalf("song change kept slot %d", i)
		}
	}
	state.Spawn(1, 0.4)
	state.Reset()
	if _, strength := state.Shock(0); strength != 0 {
		t.Fatal("reset kept a shockwave")
	}
}
