package ui

import (
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

// pageTitleView/pageMenuTitleView 为自定义页面（SearchPage、LoginPage 等）提供简化的标题渲染。
// 这些页面不在 Main 菜单栈中，因此默认不使用 foxful-cli Main.MenuTitleView 的返回按钮功能。
// 菜单栈中的正常菜单应继续使用 Main 的原生 MenuTitleView 方法。

func pageSymbolPrefix(key symbol.Key) string {
	if value := symbol.Get(key); value != "" {
		return value + " "
	}
	return ""
}

func pageInputPrompt() string {
	return pageSymbolPrefix(symbol.InputPrompt)
}

// pageBackButtonWidth includes the gap between the symbol and page title.
func pageBackButtonWidth() int {
	return lipgloss.Width(pageSymbolPrefix(symbol.Back))
}

func pageBackButtonStart(windowWidth, startColumn int) int {
	return max(0, min(max(0, startColumn), max(0, windowWidth))-pageBackButtonWidth())
}

func pageBackButtonVisibleWidth(windowWidth, startX int) int {
	return lipgloss.Width(ansi.Truncate(pageSymbolPrefix(symbol.Back), max(0, windowWidth-startX), ""))
}

func pageBackButtonHit(windowWidth, startX, x int) bool {
	return x >= startX && x < startX+pageBackButtonVisibleWidth(windowWidth, startX)
}

// pageBackButtonIcon 渲染返回图标，样式随主题/hover 状态切换。
func pageBackButtonIcon(hovered bool) string {
	ss := style.CurrentStyleSet()
	if hovered {
		return ss.BackButtonHover.Underline(true).Render(symbol.Get(symbol.Back))
	}
	return ss.BackButton.Render(symbol.Get(symbol.Back))
}

// pageMenuTitleRow 计算标题所在的 0-based 屏幕行，供命中检测使用。
func pageMenuTitleRow(_ *model.App, main *model.Main, topBefore int) int {
	return max(topBefore, max(1, main.MenuStartRow()-2))
}

func fillPageHeight(builder *strings.Builder, height int) {
	missingLines := height - strings.Count(builder.String(), "\n") - 1
	if missingLines > 0 {
		builder.WriteString(strings.Repeat("\n", missingLines))
	}
}

func finishCustomPageView(builder *strings.Builder, a *model.App) string {
	fillPageHeight(builder, a.WindowHeight())
	return model.RenderAppBackground(builder.String(), a.WindowWidth())
}

func pageSubmitText() string {
	return model.T(model.MsgConfirm)
}

func pageSubmitButton(focused bool) string {
	return pageButton(pageSubmitText(), focused)
}

func pageButton(text string, focused bool) string {
	return themeButton(text, focused)
}

func pageInputStyles() textinput.Styles {
	styles := textinput.DefaultStyles(style.HasDarkBackground())
	primary := themePrimaryStyle()
	styles.Focused.Text = primary
	styles.Focused.Prompt = primary
	styles.Focused.Suggestion = primary
	if fg := primary.GetForeground(); fg != nil {
		styles.Cursor.Color = fg
	}
	return styles
}

func refreshPageInput(input *textinput.Model, styles textinput.Styles) {
	input.Prompt = pageInputPrompt()
	input.EchoCharacter = symbol.Rune(symbol.Password)
	input.SetStyles(styles)
}

func focusPageInput(input *textinput.Model) {
	input.Focus()
	input.Prompt = pageInputPrompt()
	input.SetStyles(pageInputStyles())
}

func blurPageInput(input *textinput.Model) {
	input.Blur()
	input.Prompt = pageInputPrompt()
	input.SetStyles(pageInputStyles())
}

func pageInputView(input textinput.Model, hovered bool) string {
	if !hovered {
		return input.View()
	}

	styles := input.Styles()
	hoverColor := themePrimaryStyle().GetForeground()
	styles.Focused.Text = styles.Focused.Text.Foreground(hoverColor).Underline(false)
	styles.Focused.Prompt = styles.Focused.Prompt.Foreground(hoverColor).Underline(false)
	styles.Focused.Suggestion = styles.Focused.Suggestion.Underline(false)
	styles.Focused.Placeholder = styles.Focused.Placeholder.Underline(false)
	styles.Blurred.Text = styles.Blurred.Text.Foreground(hoverColor).Underline(false)
	styles.Blurred.Prompt = styles.Blurred.Prompt.Foreground(hoverColor).Underline(false)
	styles.Blurred.Suggestion = styles.Blurred.Suggestion.Underline(false)
	styles.Blurred.Placeholder = styles.Blurred.Placeholder.Underline(false)
	input.SetStyles(styles)
	return input.View()
}

func pageButtonHoverView(text string, navigate bool) string {
	return themeButtonHoverView(text, navigate)
}

// themePrimaryStyle follows the active StyleSet's input accent.
func themePrimaryStyle() lipgloss.Style {
	ss := style.CurrentStyleSet()
	if fg := ss.SelectedItem.GetForeground(); fg != nil {
		return lipgloss.NewStyle().Foreground(fg)
	}
	return lipgloss.NewStyle().Foreground(ss.Button.GetForeground())
}

func themeButton(text string, focused bool) string {
	ss := style.CurrentStyleSet()
	buttonStyle := ss.ButtonBlurred
	if focused {
		buttonStyle = ss.Button
	}
	return "[ " + buttonStyle.Render(text) + " ]"
}

func themeButtonHoverView(text string, navigate bool) string {
	return "[ " + style.CurrentStyleSet().Button.Underline(navigate).Render(text) + " ]"
}

func themeInputStyles() textinput.Styles {
	styles := textinput.DefaultStyles(style.HasDarkBackground())
	primary := themePrimaryStyle()
	styles.Focused.Text = primary
	styles.Focused.Prompt = primary
	styles.Focused.Suggestion = primary
	if fg := primary.GetForeground(); fg != nil {
		styles.Cursor.Color = fg
	}
	return styles
}

func themeFocusInput(input *textinput.Model) {
	input.Focus()
	input.Prompt = pageInputPrompt()
	input.SetStyles(themeInputStyles())
}

func themeInputView(input textinput.Model, hovered bool) string {
	return pageInputView(input, hovered)
}

func themeErrorText(text string) string {
	return style.CurrentStyleSet().Error.Render(text)
}

func setPageInputCursor(input *textinput.Model, mouseX, inputStartX int) {
	column := max(0, mouseX-inputStartX-lipgloss.Width(input.Prompt))
	width := 0
	position := 0
	graphemes := uniseg.NewGraphemes(input.Value())
	for graphemes.Next() {
		cluster := graphemes.Str()
		clusterWidth := lipgloss.Width(cluster)
		if input.EchoMode == textinput.EchoNone {
			clusterWidth = 0
		}
		if column < width+clusterWidth {
			input.SetCursor(position)
			return
		}
		width += clusterWidth
		position += utf8.RuneCountInString(cluster)
	}
	input.SetCursor(position)
}

func pageTitleView(a *model.App, main *model.Main, top *int) string {
	(*top)++
	// Render status bar at top (if configured), otherwise title bar
	if main.StatusBar() != nil && main.StatusBarPosition() == model.StatusBarTop {
		return main.StatusBar().View(a, main) + "\n"
	}
	return main.TitleView(a) + "\n"
}

// pageHasTopBreadcrumb reports whether the custom page currently renders a
// clickable top status bar (which carries the breadcrumb). Only in this case
// should custom pages delegate breadcrumb hover/click to Main — otherwise the
// status bar is at the bottom and not rendered on custom pages, so delegating
// would mis-hit the bottom row.
func pageHasTopBreadcrumb(main *model.Main) bool {
	return main.StatusBar() != nil && main.StatusBarPosition() == model.StatusBarTop
}

// pageBreadcrumbMotion delegates a mouse-motion event to Main's breadcrumb
// hover tracking when the top status bar is rendered. Returns whether the
// hovered segment changed (caller should re-render) and whether the cursor is
// over a clickable breadcrumb segment (caller should show a pointer).
func pageBreadcrumbMotion(a *model.App, main *model.Main, x, y int) (changed bool, over bool) {
	if !pageHasTopBreadcrumb(main) {
		return false, false
	}
	return main.UpdateBreadcrumbHover(x, y, a)
}

// pageBreadcrumbClick delegates a left-click to Main's breadcrumb handler when
// the top status bar is rendered. Returns the target page (Main navigated back
// to the clicked ancestor) or nil when no clickable segment was hit.
func pageBreadcrumbClick(a *model.App, main *model.Main, x, y int) model.Page {
	if !pageHasTopBreadcrumb(main) {
		return nil
	}
	return main.HandleBreadcrumbClick(x, y, a)
}

func pageMenuTitleView(a *model.App, main *model.Main, top *int, title *model.MenuItem) string {
	if title == nil {
		title = main.MenuTitle()
	}

	targetRow := max(1, main.MenuStartRow()-3)
	var builder strings.Builder
	if targetRow > *top {
		builder.WriteString(strings.Repeat("\n", targetRow-*top))
		*top = targetRow
	}

	startColumn := max(0, main.MenuStartColumn())
	maxWidth := max(0, a.WindowWidth()-startColumn)
	content := title.String()
	if lipgloss.Width(title.OriginString()) > maxWidth {
		content = lipgloss.NewStyle().MaxWidth(maxWidth).Render(content)
	}

	builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startColumn)))
	builder.WriteString(style.CurrentStyleSet().MenuTitle.Render(content))
	return builder.String()
}

