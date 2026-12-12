package ui

import (
	"context"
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
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestStandalonePageMenuTitleMatchesMainPageRow(t *testing.T) {
	const (
		width           = 80
		height          = 24
		mainTitle       = "MAIN_PAGE_TITLE"
		standaloneTitle = "STANDALONE_PAGE_TITLE"
	)

	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Theme.ShowTitle = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.MainMenu = &pageLayoutTestMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: mainTitle}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	app := model.NewApp(opts)
	_ = app.Run()
	if app.Main() == nil {
		t.Fatal("main page was not initialized")
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})

	wantRow := visibleRowContaining(t, app.Main().View(app), mainTitle, height)
	netease := &Netease{App: app}
	pages := map[string]model.Page{
		"search": NewSearchPage(netease),
		"login":  NewLoginPage(netease),
	}

	for name, page := range pages {
		t.Run(name, func(t *testing.T) {
			switch page := page.(type) {
			case *SearchPage:
				page.menuTitle = &model.MenuItem{Title: standaloneTitle}
			case *LoginPage:
				page.menuTitle = &model.MenuItem{Title: standaloneTitle}
			}

			view := page.View(app)
			gotHeight := lipgloss.Height(view)
			if gotHeight > height {
				t.Errorf("rendered height = %d, terminal height = %d", gotHeight, height)
			}
			if gotRow := visibleRowContaining(t, view, standaloneTitle, height); gotRow != wantRow {
				t.Errorf("visible menu title row = %d, main page row = %d", gotRow, wantRow)
			}
		})
	}
}

func TestTopStatusBarKeepsProgressBarOnLastRow(t *testing.T) {
	tests := []struct {
		name   string
		width  int
		height int
	}{
		{name: "small", width: 80, height: 18},
		{name: "tiny", width: 80, height: 16},
		{name: "compact", width: 80, height: 24},
		{name: "runtime size", width: 120, height: 30},
		{name: "tall", width: 80, height: 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if row := renderTopStatusProgressBarRow(t, tt.width, tt.height); row != tt.height-1 {
				t.Fatalf("progress bar row = %d, want last terminal row %d", row, tt.height-1)
			}
		})
	}
}

func renderTopStatusProgressBarRow(t *testing.T, width, height int) int {
	t.Helper()
	app := newTopStatusTestApp(t, width, height)
	view := app.Main().View(app)
	return visibleRowContaining(t, view, "00:00/01:00", height)
}

func newTopStatusTestApp(t *testing.T, width, height int) *model.App {
	t.Helper()

	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.StatusBar = &model.DefaultStatusBar{}
	opts.StatusBarPosition = model.StatusBarTop
	opts.DualColumn = true
	opts.BottomHeight = FixedTopBottomRows
	opts.MainMenu = &pageLayoutTestMenu{itemCount: 16}
	opts.MainMenuTitle = &model.MenuItem{Title: "HEADER_MARK"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	netease := &Netease{}
	state := songInfoTestState{song: structs.Song{Id: 1, Name: "Layout Song", Duration: time.Minute}}
	opts.Components = []model.Component{
		&LyricRenderer{netease: netease},
		NewSongInfoRenderer(netease, state),
		NewProgressRenderer(netease, state),
	}
	app := model.NewApp(opts)
	netease.App = app
	_ = app.Run()
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return app
}

// TestSmallTerminalMenuYieldsToPlaybar verifies that a short terminal reduces
// the menu page size instead of pushing the playbar off-screen.
func TestSmallTerminalMenuYieldsToPlaybar(t *testing.T) {
	app := newTopStatusTestApp(t, 80, 12)
	if got := app.Main().PageSize(); got >= 10 {
		t.Fatalf("menu page size at 80x12 = %d, want fewer than 10", got)
	}

	view := app.Main().View(app)
	if row := visibleRowContaining(t, view, "00:00/01:00", 12); row != 11 {
		t.Fatalf("progress bar row = %d, want last row 11", row)
	}
}

func visibleRowContaining(t *testing.T, view, marker string, height int) int {
	t.Helper()
	lines := strings.Split(ansi.Strip(view), "\n")
	firstVisible := max(0, len(lines)-height)
	for row, line := range lines[firstVisible:] {
		if strings.Contains(line, marker) {
			return row
		}
	}
	t.Fatalf("visible view does not contain %q", marker)
	return -1
}

type pageLayoutTestMenu struct {
	model.DefaultMenu
	itemCount int
}

func (pageLayoutTestMenu) GetMenuKey() string {
	return "page-layout-test"
}

func (pageLayoutTestMenu) HelpHints() []model.HelpHint {
	return nil
}

func (m pageLayoutTestMenu) MenuViews() []model.MenuItem {
	count := max(1, m.itemCount)
	items := make([]model.MenuItem, count)
	for i := range items {
		items[i] = model.MenuItem{Title: "item"}
	}
	return items
}

const resizeSyncProbePageType model.PageType = "resize_sync_probe"

type resizeSyncProbePage struct{}

func (*resizeSyncProbePage) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }
func (*resizeSyncProbePage) Type() model.PageType             { return resizeSyncProbePageType }
func (p *resizeSyncProbePage) Update(tea.Msg, *model.App) (model.Page, tea.Cmd) {
	return p, nil
}
func (*resizeSyncProbePage) View(*model.App) string { return "" }
func (*resizeSyncProbePage) Msg() tea.Msg           { return nil }

