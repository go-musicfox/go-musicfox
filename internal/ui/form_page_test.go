package ui

import (
	"context"
	"image/color"
	"io"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestStandaloneFormsUseLocalizedSubmitText(t *testing.T) {
	previousLocale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(previousLocale) })

	app, netease := newFormPageTestApp(t)
	views := map[string]string{
		"search": NewSearchPage(netease).View(app),
		"login":  NewLoginPage(netease).View(app),
	}
	for name, view := range views {
		t.Run(name, func(t *testing.T) {
			plain := ansi.Strip(view)
			if !strings.Contains(plain, "确认") {
				t.Fatalf("submit button is not localized:\n%s", plain)
			}
			if strings.Contains(plain, "Submit") {
				t.Fatalf("submit button still contains English text:\n%s", plain)
			}
		})
	}
}

func TestStandaloneFormFocusedStylesUseThemeColor(t *testing.T) {
	_, netease := newFormPageTestApp(t)
	search := NewSearchPage(netease)
	login := NewLoginPage(netease)
	want := themePrimaryStyle().GetForeground()

	inputs := map[string]struct {
		styles focusedInputStyles
	}{
		"search":   {focusedInputStylesOf(search.wordsInput)},
		"account":  {focusedInputStylesOf(login.accountInput)},
		"password": {focusedInputStylesOf(login.passwordInput)},
		"cookie":   {focusedInputStylesOf(login.cookieInput)},
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			if !colorsEqual(input.styles.text, want) {
				t.Errorf("focused text color = %v, want primary %v", input.styles.text, want)
			}
			if !colorsEqual(input.styles.prompt, want) {
				t.Errorf("focused prompt color = %v, want primary %v", input.styles.prompt, want)
			}
			if colorsEqual(input.styles.placeholder, want) {
				t.Errorf("focused placeholder color = primary %v, want non-highlighted", want)
			}
			if !colorsEqual(input.styles.cursor, want) {
				t.Errorf("cursor color = %v, want primary %v", input.styles.cursor, want)
			}
		})
	}
}

func TestStandaloneFormMouseClickPositionsCursor(t *testing.T) {
	app, netease := newFormPageTestApp(t)

	t.Run("search", func(t *testing.T) {
		page := NewSearchPage(netease)
		page.searchType = StSingleSong
		page.wordsInput.SetValue("abcdef")
		page.View(app)
		_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: page.inputRowY}), app)
		if !page.hoveredInput || page.mousePointer != "text" {
			t.Fatalf("input hover = %v, pointer = %q; want hovered text pointer", page.hoveredInput, page.mousePointer)
		}
		_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.submitStartX, Y: page.submitRowY}), app)
		if !page.hoveredSubmit || page.mousePointer != "pointer" {
			t.Fatalf("submit hover = %v, pointer = %q; want hovered pointer", page.hoveredSubmit, page.mousePointer)
		}

		x := netease.MustMain().MenuStartColumn() + runewidth.StringWidth(page.wordsInput.Prompt) + 2
		_, _ = page.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: page.inputRowY, Button: tea.MouseLeft}), app)
		if got := page.wordsInput.Position(); got != 2 {
			t.Fatalf("cursor position = %d, want 2", got)
		}
	})

	t.Run("login", func(t *testing.T) {
		page := NewLoginPage(netease)
		page.accountInput.SetValue("abcdef")
		page.View(app)
		_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: page.accountRowY - 1}), app)
		if page.hoveredInputBox != 0 || page.mousePointer != "text" {
			t.Fatalf("account hover = %d, pointer = %q; want account text pointer", page.hoveredInputBox, page.mousePointer)
		}

		x := netease.MustMain().MenuStartColumn() + runewidth.StringWidth(page.accountInput.Prompt) + 2
		_, _ = page.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: page.accountRowY - 1, Button: tea.MouseLeft}), app)
		if got := page.accountInput.Position(); got != 2 {
			t.Fatalf("cursor position = %d, want 2", got)
		}
	})
}