// pageMenuTitleViewWithBack 渲染带返回按钮的标题（Search/Login 专用）。
func pageMenuTitleViewWithBack(a *model.App, main *model.Main, top *int, title *model.MenuItem, hovered bool) string {
	return pageMenuTitleViewWithBackAt(a, main, top, title, hovered, main.MenuStartColumn())
}

// pageMenuTitleViewWithBackAt 与 pageMenuTitleViewWithBack 相同，但允许自定义起始列，
// 供固定宽度居中的页面（如评论页）使用。
func pageMenuTitleViewWithBackAt(a *model.App, main *model.Main, top *int, title *model.MenuItem, hovered bool, startColumn int) string {
	return pageMenuTitleViewWithBackAtRow(a, main, top, title, hovered, startColumn, pageMenuTitleRow(a, main, *top))
}

// pageMenuTitleViewWithBackAtRow 允许同时指定起始列与目标行，供需要自行计算
// 垂直布局（如窗口 resize 后的评论页）使用。
func pageMenuTitleViewWithBackAtRow(a *model.App, main *model.Main, top *int, title *model.MenuItem, hovered bool, startColumn, targetRow int) string {
	if title == nil {
		title = main.MenuTitle()
	}

	var builder strings.Builder
	if targetRow = max(*top, targetRow); targetRow > *top {
		builder.WriteString(strings.Repeat("\n", targetRow-*top))
		*top = targetRow
	}

	padding := pageBackButtonStart(a.WindowWidth(), startColumn)
	backWidth := pageBackButtonVisibleWidth(a.WindowWidth(), padding)
	maxWidth := max(0, a.WindowWidth()-padding-backWidth)
	content := ansi.Truncate(title.String(), maxWidth, "")

	builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", padding)))
	if backWidth > 0 {
		builder.WriteString(ansi.Truncate(pageBackButtonIcon(hovered)+" ", backWidth, ""))
	}
	builder.WriteString(style.CurrentStyleSet().MenuTitle.Render(content))
	return builder.String()
}
