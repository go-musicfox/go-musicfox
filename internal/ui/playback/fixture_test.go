package playback

import (
	"context"
	"image/color"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

type playbackTestMenu struct{ model.DefaultMenu }

func (playbackTestMenu) GetMenuKey() string          { return "playback-test" }
func (playbackTestMenu) HelpHints() []model.HelpHint { return nil }
func (playbackTestMenu) MenuViews() []model.MenuItem { return []model.MenuItem{{Title: "item"}} }

func newPlaybackTestApp(t *testing.T) *model.App {
	t.Helper()
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Theme.ShowTitle = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })
	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.MainMenu = &playbackTestMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: "Main"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard)}
	app := model.NewApp(opts)
	_ = app.Run()
	if app.Main() == nil {
		t.Fatal("main page was not initialized")
	}
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return app
}

type playbackTestCover struct {
	available            bool
	visible              bool
	col, row, cols, rows int
	views, clears        int
}

func (c *playbackTestCover) Available() bool      { return c.available }
func (c *playbackTestCover) InvalidatePlacement() { c.visible = false }
func (c *playbackTestCover) ClearDisplayed()      { c.visible = false; c.clears++ }
func (c *playbackTestCover) HideIfVisible() {
	if c.visible {
		c.ClearDisplayed()
	}
}
func (c *playbackTestCover) ViewAt(_ *model.App, col, row, cols, rows int) {
	c.visible = true
	c.col, c.row, c.cols, c.rows = col, row, cols, rows
	c.views++
}

func newPlaybackCoverTest(t *testing.T) (*model.App, *Page, *playbackPageTestState, *playbackTestCover) {
	t.Helper()
	app, p, state := newPlaybackPageTest(t)
	server, _ := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 210, G: 80, B: 60, A: 255}))
	state.song.PicUrl = server.URL
	cover := &playbackTestCover{available: true}
	p.cover = cover
	p.deps.Cover = cover
	return app, p, state, cover
}

// The fake records the presentation boundary without importing the host renderers.
type playbackTestVisualizer struct {
	start, end                      color.Color
	spectrumCalls, spectrogramCalls int
	paused                          bool
}

func (v *playbackTestVisualizer) SetPalette(start, end color.Color) { v.start, v.end = start, end }
func (v *playbackTestVisualizer) RenderSpectrum(_ player.SpectrumFrame, width, height int) string {
	v.spectrumCalls++
	return strings.Repeat(strings.Repeat("#", width)+"\n", height)
}
func (v *playbackTestVisualizer) RenderSpectrogram(_ player.SpectrumFrame, width, height int, _ time.Time, _ time.Duration, paused bool) string {
	v.spectrogramCalls++
	v.paused = paused
	return strings.Repeat(strings.Repeat(".", width)+"\n", height)
}
func (v *playbackTestVisualizer) Ramp(width int) []color.Color {
	start, end := v.start, v.end
	if start == nil {
		start = themePrimaryStyle().GetForeground()
	}
	if end == nil {
		end = start
	}
	return playback.Ramp(start, end, width)
}

func formStyledScreen(content string) uv.ScreenBuffer {
	width := max(lipgloss.Width(content), 1)
	height := strings.Count(content, "\n") + 1
	screen := uv.NewScreenBuffer(width, height)
	screen.Method = ansi.GraphemeWidth
	uv.NewStyledString(content).Draw(screen, screen.Bounds())
	return screen
}

func assertCellForeground(t *testing.T, cell *uv.Cell, want color.Color) {
	t.Helper()
	if cell == nil || cell.Style.Fg == nil {
		t.Fatalf("cell foreground = nil, want %v", want)
	}
	gotR, gotG, gotB, gotA := cell.Style.Fg.RGBA()
	wantR, wantG, wantB, wantA := want.RGBA()
	if gotR != wantR || gotG != wantG || gotB != wantB || gotA != wantA {
		t.Fatalf("cell foreground = %#x %#x %#x %#x, want %#x %#x %#x %#x", gotR, gotG, gotB, gotA, wantR, wantG, wantB, wantA)
	}
}
func colorsEqual(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	aR, aG, aB, aA := a.RGBA()
	bR, bG, bB, bA := b.RGBA()
	return aR == bR && aG == bG && aB == bB && aA == bA
}

func activatePageTestSymbols(t *testing.T, overrides map[string]string) {
	t.Helper()
	previous := symbol.Current()
	set, err := symbol.Resolve(symbol.Unicode, overrides, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)
	t.Cleanup(func() { symbol.Activate(previous) })
}

func assertPageBackground(t *testing.T, content string, width, height int, want color.Color) {
	t.Helper()
	screen := customPageStyledScreen(content, width, height)
	wantR, wantG, wantB, wantA := want.RGBA()
	for y := range height {
		for x := range width {
			cell := screen.CellAt(x, y)
			if cell == nil || cell.Width == 0 {
				continue
			}
			if cell.Style.Bg == nil {
				t.Fatalf("cell (%d,%d) content=%q has no app background", x, y, cell.Content)
			}
			gotR, gotG, gotB, gotA := cell.Style.Bg.RGBA()
			if gotR != wantR || gotG != wantG || gotB != wantB || gotA != wantA {
				t.Fatalf("cell (%d,%d) background = %v, want app background %v", x, y, cell.Style.Bg, want)
			}
		}
	}
}

func customPageStyledScreen(content string, width, height int) uv.ScreenBuffer {
	screen := uv.NewScreenBuffer(width, height)
	screen.Method = ansi.GraphemeWidth
	uv.NewStyledString(content).Draw(screen, screen.Bounds())
	return screen
}
func withAppBackgroundTheme(t *testing.T, appBg color.Color) {
	t.Helper()
	theme := style.DefaultDarkTheme()
	theme.AppBackground = style.Highlight{Bg: appBg}
	style.SetStyleSet(style.NewStyleSet(theme))
	t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })
}
