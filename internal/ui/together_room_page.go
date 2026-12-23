package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/playback"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const PageTypeTogetherRoom model.PageType = "together_room"

type roomAction int

const (
	roomBack roomAction = iota + 1
	roomPlayer
	roomPrevious
	roomToggle
	roomNext
	roomSkip
	roomRecommend
	roomCopy
	roomRefresh
	roomLeave
	roomOverview
	roomHeardTab
	roomChatTab
	roomChatInput
	roomChatSend
	roomChatLatest
	roomEntry // Subsequent values identify visible queue entries by index.
)

type roomButton struct {
	action   roomAction
	label    string
	navigate bool
}

type roomHit struct {
	action      roomAction
	x, y, width int
}

type roomQueueBuffer struct {
	queue              together.RoomQueuePage
	seen, queueCursors map[string]bool
}

// Keep selection and scroll position with the list they refer to. Only the
// visible list can issue requests; switching invalidates outstanding responses.
type roomListState struct {
	roomQueueBuffer
	queueLoaded, queueFailed bool
	focus                    roomAction
	offset, queueColumns     int
}

// TogetherRoomPage is a view of an existing session. It never owns the room
// heartbeat, and closing it does not leave the room.
type TogetherRoomPage struct {
	n                                      *Netease
	roomID                                 string
	userID                                 int64
	fromPlayback                           bool
	keys                                   map[string]keybindings.OperateType
	snapshot                               together.RoomSnapshot
	progress                               playback.ProgressLine
	buttons                                []roomButton
	hits                                   []roomHit
	hover                                  roomAction
	maxOffset                              int
	showBar                                bool
	started, busy, leaveConfirmed, leaving bool
	tips                                   string
	roomListState
	otherList                roomListState
	heardOpen, changingQueue bool
	multiSession             uint64
	queueVersion             uint64
	pendingQueue             *roomQueueBuffer
	detailHeight             int
	queueCmd                 tea.Cmd
	chat                     *roomChat
	chatOpen                 bool
}

type roomStartMsg struct{ page *TogetherRoomPage }
type roomTickMsg struct {
	page *TogetherRoomPage
	idle bool
}
type roomLeftMsg struct {
	page *TogetherRoomPage
	code _struct.ResCode
}
type roomDataMsg struct {
	page               *TogetherRoomPage
	bizID              string
	songID             int64
	refresh, refreshed bool
	cursor             string
	version            uint64
	queue              together.RoomQueuePage
	code               _struct.ResCode
}

func (n *Netease) newTogetherRoomPage(fromPlayback bool) *TogetherRoomPage {
	if !fromPlayback && n.coverRenderer != nil {
		n.coverRenderer.ClearDisplayed()
	}
	n.ClearAppBackgroundExclusion()
	snapshot, _ := n.together.Snapshot()
	page := &TogetherRoomPage{n: n, roomID: snapshot.RoomID, userID: n.userID(), snapshot: snapshot,
		fromPlayback: fromPlayback, keys: keybindings.BuildKeyToOperateTypeMap(configs.EffectiveKeybindings)}
	page.multiSession = n.together.MultiSessionID()
	if session := n.together.Chat(); session != nil {
		page.chat = newRoomChat(session)
	}
	return page
}

func (n *Netease) openTogetherRoom() (model.Page, tea.Cmd) {
	n.syncTogetherMenu()
	if !n.together.Active() {
		notifyTogether(MsgTogetherNoRoom, notify.ToastWarning)
		return n.MustMain(), n.RerenderCmd(false)
	}
	page := n.newTogetherRoomPage(false)
	return page, page.Msg
}

func (*TogetherRoomPage) Type() model.PageType { return PageTypeTogetherRoom }
func (p *TogetherRoomPage) IgnoreQuitKeyMsg(tea.KeyMsg) bool {
	return p.chatOpen && p.chat.input.Focused()
}
func (p *TogetherRoomPage) Msg() tea.Msg { return roomStartMsg{p} }

func (p *TogetherRoomPage) active() bool {
	room, ok := p.n.together.RoomInfo()
	return ok && room.RoomID == p.roomID && p.userID == p.n.userID() &&
		p.multiSession == p.n.together.MultiSessionID() &&
		(p.chat == nil || p.chat.session == p.n.together.Chat())
}

// Child menus can outlive the session. Never resurrect their old room.
func (p *TogetherRoomPage) returnPage() model.Page {
	if !p.active() {
		return nil
	}
	next := p.n.newTogetherRoomPage(false)
	next.fromPlayback = p.fromPlayback
	if p.heardOpen {
		next.heardOpen = true
		next.roomListState, next.otherList = p.roomListState, p.otherList
	}
	return next
}

