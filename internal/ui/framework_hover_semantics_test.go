package ui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func frameworkHoverApp(t *testing.T, options ...model.WithOption) *model.App {
	t.Helper()
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	app, _ := newFormPageTestApp(t, options...)
	return app
}

func frameworkTextPosition(t *testing.T, content, text string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(content, "\n") {
		plain := ansi.Strip(line)
		if index := strings.Index(plain, text); index >= 0 {
			return lipgloss.Width(plain[:index]), y
		}
	}
	t.Fatalf("text %q missing from rendered surface:\n%s", text, ansi.Strip(content))
	return 0, 0
}

func assertFrameworkHoverText(t *testing.T, content, text string, foreground color.Color, underline bool) {
	t.Helper()
	x, y := frameworkTextPosition(t, content, text)
	cell := formStyledScreen(content).CellAt(x, y)
	assertCellForeground(t, cell, foreground)
	want := uv.UnderlineNone
	if underline {
		want = uv.UnderlineSingle
	}
	if cell.Style.Underline != want {
		t.Fatalf("%q underline = %v, want %v", text, cell.Style.Underline, want)
	}
}

func TestFrameworkPopupHoverUsesNavigationAndTheme(t *testing.T) {
	for _, navigate := range []bool{false, true} {
		for _, focused := range []bool{false, true} {
			name := "local"
			if navigate {
				name = "navigation"
			}
			if focused {
				name += "/focused"
			}
			t.Run(name, func(t *testing.T) {
				app := frameworkHoverApp(t)
				ss := style.CurrentStyleSet()
				normalColor := lipgloss.Color("#456789")
				hoverColor := lipgloss.Color("#12AB67")
				ss.Popup.Action = ss.Popup.Action.Foreground(normalColor).Underline(true)
				ss.Popup.ActionFocused = ss.Popup.ActionFocused.Foreground(normalColor).Underline(true).Bold(true)
				ss.Popup.ActionHover = ss.Popup.ActionHover.Foreground(hoverColor).Underline(!navigate).Bold(false)
				style.SetStyleSet(ss)
				target := model.PopupAction{ID: "target", Label: "PopupTarget", Navigate: navigate}
				actions := []model.PopupAction{target, {ID: "other", Label: "Other"}}
				if !focused {
					actions[0], actions[1] = actions[1], actions[0]
				}
				popup, err := model.NewPopup(model.PopupSpec{Title: "Popup", Content: "Content", Actions: actions})
				if err != nil {
					t.Fatal(err)
				}
				app.ShowPopup(popup)
				view := app.View().Content
				assertFrameworkHoverText(t, view, target.Label, normalColor, true)
				x, y := frameworkTextPosition(t, view, target.Label)
				app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
				view = app.View().Content
				assertFrameworkHoverText(t, view, target.Label, hoverColor, navigate)
				cell := formStyledScreen(view).CellAt(x, y)
				if cell.Style.Attrs&uv.AttrBold != 0 {
					t.Fatal("popup hover ignored the configured normal text weight")
				}
				app.Update(tea.MouseMotionMsg(tea.Mouse{X: 0, Y: 0}))
				assertFrameworkHoverText(t, app.View().Content, target.Label, normalColor, true)
			})
		}
	}
}

