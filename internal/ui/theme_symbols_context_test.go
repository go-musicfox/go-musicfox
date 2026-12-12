package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestCustomSymbolContextMenusFitAndPreserveText(t *testing.T) {
	previous := symbol.Current()
	locale := model.DefaultCatalog().Locale()
	t.Cleanup(func() { symbol.Activate(previous); model.SetLocale(locale); style.SetStyleSet(style.DefaultStyleSet()) })
	SetupI18n("zh")
	set, err := symbol.Resolve(symbol.Unicode, map[string]string{"album": "[CD]", "artist": "歌手", "comment": "[comment]", "favorite": "♥♥", "unfavorite": "", "share": "", "controls": "[ctl]", "back": "[back]"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{18, 40, 100} {
		symbol.Activate(set)
		theme := style.DefaultDarkTheme()
		theme.Symbols = set
		style.SetStyleSet(style.NewStyleSet(theme))
		items := buildGroupItems("song", "当前播放：「用户♥原文」", buildSongActions(&Netease{}, true), false)
		items = appendContextMenuGlobalItems(items, true)
		menu := &actionSymbolTestMenu{items: items}
		app, _ := newFormPageTestApp(t, func(opts *model.Options) { opts.MainMenu = menu; opts.DarkTheme = theme; opts.LightTheme = theme })
		app.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		app.Update(tea.MouseClickMsg(tea.Mouse{X: 1, Y: 1, Button: tea.MouseRight}))
		view := ansi.Strip(app.View().Content)
		for _, line := range strings.Split(view, "\n") {
			if lipgloss.Width(line) > width {
				t.Fatalf("width %d overflow: %q", width, line)
			}
		}
		if width >= 40 && (!strings.Contains(view, "[CD]") || !strings.Contains(view, "用户♥原文") || !strings.Contains(view, "[ctl]")) {
			t.Fatalf("custom context symbols/content missing: %q", view)
		}
	}
}

func TestBuildingInactiveStyleDoesNotPublishSymbols(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	first, err := symbol.Resolve(symbol.Unicode, map[string]string{"favorite": "[first]"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := symbol.Resolve(symbol.Unicode, map[string]string{"favorite": "[second]"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(first)
	generation := symbol.Generation()
	theme := style.DefaultDarkTheme()
	theme.Symbols = second
	ss := style.NewStyleSet(theme)
	if symbol.Get(symbol.Favorite) != "[first]" || symbol.Generation() != generation {
		t.Fatal("constructing inactive style published symbols")
	}
	style.SetStyleSet(ss)
	if symbol.Get(symbol.Favorite) != "[second]" {
		t.Fatal("activating style did not publish symbols")
	}
}