type resizeSyncProbeMenu struct {
	model.DefaultMenu
}

func (resizeSyncProbeMenu) GetMenuKey() string { return "resize-sync-probe" }

func (resizeSyncProbeMenu) MenuViews() []model.MenuItem {
	return []model.MenuItem{{Title: "probe"}}
}

func (resizeSyncProbeMenu) Action(*model.App, int) (model.Page, tea.Cmd) {
	return &resizeSyncProbePage{}, nil
}

// TestAppResizeSyncsMainLayoutFromCustomPage guards the resize path for custom
// pages: App dispatches WindowSizeMsg to the active page, and must also refresh
// Main's cached layout while it is off the page stack.
func TestAppResizeSyncsMainLayoutFromCustomPage(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Theme.ShowTitle = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.DualColumn = true
	opts.MainMenu = &resizeSyncProbeMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: "probe"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	app := model.NewApp(opts)
	_ = app.Run()

	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := app.Main().MenuStartColumn(); got != 16 {
		t.Fatalf("Main MenuStartColumn at 80x24 = %d, want 16", got)
	}

	if _, cmd := app.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		if msg := cmd(); msg != nil {
			app.Update(msg)
		}
	}
	if got := app.CurPage().Type(); got != resizeSyncProbePageType {
		t.Fatalf("active page = %q, want %q", got, resizeSyncProbePageType)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 48})

	if got := app.CurPage().Type(); got != resizeSyncProbePageType {
		t.Fatalf("resize switched active page to %q", got)
	}
	if got, want := app.Main().MenuStartColumn(), 160/3; got != want {
		t.Errorf("Main MenuStartColumn after resize = %d, want %d", got, want)
	}
	if got, want := app.Main().MenuStartRow(), 15; got != want {
		t.Errorf("Main MenuStartRow after resize = %d, want %d", got, want)
	}
}

