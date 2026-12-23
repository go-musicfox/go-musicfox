package ui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/clipboard"
)

// Only signal changes. Chat content stays in the account's room session.
type roomChatChanged struct{}

type roomChatSent struct {
	chat *roomChat
	err  error
}

type roomChat struct {
	session                      *together.ChatSession
	input                        textinput.Model
	sending, blurred             bool
	feedback                     string
	failed                       bool
	messages                     []together.ChatMessage
	rows                         []chatRow
	revision                     uint64
	width, height, top, selected int
	browsing                     bool
	inputX                       int
}

func newRoomChat(session *together.ChatSession) *roomChat {
	input := textinput.New()
	input.SetValue(session.Draft())
	input.SetStyles(themeInputStyles())
	return &roomChat{session: session, input: input, selected: -1}
}

func (p *TogetherRoomPage) switchChat(open bool) {
	if p.chat.sending || p.chatOpen == open {
		return
	}
	p.chatOpen = open
	p.hover, p.hits = 0, p.hits[:0]
	p.chat.input.Blur()
	p.n.playbackIdle.lastActivity = time.Now()
}

func (p *TogetherRoomPage) handleChat(msg tea.Msg, a *model.App) (bool, model.Page, tea.Cmd) {
	c := p.chat
	switch m := msg.(type) {
	case roomChatSent:
		if m.chat == c {
			c.sending, c.failed = false, m.err != nil
			if m.err != nil {
				c.feedback = roomText(m.err.Error())
			} else {
				c.input.Reset()
				c.feedback = "已发送"
				c.latest()
			}
		}
		return true, p, nil
	case roomTickMsg:
		if m.page == p && !c.failed {
			c.feedback = ""
		}
	case tea.BlurMsg:
		c.blurred = true
		p.hover = 0
	case tea.FocusMsg:
		c.blurred = false
	case tea.MouseClickMsg:
		action := p.at(m.X, m.Y)
		if m.Button == tea.MouseLeft && action == roomChatTab {
			p.switchChat(true)
			return true, p, a.SetMousePointer("default")
		}
	case tea.KeyPressMsg:
		if !c.input.Focused() && m.String() == "t" {
			p.switchChat(!p.chatOpen)
			return true, p, a.SetMousePointer("default")
		}
	}
	if !p.chatOpen {
		return false, nil, nil
	}
	switch m := msg.(type) {
	case tea.MouseClickMsg:
		action := p.at(m.X, m.Y)
		if action == roomBack || m.Button == tea.MouseBackward || p.showBar && m.Y == 0 {
			if c.sending {
				return true, p, nil
			}
			return false, nil, nil
		}
		if m.Button == tea.MouseLeft || m.Button == tea.MouseRight && action >= roomEntry {
			switch {
			case action == roomChatInput:
				themeFocusInput(&c.input)
				setPageInputCursor(&c.input, m.X, c.inputX)
			case action == roomChatSend:
				return true, p, c.send()
			case action == roomChatLatest:
				c.latest()
			case action >= roomEntry:
				c.selected = int(action - roomEntry)
				c.browsing = true
				p.chatActions(a)
			default:
				c.input.Blur()
			}
		}
		return true, p, nil
	case tea.MouseWheelMsg:
		switch m.Button {
		case tea.MouseWheelUp:
			c.scroll(-3)
		case tea.MouseWheelDown:
			c.scroll(3)
		}
		p.hover = 0
		return true, p, nil
	case tea.KeyPressMsg:
		if c.input.Focused() {
			switch m.String() {
			case "esc", "tab", "shift+tab":
				c.input.Blur()
				return true, p, nil
			case "enter":
				return true, p, c.send()
			}
			return true, p, c.edit(msg)
		}
		p.hover = 0
		switch m.String() {
		case "esc", "b":
			if c.sending {
				return true, p, nil
			}
			if p.fromPlayback {
				page, cmd := p.back(a)
				return true, page, cmd
			}
			p.switchChat(false)
		case "i", "tab", "shift+tab":
			themeFocusInput(&c.input)
		case "up", "k":
			c.move(-1)
		case "down", "j":
			c.move(1)
		case "pgup":
			c.scroll(-max(1, c.height-1))
		case "pgdown":
			c.scroll(max(1, c.height-1))
		case "home", "g":
			c.scroll(-len(c.rows) - 1)
		case "end", "G":
			c.latest()
		case "r":
			c.session.Refresh()
		case "c":
			if !c.sending {
				cmd := p.switchList(false)
				p.focusQueue(0)
				return true, p, cmd
			}
		case "enter", "m":
			p.chatActions(a)
		case "y", "@":
			if c.selected >= 0 && c.selected < len(c.messages) {
				if m.String() == "y" {
					c.copyMessage(c.messages[c.selected])
				} else {
					c.mention(c.messages[c.selected])
				}
			}
		default:
			// Do not let room queue shortcuts act on the hidden overview.
			return true, p, nil
		}
		return true, p, nil
	case tea.PasteMsg:
		if !c.input.Focused() {
			themeFocusInput(&c.input)
		}
		return true, p, c.edit(m)
	case tea.MouseMotionMsg, tea.WindowSizeMsg, roomStartMsg, roomDataMsg, roomTickMsg, roomQueueResult, roomHeardActionMsg, roomChatChanged:
		return false, nil, nil
	default:
		// Includes asynchronous clipboard results and cursor blink events.
		if c.input.Focused() {
			return true, p, c.edit(msg)
		}
	}
	return false, nil, nil
}