func TestLoginPageUsesFoxfulTabsWithMouseAndKeyboard(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewLoginPage(netease)
	page.View(app)
	if page.tabs == nil {
		t.Fatal("foxful-cli Tabs was not initialized")
	}

	accountWidth := lipgloss.Width(model.T(MsgLoginAccountTab)) + 4
	cookieX := page.tabStartX + accountWidth + 1
	tabY := page.tabsStartRowY - 1
	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: cookieX, Y: tabY}), app)
	if page.hoveredTab != tabCookie || page.mousePointer != "pointer" {
		t.Fatalf("tab hover = %d, pointer = %q; want cookie pointer", page.hoveredTab, page.mousePointer)
	}
	_, _ = page.Update(tea.MouseClickMsg(tea.Mouse{X: cookieX, Y: tabY, Button: tea.MouseLeft}), app)
	if page.tabs.Active() != tabCookie || !page.tabs.Focused() {
		t.Fatalf("after click active = %d, focused = %v; want cookie tab focused", page.tabs.Active(), page.tabs.Focused())
	}
	if page.menuTitle.Subtitle != model.T(MsgLoginCookieTab) {
		t.Fatalf("menu subtitle = %q, want cookie login", page.menuTitle.Subtitle)
	}

	page.tabs.SetActive(tabAccount)
	page.index = idxTabAccount
	page.updateTabStyle()
	page.applyFocus()
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyRight}, app)
	if page.tabs.Active() != tabCookie {
		t.Fatalf("right key active tab = %d, want cookie", page.tabs.Active())
	}
}

func TestSearchPageMouseRowsMatchRenderedControls(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewSearchPage(netease)
	page.wordsInput.SetValue("SEARCH_INPUT_MARKER")
	view := page.View(app)

	inputRow := visibleRowContaining(t, view, "SEARCH_INPUT_MARKER", app.WindowHeight())
	submitRow := visibleRowContaining(t, view, pageSubmitText(), app.WindowHeight())
	if page.inputRowY != inputRow {
		t.Errorf("input mouse row = %d, rendered row = %d", page.inputRowY, inputRow)
	}
	if page.submitRowY != submitRow {
		t.Errorf("submit mouse row = %d, rendered row = %d", page.submitRowY, submitRow)
	}

	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: inputRow - 1}), app)
	if page.hoveredInput || page.hoveredSubmit {
		t.Fatal("hover activated one row above the rendered input")
	}
	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: inputRow}), app)
	if !page.hoveredInput {
		t.Fatal("hover did not activate on the rendered input row")
	}
}

func TestFocusedFormPromptsContainNoANSI(t *testing.T) {
	app, netease := newFormPageTestApp(t)

	search := NewSearchPage(netease)
	search.View(app)
	_, _ = search.Update(tea.MouseMotionMsg(tea.Mouse{X: search.inputStartX, Y: search.inputRowY}), app)

	login := NewLoginPage(netease)
	login.View(app)
	_, _ = login.Update(tea.MouseMotionMsg(tea.Mouse{X: login.inputStartX, Y: login.accountRowY - 1}), app)

	prompts := map[string]string{
		"search": search.wordsInput.Prompt,
		"login":  login.accountInput.Prompt,
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			if stripped := ansi.Strip(prompt); prompt != stripped {
				t.Fatalf("focused prompt contains ANSI control sequences: %q", prompt)
			}
			if prompt != pageInputPrompt() {
				t.Fatalf("focused prompt = %q, want plain %q", prompt, pageInputPrompt())
			}
		})
	}
}

func TestLoginTabsKeepEveryRenderedRowAligned(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewLoginPage(netease)
	view := ansi.Strip(page.View(app))
	lines := strings.Split(view, "\n")
	wantPrefix := strings.Repeat(" ", page.tabStartX)

	for row := page.tabsStartRowY - 1; row < page.tabsEndRowY; row++ {
		if row >= len(lines) {
			t.Fatalf("Tabs row %d is outside rendered view", row)
		}
		if !strings.HasPrefix(lines[row], wantPrefix) {
			t.Errorf("Tabs row %d is not aligned to column %d: %q", row, page.tabStartX, lines[row])
		}
	}
}

func TestHoveredInputsHaveNoUnderline(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewSearchPage(netease)
	page.wordsInput.SetValue("hover")
	page.View(app)
	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: page.inputRowY}), app)
	screen := formStyledScreen(page.View(app))
	cell := screen.CellAt(page.inputStartX, page.inputRowY)
	if cell == nil {
		t.Fatal("hovered input prompt cell is missing")
	}
	if cell.Style.Underline != uv.UnderlineNone {
		t.Fatalf("hovered input underline = %v, want none", cell.Style.Underline)
	}
}