func TestFrameworkContextMenuHoverUsesNavigationAndTheme(t *testing.T) {
	items := []model.ContextMenuItem{
		{ID: "local", Label: "ContextLocal"},
		{ID: "navigation", Label: itemIndent + "> ContextNavigate ", Navigate: true},
		{ID: "disabled", Label: "ContextDisabled", Navigate: true, Disabled: true},
	}
	app := frameworkHoverApp(t, func(opts *model.Options) {
		opts.MainMenu = &actionSymbolTestMenu{items: items}
	})
	ss := style.CurrentStyleSet()
	hoverColor := lipgloss.Color("#AB45CD")
	normalColor := lipgloss.Color("#56789A")
	ss.Popup.ContextMenuItem = ss.Popup.ContextMenuItem.Foreground(normalColor).Underline(true)
	ss.Popup.ContextMenuItemHover = ss.Popup.ContextMenuItemHover.Foreground(hoverColor).Underline(false)
	ss.Popup.ContextMenuItemDisabled = ss.Popup.ContextMenuItemDisabled.Foreground(normalColor).Underline(true)
	style.SetStyleSet(ss)
	app.Update(tea.MouseClickMsg(tea.Mouse{X: 1, Y: 1, Button: tea.MouseRight}))
	assertFrameworkHoverText(t, app.View().Content, strings.TrimSpace(items[1].Label), normalColor, true)
	for _, item := range items {
		x, y := frameworkTextPosition(t, app.View().Content, item.Label)
		app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
		wantColor := color.Color(hoverColor)
		if item.Disabled {
			wantColor = normalColor
		}
		content := app.View().Content
		assertFrameworkHoverText(t, content, strings.TrimSpace(item.Label), wantColor, item.Navigate && !item.Disabled)
		if item.ID == "navigation" {
			assertFrameworkHoverText(t, content, "ContextNavigate", wantColor, true)
		}
		screen := formStyledScreen(content)
		text := strings.TrimSpace(item.Label)
		textX, _ := frameworkTextPosition(t, content, text)
		for column := x - 1; column <= x+lipgloss.Width(item.Label); column++ {
			cell := screen.CellAt(column, y)
			want := uv.UnderlineNone
			if item.Navigate && !item.Disabled && column >= textX && column < textX+lipgloss.Width(text) {
				want = uv.UnderlineSingle
			}
			if cell.Content == " " && cell.Style.Underline != want {
				t.Fatalf("%q space at column %d underline = %v, want %v", item.Label, column, cell.Style.Underline, want)
			}
		}
	}
	// A theme requesting underlines cannot turn a local action into navigation.
	ss.Popup.ContextMenuItemHover = ss.Popup.ContextMenuItemHover.Underline(true)
	style.SetStyleSet(ss)
	x, y := frameworkTextPosition(t, app.View().Content, items[0].Label)
	app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
	assertFrameworkHoverText(t, app.View().Content, items[0].Label, hoverColor, false)
}

func TestFrameworkNotificationHoverUsesNavigationAndTheme(t *testing.T) {
	app := frameworkHoverApp(t)
	ss := style.CurrentStyleSet()
	normalColor := lipgloss.Color("#654321")
	hoverColor := lipgloss.Color("#AB6789")
	ss.Notification.Action = ss.Notification.Action.Foreground(normalColor).Underline(true)
	ss.Notification.ActionHover = ss.Notification.ActionHover.Foreground(hoverColor).Underline(true)
	style.SetStyleSet(ss)
	app.SetStyleSet(ss)
	actions := []model.NotificationAction{
		{ID: "copy", Label: "CopyLocal"},
		{ID: "url", Label: "OpenURL", Navigate: true},
	}
	app.Update(model.ShowNotificationMsg{Spec: model.NotificationSpec{
		Title: "Notification", Message: "Message", Actions: actions,
	}})
	for _, action := range actions {
		ss.Notification.ActionHover = ss.Notification.ActionHover.Underline(!action.Navigate)
		app.SetStyleSet(ss)
		view := app.View().Content
		assertFrameworkHoverText(t, view, action.Label, normalColor, true)
		x, y := frameworkTextPosition(t, view, action.Label)
		app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
		assertFrameworkHoverText(t, app.View().Content, action.Label, hoverColor, action.Navigate)
		app.Update(tea.MouseMotionMsg(tea.Mouse{X: 0, Y: 23}))
		assertFrameworkHoverText(t, app.View().Content, action.Label, normalColor, true)
	}
}