func (c *roomChat) edit(msg tea.Msg) tea.Cmd {
	if c.sending {
		return nil
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = sanitizeCommentText(paste.Content)
		msg = paste
	}
	before := c.input.Value()
	var cmd tea.Cmd
	c.input, cmd = c.input.Update(msg)
	if after := c.input.Value(); after != before {
		c.feedback, c.failed = "", false
		c.session.SetDraft(after)
	}
	return cmd
}

func (c *roomChat) send() tea.Cmd {
	if c.sending {
		return nil
	}
	text := c.input.Value()
	if strings.TrimSpace(text) == "" {
		c.feedback, c.failed = "请输入消息", true
		return nil
	}
	if together.ChatTextUnits(text) > 100 {
		c.feedback, c.failed = "消息过长，请缩短到 100 个 UTF-16 单位以内", true
		return nil
	}
	c.sending, c.failed, c.feedback = true, false, ""
	return func() tea.Msg { return roomChatSent{chat: c, err: c.session.Send(text)} }
}

func (c *roomChat) latest() {
	c.browsing = false
	c.selected = len(c.messages) - 1
	c.top = max(0, len(c.rows)-c.height)
}

func (c *roomChat) move(delta int) {
	if len(c.rows) == 0 {
		if delta < 0 && c.session.Snapshot().More {
			c.session.LoadOlder()
		}
		return
	}
	if c.height <= 0 {
		return
	}
	next := c.selected + delta
	if next < 0 {
		c.scroll(-1)
		return
	}
	if next >= len(c.messages) {
		c.scroll(1)
		return
	}
	// Traverse long messages a line at a time before selecting their neighbor.
	first, last := c.rows[c.top], c.rows[min(len(c.rows)-1, c.top+c.height-1)]
	if delta < 0 && first.index >= c.selected || delta > 0 && last.index <= c.selected {
		c.scroll(delta)
		return
	}
	c.selected, c.browsing = next, next != len(c.messages)-1
	if next == 0 && c.top == 0 && c.session.Snapshot().More {
		c.session.LoadOlder()
	}
}

func (c *roomChat) scroll(delta int) {
	if c.height < 1 {
		return
	}
	last := max(0, len(c.rows)-c.height)
	c.top = min(last, max(0, c.top+delta))
	more := delta < 0 && c.session.Snapshot().More
	c.browsing = c.top < last || more
	if len(c.rows) > 0 {
		row := c.top
		if delta > 0 {
			row = min(len(c.rows)-1, c.top+c.height-1)
		}
		c.selected = c.rows[row].index
	}
	if more && c.top == 0 {
		c.session.LoadOlder()
	}
}

func (c *roomChat) copyMessage(message together.ChatMessage) {
	if clipboard.Write(chatBody(message)) != nil {
		c.feedback, c.failed = "复制消息失败", true
	} else {
		c.feedback, c.failed = "已复制消息", false
	}
}

func (c *roomChat) mention(message together.ChatMessage) {
	if c.sending {
		return
	}
	name := roomText(message.Nickname)
	if message.Sender <= 0 || name == "" {
		return
	}
	themeFocusInput(&c.input)
	c.input.CursorEnd()
	c.edit(tea.PasteMsg{Content: "@" + name + " "})
}

func (p *TogetherRoomPage) chatActions(a *model.App) {
	c := p.chat
	if c.selected < 0 || c.selected >= len(c.messages) {
		return
	}
	message := c.messages[c.selected]
	actions := []model.PopupAction{{ID: "copy", Label: "复制消息"}}
	if message.Sender > 0 && roomText(message.Nickname) != "" && !c.sending {
		actions = append(actions, model.PopupAction{ID: "mention", Label: "@ 提及"})
	}
	if message.Kind == 2 && message.SongID > 0 {
		actions = append(actions, model.PopupAction{ID: "song", Label: "打开歌曲", Navigate: true})
	}
	actions = append(actions, model.PopupAction{ID: "cancel", Label: "取消", IsCancel: true})
	popup, err := model.NewPopup(model.PopupSpec{
		Title: "消息操作", Content: chatBody(message), Actions: actions,
		OnResult: func(result model.PopupResult) {
			if !p.active() {
				return
			}
			switch result.ActionID {
			case "copy":
				c.copyMessage(message)
			case "mention":
				c.mention(message)
			case "song":
				if open.Start(webURLOfItem(structs.Song{Id: message.SongID})) != nil {
					c.feedback, c.failed = "无法打开歌曲", true
				}
			}
		},
	})
	if err == nil {
		a.ShowPopup(popup)
	}
}