func TestHoveredInputsClearThemeUnderlineAndPreserveStyle(t *testing.T) {
	for _, focused := range []bool{false, true} {
		for _, value := range []string{"", "hover"} {
			input := textinput.New()
			input.SetWidth(20)
			input.Prompt = "> "
			input.Placeholder = "placeholder"
			input.SetValue(value)
			styles := pageInputStyles()
			decorated := lipgloss.NewStyle().Underline(true).Bold(true).Background(lipgloss.Color("#123456"))
			styles.Focused.Text = decorated
			styles.Focused.Prompt = decorated
			styles.Focused.Placeholder = decorated
			styles.Blurred = styles.Focused
			input.SetStyles(styles)
			if focused {
				input.Focus()
			}
			for _, render := range []func(textinput.Model, bool) string{pageInputView, themeInputView} {
				screen := formStyledScreen(render(input, true))
				for _, x := range []int{0, 3} {
					cell := screen.CellAt(x, 0)
					if cell == nil || cell.Style.Underline != uv.UnderlineNone {
						t.Fatalf("focused=%v value=%q input hover retained underline: %v", focused, value, cell)
					}
					if cell.Style.Attrs&uv.AttrBold == 0 || !colorsEqual(cell.Style.Bg, lipgloss.Color("#123456")) {
						t.Fatalf("input hover discarded theme weight/background: %v", cell)
					}
				}
			}
		}
	}
}

func TestFormHoverNavigationUsesCurrentTheme(t *testing.T) {
	app, n := newFormPageTestApp(t)
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	search := NewSearchPage(n)
	login := NewLoginPage(n)
	login.webviewAvailable = true
	lastfm := NewLastfmAuthPage(n)
	api := newLastfmCustomApiPage(n)
	comment := NewCommentInputPage(n, CommentTarget{}, nil)
	preference := NewStylePreferencePage(n, nil, ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{{ID: 1, Name: "曲风", Tags: []ne.StyleRecommendTag{{TagID: 1, Name: "tag"}}}},
		CategoryID: 1,
	})
	tests := []struct {
		name     string
		navigate bool
		render   func() (string, string)
	}{
		{"search results", true, func() (string, string) {
			search.hoveredSubmit = true
			return search.View(app), pageSubmitText()
		}},
		{"account login", true, func() (string, string) {
			login.tabs.SetActive(tabAccount)
			login.hoveredButton = 0
			return login.View(app), pageSubmitText()
		}},
		{"cookie login", true, func() (string, string) {
			login.tabs.SetActive(tabCookie)
			login.hoveredButton = 0
			return login.View(app), pageSubmitText()
		}},
		{"QR login", true, func() (string, string) {
			login.tabs.SetActive(tabAccount)
			login.hoveredButton = 1
			return login.View(app), login.qrButtonTextByStep()
		}},
		{"web login", true, func() (string, string) {
			login.hoveredButton = 2
			return login.View(app), model.T(MsgLoginWebviewButton)
		}},
		{"LastFM account", true, func() (string, string) {
			lastfm.hoveredButton = 0
			return lastfm.View(app), pageSubmitText()
		}},
		{"LastFM QR", true, func() (string, string) {
			lastfm.hoveredButton = 1
			return lastfm.View(app), lastfm.qrButtonTextByStep()
		}},
		{"LastFM browser URL", true, func() (string, string) {
			lastfm.browserAuthStep = 0
			lastfm.hoveredButton = 2
			return lastfm.View(app), lastfm.browserButtonTextByStep()
		}},
		{"LastFM authorized return", true, func() (string, string) {
			lastfm.browserAuthStep = 1
			lastfm.hoveredButton = 2
			return lastfm.View(app), lastfm.browserButtonTextByStep()
		}},
		{"API save", false, func() (string, string) {
			api.hoveredButton = 0
			return api.View(app), pageSubmitText()
		}},
		{"API reload", false, func() (string, string) {
			api.hoveredButton = 1
			return api.View(app), api.reloadText
		}},
		{"API clear", false, func() (string, string) {
			api.hoveredButton = 2
			return api.View(app), api.clearText
		}},
		{"comment submit", true, func() (string, string) {
			comment.hoveredSubmit = true
			return comment.View(app), pageSubmitText()
		}},
		{"preference save", true, func() (string, string) {
			preference.saveHovered = true
			return preference.View(app), model.T(MsgStylePreferenceSave)
		}},
	}
	for _, color := range []string{"#12AB34", "#CB4567"} {
		ss := previous
		ss.Button = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color("#142536")).Bold(false).Underline(true)
		ss.SelectedItem = lipgloss.NewStyle().Foreground(lipgloss.Color("#887766"))
		style.SetStyleSet(ss)
		for _, test := range tests {
			t.Run(color+"/"+test.name, func(t *testing.T) {
				view, label := test.render()
				row := visibleRowContaining(t, view, label, app.WindowHeight())
				x := visibleColumnContaining(t, view, row, label)
				cell := formStyledScreen(view).CellAt(x, row)
				assertCellForeground(t, cell, lipgloss.Color(color))
				want := uv.UnderlineNone
				if test.navigate {
					want = uv.UnderlineSingle
				}
				if cell.Style.Underline != want {
					t.Fatalf("hover underline=%v, want %v", cell.Style.Underline, want)
				}
				if cell.Style.Attrs&uv.AttrBold != 0 || !colorsEqual(cell.Style.Bg, lipgloss.Color("#142536")) {
					t.Fatalf("hover discarded theme weight/background: %v", cell)
				}
			})
		}
	}
}

