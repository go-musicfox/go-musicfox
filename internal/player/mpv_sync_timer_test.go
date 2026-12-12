package player

import (
	"testing"
	"time"
)

// TestSyncTimerPosition verifies how time-pos corrections are applied to the
// local timer.
func TestSyncTimerPosition(t *testing.T) {
	p := newTestMpvPlayer()
	defer p.timer.Stop()

	// A generation whose file-loaded has not arrived yet must be ignored: an
	// in-flight time-pos can still belong to the previous track.
	p.loadSeq = 3
	p.loadedSeq = 2
	p.timer.SetPassed(10 * time.Second)
	p.syncTimerPosition(50 * time.Second)
	if got := p.timer.Passed(); got != 10*time.Second {
		t.Fatalf("unloaded generation must not be corrected, got %v", got)
	}

	// Once the current track is loaded, a deviation above the threshold is
	// applied.
	p.loadedSeq = 3
	p.syncTimerPosition(50 * time.Second)
	if got := p.timer.Passed(); got != 50*time.Second {
		t.Fatalf("deviation above threshold should be corrected, got %v", got)
	}

	// A deviation inside the threshold is left alone so the UI progress stays
	// smooth between two property-change events.
	p.syncTimerPosition(51 * time.Second)
	if got := p.timer.Passed(); got != 50*time.Second {
		t.Fatalf("deviation within threshold should be ignored, got %v", got)
	}

	// A backward deviation above the threshold is corrected as well: mpv may
	// report a position behind the local timer after an underrun.
	p.syncTimerPosition(40 * time.Second)
	if got := p.timer.Passed(); got != 40*time.Second {
		t.Fatalf("backward deviation should be corrected, got %v", got)
	}
}

// TestSyncTimerPositionWithoutTimer makes sure a nil timer does not panic.
func TestSyncTimerPositionWithoutTimer(t *testing.T) {
	p := newTestMpvPlayer()
	p.timer.Stop()
	p.timer = nil
	p.loadSeq = 1
	p.loadedSeq = 1

	p.syncTimerPosition(30 * time.Second)
}
