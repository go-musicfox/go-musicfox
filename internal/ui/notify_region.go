package ui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

// NotifyLevel 区分瞬时消息的级别，决定展示时长。
type NotifyLevel int

const (
	NotifyInfo NotifyLevel = iota
	NotifySuccess
	NotifyError
)

const (
	notifyInfoTimeout    = 5 * time.Second
	notifySuccessTimeout = 5 * time.Second
	notifyErrorTimeout   = 8 * time.Second
)

// 通知文字取主题调色板：普通/成功用主色（默认偏红），错误用主题错误色。
const notifyFallbackColor = "#EA403F"

// notifyRegion 是状态栏：左侧显示瞬时状态，右侧始终保留时钟；消息到期后
// 左侧清空，只剩时钟，且不改变任何布局。
// 它实现 model.StatusBar，由 App 直接使用。
type notifyRegion struct {
	text  string
	level NotifyLevel
	until time.Time
	cmd   *commandLine // 命令行激活时优先显示命令输入
}

func newNotifyRegion() *notifyRegion { return &notifyRegion{} }

// Notify 推入一条瞬时消息，新消息覆盖旧消息。
func (r *notifyRegion) Notify(level NotifyLevel, text string) {
	if text == "" {
		return
	}
	d := notifyInfoTimeout
	switch level {
	case NotifySuccess:
		d = notifySuccessTimeout
	case NotifyError:
		d = notifyErrorTimeout
	}
	r.text, r.level, r.until = stripEmoji(text), level, time.Now().Add(d)
}

// View 左侧展示瞬时状态（或命令行），右侧始终保留时钟。
func (r *notifyRegion) View(a *model.App, m *model.Main) string {
	if r.cmd != nil && r.cmd.Active() {
		return r.renderLeft(a, m, r.cmd.Prompt(), NotifyInfo, true)
	}
	if r.text == "" || time.Now().After(r.until) {
		r.text = ""
		return (&model.DefaultStatusBar{}).View(a, m)
	}
	return r.renderLeft(a, m, r.text, r.level, false)
}

// renderLeft 渲染「左侧文本 + 右侧时钟」的整行状态栏。
func (r *notifyRegion) renderLeft(a *model.App, m *model.Main, text string, level NotifyLevel, muted bool) string {
	w := a.WindowWidth()
	if w <= 0 {
		return ""
	}
	ss := style.CurrentStyleSet()
	appColors := configs.GetCurrentAppColors()
	clock := " " + time.Now().Format("15:04") + " "
	clockW := runewidth.StringWidth(clock)
	maxTextW := w - clockW - 2
	if maxTextW < 1 {
		maxTextW = 1
	}
	msgText := text
	if runewidth.StringWidth(msgText) > maxTextW {
		msgText = runewidth.Truncate(msgText, maxTextW, "…")
	}
	msg := " " + msgText
	pad := w - runewidth.StringWidth(msg) - clockW
	if pad < 0 {
		pad = 0
	}
	// 命令行与时钟同色（弱化灰）；状态更新才用主题色，错误用错误色。
	fg := ss.Subtitle.GetForeground()
	if !muted {
		fg = configs.SafeGetForeground(appColors.StatusBarLogo, notifyFallbackColor)
		if level == NotifyError {
			fg = configs.SafeGetForeground(appColors.LoginError, notifyFallbackColor)
		}
	}
	msgStyle := lipgloss.NewStyle().Foreground(fg).Background(ss.StatusBarText.GetBackground())
	fillStyle := lipgloss.NewStyle().Background(ss.StatusBarText.GetBackground())
	// 默认内容（时钟）用终端弱化的灰色；只有状态更新用主题色。
	clockStyle := lipgloss.NewStyle().
		Foreground(ss.Subtitle.GetForeground()).
		Background(ss.StatusBarText.GetBackground())
	line := msgStyle.Render(msg) + fillStyle.Render(strings.Repeat(" ", pad)) + clockStyle.Render(clock)
	return ss.StatusBar.Width(w).Render(line)
}