func TestActiveButtonsUseThemeButtonColor(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	want := style.CurrentStyleSet().Button.GetForeground()

	search := NewSearchPage(netease)
	search.submitButton = pageSubmitButton(true)
	search.View(app)
	assertCellForeground(t, formStyledScreen(search.View(app)).CellAt(search.submitStartX+2, search.submitRowY), want)

	login := NewLoginPage(netease)
	login.index = submitIndex
	login.applyFocus()
	login.View(app)
	assertCellForeground(t, formStyledScreen(login.View(app)).CellAt(login.submitStartX+2, login.buttonsRowY-1), want)

	login.index = qrLoginIndex
	login.applyFocus()
	login.View(app)
	assertCellForeground(t, formStyledScreen(login.View(app)).CellAt(login.qrStartX+2, login.buttonsRowY-1), want)
}

func TestPlaceholderDoesNotHighlightOnFocusOrHover(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewSearchPage(netease)
	view := page.View(app)
	placeholderX := page.inputStartX + lipgloss.Width(page.wordsInput.Prompt) + 1
	activeCell := formStyledScreen(view).CellAt(placeholderX, page.inputRowY)
	if activeCell == nil || activeCell.Style.Fg == nil {
		t.Fatal("active placeholder cell or foreground is missing")
	}
	if colorsEqual(activeCell.Style.Fg, util.GetPrimaryColor()) {
		t.Fatalf("active placeholder uses primary color %v", activeCell.Style.Fg)
	}

	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: page.inputStartX, Y: page.inputRowY}), app)
	hoverCell := formStyledScreen(page.View(app)).CellAt(placeholderX, page.inputRowY)
	if hoverCell == nil || !colorsEqual(hoverCell.Style.Fg, activeCell.Style.Fg) {
		t.Fatalf("hover placeholder color = %v, want unchanged %v", hoverCell, activeCell.Style.Fg)
	}
}

