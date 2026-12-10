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
		if after[2] != before[2]+1 {
			t.Fatalf("play/pause activity = %v, before %v", after, before)
		}
	}
}
