package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestMultiroomDisabledPlaybackRendering(t *testing.T) {
	for _, light := range []bool{false, true} {
		for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
			t.Run(fmt.Sprintf("light=%t/%s", light, preset), func(t *testing.T) {
				app, n, _ := newMultiroomControlTestApp(t)
				previousStyle, previousSymbols := style.CurrentStyleSet(), symbol.Current()
				theme := style.DefaultDarkTheme()
				if light {
					theme = style.DefaultLightTheme()
				}
				style.SetStyleSet(style.NewStyleSet(theme))
				symbol.Activate(symbol.Default(preset))
				t.Cleanup(func() { style.SetStyleSet(previousStyle); symbol.Activate(previousSymbols) })
				state := progressTestState{song: structs.Song{Id: 1, Name: "Room song", Artists: []structs.Artist{{Name: "Artist"}}, Duration: 4 * time.Minute}, passed: time.Minute}
				renderer := NewSongInfoRenderer(n, state)
				view, _ := renderer.View(app, app.MustMain())
				plain := ansi.Strip(view)
				if !strings.Contains(plain, "[房间同步·只读]") || !strings.Contains(plain, "50%") || !strings.Contains(plain, "Room song") || !strings.Contains(plain, "Artist") {
					t.Fatalf("disabled playbar is unclear: %q", plain)
				}
				regions := playbarRegions(state, app.MustMain().MenuStartColumn(), app.WindowWidth(), app.MustMain().CenterEverything(), true)
				screen := formStyledScreen(view)
				muted := style.CurrentStyleSet().Muted.GetForeground()
				for _, i := range []int{0, 1} {
					cell := screen.CellAt(regions[i].start, 0)
					if cell == nil || !colorsEqual(cell.Style.Fg, muted) {
						t.Fatalf("disabled region %v is not muted", regions[i].element)
					}
				}
				songColumn := lipgloss.Width(plain[:strings.Index(plain, "Room song")])
				if playbarElementAt(regions, songColumn) != PlaybarElementSongName {
					t.Fatal("room label shifted song hit region")
				}
				if colorsEqual(screen.CellAt(songColumn, 0).Style.Fg, muted) {
					t.Fatal("song title is disabled along with controls")
				}
				for _, hover := range []PlaybarElement{PlaybarElementMode, PlaybarElementState} {
					n.playbarHoveredElement = hover
					hovered, _ := renderer.View(app, app.MustMain())
					if hovered != view {
						t.Fatal("disabled control acquired hover styling")
					}
				}
				progress := NewProgressRenderer(n, state)
				for _, mode := range []string{"smooth", "wave", "glow"} {
					progress = NewProgressRenderer(n, state)
					configs.AppConfig.Theme.Progress.RenderMode = mode
					disabled, _ := progress.View(app, app.MustMain())
					if !strings.Contains(ansi.Strip(disabled), "01:00/04:00") {
						t.Fatal("disabled progress lost playback time")
					}
					cell := formStyledScreen(disabled).CellAt(0, 0)
					if cell == nil || !colorsEqual(cell.Style.Fg, muted) {
						t.Fatalf("%s progress is not disabled", mode)
					}
				}
				if code := n.together.Leave(); code != _struct.Success {
					t.Fatal(code)
				}
				n.playbarHoveredElement = PlaybarElementNone
				restored, _ := renderer.View(app, app.MustMain())
				if strings.Contains(ansi.Strip(restored), "只读") || !strings.Contains(ansi.Strip(restored), "[列表循环]") {
					t.Fatal("playbar cache kept room label after leaving")
				}
				restoredProgress, _ := progress.View(app, app.MustMain())
				if colorsEqual(formStyledScreen(restoredProgress).CellAt(0, 0).Style.Fg, muted) {
					t.Fatal("progress cache kept disabled color after leaving")
				}
			})
		}
	}
}

func TestMultiroomLabelFitsWidthsAndCenters(t *testing.T) {
	app, n, _ := newMultiroomControlTestApp(t)
	state := songInfoTestState{song: structs.Song{Id: 1, Name: "Room song", Artists: []structs.Artist{{Name: "Artist"}}}}
	for _, centered := range []bool{false, true} {
		app.Options().CenterEverything = centered
		for _, width := range []int{1, 8, 19, 40, 80} {
			app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			renderer := NewSongInfoRenderer(n, state)
			view, _ := renderer.View(app, app.MustMain())
			plain := strings.Split(ansi.Strip(view), "\n")[0]
			if lipgloss.Width(plain) != width {
				t.Fatalf("centered=%t width=%d got=%d", centered, width, lipgloss.Width(plain))
			}
			regions := playbarRegions(state, app.MustMain().MenuStartColumn(), width, centered, true)
			for _, text := range []struct {
				value   string
				element PlaybarElement
			}{{"Room song", PlaybarElementSongName}, {"Artist", PlaybarElementArtist}} {
				if i := strings.Index(plain, text.value); i >= 0 && playbarElementAt(regions, lipgloss.Width(plain[:i])) != text.element {
					t.Fatalf("centered=%t width=%d misaligned %s", centered, width, text.value)
				}
			}
		}
	}
}
