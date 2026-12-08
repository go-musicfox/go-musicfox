package playback

import (
	tea "charm.land/bubbletea/v2"
	"testing"
)

func TestPlaybackTransportFocusCyclesAndSmallWindow(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != 3 {
		t.Fatal("first Tab must preserve collapse focus")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != 0 {
		t.Fatal("Tab did not cycle to previous button")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, a)
	if p.controlFocus != 3 {
		t.Fatal("shift-tab did not reverse focus")
	}
	a.Update(tea.WindowSizeMsg{Width: 10, Height: 4})
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != 3 {
		t.Fatal("narrow screen focused hidden transport button")
	}
}
