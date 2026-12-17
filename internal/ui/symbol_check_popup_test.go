package ui

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

func symbolCheckTestApp(t *testing.T) (*model.App, *Netease) {
	t.Helper()
	previous, previousStyle, locale := symbol.Current(), style.CurrentStyleSet(), model.DefaultCatalog().Locale()
	app, n := newFormPageTestApp(t)
	SetupI18n("zh")
	t.Cleanup(func() { style.SetStyleSet(previousStyle); symbol.Activate(previous); model.SetLocale(locale) })
	return app, n
}

func TestSymbolCheckPopupEntriesAndClose(t *testing.T) {
	app, n := symbolCheckTestApp(t)
	original := symbol.Current()
	menu := NewMainMenu(n)
	for _, item := range menu.menus {
		if item.Title == model.T(MsgSymbolCheckTitle) {
			t.Fatal("diagnostics still has a main menu entry")
		}
	}
	items := appendContextMenuGlobalItems(nil, false)
	item := items[len(items)-1]
	if item.ID != "generic:symbolCheck" {
		t.Fatal("diagnostics is not last in context menu")
	}
	page, _ := handleGenericContextAction(n, app, item.ID)
	if page != nil || !app.HasPopup() || app.CurPage() != app.MustMain() {
		t.Fatal("context action did not open a modal over current page")
	}
	app.View()
	app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.HasPopup() || symbol.Current() != original {
		t.Fatal("escape changed symbols or left modal open")
	}
	configs.AppConfig.Main.EnableMouseEvent = true
	spec := n.nerdFontHintSpec()
	if len(spec.Actions) != 1 || spec.Actions[0].ID != nerdFontHintOpenID || spec.Actions[0].Label != "进行自检" {
		t.Fatalf("first-run hint must only offer diagnostics: %+v", spec.Actions)
	}
	spec.OnAction(model.NotificationActionResult{ActionID: spec.Actions[0].ID})
	if !app.HasPopup() {
		t.Fatal("first-run notification no longer opens diagnostics")
	}
	app.View()
	app.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if app.HasPopup() || symbol.Current() != original {
		t.Fatal("q did not close without changing symbols")
	}
	configs.AppConfig.Main.EnableMouseEvent = false
	if spec := n.nerdFontHintSpec(); spec.Timeout != nerdFontHintTimeout || len(spec.Actions) != 0 {
		t.Fatal("keyboard-only first-run notification no longer times out")
	}
}

