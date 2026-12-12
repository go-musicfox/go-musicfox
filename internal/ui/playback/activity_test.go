package playback

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackBusinessActivityFlashesWithoutInput(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	state.status = types.Paused
	p.observedState = state.status
	p.deps.Activity = &ControlActivity{}
	p.deps.Liked = func(int64) bool { return false }
	p.deps.ToggleLike = func(int64) tea.Cmd { return nil }
	p.View(a)
	for _, tc := range []struct {
		op    keybindings.OperateType
		index int
		icon  symbol.Key
	}{
		{keybindings.OpPrevious, controlPrevious, symbol.Previous},
		{keybindings.OpNext, controlNext, symbol.Next},
		{keybindings.OpSeekBackward5s, controlSeekBackward, symbol.SeekBackward},
		{keybindings.OpSeekBackward1s, controlSeekBackward, symbol.SeekBackward},
		{keybindings.OpSeekBackward10s, controlSeekBackward, symbol.SeekBackward},
		{keybindings.OpSeekForward5s, controlSeekForward, symbol.SeekForward},
		{keybindings.OpSeekForward10s, controlSeekForward, symbol.SeekForward},
		{keybindings.OpToggle, controlToggle, symbol.Play},
		{keybindings.OpLikePlayingSong, controlLike, symbol.Favorite},
	} {
		p.deps.Activity.Record(tc.op)
		_, cmd := p.Update(p.Msg(), a)
		if cmd == nil || !p.controlFlashes[tc.index] {
			t.Fatalf("business operation %v did not flash while paused", tc.op)
		}
		view := p.View(a)
		want := themeButtonHoverView(symbol.Get(tc.icon), false)
		if tc.index == controlLike {
			want = likeButton(symbol.Get(tc.icon), false, false, true)
		}
		if !strings.Contains(view, want) {
			t.Fatalf("operation %v did not render highlighted icon", tc.op)
		}
	}
	old := playbackControlFlashMsg{page: p, index: controlNext, token: p.flashTokens[controlNext]}
	p.deps.Activity.Record(keybindings.OpNext)
	p.Update(p.Msg(), a)
	p.Update(old, a)
	if !p.controlFlashes[controlNext] || !p.controlFlashes[controlPrevious] {
		t.Fatal("older timeout or another operation erased active feedback")
	}
	p.Update(playbackControlFlashMsg{page: p, index: controlNext, token: p.flashTokens[controlNext]}, a)
	if p.controlFlashes[controlNext] || !p.controlFlashes[controlPrevious] {
		t.Fatal("flash expiry affected a different control")
	}
}

func TestPlaybackBusinessActivityDoesNotReplayOnEntry(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	activity := &ControlActivity{}
	activity.Record(keybindings.OpNext)
	p = New(Dependencies{State: p.state, Activity: activity}, a.MustMain())
	p.Update(p.Msg(), a)
	if p.controlFlashes[controlNext] {
		t.Fatal("entering playback replayed an old operation")
	}
	activity.Record(keybindings.OpVolumeUp)
	p.Update(p.Msg(), a)
	for _, active := range p.controlFlashes {
		if active {
			t.Fatal("volume operation flashed an unrelated button")
		}
	}
}

func TestPlaybackExternalStateChangeFlashesToggle(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	p.deps.Activity = &ControlActivity{}
	for _, status := range []types.State{types.Paused, types.Playing} {
		state.status = status
		p.Update(p.Msg(), a)
		if !p.controlFlashes[controlToggle] {
			t.Fatal("external engine state change did not flash toggle")
		}
		token := p.flashTokens[controlToggle]
		p.Update(playbackControlFlashMsg{page: p, index: controlToggle, token: token}, a)
		p.Update(p.Msg(), a)
		if p.controlFlashes[controlToggle] {
			t.Fatal("unchanged state restarted the flash")
		}
	}
}

func TestPlaybackInputWithoutBusinessActivityDoesNotFlash(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	p.deps.Activity = &ControlActivity{}
	p.controlKeys = map[string]keybindings.OperateType{"n": keybindings.OpNext}
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: 'n'}, a)
	b := p.controlButtons[controlNext]
	p.Update(tea.MouseClickMsg{X: b.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	if p.controlFlashes[controlNext] {
		t.Fatal("input flashed a button without a business operation")
	}
}