func TestLoginTabsOnlyFocusedTabUsesPrimaryWithoutBackground(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	page := NewLoginPage(netease)
	accountWidth := lipgloss.Width(model.T(MsgLoginAccountTab)) + 4

	page.index = idxTabAccount
	page.applyFocus()
	view := page.View(app)
	screen := formStyledScreen(view)
	topRow := page.tabsStartRowY - 1
	assertCellForeground(t, screen.CellAt(page.tabStartX, topRow), style.CurrentStyleSet().SelectedItem.GetForeground())
	if cell := screen.CellAt(page.tabStartX+accountWidth, topRow); cell != nil && cell.Style.Fg != nil {
		t.Fatalf("inactive tab border color = %v, want unspecified", cell.Style.Fg)
	}
	if cell := screen.CellAt(page.tabStartX+2, topRow+1); cell == nil || cell.Style.Bg != nil {
		if cell == nil {
			t.Fatal("focused tab title cell is missing")
		}
		t.Fatalf("focused tab title background = %v, want unspecified", cell.Style.Bg)
	}
	bottomRow := page.tabsEndRowY - 1
	assertCellForeground(t, screen.CellAt(page.tabStartX, bottomRow), style.CurrentStyleSet().SelectedItem.GetForeground())

	page.tabs.SetActive(tabCookie)
	page.index = idxTabCookie
	page.updateTabStyle()
	page.applyFocus()
	view = page.View(app)
	screen = formStyledScreen(view)
	bottomRow = page.tabsEndRowY - 1
	bottomLine := strings.TrimRight(strings.Split(ansi.Strip(view), "\n")[bottomRow], " ")
	farRight := lipgloss.Width(bottomLine) - 1
	assertCellForeground(t, screen.CellAt(farRight, bottomRow), style.CurrentStyleSet().SelectedItem.GetForeground())
	if cell := screen.CellAt(page.tabStartX, bottomRow); cell != nil && cell.Style.Fg != nil {
		t.Fatalf("left edge color = %v while rightmost tab is focused, want unspecified", cell.Style.Fg)
	}

	page.index = 0
	page.applyFocus()
	view = page.View(app)
	screen = formStyledScreen(view)
	if cell := screen.CellAt(page.tabStartX, page.tabsStartRowY-1); cell != nil && cell.Style.Fg != nil {
		t.Fatalf("blurred active tab border color = %v, want unspecified", cell.Style.Fg)
	}
}

func TestStandaloneFormPlaceholdersRenderCompletely(t *testing.T) {
	previousLocale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(previousLocale) })
	app, netease := newFormPageTestApp(t)

	search := NewSearchPage(netease)
	searchLines := strings.Split(ansi.Strip(search.View(app)), "\n")
	if line := searchLines[search.inputRowY]; !strings.Contains(line, "输入关键词") {
		t.Fatalf("search placeholder is incomplete: %q", line)
	}

	login := NewLoginPage(netease)
	loginLines := strings.Split(ansi.Strip(login.View(app)), "\n")
	if line := loginLines[login.accountRowY-1]; !strings.Contains(line, "手机号或邮箱") {
		t.Fatalf("account placeholder is incomplete: %q", line)
	}
	if line := loginLines[login.passwordRowY-1]; !strings.Contains(line, "密码") {
		t.Fatalf("password placeholder is incomplete: %q", line)
	}

	login.tabs.SetActive(tabCookie)
	login.updateTabStyle()
	login.index = 0
	login.applyFocus()
	loginLines = strings.Split(ansi.Strip(login.View(app)), "\n")
	if line := loginLines[login.cookieRowY-1]; !strings.Contains(line, "请输入 Cookie") {
		t.Fatalf("cookie placeholder is incomplete: %q", line)
	}
}