func (p *TogetherRoomPage) back(a *model.App) (model.Page, tea.Cmd) {
	if p.fromPlayback && p.active() && p.canOpenPlayer() {
		return p.openPlayer(a)
	}
	p.n.playbackIdle.lastActivity = time.Now()
	p.n.syncTogetherMenu()
	return a.MustMain(), tea.Batch(a.SetMousePointer("default"), a.RerenderCmd(true))
}

func (p *TogetherRoomPage) canOpenPlayer() bool {
	if !configs.AppConfig.Main.PlaybackPage.Enable {
		return false
	}
	state := p.n.player.State()
	return state == types.Playing || state == types.Paused
}

func (p *TogetherRoomPage) openPlayer(a *model.App) (model.Page, tea.Cmd) {
	page := p.n.playbackPage(a.MustMain())
	return page, tea.Batch(page.Init(a), a.SetMousePointer("default"))
}

func (p *TogetherRoomPage) tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return roomTickMsg{page: p} })
}

func (p *TogetherRoomPage) switchList(heard bool) tea.Cmd {
	if p.snapshot.Kind != together.KindMulti || p.changingQueue || (p.chat != nil && p.chat.sending) {
		return nil
	}
	if p.chatOpen {
		p.switchChat(false)
	}
	if p.heardOpen == heard {
		return nil
	}
	p.roomListState, p.otherList = p.otherList, p.roomListState
	p.heardOpen, p.busy = heard, false
	p.hover, p.hits, p.tips = 0, p.hits[:0], ""
	p.n.playbackIdle.lastActivity = time.Now()
	return p.load(false)
}

func (p *TogetherRoomPage) load(refresh bool) tea.Cmd {
	return p.loadQueue(refresh, "")
}

func (p *TogetherRoomPage) loadQueue(refresh bool, cursor string) tea.Cmd {
	if p.busy || (!refresh && p.snapshot.Kind != together.KindMulti) {
		return nil
	}
	// A new read supersedes unfinished pages, never the visible list.
	if cursor == "" {
		p.pendingQueue = nil
	}
	p.busy = cursor == ""
	p.queueVersion++
	version := p.queueVersion
	snapshot, heard := p.snapshot, p.heardOpen
	return func() tea.Msg {
		msg := roomDataMsg{page: p, refresh: refresh, cursor: cursor, version: version, bizID: snapshot.SongBizID, songID: snapshot.SongID}
		manager := p.n.together
		if room, ok := manager.RoomInfo(); !ok || room.RoomID != p.roomID || manager.MultiSessionID() != p.multiSession {
			msg.code = _struct.UnknownError
			return msg
		}
		if refresh && !heard {
			msg.refreshed = manager.RefreshSnapshot()
		}
		if heard {
			msg.queue, msg.code = manager.PlayedSongs()
		} else if snapshot.Kind == together.KindMulti {
			msg.queue, msg.code = manager.WaitingSongs(cursor)
		}
		return msg
	}
}

func (p *TogetherRoomPage) updateSnapshot() bool {
	s, ok := p.n.together.Snapshot()
	if !ok || s.RoomID != p.roomID {
		return false
	}
	changed := s.SongBizID != p.snapshot.SongBizID || s.SongID != p.snapshot.SongID || (!p.heardOpen && s.WaitSongCount != p.snapshot.WaitSongCount)
	p.snapshot = s
	return changed
}

