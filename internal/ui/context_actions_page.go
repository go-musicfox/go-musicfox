package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
)

// ContextActionsPage 把右键上下文菜单变成全屏操作列表（终端习惯：列表 + 回车执行）。
// 后续可迭代为"填充下方空区域"的内嵌面板，空间不足时仍回退到本页。
type ContextActionsPage struct {
	items []model.ContextMenuItem
	sel   int
	exec  func(model.ContextMenuItem) tea.Cmd
	back  model.Page
}

// NewContextActionsPage 构造上下文操作页；sel 自动落到第一个可执行项。
func NewContextActionsPage(items []model.ContextMenuItem, exec func(model.ContextMenuItem) tea.Cmd, back model.Page) *ContextActionsPage {
	p := &ContextActionsPage{items: items, exec: exec, back: back}
	p.sel = p.nextSelectable(-1)
	return p
}

func (p *ContextActionsPage) Type() model.PageType { return model.PageType("context_actions") }

func (p *ContextActionsPage) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }

func (p *ContextActionsPage) Msg() tea.Msg { return nil }

// selectable 判断某一项能否被选中（Header/Separator 不可选）。
func selectable(it model.ContextMenuItem) bool { return !it.Header && !it.Separator }

func (p *ContextActionsPage) nextSelectable(from int) int {
	for i := from + 1; i < len(p.items); i++ {
		if selectable(p.items[i]) {
			return i
		}
	}
	return from
}

func (p *ContextActionsPage) prevSelectable(from int) int {
	for i := from - 1; i >= 0; i-- {
		if selectable(p.items[i]) {
			return i
		}
	}
	return from
}

func (p *ContextActionsPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	switch key.String() {
	case "esc", "q", "left":
		if p.back != nil {
			return p.back, func() tea.Msg { return p.back.Msg() }
		}
		return p, nil
	case "j", "down":
		p.sel = p.nextSelectable(p.sel)
	case "k", "up":
		p.sel = p.prevSelectable(p.sel)
	case "enter":
		if p.sel >= 0 && p.sel < len(p.items) && selectable(p.items[p.sel]) && p.exec != nil {
			cmd := p.exec(p.items[p.sel])
			if p.back != nil {
				return p.back, cmd
			}
			return p, cmd
		}
	}
	return p, a.RerenderCmd(true)
}

func (p *ContextActionsPage) View(a *model.App) string {
	w, h := a.WindowWidth(), a.WindowHeight()
	if w <= 0 || h <= 0 {
		return ""
	}
	ss := style.CurrentStyleSet()
	bg := ss.AppBackground
	pad := func(s string) string {
		if ansiWidth(s) > w {
			s = ansiCut(s, w)
		}
		if d := w - ansiWidth(s); d > 0 {
			s += strings.Repeat(" ", d)
		}
		return bg.Render(s)
	}
	var b strings.Builder
	b.WriteString(pad(" <- 操作 "))
	b.WriteByte('\n')
	rows := max(h-2, 1)
	start := 0
	if p.sel >= rows {
		start = p.sel - rows + 1
	}
	for i := 0; i < rows; i++ {
		idx := start + i
		if idx >= len(p.items) {
			b.WriteString(pad(""))
			b.WriteByte('\n')
			continue
		}
		it := p.items[idx]
		switch {
		case it.Separator:
			b.WriteString(pad(""))
		case it.Header:
			b.WriteString(pad(ss.Subtitle.Render(it.Label)))
		case idx == p.sel:
			b.WriteString(pad("=> " + it.Label))
		default:
			b.WriteString(pad("   " + it.Label))
		}
		b.WriteByte('\n')
	}
	b.WriteString(pad(ss.Subtitle.Render(" Enter 执行  j/k 选择  Esc 返回 ")))
	return b.String()
}
