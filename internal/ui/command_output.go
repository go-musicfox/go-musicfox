package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/mattn/go-runewidth"
)

// commandOutputComponent 在状态栏上方渲染命令的临时多行输出面板。
// 有输出时作为组件参与布局（菜单区随之收缩），输出清空后自动消失。
type commandOutputComponent struct {
	cmd *commandLine
}

func newCommandOutputComponent(cmd *commandLine) *commandOutputComponent {
	return &commandOutputComponent{cmd: cmd}
}

func (c *commandOutputComponent) Update(tea.Msg, *model.App) {}

func (c *commandOutputComponent) View(a *model.App, m *model.Main) (string, int) {
	if c.cmd == nil || len(c.cmd.output) == 0 {
		return "", 0
	}
	w := a.WindowWidth()
	if w <= 0 {
		return "", 0
	}
	ss := style.CurrentStyleSet()
	bg := ss.AppBackground
	var b strings.Builder
	for i, line := range c.cmd.output {
		if i > 0 {
			b.WriteByte('\n')
		}
		if runewidth.StringWidth(line) > w {
			line = runewidth.Truncate(line, w, "…")
		}
		if pad := w - runewidth.StringWidth(line); pad > 0 {
			line += strings.Repeat(" ", pad)
		}
		b.WriteString(bg.Render(line))
	}
	return b.String(), len(c.cmd.output)
}