func TestQRLoginPageMenuTitleHasClickableBackButton(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	from := NewLoginPage(netease)
	page := NewQRLoginPage(netease, from, nil)
	view := page.View(app)
	if row := visibleRowContaining(t, view, model.T(MsgQRLoginPageTitle), app.WindowHeight()); !strings.Contains(ansi.Strip(strings.Split(view, "\n")[row]), symbol.Get(symbol.Back)) {
		t.Fatal("QR login menu title does not contain a back button")
	}

	backRow := visibleRowContaining(t, view, model.T(MsgQRLoginPageTitle), app.WindowHeight())
	backX := max(0, netease.MustMain().MenuStartColumn()-pageBackButtonWidth())
	next, _ := page.Update(tea.MouseClickMsg(tea.Mouse{X: backX, Y: backRow, Button: tea.MouseLeft}), app)
	if next != from {
		t.Fatalf("back button returned %T, want originating login page", next)
	}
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

type focusedInputStyles struct {
	text        color.Color
	prompt      color.Color
	placeholder color.Color
	cursor      color.Color
}

func focusedInputStylesOf(input textinput.Model) focusedInputStyles {
	styles := input.Styles()
	return focusedInputStyles{
		text:        styles.Focused.Text.GetForeground(),
		prompt:      styles.Focused.Prompt.GetForeground(),
		placeholder: styles.Focused.Placeholder.GetForeground(),
		cursor:      styles.Cursor.Color,
	}
}

func newFormPageTestApp(t *testing.T, options ...model.WithOption) (*model.App, *Netease) {
	t.Helper()

	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Theme.ShowTitle = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.MainMenu = &pageLayoutTestMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: "Main"}
	for _, option := range options {
		option(opts)
	}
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
	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return app, &Netease{App: app}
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

func TestOpenFormsRefreshSymbolsAndStyles(t *testing.T) {
	app, n := newFormPageTestApp(t)
	previousStyle := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previousStyle) })
	search := NewSearchPage(n)
	login := NewLoginPage(n)
	lastfm := NewLastfmAuthPage(n)
	custom := newLastfmCustomApiPage(n)
	comment := NewCommentInputPage(n, CommentTarget{}, nil)
	search.wordsInput.SetValue("Ae\u0301中B")
	login.passwordInput.SetValue("secret")
	for _, prompt := range []string{"前e\u0301>>", ""} {
		activatePageTestSymbols(t, map[string]string{"inputPrompt": prompt, "password": "#"})
		ss := style.CurrentStyleSet()
		ss.Symbols = symbol.Current()
		ss.SelectedItem = lipgloss.NewStyle().Foreground(lipgloss.Color("#12AB34"))
		style.SetStyleSet(ss)
		search.View(app)
		login.View(app)
		lastfm.View(app)
		custom.View(app)
		comment.View(app)
		want := prompt
		if prompt != "" {
			want += " "
		}
		for name, input := range map[string]textinput.Model{
			"search": search.wordsInput, "account": login.accountInput, "password": login.passwordInput,
			"cookie": login.cookieInput, "lastfm": lastfm.accountInput, "lastfm password": lastfm.passwordInput,
			"api key": custom.keyInput, "api secret": custom.secretInput, "comment": comment.input,
		} {
			if input.Prompt != want {
				t.Errorf("%s prompt=%q, want %q", name, input.Prompt, want)
			}
			if !colorsEqual(input.Styles().Focused.Prompt.GetForeground(), lipgloss.Color("#12AB34")) {
				t.Errorf("%s prompt retained previous theme", name)
			}
		}
		if login.passwordInput.EchoCharacter != '#' || lastfm.passwordInput.EchoCharacter != '#' || custom.secretInput.EchoCharacter != '#' {
			t.Fatal("password mask retained previous theme")
		}
		x := search.inputStartX + lipgloss.Width(want) + 2
		search.Update(tea.MouseClickMsg{X: x, Y: search.inputRowY, Button: tea.MouseLeft}, app)
		if got := search.wordsInput.Position(); got != 3 {
			t.Errorf("cursor after combining character=%d, want rune offset 3", got)
		}
		if got := login.passwordInput.Value(); got != "secret" {
			t.Fatalf("theme switch changed password: %q", got)
		}
	}
}

func TestBackControlHitboxUsesVisibleCells(t *testing.T) {
	app, n := newFormPageTestApp(t)
	for _, back := range []string{"返回e\u0301>>", ""} {
		activatePageTestSymbols(t, map[string]string{"back": back})
		for _, width := range []int{1, 3, 12} {
			app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			page := NewSearchPage(n)
			view := page.View(app)
			line := strings.Split(ansi.Strip(view), "\n")[page.backBtnRowY]
			if got := lipgloss.Width(line); got > width {
				t.Fatalf("back=%q width=%d rendered %d cells", back, width, got)
			}
			visible := lipgloss.Width(ansi.Truncate(pageSymbolPrefix(symbol.Back), width-page.backBtnStartX, ""))
			for x := 0; x <= width; x++ {
				page.Update(tea.MouseMotionMsg{X: x, Y: page.backBtnRowY}, app)
				want := x >= page.backBtnStartX && x < page.backBtnStartX+visible
				if page.backBtnHovered != want {
					t.Errorf("back=%q width=%d x=%d hovered=%v, want %v", back, width, x, page.backBtnHovered, want)
				}
			}
		}
	}
}