func TestSymbolCheckMarkdownCatalogAndScrolling(t *testing.T) {
	app, n := symbolCheckTestApp(t)
	set, err := symbol.Resolve(symbol.Unicode, map[string]string{"play": "`|*[]", "favorite": ""}, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)
	md := buildSymbolCheckMarkdown()
	for _, text := range []string{"# Symbol 自检", "| 配置键 | 符号 | 列宽 | 来源 |", "隐藏", "主题覆写", "无法检测终端字体覆盖"} {
		if !strings.Contains(md, text) {
			t.Errorf("missing %q", text)
		}
	}
	definitions := symbol.Definitions()
	for _, def := range definitions {
		if !strings.Contains(md, "| "+def.Name+" |") {
			t.Errorf("missing %s", def.Name)
		}
	}
	rendered, err := model.NewMarkdown(md).RenderToString(100)
	if err != nil || !strings.Contains(ansi.Strip(rendered), "`|*[]") {
		t.Fatalf("custom Markdown punctuation did not render literally: %v\n%s", err, ansi.Strip(rendered))
	}
	for _, size := range [][2]int{{120, 36}, {80, 24}, {40, 16}} {
		app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		showSymbolCheckPopup(n)
		view := ansi.Strip(app.View().Content)
		if !strings.Contains(view, "Symbol 自检") || !strings.Contains(view, "unicode") {
			t.Fatalf("missing modal title or actions:\n%s", view)
		}
		_, _, w, h, ok := app.TopModalBounds()
		if !ok || w > size[0] || h > size[1] {
			t.Fatalf("popup bounds %dx%d exceed %v", w, h, size)
		}
		if size[0] == 80 {
			t.Log("SELF CHECK POPUP\n" + view)
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		end := ansi.Strip(app.View().Content)
		if end == view || !strings.Contains(end, set.Get(definitions[len(definitions)-1].Key)) {
			t.Fatalf("catalog not scrollable to its final entry:\n%s", end)
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyHome})
		app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	if symbol.Current() != set {
		t.Fatal("opening or scrolling diagnostics mutated symbols")
	}
}

func TestSymbolCheckPopupSwitchAndSave(t *testing.T) {
	root := os.Getenv("MUSICFOX_SYMBOL_CHECK_TEST_ROOT")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSymbolCheckPopupSwitchAndSave$", "-test.v")
		cmd.Env = append(os.Environ(), "MUSICFOX_SYMBOL_CHECK_TEST_ROOT="+t.TempDir())
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("save tests: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	apputils.SetupPureRoot(root)
	app, n := symbolCheckTestApp(t)
	path := apputils.ConfigFilePath()
	const original = "# Keep this comment\n[theme]\nsymbolPreset = \"nerd-font\" # Keep trailing\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	configs.LoadThemeRegistry(root)
	registry := configs.CurrentThemeRegistry()
	theme, ok := registry.Get(registry.CurrentName(true))
	if !ok {
		t.Fatal("no theme loaded")
	}
	theme.Symbols.Common = map[string]string{"play": "GO"}
	theme.Symbols.Presets = map[symbol.Preset]map[string]string{symbol.Unicode: {"favorite": "[fav]"}, symbol.ASCII: {"favorite": "[like]"}}
	showSymbolCheckPopup(n)
	app.View()
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !app.HasPopup() || symbol.CurrentPreset() != symbol.Unicode || configs.AppConfig.Theme.SymbolPreset != symbol.Unicode || app.StyleSet().Symbols.Preset() != symbol.Unicode {
		t.Fatal("keyboard switch did not save/apply and refresh popup")
	}
	if symbol.Get(symbol.Play) != "GO" || symbol.Get(symbol.Favorite) != "[fav]" {
		t.Fatal("theme overrides lost after switch")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `symbolPreset = "unicode" # Keep trailing`) || !strings.Contains(string(content), "# Keep this comment") {
		t.Fatalf("config not preserved: %s", content)
	}
	view := ansi.Strip(app.View().Content)
	if !strings.Contains(view, "已应用并保存 unicode") {
		t.Fatalf("switch feedback missing:\n%s", view)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if symbol.CurrentPreset() != symbol.ASCII || symbol.Get(symbol.Favorite) != "[like]" {
		t.Fatal("ascii action failed")
	}
	view = ansi.Strip(app.View().Content)
	clicked := false
	for y, row := range strings.Split(view, "\n") {
		if !strings.Contains(row, "使用 unicode") {
			continue
		}
		x := ansi.StringWidth(row[:strings.Index(row, "使用 unicode")]) + 1
		app.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
		clicked = true
		break
	}
	if !clicked || symbol.CurrentPreset() != symbol.Unicode || !app.HasPopup() {
		t.Fatal("mouse action did not switch and refresh diagnostics")
	}
	app.View()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if symbol.CurrentPreset() != symbol.Unicode || !app.HasPopup() {
		t.Fatal("failed save changed symbols or closed diagnostics")
	}
	view = ansi.Strip(app.View().Content)
	if !strings.Contains(view, "保存失败") {
		t.Fatal("save error not shown inside popup")
	}
}

func TestSymbolCheckPopupMarksActivePreset(t *testing.T) {
	_, n := symbolCheckTestApp(t)
	set, err := symbol.Resolve(symbol.Unicode, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)

	spec := n.symbolCheckPopupSpec("")
	selected := symbol.Get(symbol.Selected) + " "
	for _, action := range spec.Actions {
		if action.ID == "close" {
			continue
		}
		marked := strings.HasPrefix(action.Label, selected)
		if action.ID == string(symbol.Unicode) && (!marked || !action.Selected) {
			t.Fatalf("active preset is not marked: %+v", action)
		}
		if action.ID != string(symbol.Unicode) && (marked || action.Selected) {
			t.Fatalf("inactive preset is marked: %+v", action)
		}
	}
}
