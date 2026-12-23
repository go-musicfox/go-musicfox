package ui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func (p *TogetherRoomPage) queueRetry() bool {
	return p.queueFailed && p.queue.HasMore
}

func (p *TogetherRoomPage) queueItems() int {
	if p.queueRetry() {
		return len(p.queue.Entries) + 1
	}
	return len(p.queue.Entries)
}

func (p *TogetherRoomPage) columns() int { return max(1, p.queueColumns) }

func (p *TogetherRoomPage) gridRows() int {
	cols := p.columns()
	rows := (len(p.queue.Entries) + cols - 1) / cols
	if p.queueRetry() {
		rows++
	}
	return rows
}

func (p *TogetherRoomPage) queueRow(index int) int {
	if index == len(p.queue.Entries) {
		return p.gridRows()
	}
	return 1 + index/p.columns()
}

func (p *TogetherRoomPage) revealQueue(index int) {
	if p.detailHeight > 0 {
		row := p.queueRow(index) - 1
		p.offset = min(row, max(p.offset, row-p.detailHeight+1))
	}
}

func (p *TogetherRoomPage) focusQueue(index int) {
	if index < 0 || index >= p.queueItems() {
		return
	}
	p.focus, p.hover = roomEntry+roomAction(index), 0
	if index == 0 {
		p.offset = 0
	}
	p.revealQueue(index)
}

func (p *TogetherRoomPage) moveQueue(delta int) {
	last, cols := p.gridRows(), p.columns()
	if last == 0 || p.detailHeight == 0 {
		return
	}
	row, col := 0, 0
	if p.focus >= roomEntry {
		index := int(p.focus - roomEntry)
		row = p.queueRow(index) + delta
		if index < len(p.queue.Entries) {
			col = index % cols
		}
	} else if delta > 0 {
		row = p.offset + 1
	} else if delta < 0 && p.offset < last {
		row = min(last, p.offset+p.detailHeight)
	}
	switch {
	case row < 1:
		p.scroll(delta)
	case row > last:
		return
	case row == last && p.queueRetry():
		p.focusQueue(len(p.queue.Entries))
	default:
		p.focusQueue(min((row-1)*cols+col, len(p.queue.Entries)-1))
	}
}

// Deduplicate by recommendation, not by song. An overlapping page can still
// have a new cursor even when it contains no new recommendations.
func (b *roomQueueBuffer) appendPage(page together.RoomQueuePage) {
	if b.seen == nil {
		b.seen = make(map[string]bool, len(page.Entries))
	}
	if page.HasMore {
		if b.queueCursors == nil {
			b.queueCursors = make(map[string]bool)
		}
		b.queueCursors[page.Cursor] = true
	}
	entries := b.queue.Entries
	if entries == nil {
		entries = page.Entries[:0]
	}
	for _, entry := range page.Entries {
		if !b.seen[entry.BizID] {
			b.seen[entry.BizID] = true
			entries = append(entries, entry)
		}
	}
	b.queue = page
	b.queue.Entries = entries
}

func (p *TogetherRoomPage) applyQueue(page together.RoomQueuePage, continuation bool) tea.Cmd {
	// Progressively show the initial load, but never replace a populated
	// list with just the first page of a refresh.
	if !continuation && !p.heardOpen && len(p.queue.Entries) > 0 && page.HasMore {
		p.pendingQueue = &roomQueueBuffer{}
	}
	if p.pendingQueue != nil {
		p.pendingQueue.appendPage(page)
		if page.HasMore {
			return p.loadQueue(false, page.Cursor)
		}
	}
	// A played response is already a complete window. When its order is
	// unchanged, update metadata without resetting focus, hover or scrolling.
	if p.heardOpen && p.queueLoaded && slices.EqualFunc(p.queue.Entries, page.Entries, func(a, b together.RoomQueueEntry) bool {
		return a.BizID == b.BizID && a.Song.Id == b.Song.Id
	}) {
		p.queue, p.queueFailed = page, false
		return nil
	}
	var focused, anchor string
	if i := int(p.focus - roomEntry); i >= 0 && i < len(p.queue.Entries) {
		focused = p.queue.Entries[i].BizID
	} else if first := p.offset * p.columns(); first > 0 && first < len(p.queue.Entries) {
		anchor = p.queue.Entries[first].BizID
	}
	switch {
	case p.pendingQueue != nil:
		p.roomQueueBuffer = *p.pendingQueue
		p.pendingQueue = nil
		continuation = false
	case p.heardOpen:
		p.queue = page
	default:
		if !continuation {
			p.roomQueueBuffer = roomQueueBuffer{}
		}
		p.roomQueueBuffer.appendPage(page)
	}
	p.queueLoaded, p.queueFailed = true, false
	var next tea.Cmd
	if p.queue.HasMore {
		next = p.loadQueue(false, p.queue.Cursor)
	}
	if continuation && p.focus < roomEntry+roomAction(len(p.queue.Entries)) {
		return next
	}
	p.hover = 0
	if anchor != "" {
		if i := slices.IndexFunc(p.queue.Entries, func(e together.RoomQueueEntry) bool { return e.BizID == anchor }); i >= 0 {
			p.offset = i / p.columns()
		}
	} else if p.focus >= roomEntry {
		index := slices.IndexFunc(p.queue.Entries, func(e together.RoomQueueEntry) bool { return e.BizID == focused })
		if index < 0 {
			index = min(int(p.focus-roomEntry), p.queueItems()-1)
		}
		if index < 0 {
			p.focus = roomRecommend
		} else {
			p.focusQueue(index)
		}
	}
	return next
}