func TestQRPagesRefreshSymbolsWithoutChangingAuthState(t *testing.T) {
	app, n := newFormPageTestApp(t)
	login := NewQRLoginPage(n, nil, nil)
	login.url, login.uniKey, login.statusMsg = "https://example.com/login", "same-key", "waiting"
	lastfm := NewLastfmQRAuthPage(n, nil, nil)
	lastfm.url, lastfm.token, lastfm.statusMsg = "https://example.com/auth", "same-token", "waiting"
	for _, mark := range []string{"X", "Y"} {
		activatePageTestSymbols(t, map[string]string{"qrFull": mark, "qrBlank": " ", "qrUpper": mark, "qrLower": mark})
		login.View(app)
		lastfm.View(app)
		for name, qr := range map[string]string{"login": login.qrCodeView, "lastfm": lastfm.qrCodeView} {
			if !strings.Contains(qr, mark) || (mark == "Y" && strings.Contains(qr, "X")) {
				t.Errorf("%s QR retained stale modules", name)
			}
		}
		if login.uniKey != "same-key" || lastfm.token != "same-token" || login.statusMsg != "waiting" || lastfm.statusMsg != "waiting" {
			t.Fatal("symbol refresh changed auth state")
		}
	}
}

func TestQRLoginShortTerminal(t *testing.T) {
	a, n := newFormPageTestApp(t)
	from := NewLoginPage(n)
	p := NewQRLoginPage(n, from, nil)
	p.qrCodeView = strings.Repeat("CODE\n", 26)
	p.statusMsg = model.T(MsgQRLoginScanPrompt)
	title := model.T(MsgQRLoginPageTitle)
	const backTip = "Press 'b' or 'esc' to return"
	render := func(height int) string {
		t.Helper()
		a.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		view := ansi.Strip(p.View(a))
		if rows := strings.Count(view, "\n") + 1; rows != height {
			t.Errorf("height %d: got %d rows", height, rows)
		}
		return view
	}
	for _, h := range []int{60, 40, 39, 35, 29, 28, 27, 26} {
		view := render(h)
		wantNav := h >= 29
		if strings.Contains(view, title) != wantNav ||
			strings.Contains(view, backTip) != wantNav ||
			(p.backBtnEndX > p.backBtnStartX) != wantNav {
			t.Errorf("height %d: inconsistent navigation", h)
		}
		if strings.Count(view, "CODE") != 26 || (h > 26 && !strings.Contains(view, p.statusMsg)) {
			t.Errorf("height %d: incomplete QR or missing status", h)
		}
	}
	view := render(35)
	row := visibleRowContaining(t, view, model.T(MsgQRLoginPageTitle), 35)
	line := strings.Split(view, "\n")[row]
	label := strings.TrimSpace(line)
	x := strings.Index(line, label)
	if x != (80-lipgloss.Width(label))/2 || !strings.HasPrefix(label, symbol.Get(symbol.Back)) {
		t.Errorf("misaligned title: %q", line)
	}
	click := func() model.Page {
		next, _ := p.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: row, Button: tea.MouseLeft}), a)
		return next
	}
	if click() != from {
		t.Error("compact back button did not return to login")
	}
	if strings.Contains(render(28), model.T(MsgQRLoginPageTitle)) || click() != p {
		t.Error("hidden back button still active")
	}
	p.qrCodePath = "qr.png"
	for _, h := range []int{25, 21, 2, 1} {
		view := render(h)
		if strings.Contains(view, "CODE") || strings.Contains(view, p.statusMsg) ||
			strings.Contains(view, title) || !strings.Contains(view, model.T(MsgQRLoginShortWindow)) ||
			strings.Contains(view, backTip) != (h >= 2) || click() != p {
			t.Errorf("height %d: unexpected fallback %q", h, view)
		}
	}
	p.Update(qrStatusMsg{code: 802}, a)
	if view := render(21); !strings.Contains(view, model.T(MsgQRLoginWaitingConfirm)) {
		t.Error("missing phone confirmation prompt")
	}
	p.Update(qrStatusMsg{code: 801}, a)
	if view := render(21); strings.Contains(view, p.statusMsg) || !strings.Contains(view, model.T(MsgQRLoginShortWindow)) {
		t.Error("scan status displaced the fallback")
	}
	p.qrCodePath = ""
	if view := render(21); !strings.Contains(view, model.T(MsgQRLoginResize)) {
		t.Error("missing resize hint without a PNG")
	}
	p.Update(qrStatusMsg{code: 800}, a)
	if view := render(21); !strings.Contains(view, model.T(MsgQRLoginExpired)) || strings.Contains(view, model.T(MsgQRLoginShortWindow)) {
		t.Error("expired QR still offers image shortcut")
	}
	p.isExpired = false
	if view := render(60); !strings.Contains(view, "CODE") || !strings.Contains(view, model.T(MsgQRLoginPageTitle)) {
		t.Error("normal layout not restored")
	}
}
