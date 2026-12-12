package ui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

type scrollingTitleMenu struct {
	model.DefaultMenu
	title string
}

func (m *scrollingTitleMenu) GetMenuKey() string { return "scrolling-title" }
func (m *scrollingTitleMenu) MenuViews() []model.MenuItem {
	return []model.MenuItem{{Title: m.title}, {Title: "Right column"}}
}
func (*scrollingTitleMenu) HelpHints() []model.HelpHint { return nil }

// menuTitleTimer selects the timer from Main.Update's render/timer batch.
func menuTitleTimer(t *testing.T, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("long title did not schedule a scrolling frame")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		return batch[len(batch)-1]
	}
	return func() tea.Msg { return msg }
}

func TestMenuLongTitlesScrollWithoutPlayback(t *testing.T) {
	previous := symbol.Current()
	symbol.Activate(symbol.Default(symbol.Unicode))
	t.Cleanup(func() { symbol.Activate(previous) })

	for _, centered := range []bool{false, true} {
		for _, width := range []int{44, 130} {
			for _, title := range []string{
				strings.Repeat("abcdefghij", 8) + "TAIL",
				strings.Repeat("中文e\u0301🎵", 14) + "尾部",
			} {
				t.Run(fmt.Sprintf("center=%t/width=%d/unicode=%t", centered, width, strings.Contains(title, "中文")), func(t *testing.T) {
					opts := model.DefaultOptions()
					opts.EnableStartup = false
					opts.WhetherDisplayTitle = false
					opts.CenterEverything = centered
					opts.MainMenu = &scrollingTitleMenu{title: title}
					opts.MainMenuTitle = &model.MenuItem{Title: "Podcasts"}
					ctx, cancel := context.WithCancel(context.Background())
					cancel()
					opts.TeaOptions = []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard)}
					app := model.NewApp(opts)
					_ = app.Run()
					_, cmd := app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
					timer := menuTitleTimer(t, cmd)
					before := ansi.Strip(app.View().Content)
					tick := timer()
					_, _ = app.Update(tick)
					after := ansi.Strip(app.View().Content)
					beforeRow, afterRow := "", ""
					for _, line := range strings.Split(before, "\n") {
						if strings.Contains(line, "0. ") {
							beforeRow = line
						}
					}
					for _, line := range strings.Split(after, "\n") {
						if strings.Contains(line, "0. ") {
							afterRow = line
						}
						if strings.Contains(line, "0. ") && ansi.StringWidth(line) > width {
							t.Fatalf("row exceeds terminal width %d: %q", width, line)
						}
					}
					if beforeRow == "" || afterRow == "" || beforeRow == afterRow {
						t.Fatalf("title did not advance without a player ticker:\nbefore %q\nafter  %q", beforeRow, afterRow)
					}
					beforeIndex, afterIndex := strings.Index(beforeRow, "0. "), strings.Index(afterRow, "0. ")
					if beforeRow[:beforeIndex] != afterRow[:afterIndex] {
						t.Fatal("selection marker or index moved with title")
					}
					if !utf8.ValidString(afterRow) || strings.ContainsRune(afterRow, '\ufffd') {
						t.Fatal("scrolling broke a character")
					}
					if width >= 75 {
						beforeRight := strings.Index(beforeRow, "1. Right column")
						afterRight := strings.Index(afterRow, "1. Right column")
						if beforeRight < 0 || afterRight < 0 || ansi.StringWidth(beforeRow[:beforeRight]) != ansi.StringWidth(afterRow[:afterRight]) {
							t.Fatalf("scrolling moved the second column:\nbefore %q\nafter  %q", beforeRow, afterRow)
						}
					}
					tail := "TAIL"
					if strings.Contains(title, "中文") {
						tail = "尾部"
					}
					seenTail := strings.Contains(afterRow, tail)
					for step := 0; step < ansi.StringWidth(title)+3 && !seenTail; step++ {
						app.Update(tick)
						seenTail = strings.Contains(ansi.Strip(app.View().Content), tail)
					}
					if !seenTail {
						t.Fatalf("title suffix %q never becomes visible", tail)
					}
					separator := symbol.Get(symbol.Separator)
					if separator == "" {
						t.Fatal("separator symbol is empty")
					}
					seenSeparator := strings.Contains(afterRow, separator)
					for step := 0; step < 200 && !seenSeparator; step++ {
						app.Update(tick)
						for _, line := range strings.Split(ansi.Strip(app.View().Content), "\n") {
							if strings.Contains(line, "0. ") && strings.Contains(line, separator) {
								seenSeparator = true
								break
							}
						}
					}
					if !seenSeparator {
						t.Fatalf("title wrap separator %q never becomes visible", separator)
					}
					// A resize must replace the scrolling budget, not retain the old row.
					app.Update(tea.WindowSizeMsg{Width: 32, Height: 20})
					for _, line := range strings.Split(ansi.Strip(app.View().Content), "\n") {
						if strings.Contains(line, "0. ") && ansi.StringWidth(line) > 32 {
							t.Fatalf("resized row overflows: %q", line)
						}
					}
				})
			}
		}
	}
}