func (p *TogetherRoomPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	if p.leaving {
		if result, ok := msg.(roomLeftMsg); ok && result.page == p {
			if result.code != _struct.Success {
				notifyTogether(MsgTogetherLeaveFailed, notify.ToastError)
			} else {
				notifyTogether(MsgTogetherLeaveOK, notify.ToastSuccess)
			}
			return p.back(a)
		}
		return p, nil
	}
	if !p.active() {
		return p.back(a)
	}
	if p.leaveConfirmed {
		p.leaving = true
		return p, func() tea.Msg { return roomLeftMsg{p, p.n.together.Leave()} }
	}
	if p.chat == nil && p.snapshot.Kind == together.KindMulti {
		if session := p.n.together.Chat(); session != nil {
			p.chat = newRoomChat(session)
		}
	}
	if p.snapshot.Kind == together.KindMulti {
		switch input := msg.(type) {
		case tea.MouseClickMsg:
			if action := p.at(input.X, input.Y); input.Button == tea.MouseLeft && (action == roomOverview || action == roomHeardTab) {
				return p, p.switchList(action == roomHeardTab)
			}
		case tea.KeyPressMsg:
			if input.String() == "w" && (!p.chatOpen || !p.chat.input.Focused()) {
				return p, p.switchList(!p.heardOpen || p.chatOpen)
			}
		}
	}
	if p.chat != nil {
		if handled, page, cmd := p.handleChat(msg, a); handled {
			return page, cmd
		}
	}
	switch msg := msg.(type) {
	case roomHeardActionMsg:
		if msg.page == p {
			return p.runHeardAction(a, msg)
		}
	case roomQueueResult:
		if msg.page == p {
			return p, p.finishQueueChange(msg)
		}
	case roomStartMsg:
		if msg.page == p && p.queueCmd != nil {
			cmd := p.queueCmd
			p.queueCmd = nil
			return p, cmd
		}
		if msg.page == p && !p.started {
			p.started = true
			p.updateSnapshot()
			return p, tea.Batch(p.tick(), p.load(false))
		}
	case roomTickMsg:
		if msg.page == p && p.started {
			p.tips = ""
			cfg := configs.AppConfig.Main.PlaybackPage
			if msg.idle && !p.busy && !p.chatOpen && !p.heardOpen && !a.HasPopup() && cfg.Enable && cfg.IdleTimeout() > 0 && p.n.player.State() == types.Playing {
				// Consume this tick. Playback sends the room's start message on collapse.
				p.started, p.hover = false, 0
				page := p.n.playbackPage(p)
				return page, tea.Batch(page.Init(a), a.SetMousePointer("default"))
			}
			if p.updateSnapshot() {
				return p, tea.Batch(p.tick(), p.load(false))
			}
			return p, p.tick()
		}
	case roomDataMsg:
		if msg.page != p || msg.version != p.queueVersion {
			break
		}
		p.busy = false
		p.updateSnapshot()
		if msg.refresh && !p.heardOpen {
			p.tips = "房间信息已刷新"
			if !msg.refreshed {
				p.tips = "未能刷新房间信息，请稍后重试"
			}
		}
		if p.snapshot.Kind == together.KindMulti {
			buffer := &p.roomQueueBuffer
			if p.pendingQueue != nil {
				buffer = p.pendingQueue
			}
			if msg.bizID != p.snapshot.SongBizID || msg.songID != p.snapshot.SongID || (msg.cursor != "" && msg.cursor != buffer.queue.Cursor) {
				return p, p.load(msg.refresh && p.heardOpen)
			}
			if msg.code != _struct.Success || (msg.cursor != "" && msg.queue.HasMore && buffer.queueCursors[msg.queue.Cursor]) {
				p.pendingQueue = nil
				p.queueFailed = true
				p.tips = "待播列表加载失败，请刷新或重试"
				if p.heardOpen {
					p.tips = "我听过加载失败，按 r 重试"
				}
				return p, nil
			}
			if p.heardOpen && msg.refresh {
				p.tips = "已播记录已刷新"
			}
			return p, p.applyQueue(msg.queue, msg.cursor != "")
		}
	case tea.WindowSizeMsg:
		p.hits, p.hover = nil, 0
		return p, a.SetMousePointer("default")
	case tea.MouseMotionMsg:
		p.hover = p.at(msg.X, msg.Y)
		var crumb bool
		if p.showBar {
			_, crumb = pageBreadcrumbMotion(a, a.MustMain(), msg.X, msg.Y)
		}
		if p.hover == roomChatInput {
			return p, a.SetMousePointer("text")
		}
		if p.hover != 0 || crumb {
			return p, a.SetMousePointer("pointer")
		}
		return p, a.SetMousePointer("default")
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseBackward {
			return p.back(a)
		}
		if msg.Button == tea.MouseRight {
			if action := p.at(msg.X, msg.Y); action >= roomEntry {
				return p.activate(action, a)
			}
		}
		if msg.Button != tea.MouseLeft {
			break
		}
		if p.showBar && msg.Y == 0 {
			main := a.MustMain()
			before := main.CurMenu()
			if target := pageBreadcrumbClick(a, main, msg.X, msg.Y); target != nil {
				return target, a.RerenderCmd(true)
			}
			cmd, _ := main.HandleStatusBarClick(msg.Mouse(), a)
			if main.CurMenu() != before {
				return main, a.RerenderCmd(true)
			}
			return p, cmd
		}
		if action := p.at(msg.X, msg.Y); action != 0 {
			return p.activate(action, a)
		}
	case tea.MouseWheelMsg:
		delta := 3
		if msg.Button == tea.MouseWheelUp {
			delta = -3
		} else if msg.Button != tea.MouseWheelDown {
			break
		}
		p.scroll(delta)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "b":
			if p.heardOpen {
				return p, p.switchList(false)
			}
			return p.back(a)
		case "tab":
			p.move(1)
		case "shift+tab":
			p.move(-1)
		case "left", "h", "right", "l":
			delta := 1
			if msg.String() == "left" || msg.String() == "h" {
				delta = -1
			}
			if p.focus >= roomEntry && p.columns() > 1 {
				p.focusQueue(int(p.focus-roomEntry) + delta)
			} else {
				p.move(delta)
			}
		case "up", "k":
			p.moveQueue(-1)
		case "down", "j":
			p.moveQueue(1)
		case "pgdown":
			p.scroll(max(1, a.WindowHeight()/2))
		case "pgup":
			p.scroll(-max(1, a.WindowHeight()/2))
		case "home", "g":
			p.scroll(-p.maxOffset)
		case "end", "G":
			p.scroll(p.maxOffset)
		case "enter":
			return p.activate(p.focus, a)
		case "r":
			return p.activate(roomRefresh, a)
		case "y":
			return p.activate(roomCopy, a)
		default:
			op := p.keys[msg.String()]
			switch op {
			case keybindings.OpCurPlaylist:
				p.focusQueue(0)
			case keybindings.OpActionOfSelected:
				if p.focus >= roomEntry {
					return p.activate(p.focus, a)
				}
			case keybindings.OpOpenPlaybackPage:
				return p.activate(roomPlayer, a)
			case keybindings.OpVolumeUp, keybindings.OpVolumeDown, keybindings.OpToggle, keybindings.OpPlayOrToggle, keybindings.OpNext, keybindings.OpPrevious, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward5s, keybindings.OpSeekBackward10s, keybindings.OpSeekForward5s, keybindings.OpSeekForward10s:
				p.n.controlPlaybackPage(op)
				if p.updateSnapshot() {
					return p, p.load(false)
				}
			}
		}
	}
	return p, nil
}

