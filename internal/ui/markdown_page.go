package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"

	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
)

// MarkdownPage 是全屏 Markdown 页面（帮助、更新日志等），替代浮窗。
// Esc / Enter / q 返回，↑↓/jk 滚动，PgUp/PgDn 翻页，鼠标滚轮同 ↑↓。
type MarkdownPage struct {
	title  string
	lines  []string
	offset int
	back   model.Page
}

// NewMarkdownPage 用 Glamour（经 foxful-cli 封装）渲染 Markdown 内容。
func NewMarkdownPage(title, content string, width int, back model.Page) *MarkdownPage {
	renderWidth := max(width-4, 20)
	md := model.NewMarkdown(
		content,
		model.WithMarkdownDarkStyle(configs.GetCurrentMarkdownTheme(true)),
		model.WithMarkdownLightStyle(configs.GetCurrentMarkdownTheme(false)),
		model.WithMarkdownEmoji(false),
		model.WithMarkdownWordWrap(renderWidth),
	)
	rendered, err := md.RenderToString(renderWidth)
	if err != nil {
		rendered = content
	}
	return &MarkdownPage{
		title: title,
		lines: strings.Split(strings.TrimRight(rendered, "\n"), "\n"),
		back:  back,
	}
}

func (p *MarkdownPage) Type() model.PageType { return model.PageType("markdown_page") }

func (p *MarkdownPage) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }

func (p *MarkdownPage) Msg() tea.Msg { return nil }

func (p *MarkdownPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	h := p.contentRows(a.WindowHeight())
	switch key.String() {
	case "esc", "enter", "q":
		if p.back != nil {
			return p.back, func() tea.Msg { return p.back.Msg() }
		}
		return p, nil
	case "up", "k":
		if p.offset > 0 {
			p.offset--
		}
	case "down", "j":
		if p.offset < max(len(p.lines)-h, 0) {
			p.offset++
		}
	case "pgup":
		p.offset = max(p.offset-h, 0)
	case "pgdown":
		p.offset = min(p.offset+h, max(len(p.lines)-h, 0))
	}
	return p, a.RerenderCmd(true)
}

// contentRows 返回正文可用行数（去掉标题行与底部提示行）。
func (p *MarkdownPage) contentRows(windowHeight int) int {
	return max(windowHeight-2, 1)
}

func (p *MarkdownPage) View(a *model.App) string {
	w, h := a.WindowWidth(), a.WindowHeight()
	if w <= 0 || h <= 0 {
		return ""
	}
	ss := style.CurrentStyleSet()
	bg := ss.AppBackground
	// 按显示宽度处理（其中可能含 ANSI 样式），不能用 runewidth 直接量原始串。
	pad := func(s string) string {
		if ansi.StringWidth(s) > w {
			s = ansi.Truncate(s, w, "…")
		}
		if d := w - ansi.StringWidth(s); d > 0 {
			s += strings.Repeat(" ", d)
		}
		return bg.Render(s)
	}

	rows := p.contentRows(h)
	var b strings.Builder
	// 标题行：← 返回 + 标题
	b.WriteString(pad(" <- " + p.title))
	b.WriteByte('\n')
	for i := 0; i < rows; i++ {
		idx := p.offset + i
		if idx < len(p.lines) {
			b.WriteString(pad(p.lines[idx]))
		} else {
			b.WriteString(pad(""))
		}
		b.WriteByte('\n')
	}
	// 底部提示行
	hint := " Esc/Enter 关闭  j/k 滚动  PgUp/PgDn 翻页 "
	if len(p.lines) <= rows {
		hint = " Esc/Enter 关闭 "
	}
	b.WriteString(pad(lipgloss.NewStyle().Inherit(ss.Subtitle).Render(hint)))
	return b.String()
}

// markdownPageTitleRow 供测试/其他页面复用的标题格式。
func markdownPageTitleRow(title string) string { return fmt.Sprintf(" ← %s", title) }

var _ model.Page = (*MarkdownPage)(nil)