func (p *TogetherRoomPage) queueActions(a *model.App, index int) tea.Cmd {
	if p.busy || index < 0 || index >= p.queueItems() {
		return nil
	}
	p.focusQueue(index)
	if index == len(p.queue.Entries) {
		p.queueFailed = false
		return p.loadQueue(false, p.queue.Cursor)
	}
	entry := p.queue.Entries[index]
	if p.heardOpen {
		return p.heardActions(a, entry)
	}
	actions := []model.PopupAction{{ID: "cancel", Label: "取消", IsCancel: true}}
	if !entry.Uped {
		actions = append(actions, model.PopupAction{ID: "up", Label: "顶歌"})
	}
	if entry.UserID > 0 && entry.UserID == p.userID {
		actions = append(actions, model.PopupAction{ID: "remove", Label: "删除我的推荐"})
	}
	state := fmt.Sprintf("顶歌 %d", entry.UpCount)
	if entry.Uped {
		state += " · 已顶歌"
	}
	name := roomText(entry.Song.Name)
	if artist := roomText(entry.Song.ArtistName()); artist != "" {
		name += " - " + artist
	}
	if who := roomText(entry.Recommender); who != "" {
		state = "推荐者：" + who + " · " + state
	}
	popup, err := model.NewPopup(model.PopupSpec{
		Title: "待播歌曲操作", Content: name + "\n" + state, Actions: actions,
		OnResult: func(result model.PopupResult) {
			switch result.ActionID {
			case "up":
				p.scheduleQueueChange(a, entry, false)
			case "remove":
				showConfirmPopup(a, "删除我的推荐", "确定删除「"+roomText(entry.Song.Name)+"」这条推荐吗？", func() {
					p.scheduleQueueChange(a, entry, true)
				})
			}
		},
	})
	if err == nil {
		a.ShowPopup(popup)
	}
	return nil
}

type roomQueueResult struct {
	page    *TogetherRoomPage
	remove  bool
	message string
	code    _struct.ResCode
}

func (p *TogetherRoomPage) scheduleQueueChange(a *model.App, entry together.RoomQueueEntry, remove bool) {
	if p.busy || p.heardOpen || !p.active() || p.snapshot.Kind != together.KindMulti {
		return
	}
	i := slices.IndexFunc(p.queue.Entries, func(current together.RoomQueueEntry) bool {
		return current.BizID == entry.BizID && current.Song.Id == entry.Song.Id
	})
	if i < 0 {
		return
	}
	current := p.queue.Entries[i]
	if remove && (current.UserID <= 0 || current.UserID != p.userID) || !remove && current.Uped {
		return
	}
	p.busy, p.changingQueue = true, true
	p.pendingQueue = nil
	p.queueVersion++
	// Modal callbacks cannot return commands. Dispatch via the next page update.
	p.queueCmd = func() tea.Msg {
		result := roomQueueResult{page: p, remove: remove, code: _struct.UnknownError}
		manager := p.n.together
		if room, ok := manager.RoomInfo(); ok && room.RoomID == p.roomID && room.Kind == together.KindMulti {
			if remove {
				result.message, result.code = manager.RemoveRecommendedSong(current.Song.Id, current.BizID)
			} else {
				result.message, result.code = manager.UpvoteSong(current.Song.Id, current.BizID)
			}
		}
		return result
	}
	a.Rerender(false)
}

func (p *TogetherRoomPage) finishQueueChange(result roomQueueResult) tea.Cmd {
	p.busy, p.changingQueue = false, false
	if result.code != _struct.Success {
		message := roomText(result.message)
		if message == "" {
			message = "顶歌失败"
			if result.remove {
				message = "删除推荐失败"
			}
		}
		notify.Notify(notify.NotifyContent{Title: message, Level: notify.ToastError})
		if !p.queueLoaded {
			return p.load(false)
		}
		if p.queue.HasMore && !p.queueFailed {
			return p.loadQueue(false, p.queue.Cursor)
		}
		return nil
	}
	message := "已顶歌"
	if result.remove {
		message = "已删除我的推荐"
	}
	notify.Notify(notify.NotifyContent{Title: message, Level: notify.ToastSuccess})
	return p.load(false)
}