func (p *TogetherRoomPage) at(x, y int) roomAction {
	for _, hit := range p.hits {
		if hit.y == y && x >= hit.x && x < hit.x+hit.width {
			return hit.action
		}
	}
	return 0
}

func (p *TogetherRoomPage) scroll(delta int) {
	if p.focus >= roomEntry {
		p.focus = roomRecommend
	}
	p.offset = min(p.maxOffset, max(0, p.offset+delta))
	p.hover = 0
}

func (p *TogetherRoomPage) move(delta int) {
	if p.focus >= roomEntry {
		i := 0
		if delta < 0 {
			i = len(p.buttons) - 1
		}
		p.focus, p.hover = p.buttons[i].action, 0
		return
	}
	for i, button := range p.buttons {
		if button.action == p.focus {
			p.focus = p.buttons[(i+delta+len(p.buttons))%len(p.buttons)].action
			p.hover = 0
			return
		}
	}
}

func (p *TogetherRoomPage) activate(action roomAction, a *model.App) (model.Page, tea.Cmd) {
	if action == roomBack {
		return p.back(a)
	}
	p.tips = ""
	multi := p.snapshot.Kind == together.KindMulti
	if multi && action >= roomEntry {
		return p, p.queueActions(a, int(action-roomEntry))
	}
	switch action {
	case roomPlayer:
		if p.canOpenPlayer() {
			return p.openPlayer(a)
		}
	case roomCopy:
		p.n.copyTogetherLink()
	case roomRefresh:
		return p, p.load(true)
	case roomLeave:
		showConfirmPopup(a, model.T(MsgTogetherLeave), "确定要退出当前一起听房间吗？", func() {
			p.leaveConfirmed = true
			a.Rerender(false)
		})
	case roomSkip:
		if multi {
			current, _ := p.n.together.RoomSummary()
			if current.SongID != p.snapshot.SongID || current.SongBizID != p.snapshot.SongBizID {
				p.tips = "歌曲已切换，请确认后再试"
				return p, nil
			}
			return p, p.n.togetherSkipCmd()
		}
	case roomRecommend:
		if multi {
			search := NewSearchPage(p.n)
			search.searchType, search.room = StSingleSong, p
			return search, tickSearch(time.Nanosecond)
		}
	case roomPrevious, roomToggle, roomNext:
		if !multi && p.snapshot.SongID > 0 {
			op := keybindings.OpToggle
			switch action {
			case roomPrevious:
				op = keybindings.OpPrevious
			case roomNext:
				op = keybindings.OpNext
			}
			p.n.controlPlaybackPage(op)
			p.updateSnapshot()
		}
	}
	return p, nil
}
