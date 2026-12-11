package ui

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackBusinessControlsRecordRemoteAndDirectActions(t *testing.T) {
	engine := &playbackTransportAudio{status: types.Playing}
	p := &Player{Player: engine, netease: &Netease{}}
	for _, call := range []func(){p.Pause, p.Resume, p.Toggle,
		func() { p.handleControlSignal(CtrlSignal{Type: CtrlPaused}) },
		func() { p.handleControlSignal(CtrlSignal{Type: CtrlResume}) },
		func() { p.handleControlSignal(CtrlSignal{Type: CtrlToggle}) },
	} {
		before := p.controlActivity.Snapshot()
		call()
		after := p.controlActivity.Snapshot()
		changed := 0
		for i := range after {
			if after[i] != before[i] {
				changed++
				if after[i] != before[i]+1 {
					t.Fatalf("activity index %d = %d, before %d", i, after[i], before[i])
				}
			}
		}
		if changed != 1 {
			t.Fatalf("activity changed %d indices, before %v after %v", changed, before, after)
		}
	}
}
