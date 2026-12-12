package playback

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackIconControlsAcrossPresets(t *testing.T) {
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			previous := symbol.Current()
			symbol.SetPreset(preset)
			t.Cleanup(func() { symbol.Activate(previous) })
			var calls []keybindings.OperateType
			p.deps.Control = func(op keybindings.OperateType) { calls = append(calls, op) }
			liked := false
			p.deps.Liked = func(int64) bool { return liked }
			p.deps.ToggleLike = func(int64) tea.Cmd { return func() tea.Msg { liked = !liked; return nil } }
			plain := ansi.Strip(p.View(a))
			for i, key := range []symbol.Key{symbol.Favorite, symbol.Previous, symbol.SeekBackward, symbol.Pause, symbol.SeekForward, symbol.Next, symbol.Close} {
				if i == controlLike && !p.likeVisible() {
					t.Fatalf("preset %s hid the like control", preset)
				}
				b := p.controlButtons[i]
				if b.width == 0 || !strings.Contains(plain, symbol.Get(key)) {
					t.Fatalf("preset %s missing icon %s", preset, key.Name())
				}
				if p.controlAt(b.x+b.width-1, p.buttonY) != i || p.controlAt(b.x+b.width, p.buttonY) == i {
					t.Fatal("icon hitbox does not match visible width")
				}
				if i != controlLike && i != controlClose {
					p.Update(tea.MouseClickMsg{X: b.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
				}
			}
			wantCalls := []keybindings.OperateType{
				keybindings.OpPrevious, keybindings.OpSeekBackward5s, keybindings.OpToggle,
				keybindings.OpSeekForward5s, keybindings.OpNext,
			}
			if len(calls) != len(wantCalls) {
				t.Fatalf("icon actions = %v, want %v", calls, wantCalls)
			}
			for i, want := range wantCalls {
				if calls[i] != want {
					t.Fatalf("icon actions = %v, want %v", calls, wantCalls)
				}
			}
			calls = nil
			p.Update(tea.MouseMotionMsg{X: p.controlButtons[controlSeekBackward].x, Y: p.buttonY, Mod: tea.ModShift}, a)
			shifted := ansi.Strip(p.View(a))
			for _, key := range []symbol.Key{symbol.SeekBackwardLong, symbol.SeekForwardLong} {
				if !strings.Contains(shifted, symbol.Get(key)) {
					t.Fatalf("preset %s missing shifted icon %s", preset, key.Name())
				}
			}
			p.Update(tea.MouseClickMsg{X: p.controlButtons[controlSeekBackward].x, Y: p.buttonY, Button: tea.MouseLeft, Mod: tea.ModShift}, a)
			p.Update(tea.MouseClickMsg{X: p.controlButtons[controlSeekForward].x, Y: p.buttonY, Button: tea.MouseLeft, Mod: tea.ModShift}, a)
			wantShiftCalls := []keybindings.OperateType{keybindings.OpSeekBackward10s, keybindings.OpSeekForward10s}
			if len(calls) != len(wantShiftCalls) {
				t.Fatalf("shifted icon actions = %v, want %v", calls, wantShiftCalls)
			}
			for i, want := range wantShiftCalls {
				if calls[i] != want {
					t.Fatalf("shifted icon actions = %v, want %v", calls, wantShiftCalls)
				}
			}
			state.status = types.Paused
			if paused := ansi.Strip(p.View(a)); !strings.Contains(paused, symbol.Get(symbol.Play)) {
				t.Fatal("paused control did not switch to play icon")
			}
			if preset == symbol.ASCII {
				controls := ansi.Strip(p.controlsView(80))
				for _, r := range controls {
					if r < 32 || r > 126 {
						t.Fatalf("ASCII controls contain %q", r)
					}
				}
			}
		})
	}
}

func TestPlaybackIconOverridesUpdateLayoutAndFocus(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	activatePageTestSymbols(t, map[string]string{"previous": "<<prev", "pause": "||", "next": ">>next", "close": "x"})
	p.View(a)
	if p.controlButtons[controlPrevious].width != ansi.StringWidth("<<prev") {
		t.Fatal("multi-character icon override truncated")
	}
	activatePageTestSymbols(t, map[string]string{"previous": "", "pause": "p", "next": "n", "close": "c"})
	p.View(a)
	if p.controlButtons[controlPrevious].width != 0 {
		t.Fatal("hidden symbol retained clickable control")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != controlToggle {
		t.Fatal("focus did not skip hidden icon")
	}
}
