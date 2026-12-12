package ui

import (
	"strings"
	"testing"

	"charm.land/glamour/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestSymbolPresetFrameworkChromeAndMarkdown(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous); style.SetStyleSet(style.DefaultStyleSet()) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			symbol.SetPreset(preset)
			style.SetStyleSet(style.DefaultStyleSet())
			app, _ := newFormPageTestApp(t, func(opts *model.Options) { opts.StatusBar = &model.DefaultStatusBar{} })
			_, _ = app.Update(model.ShowNotificationMsg{Spec: model.NotificationSpec{Title: "Status", Message: "Ready", Level: model.NotificationSuccess}})
			plain := ansi.Strip(app.View().Content)
			if !strings.Contains(plain, "Ready") {
				t.Fatalf("missing notification: %q", plain)
			}
			if preset == symbol.ASCII {
				assertASCIIChrome(t, plain)
			}
			const source = "# Header\n\n> Quote\n\n- Item\n- [x] Done\n\n---\n\n| Key | Value |\n| --- | --- |\n| A | B |\n\n![image](https://example.com/image.png)\n"
			md := model.NewMarkdown(source)
			rendered, err := md.RenderToString(60)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(ansi.Strip(rendered), "Item") || !strings.Contains(ansi.Strip(rendered), "Quote") {
				t.Fatalf("dependency Markdown renderer lost content: %q", rendered)
			}
			user := model.NewMarkdown("用户原文 ♥ … →")
			rendered, err = user.RenderToString(60)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(ansi.Strip(rendered), "用户原文 ♥ … →") {
				t.Fatalf("modified user content: %q", rendered)
			}
		})
	}
}

func assertASCIIChrome(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if r > '~' {
			t.Fatalf("ASCII chrome leaked %U: %q", r, text)
		}
	}
}

func TestUnicodeChromeUsesBlankSegmentEdges(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous); style.SetStyleSet(style.DefaultStyleSet()) })
	symbol.SetPreset(symbol.Unicode)
	for _, theme := range []style.Theme{style.DefaultDarkTheme(), style.DefaultLightTheme()} {
		ss := style.NewStyleSet(theme)
		for _, edge := range []string{ss.MenuSelectedSepLeft, ss.MenuSelectedSepRight,
			ss.StatusBarTimeSepLeft, ss.StatusBarBreadcrumbSepRight} {
			if edge != " " {
				t.Errorf("Unicode chrome has visible segment edge %q", edge)
			}
		}
		style.SetStyleSet(ss)
		app, _ := newFormPageTestApp(t, func(opts *model.Options) { opts.StatusBar = &model.DefaultStatusBar{} })
		view := ansi.Strip(app.View().Content)
		if strings.ContainsAny(view, "▏▕") {
			t.Fatalf("Unicode menu/status bar still has decorative bars: %q", view)
		}
	}
}

func TestDependencyMarkdownSymbolsIgnoreThemeOverrides(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	set, err := symbol.Resolve(symbol.ASCII, map[string]string{
		"selected": "CUSTOM_SELECTED", "dot": "@", "right": "CUSTOM_RIGHT",
		"vertical": "!", "horizontal": "=", "junctionMiddle": "+",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)
	const content = "> Quote\n\n- Item\n- [x] Done\n\n![image](https://example.com/image.png)\n"
	renderer, err := glamour.NewTermRenderer(glamour.WithStylePath("dark"), glamour.WithWordWrap(60), glamour.WithPreservedNewLines())
	if err != nil {
		t.Fatal(err)
	}
	want, err := renderer.Render(content)
	if err != nil {
		t.Fatal(err)
	}
	got, err := model.NewMarkdown(content, model.WithMarkdownDarkStyle("dark"), model.WithMarkdownLightStyle("dark")).RenderToString(60)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("dependency markers were customized: got %q, want %q", got, want)
	}
}
