package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
)

type chatRow struct {
	index, part int
	text        string
}

func chatBody(m together.ChatMessage) string {
	text := strings.TrimSpace(sanitizeCommentText(m.Text))
	if m.Kind == 2 && m.SongTitle != "" {
		if name := roomText(m.SongTitle); name != "" && !strings.Contains(text, name) {
			if text == "" {
				text = "推荐了"
			}
			return text + "《" + name + "》"
		}
	}
	if text != "" {
		return text
	}
	switch m.Kind {
	case 2:
		return "推荐了一首歌"
	default:
		return "[非文字消息]"
	}
}

func (p *TogetherRoomPage) chatTabs(x, y, width int) string {
	chat := p.chat.session.Snapshot()
	overview, label := "房间概览", pageSymbolPrefix(symbol.RoomChat)+"聊天"
	if width < 24 {
		overview, label = "概览", "聊天"
	}
	if chat.Unread > 0 && (!p.chatOpen || p.chat.browsing) {
		label += fmt.Sprintf(" (%d)", chat.Unread)
	}
	if width < 12 {
		label, action := "聊天", roomChatTab
		if p.chatOpen {
			label, action = "概览", roomOverview
		}
		p.hits = append(p.hits, roomHit{action, x, y, min(4, width)})
		return themePrimaryStyle().Render(label)
	}
	ss := style.CurrentStyleSet()
	tab := func(action roomAction, text string, selected bool) string {
		if p.hover == action {
			return ss.MenuItemHover.Underline(!selected).Render(text)
		}
		if selected {
			return themePrimaryStyle().Bold(true).Underline(true).Render(text)
		}
		return ss.Muted.Render(text)
	}
	left := tab(roomOverview, overview, !p.chatOpen)
	gap := ansi.StringWidth(left) + 3
	label = truncateDisplay(label, width-gap)
	p.hits = append(p.hits, roomHit{roomOverview, x, y, gap - 3}, roomHit{roomChatTab, x + gap, y, ansi.StringWidth(label)})
	return left + "   " + tab(roomChatTab, label, p.chatOpen)
}

func chatSender(m together.ChatMessage, viewer, owner int64) string {
	name := roomText(m.Nickname)
	if name == "" {
		name = "听友"
	}
	if m.Sender == viewer {
		name = "我"
	}
	if m.Sender == owner {
		name += " · 房主"
	}
	return name
}

// Reserve the same columns for each sender so bodies and continuation lines
// align. Compact terminals drop the timestamp first, then the sender.
func chatHeaderWidth(width int) int {
	switch {
	case width >= 32:
		return 7 + min(18, width/4) + 2
	case width >= 14:
		return width/3 + 2
	default:
		return 0
	}
}

func chatDisplayBody(m together.ChatMessage) string {
	if m.Kind != 2 {
		return chatBody(m)
	}
	if title := roomText(m.SongTitle); title != "" {
		return "推荐《" + title + "》"
	}
	text := strings.TrimSpace(strings.TrimPrefix(chatBody(m), roomText(m.Nickname)))
	if start := strings.Index(text, "《"); start >= 0 {
		if end := strings.LastIndex(text, "》"); end > start {
			return "推荐" + text[start:end+len("》")]
		}
	}
	return text
}

// Anchor a scrolled viewport to its first visible message, not a distance
// from the end: historical pages prepend while live messages append.
func (c *roomChat) layout(snapshot together.ChatSnapshot, width, height int) {
	reflow := c.width != width
	c.height = height
	if reflow || c.revision != snapshot.Revision || len(c.messages) != len(snapshot.Messages) {
		var anchor together.ChatMessage
		var part int
		haveAnchor := c.browsing && c.top < len(c.rows)
		if haveAnchor {
			r := c.rows[c.top]
			anchor, part = c.messages[r.index], r.part
		}
		selected := -1
		rows := c.rows[:0]
		// Polls normally append to the same immutable prefix. Wrap only the
		// suffix in that case, not every message since joining the room.
		start := 0
		if !reflow && len(c.messages) > 0 && len(snapshot.Messages) >= len(c.messages) && &snapshot.Messages[0] == &c.messages[0] {
			rows, selected, start = c.rows, c.selected, len(c.messages)
		}
		headerWidth := chatHeaderWidth(width)
		for i := start; i < len(snapshot.Messages); i++ {
			m := snapshot.Messages[i]
			if c.selected >= 0 && c.selected < len(c.messages) && c.messages[c.selected] == m {
				selected = i
			}
			text := chatDisplayBody(m)
			if m.Kind == 2 {
				text = truncateDisplay(roomText(text), width-headerWidth)
			}
			parts := wrapCommentText(text, width-headerWidth)
			if haveAnchor && m == anchor {
				c.top = len(rows) + max(0, min(part, len(parts)-1))
			}
			for j, text := range parts {
				rows = append(rows, chatRow{index: i, part: j, text: text})
			}
		}
		if len(rows) < len(c.rows) {
			clear(c.rows[len(rows):])
		}
		c.rows, c.messages, c.width, c.revision = rows, snapshot.Messages, width, snapshot.Revision
		c.selected = selected
	}
	if c.browsing {
		c.top = min(c.top, max(0, len(c.rows)-max(1, height)))
		if c.top < len(c.rows) && height > 0 {
			c.selected = max(c.rows[c.top].index, min(c.selected, c.rows[min(len(c.rows)-1, c.top+height-1)].index))
		}
	} else {
		c.latest()
	}
}

