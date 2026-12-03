package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/app"
)

// maxCommandHistory 是持久化保留的历史条数上限。
const maxCommandHistory = 200

// commandLine 是状态栏上的命令行（cmus 风格）：`:` 打开，Enter 执行，Esc 取消。
// 命令只映射到已有能力，不新增业务逻辑。
type commandLine struct {
	active  bool
	input   []rune
	history []string
	histIdx int
	msg     string
	// output 是命令的临时多行输出，显示在状态栏上方面板。
	output []string
}

func (c *commandLine) Active() bool { return c.active }

func (c *commandLine) Open() {
	c.active = true
	c.input = nil
	c.loadHistory()
	c.histIdx = len(c.history)
}

// historyPath 返回命令历史文件路径（状态目录下）。
func historyPath() string {
	return filepath.Join(app.StateDir(), "command_history")
}

// loadHistory 从磁盘读取历史（失败静默忽略）。
func (c *commandLine) loadHistory() {
	if len(c.history) > 0 {
		return
	}
	data, err := os.ReadFile(historyPath())
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			c.history = append(c.history, line)
		}
	}
}

// saveHistory 把历史写回磁盘，只保留最近 maxCommandHistory 条。
func (c *commandLine) saveHistory() {
	if len(c.history) > maxCommandHistory {
		c.history = c.history[len(c.history)-maxCommandHistory:]
	}
	if err := os.MkdirAll(app.StateDir(), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(historyPath(), []byte(strings.Join(c.history, "\n")+"\n"), 0o644)
}

func (c *commandLine) Close() {
	c.active = false
	c.input = nil
}

// SetOutput 设置多行输出面板内容（nil 表示关闭）。
func (c *commandLine) SetOutput(lines []string) { c.output = lines }

// ClearOutput 关闭输出面板。
func (c *commandLine) ClearOutput() { c.output = nil }

// HasOutput 是否有可见输出。
func (c *commandLine) HasOutput() bool { return len(c.output) > 0 }

// Prompt 返回命令行要显示的文本（含提示符）。
func (c *commandLine) Prompt() string {
	if !c.active {
		return ""
	}
	return ":" + string(c.input)
}

// HandleKey 处理命令模式下的按键；返回是否消费、以及需要执行的命令。
func (c *commandLine) HandleKey(msg tea.KeyMsg, n *Netease, a *model.App) (bool, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		c.Close()
		return true, a.Tick(time.Nanosecond)
	case "enter":
		line := string(c.input)
		// 空输入回车不执行任何动作（取消请用 Esc 或空输入再按退格）。
		if strings.TrimSpace(line) == "" {
			return true, a.Tick(time.Nanosecond)
		}
		c.Close()
		if strings.TrimSpace(line) != "" && (len(c.history) == 0 || c.history[len(c.history)-1] != line) {
			c.history = append(c.history, line)
		}
		c.histIdx = len(c.history)
		c.saveHistory()
		c.run(line, n, a)
		return true, a.Tick(time.Nanosecond)
	case "backspace":
		// 空输入时再按一次退格 = 取消命令模式（与 Esc 等价）。
		if len(c.input) == 0 {
			c.Close()
			return true, a.Tick(time.Nanosecond)
		}
		c.input = c.input[:len(c.input)-1]
		return true, a.Tick(time.Nanosecond)
	case "up":
		if c.histIdx > 0 {
			c.histIdx--
			c.input = []rune(c.history[c.histIdx])
		}
		return true, a.Tick(time.Nanosecond)
	case "down":
		if c.histIdx < len(c.history)-1 {
			c.histIdx++
			c.input = []rune(c.history[c.histIdx])
		} else {
			c.histIdx = len(c.history)
			c.input = nil
		}
		return true, a.Tick(time.Nanosecond)
	case "space":
		c.input = append(c.input, ' ')
		return true, a.Tick(time.Nanosecond)
	case "tab":
		c.complete(n)
		return true, a.Tick(time.Nanosecond)
	}
	if s := msg.String(); len(s) == 1 {
		c.input = append(c.input, []rune(s)[0])
		return true, a.Tick(time.Nanosecond)
	}
	return true, nil // 命令模式下吞掉其它按键
}