type scrollReturnPage struct {
	main *model.Main
}

func (*scrollReturnPage) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }
func (*scrollReturnPage) Type() model.PageType             { return "scroll-return" }
func (*scrollReturnPage) Msg() tea.Msg                     { return nil }
func (*scrollReturnPage) View(*model.App) string           { return "Search" }
func (p *scrollReturnPage) Update(tea.Msg, *model.App) (model.Page, tea.Cmd) {
	return p.main, nil
}

func TestMenuLongTitlesResumeAfterPageReturn(t *testing.T) {
	for _, centered := range []bool{false, true} {
		for _, modal := range []bool{false, true} {
			t.Run(fmt.Sprintf("center=%t/modal=%t", centered, modal), func(t *testing.T) {
				opts := model.DefaultOptions()
				opts.EnableStartup = false
				opts.CenterEverything = centered
				opts.MainMenu = &scrollingTitleMenu{title: strings.Repeat("中文长标题abcdefgh", 12)}
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				opts.TeaOptions = []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard)}
				app := model.NewApp(opts)
				_ = app.Run()
				_, cmd := app.Update(tea.WindowSizeMsg{Width: 130, Height: 24})
				tick := menuTitleTimer(t, cmd)()
				app.View()
				main := app.MustMain()
				if modal {
					popup, err := model.NewPopup(model.PopupSpec{Title: "Help", Content: "Menu help"})
					if err != nil {
						t.Fatal(err)
					}
					app.ShowPopup(popup)
				} else {
					page := &scrollReturnPage{main: main}
					opts.UnknownMsgHandler = func(tea.Msg, *model.App) (model.Page, tea.Cmd) { return page, nil }
					app.Update(struct{}{})
				}
				// The pending timer expires while the main menu is inactive.
				app.Update(tick)
				_, cmd = app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
				before := ansi.Strip(app.View().Content)
				for range 3 {
					timer := menuTitleTimer(t, cmd)
					_, cmd = app.Update(timer())
					after := ansi.Strip(app.View().Content)
					if before == after {
						t.Fatal("long title stopped scrolling after returning to the menu")
					}
					before = after
				}
			})
		}
	}
}

type staticTitleMenu struct {
	model.DefaultMenu
	titles []string
}

func (*staticTitleMenu) GetMenuKey() string { return "static-title" }
func (m *staticTitleMenu) MenuViews() []model.MenuItem {
	items := make([]model.MenuItem, len(m.titles))
	for i, title := range m.titles {
		items[i] = model.MenuItem{Title: title}
	}
	return items
}
func (*staticTitleMenu) HelpHints() []model.HelpHint { return nil }

// TestMenuOnlyFocusedLongTitleScrolls pins the rule that an overlong menu item
// title animates only while its row is selected or hovered.
func TestMenuOnlyFocusedLongTitleScrolls(t *testing.T) {
	for _, centered := range []bool{false, true} {
		t.Run(fmt.Sprintf("center=%t", centered), func(t *testing.T) {
			opts := model.DefaultOptions()
			opts.EnableStartup = false
			opts.WhetherDisplayTitle = false
			opts.DualColumn = false
			opts.CenterEverything = centered
			opts.MainMenu = &staticTitleMenu{titles: []string{
				strings.Repeat("selected-abcdefghij", 6) + "SELTAIL",
				strings.Repeat("other-klmnopqrstu", 6) + "OTHERTAIL",
			}}
			opts.MainMenuTitle = &model.MenuItem{Title: "Podcasts"}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			opts.TeaOptions = []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard)}
			app := model.NewApp(opts)
			_ = app.Run()
			_, cmd := app.Update(tea.WindowSizeMsg{Width: 60, Height: 24})

			rowFor := func(content, prefix string) string {
				for _, line := range strings.Split(content, "\n") {
					if strings.Contains(line, prefix) {
						return line
					}
				}
				t.Fatalf("row %q missing:\n%s", prefix, content)
				return ""
			}

			before := ansi.Strip(app.View().Content)
			_, cmd = app.Update(menuTitleTimer(t, cmd)())
			after := ansi.Strip(app.View().Content)
			if rowFor(before, "0. ") == rowFor(after, "0. ") {
				t.Fatal("selected long title did not scroll")
			}
			if rowFor(before, "1. ") != rowFor(after, "1. ") {
				t.Fatalf("unfocused long title scrolled:\nbefore %q\nafter  %q", rowFor(before, "1. "), rowFor(after, "1. "))
			}

			x, y := frameworkTextPosition(t, app.View().Content, "1. ")
			app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
			hovered := ansi.Strip(app.View().Content)
			app.Update(menuTitleTimer(t, cmd)())
			hoveredNext := ansi.Strip(app.View().Content)
			if rowFor(hovered, "1. ") == rowFor(hoveredNext, "1. ") {
				t.Fatal("hovered long title did not scroll")
			}
		})
	}
}
