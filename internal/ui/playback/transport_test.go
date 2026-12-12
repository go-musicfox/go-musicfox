package playback

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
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
	p.deps.Activity = &ControlActivity{}
	p.deps.Control = p.deps.Activity.Record
	p.controlKeys = map[string]keybindings.OperateType{
		"n": keybindings.OpNext,
		",": keybindings.OpLikePlayingSong,
		"v": keybindings.OpSeekForward5s,
		"x": keybindings.OpSeekBackward1s,
	}
	p.View(a)
	if gap := p.controlButtons[controlSeekForward].x - (p.controlButtons[controlToggle].x + p.controlButtons[controlToggle].width); gap != controlButtonGap {
		t.Fatalf("control gap = %d, want %d", gap, controlButtonGap)
	}

	if _, cmd := p.Update(tea.KeyPressMsg{Code: 'n'}, a); cmd == nil || !p.controlFlashes[controlNext] {
		t.Fatalf("next operation did not flash its control: cmd=%t", cmd != nil)
	}
	if view := p.View(a); !strings.Contains(view, themeButtonHoverView(symbol.Get(symbol.Next), false)) {
		t.Fatal("flashed next button was not highlighted")
	}
	p.Update(playbackControlFlashMsg{page: p, index: controlNext, token: p.flashTokens[controlNext]}, a)
	if p.controlFlashes[controlNext] {
		t.Fatal("flash message did not clear the highlight")
	}
	if view := p.View(a); strings.Contains(view, themeButtonHoverView(symbol.Get(symbol.Next), false)) {
		t.Fatal("highlight persisted after the flash expired")
	}

	_, request := p.Update(tea.KeyPressMsg{Code: ','}, a)
	if p.controlFlashes[controlLike] {
		t.Fatal("like flashed before the business operation completed")
	}
	liked = true
	p.deps.Activity.Record(keybindings.OpLikePlayingSong)
	p.Update(p.Msg(), a)
	if request == nil || !p.controlFlashes[controlLike] {
		t.Fatal("completed like did not flash the heart")
	}
	if view := p.View(a); !strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), true, false, true)) {
		t.Fatal("flashed heart was not highlighted")
	}

	for _, tc := range []struct {
		key   rune
		index int
		sym   symbol.Key
	}{
		{'v', controlSeekForward, symbol.SeekForward},
		{'x', controlSeekBackward, symbol.SeekBackward},
	} {
		if _, cmd := p.Update(tea.KeyPressMsg{Code: tc.key, Text: string(tc.key)}, a); cmd == nil || !p.controlFlashes[tc.index] {
			t.Fatalf("seek %q did not flash its control", tc.key)
		}
		if view := p.View(a); !strings.Contains(view, themeButtonHoverView(symbol.Get(tc.sym), false)) {
			t.Fatalf("seek %q did not render a highlighted control", tc.key)
		}
	}
}

func TestPlaybackHeartUsesTransportStylesAndThemeLikedColor(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	activatePageTestSymbols(t, map[string]string{"favorite": "H", "previous": "P"})
	theme := style.DefaultDarkTheme()
	theme.Custom = configs.AppCustomStyles{
		PlaybarHeartLiked:   style.Highlight{Fg: lipgloss.Color("#CC1234")},
		PlaybarHeartUnliked: style.Highlight{Fg: lipgloss.Color("#DDCC11")},
		PlaybarHover:        style.Highlight{Fg: lipgloss.Color("#00FF00")},
	}
	set := style.NewStyleSet(theme)
	set.ButtonBlurred = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	set.Button = lipgloss.NewStyle().Foreground(lipgloss.Color("#33AAFF")).Bold(true)
	style.SetStyleSet(set)
	liked := false
	p.deps.Liked = func(int64) bool { return liked }
	p.deps.ToggleLike = func(int64) tea.Cmd { return nil }
	configs.AppConfig.Main.PlaybackPage.CoverColors = true
	server, _ := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 220, G: 160, B: 60, A: 255}))
	state.song.PicUrl = server.URL
	applyPlaybackPaletteCommand(t, p)
	for _, coverColors := range []bool{true, false} {
		configs.AppConfig.Main.PlaybackPage.CoverColors = coverColors
		for _, tc := range []struct {
			name                    string
			liked, focused, hovered bool
		}{
			{"idle", false, false, false},
			{"hovered", false, false, true},
			{"focused", false, true, false},
			{"liked", true, false, false},
			{"liked hovered", true, false, true},
			{"liked focused", true, true, false},
		} {
			liked = tc.liked
			p.buttonFocused, p.controlFocus = tc.focused, controlLike
			p.controlHover = -1
			if tc.hovered {
				p.controlHover = controlLike
			}
			screen := formStyledScreen(p.View(a))
			heart := p.controlButtons[controlLike]
			want := set.ButtonBlurred
			if tc.focused || tc.hovered {
				want = set.Button
			} else if tc.liked {
				want = want.Foreground(configs.GetCurrentAppColors().PlaybarHeartLiked.GetForeground())
			}
			cell := screen.CellAt(heart.x, p.buttonY)
			assertCellForeground(t, cell, want.GetForeground())
			if expected := formStyledScreen(want.Render("H")).CellAt(0, 0); cell.Style.Attrs != expected.Style.Attrs || cell.Style.Underline != expected.Style.Underline {
				t.Fatalf("%s (cover colors %t): heart style differs from transport/theme style", tc.name, coverColors)
			}
		}
	}
}