func TestFrameworkTabsHoverUsesThemeWithoutNavigation(t *testing.T) {
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	ss := style.DefaultStyleSet()
	normalColor := lipgloss.Color("#456789")
	hoverColor := lipgloss.Color("#12AB67")
	ss.MenuItem = ss.MenuItem.Foreground(normalColor).Underline(true)
	ss.MenuItemHover = ss.MenuItemHover.Foreground(hoverColor).Underline(true)
	ss.SelectedItemHover = ss.SelectedItemHover.Foreground(hoverColor).Underline(true)
	style.SetStyleSet(ss)
	for _, border := range []bool{false, true} {
		tabs := model.NewTabs([]string{"ActiveTab", "InactiveTab"})
		tabs.SetBorder(border)
		tabs.SetSize(60, 0)
		assertFrameworkHoverText(t, tabs.View(), "InactiveTab", normalColor, true)
		for index, title := range []string{"ActiveTab", "InactiveTab"} {
			tabs.SetHovered(index)
			assertFrameworkHoverText(t, tabs.View(), title, hoverColor, false)
		}
		tabs.SetHovered(-1)
		assertFrameworkHoverText(t, tabs.View(), "InactiveTab", normalColor, true)
	}
}

func TestFrameworkMainMenuHoverSelectsWithoutNavigation(t *testing.T) {
	app := frameworkHoverApp(t, func(opts *model.Options) {
		opts.DualColumn = false
		opts.MainMenu = &frameworkHoverMenu{}
	})
	ss := style.CurrentStyleSet()
	hoverColor := lipgloss.Color("#23AB89")
	ss.MenuItemHover = ss.MenuItemHover.Foreground(hoverColor).Underline(true)
	ss.SelectedItemHover = ss.SelectedItemHover.Foreground(hoverColor).Underline(true)
	style.SetStyleSet(ss)
	for index, label := range []string{"SelectedSurface", "OtherSurface"} {
		x, y := frameworkTextPosition(t, app.View().Content, label)
		app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
		assertFrameworkHoverText(t, app.View().Content, label, hoverColor, false)
		if index == 1 {
			app.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
			if app.Main().SelectedIndex() != index || app.Main().CurMenu().GetMenuKey() != "framework-hover" {
				t.Fatal("single-click must only select the main menu row")
			}
		}
	}
}

func TestFrameworkBackAndBreadcrumbHoverForceNavigation(t *testing.T) {
	app := frameworkHoverApp(t, func(opts *model.Options) {
		opts.DualColumn = false
		opts.MainMenu = &frameworkHoverMenu{}
		opts.MainMenuTitle = &model.MenuItem{Title: "RootSurface"}
		opts.StatusBar = &model.DefaultStatusBar{}
		opts.StatusBarPosition = model.StatusBarTop
	})
	ss := style.CurrentStyleSet()
	backColor := lipgloss.Color("#AB6789")
	breadcrumbColor := lipgloss.Color("#12AB67")
	ss.BackButtonHover = ss.BackButtonHover.Foreground(backColor).Underline(false)
	ss.StatusBarBreadcrumbHover = ss.StatusBarBreadcrumbHover.Foreground(breadcrumbColor).Underline(false)
	style.SetStyleSet(ss)
	app.Main().EnterMenu(&frameworkHoverMenu{}, &model.MenuItem{Title: "ChildSurface"})
	for _, target := range []struct {
		text  string
		color color.Color
	}{
		{symbol.Get(symbol.Back), backColor},
		{"RootSurface", breadcrumbColor},
	} {
		x, y := frameworkTextPosition(t, app.View().Content, target.text)
		app.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}))
		assertFrameworkHoverText(t, app.View().Content, target.text, target.color, true)
	}
}

type frameworkHoverMenu struct{ model.DefaultMenu }

func (*frameworkHoverMenu) GetMenuKey() string { return "framework-hover" }

func (*frameworkHoverMenu) MenuViews() []model.MenuItem {
	return []model.MenuItem{{Title: "SelectedSurface"}, {Title: "OtherSurface"}}
}

func (*frameworkHoverMenu) HelpHints() []model.HelpHint { return nil }