// TestDynamicMenuShortTerminalLayout verifies that dynamic mode narrows the
// bottom reserve on a short terminal: unsupported spectrum is not reserved,
// lyrics fall back to compact rows, and the menu keeps usable rows while the
// playbar stays on the last row.
func TestDynamicMenuShortTerminalLayout(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.StatusBar = &model.DefaultStatusBar{}
	opts.StatusBarPosition = model.StatusBarTop
	opts.DualColumn = true
	opts.DynamicRowCount = true
	opts.MainMenu = &pageLayoutTestMenu{itemCount: 16}
	opts.MainMenuTitle = &model.MenuItem{Title: "HEADER_MARK"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	netease := &Netease{}
	lyricService := lyric.NewService(nil, false, 0, false)
	lyricRenderer := NewLyricRenderer(netease, lyricService, true)
	netease.lyricRenderer = lyricRenderer
	netease.spectrumRenderer = &SpectrumRenderer{}
	netease.spectrogramRenderer = &SpectrogramRenderer{}
	state := songInfoTestState{song: structs.Song{Id: 1, Name: "Layout Song", Duration: time.Minute}}
	opts.Components = []model.Component{
		lyricRenderer,
		NewSongInfoRenderer(netease, state),
		NewProgressRenderer(netease, state),
	}
	opts.BottomHeight = netease.DynamicMenuBottomHeight(0, 0)

	opts.WindowResizeHook = func(width, height int) {
		netease.SyncLayoutForWindow(width, height)
	}

	app := model.NewApp(opts)
	netease.App = app
	_ = app.Run()

	for _, tc := range []struct {
		height     int
		wantBottom int
	}{
		{height: 12, wantBottom: SongInfoLines + ProgressBarLines + 1},
		{height: 13, wantBottom: SongInfoLines + ProgressBarLines + 1},
		{height: 16, wantBottom: SongInfoLines + ProgressBarLines + 1},
		{height: 20, wantBottom: SongInfoLines + ProgressBarLines + 1 + CompactLyricLines + 1},
	} {
		_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: tc.height})
		if got := app.Options().BottomHeight; got != tc.wantBottom {
			t.Fatalf("BottomHeight at 80x%d = %d, want %d", tc.height, got, tc.wantBottom)
		}
		if got := app.Main().PageSize(); got < 3 {
			t.Fatalf("menu page size at 80x%d = %d, want at least 3", tc.height, got)
		}
		view := app.Main().View(app)
		if row := visibleRowContaining(t, view, "00:00/01:00", tc.height); row != tc.height-1 {
			t.Fatalf("progress bar row at 80x%d = %d, want last row %d", tc.height, row, tc.height-1)
		}
		lines := strings.Split(ansi.Strip(view), "\n")
		if len(lines) < 3 || !strings.Contains(lines[2], "HEADER_MARK") {
			t.Fatalf("menu title at 80x%d is not on row 2 (one blank line below the status bar)", tc.height)
		}
	}
}

func TestPageBackTitleFitsPresetsAndNarrowColumns(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	app, n := newFormPageTestApp(t)
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		for _, width := range []int{1, 8, 40} {
			app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			for _, start := range []int{0, 4} {
				top := 0
				view := pageMenuTitleViewWithBackAtRow(app, n.MustMain(), &top, &model.MenuItem{Title: "中🙂e\u0301 long title"}, false, start, 0)
				if got := lipgloss.Width(view); got > width {
					t.Errorf("%s width=%d start=%d renders %d cells: %q", preset, width, start, got, ansi.Strip(view))
				}
				if width > pageBackButtonWidth() && !strings.Contains(ansi.Strip(view), symbol.Get(symbol.Back)+" ") {
					t.Errorf("%s title missing back control: %q", preset, ansi.Strip(view))
				}
			}
		}
	}
}

func TestPreferenceTabsRespectPresetHitboxes(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	page := &StylePreferencePage{categories: []ne.StyleRecommendCategory{{Name: "曲风"}, {Name: "语种"}}, hoveredTab: -1}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		for _, width := range []int{3, 10, 40} {
			view := page.tabsView(5, width)
			if got := lipgloss.Width(view); got > width {
				t.Errorf("%s tabs width=%d, budget=%d", preset, got, width)
			}
			for i := range page.tabStarts {
				if page.tabEnds[i] > 5+width || page.tabAt(page.tabStarts[i], page.tabRowY) != i {
					t.Errorf("%s tab %d has invalid hitbox %d-%d", preset, i, page.tabStarts[i], page.tabEnds[i])
				}
			}
		}
	}
}