func (p *TogetherRoomPage) chatLine(row chatRow, width int) string {
	c := p.chat
	m := c.messages[row.index]
	ss := style.CurrentStyleSet()
	body := ss.MenuItem
	if m.Kind == 2 {
		body = ss.Muted
	}
	if p.hover == roomEntry+roomAction(row.index) {
		body = ss.MenuItemHover
	} else if c.browsing && row.index == c.selected {
		body = ss.SelectedItem
	}
	cells := chatHeaderWidth(width)
	if cells == 0 || row.part > 0 {
		return strings.Repeat(" ", cells) + body.Render(row.text)
	}
	stamp := ""
	if width >= 32 {
		stamp = "       "
		if m.SentAt > 0 {
			if row.index > 0 && c.rows[c.top].index != row.index {
				prev := c.messages[row.index-1]
				if m.Kind == 0 && prev.Kind == 0 && m.Sender == prev.Sender && m.SentAt/60000 == prev.SentAt/60000 {
					return strings.Repeat(" ", cells) + body.Render(row.text)
				}
			}
			stamp = ss.Muted.Render(time.UnixMilli(m.SentAt).Format("15:04")) + "  "
		}
		cells -= 7
	}
	name := themePrimaryStyle()
	if m.Sender == p.userID || m.Sender == p.snapshot.CreatorID {
		name = name.Bold(true)
	}
	sender := chatSender(m, p.userID, p.snapshot.CreatorID)
	if ansi.StringWidth(sender) > cells-2 {
		sender = truncateDisplay(strings.TrimSuffix(sender, " · 房主"), cells-2)
	}
	return stamp + name.Render(sender) + strings.Repeat(" ", cells-ansi.StringWidth(sender)) + body.Render(row.text)
}

func (p *TogetherRoomPage) chatView(a *model.App, x, y, width, height int, write func(string)) {
	if height <= 0 {
		return
	}
	c := p.chat
	s := c.session.Snapshot()
	ss := style.CurrentStyleSet()
	line := func(text string) { write(text); y++ }
	link := func(action roomAction, label string) {
		label = truncateDisplay(label, width)
		cells := ansi.StringWidth(label)
		left := (width - cells) / 2
		p.hits = append(p.hits, roomHit{action, x + left, y, cells})
		linkStyle := themePrimaryStyle()
		if p.hover == action {
			linkStyle = ss.MenuItemHover
		}
		line(strings.Repeat(" ", left) + linkStyle.Render(label))
	}
	if height >= 5 && s.Error != "" {
		line(themeErrorText(roomText(s.Error)))
		height--
	}
	footer := min(height, 2)
	if height >= 9 {
		footer++
	}
	viewHeight := height - footer
	c.layout(s, width, viewHeight)
	if !c.browsing && viewHeight > 0 && s.Unread > 0 && !a.HasPopup() && !c.blurred {
		c.session.MarkRead(s.Revision)
	}
	for i := range viewHeight {
		if c.top+i >= len(c.rows) {
			text := ""
			if i == 0 {
				if s.Loading && !s.LoadingOlder {
					text = "正在读取消息…"
				} else if !s.More && s.Error == "" {
					text = "暂无聊天消息"
				}
			}
			line(ss.Muted.Render(text))
			continue
		}
		row := c.rows[c.top+i]
		text := p.chatLine(row, width)
		p.hits = append(p.hits, roomHit{roomEntry + roomAction(row.index), x, y, min(width, ansi.StringWidth(text))})
		line(text)
	}
	if footer >= 3 {
		line(ss.Muted.Render(strings.Repeat(symbol.Get(symbol.Horizontal), width)))
	}
	line(p.chatComposer(x, y, width))
	if footer < 2 {
		return
	}
	switch {
	case c.sending:
		line(ss.Muted.Render("正在发送…"))
	case s.LoadingOlder:
		line(ss.Muted.Render("正在加载历史消息…"))
	case c.failed:
		line(themeErrorText(c.feedback))
	case c.browsing && s.Unread > 0:
		link(roomChatLatest, fmt.Sprintf("%d 条新消息", s.Unread))
	case c.feedback != "":
		line(ss.Muted.Render(c.feedback))
	case c.browsing:
		link(roomChatLatest, "回到最新")
	}
}

func (p *TogetherRoomPage) chatComposer(x, y, width int) string {
	c := p.chat
	ss := style.CurrentStyleSet()
	units := together.ChatTextUnits(c.input.Value())
	button := pageButton("发送", false)
	if p.hover == roomChatSend {
		button = pageButtonHoverView("发送", false)
	}
	if c.sending {
		button = ss.Muted.Render("[ 发送 ]")
	}
	right := ""
	if width >= 18 {
		right = "  " + button
		p.hits = append(p.hits, roomHit{roomChatSend, x + width - ansi.StringWidth(button), y, ansi.StringWidth(button)})
	}
	if width >= 29 {
		counter := fmt.Sprintf("%d/100", units)
		if units > 100 {
			counter = themeErrorText(counter)
		} else {
			counter = ss.Muted.Render(counter)
		}
		right = "  " + counter + right
	}
	cells := width - ansi.StringWidth(right)
	refreshPageInput(&c.input, themeInputStyles())
	c.input.SetWidth(max(1, cells-ansi.StringWidth(c.input.Prompt)-1))
	var input string
	if units == 0 && !c.input.Focused() {
		// Bubbles pads wide placeholders by rune count instead of cell width.
		placeholder := c.input.Prompt + "说点什么…"
		input = ss.Muted.Render(placeholder)
		if p.hover == roomChatInput {
			input = themePrimaryStyle().Render(placeholder)
		}
	} else {
		input = themeInputView(c.input, p.hover == roomChatInput)
	}
	input = ansi.Truncate(input, cells, "")
	c.inputX = x
	p.hits = append(p.hits, roomHit{roomChatInput, x, y, cells})
	return input + strings.Repeat(" ", max(0, cells-ansi.StringWidth(input))) + right
}