// commandNames 是可用于补全的命令名（按字母序）。
var commandNames = []string{
	"help", "next", "pause", "play", "prev", "quit", "seek", "toggle", "volume",
}

// complete 对当前输入做命令名补全：唯一命中直接补全，否则提示候选。
func (c *commandLine) complete(n *Netease) {
	input := string(c.input)
	if input == "" || strings.Contains(input, " ") {
		return
	}
	var matches []string
	for _, name := range commandNames {
		if strings.HasPrefix(name, input) {
			matches = append(matches, name)
		}
	}
	switch len(matches) {
	case 0:
		if n != nil && n.notify != nil {
			n.notify.Notify(NotifyError, "无匹配命令："+input)
		}
	case 1:
		c.input = []rune(matches[0] + " ")
	default:
		if n != nil && n.notify != nil {
			n.notify.Notify(NotifyInfo, strings.Join(matches, " "))
		}
	}
}

// run 解析并执行命令。
func (c *commandLine) run(line string, n *Netease, a *model.App) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return
	}
	name := fields[0]
	args := fields[1:]
	// 新命令开始时先清掉上一次的输出面板（并让布局回收行数）。
	c.ClearOutput()
	n.SyncLayoutForWindow(n.WindowWidth(), n.WindowHeight())
	player := n.player
	fail := func(format string, v ...any) { n.notify.Notify(NotifyError, fmt.Sprintf(format, v...)) }
	ok := func(format string, v ...any) { n.notify.Notify(NotifyInfo, fmt.Sprintf(format, v...)) }

	switch name {
	case "play":
		if player.State() != types.Playing {
			player.Resume()
		}
		ok("播放")
	case "pause":
		if player.State() == types.Playing {
			player.Pause()
		}
		ok("暂停")
	case "toggle":
		player.Toggle()
		ok("切换播放状态")
	case "next":
		player.NextSong(true)
		ok("下一首")
	case "prev", "previous":
		player.PreviousSong(true)
		ok("上一首")
	case "seek":
		if len(args) == 0 {
			fail("用法：:seek <秒数|mm:ss>")
			return
		}
		d, err := parseSeekDuration(args[0])
		if err != nil {
			fail("解析时间失败：%v", err)
			return
		}
		player.Seek(d)
		ok("跳转到 %s", d)
	case "volume", "vol":
		if len(args) == 0 {
			fail("用法：:volume <0-100>")
			return
		}
		v, err := strconv.Atoi(args[0])
		if err != nil || v < 0 || v > 100 {
			fail("音量必须是 0-100")
			return
		}
		player.SetVolume(v)
		ok("音量 %d%%", v)
	case "help", "h":
		c.SetOutput([]string{
			"命令列表（:help）：",
			"  play / pause / toggle     播放 / 暂停 / 切换",
			"  next / prev               下一首 / 上一首",
			"  seek <秒|mm:ss>           跳转到指定位置",
			"  volume <0-100>            设置音量",
			"  help                      显示本说明",
			"  quit / q                  退出",
			"取消：Esc 或空输入再按退格",
		})
		n.SyncLayoutForWindow(n.WindowWidth(), n.WindowHeight())
	case "q", "quit", "exit":
		a.Quit()
	default:
		fail("未知命令：%s（:help 查看）", name)
	}
}

// parseSeekDuration 支持 "90"、"1:30"、"01:02:03"。
func parseSeekDuration(s string) (time.Duration, error) {
	parts := strings.Split(s, ":")
	total := 0
	for _, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("无效时间 %q", s)
		}
		total = total*60 + v
	}
	return time.Duration(total) * time.Second, nil
}
