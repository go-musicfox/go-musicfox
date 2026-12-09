package playback

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/symbol"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
)

func TestPlaybackTransportFocusCyclesAndSmallWindow(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	p.deps.Liked = func(int64) bool { return false }
	p.deps.ToggleLike = func(int64) tea.Cmd { return nil }
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != controlClose {
		t.Fatal("first Tab must preserve collapse focus")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != controlLike {
		t.Fatal("Tab did not cycle to the leftmost like button")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, a)
	if p.controlFocus != controlClose {
		t.Fatal("shift-tab did not reverse focus")
	}
	a.Update(tea.WindowSizeMsg{Width: 6, Height: 4})
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != controlClose {
		t.Fatal("narrow screen focused hidden transport button")
	}
}

func TestPlaybackKeyboardActionsFlashControls(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	liked := false
	p.deps.Liked = func(int64) bool { return liked }
	p.deps.ToggleLike = func(int64) tea.Cmd { return func() tea.Msg { liked = !liked; return nil } }
	p.controlKeys = map[string]keybindings.OperateType{
		"n": keybindings.OpNext,
		",": keybindings.OpLikePlayingSong,
	}
	p.View(a)
	if gap := p.controlButtons[controlNext].x - (p.controlButtons[controlToggle].x + p.controlButtons[controlToggle].width); gap != controlButtonGap {
		t.Fatalf("control gap = %d, want %d", gap, controlButtonGap)
	}

	if _, cmd := p.Update(tea.KeyPressMsg{Code: 'n'}, a); cmd == nil || p.controlFlash != controlNext {
		t.Fatalf("next key did not flash its control: flash=%d cmd=%t", p.controlFlash, cmd != nil)
	}
	if view := p.View(a); !strings.Contains(view, themeButtonHoverView(symbol.Get(symbol.Next), false)) {
		t.Fatal("flashed next button was not highlighted")
	}
	p.Update(playbackControlFlashMsg{page: p, token: p.flashToken}, a)
	if p.controlFlash != -1 {
		t.Fatalf("flash message did not clear the highlight: %d", p.controlFlash)
	}
	if view := p.View(a); strings.Contains(view, themeButtonHoverView(symbol.Get(symbol.Next), false)) {
		t.Fatal("highlight persisted after the flash expired")
	}

	if _, cmd := p.Update(tea.KeyPressMsg{Code: ','}, a); cmd == nil || p.controlFlash != controlLike {
		t.Fatalf("like key did not flash the heart: flash=%d cmd=%t", p.controlFlash, cmd != nil)
	}
	if view := p.View(a); !strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), false, false, true)) {
		t.Fatal("flashed heart was not highlighted")
	}
}