func TestPreferenceSelectionAlignsAcrossPresets(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	page := &StylePreferencePage{
		categories: []ne.StyleRecommendCategory{{Tags: []ne.StyleRecommendTag{{Name: "tag", TagID: 1}}}},
		hoveredTag: -1,
	}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		theme := stylePreferenceTheme(true)
		keys := stylePreferenceKeyMap()
		if keys.MultiSelect.Up.Help().Key != symbol.Get(symbol.Up) || keys.MultiSelect.Down.Help().Key != symbol.Get(symbol.Down) {
			t.Errorf("%s form help lost directional symbols", preset)
		}
		if got := theme.Focused.NextIndicator.String(); !strings.Contains(got, symbol.Get(symbol.Right)) {
			t.Errorf("%s next indicator=%q", preset, got)
		}
		if got := theme.Focused.PrevIndicator.String(); !strings.Contains(got, symbol.Get(symbol.Left)) {
			t.Errorf("%s previous indicator=%q", preset, got)
		}
		page.selected = nil
		unselected := ansi.Strip(page.tagRowView(0, 0))
		page.selected = []int64{1}
		selected := ansi.Strip(page.tagRowView(0, 1))
		if got, want := lipgloss.Width(selected), lipgloss.Width(unselected); got != want {
			t.Errorf("%s selected width=%d, unselected=%d", preset, got, want)
		}
		if !strings.Contains(selected, symbol.Get(symbol.Checkbox)) || !strings.HasPrefix(selected, symbol.Get(symbol.InputPrompt)+" ") {
			t.Errorf("%s selection lost its semantic indicators: %q", preset, selected)
		}
		if lipgloss.Width(theme.Focused.SelectedPrefix.String()) != lipgloss.Width(theme.Focused.UnselectedPrefix.String()) {
			t.Errorf("%s huh prefixes do not align", preset)
		}
		if got := lipgloss.Width(strings.TrimSuffix(selected, "tag")); got != stylePreferenceArrowIndent() {
			t.Errorf("%s overflow arrow indent=%d, tag prefix=%d", preset, stylePreferenceArrowIndent(), got)
		}
	}
}

func TestPreferenceHoverKeepsTabsAndTagsInPlace(t *testing.T) {
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	page := &StylePreferencePage{
		categories: []ne.StyleRecommendCategory{
			{Name: "曲风", Tags: []ne.StyleRecommendTag{{TagID: 1, Name: "tag"}}},
			{Name: "语种"},
		},
		hoveredTab: 1,
		hoveredTag: 0,
	}
	for _, color := range []string{"#12AB34", "#CB4567"} {
		ss := previous
		ss.MenuItemHover = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color("#142536")).Underline(true).Bold(false)
		ss.SelectedItem = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Underline(true)
		ss.Muted = ss.Muted.Underline(true)
		style.SetStyleSet(ss)
		for _, active := range []int{0, 1} {
			page.active = active
			view := page.tabsView(0, 80)
			x := visibleColumnContaining(t, view, 0, "语种")
			cell := formStyledScreen(view).CellAt(x, 0)
			assertCellForeground(t, cell, lipgloss.Color(color))
			if cell.Style.Underline != uv.UnderlineNone {
				t.Fatalf("active=%d hovered tab retained theme underline: %v", active, cell)
			}
		}
		page.active = 0
		for _, selected := range [][]int64{nil, {1}} {
			page.selected = selected
			view := page.tagRowView(0, 1)
			screen := formStyledScreen(view)
			for x := range lipgloss.Width(view) {
				if cell := screen.CellAt(x, 0); cell != nil && cell.Style.Underline != uv.UnderlineNone {
					t.Fatalf("selected=%v hovered tag retained theme underline: %v", selected, cell)
				}
			}
			x := visibleColumnContaining(t, view, 0, "tag")
			cell := screen.CellAt(x, 0)
			assertCellForeground(t, cell, lipgloss.Color(color))
			if len(selected) == 0 && (cell.Style.Attrs&uv.AttrBold != 0 || !colorsEqual(cell.Style.Bg, lipgloss.Color("#142536"))) {
				t.Fatalf("tag hover discarded theme weight/background: %v", cell)
			}
		}
	}
}

func TestPageBackHoverAlwaysSignalsNavigation(t *testing.T) {
	app, n := newFormPageTestApp(t)
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	page := NewSearchPage(n)
	page.backBtnHovered = true
	for _, color := range []string{"#12AB34", "#CB4567"} {
		ss := previous
		ss.BackButtonHover = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color("#142536")).Underline(false).Bold(false)
		style.SetStyleSet(ss)
		view := page.View(app)
		cell := formStyledScreen(view).CellAt(page.backBtnStartX, page.backBtnRowY)
		assertCellForeground(t, cell, lipgloss.Color(color))
		if cell.Style.Underline != uv.UnderlineSingle {
			t.Fatalf("back hover underline=%v, want navigation underline", cell.Style.Underline)
		}
		if cell.Style.Attrs&uv.AttrBold != 0 || !colorsEqual(cell.Style.Bg, lipgloss.Color("#142536")) {
			t.Fatalf("back hover discarded theme weight/background: %v", cell)
		}
	}
}
