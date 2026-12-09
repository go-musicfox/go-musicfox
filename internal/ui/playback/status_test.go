package playback

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackStatusUsesSeparateColorRoles(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	theme := style.DefaultDarkTheme()
	theme.Custom = configs.AppCustomStyles{
		PlaybarPlaying: style.Highlight{Fg: lipgloss.Color("#12AB34")},
		PlaybarPaused:  style.Highlight{Fg: lipgloss.Color("#CDA034")},
		PlaybarMode:    style.Highlight{Fg: lipgloss.Color("#A034CD")},
		PlaybarVolume:  style.Highlight{Fg: lipgloss.Color("#3456CD")},
	}
	style.SetStyleSet(style.NewStyleSet(theme))
	for _, status := range []types.State{types.Playing, types.Paused} {
		state.status = status
		text := p.statusLine()
		if ansi.Strip(text) == "" {
			t.Fatal("playback status absent")
		}
		screen := formStyledScreen(text)
		colors := configs.GetCurrentAppColors()
		stateColor := colors.PlaybarPlaying.GetForeground()
		if status == types.Paused {
			stateColor = colors.PlaybarPaused.GetForeground()
		}
		assertCellForeground(t, screen.CellAt(0, 0), stateColor)
		for x := range screen.Bounds().Dx() {
			cell := screen.CellAt(x, 0)
			if cell == nil {
				continue
			}
			switch cell.Content {
			case "列":
				assertCellForeground(t, cell, colors.PlaybarMode.GetForeground())
			case "音":
				assertCellForeground(t, cell, colors.PlaybarVolume.GetForeground())
			}
		}
	}
}

func TestPlaybackTrackTransitionNeverClosesPage(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	for _, status := range []types.State{types.Playing, types.Paused, types.Stopped, types.Playing} {
		state.status = status
		if status == types.Stopped {
			state.song = structs.Song{Id: 9, Name: "Next song", Duration: time.Minute}
		}
		next, _ := p.Update(p.Msg(), app)
		if next != p {
			t.Fatalf("state %v closed playback page", status)
		}
	}
	next, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, app)
	if next != p.back {
		t.Fatal("explicit return no longer works")
	}
}
