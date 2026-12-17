package together

import (
	"context"
	"errors"
	"slices"
	"time"
)

const chatInterval = 10 * time.Second

var (
	errChatSwitched = errors.New("聊天账号已切换")
	errChatClosed   = errors.New("聊天会话已结束")
	errChatRoom     = errors.New("无法确认当前聊天室，消息未发送")
	errChatUnknown  = errors.New("发送结果未知，请先查看聊天记录，避免重复发送")
)

// ChatSnapshot is a point-in-time view. Messages are read-only, oldest first.
// Revision identifies the history shown to the reader, not transient UI state.
type ChatSnapshot struct {
	Messages               []ChatMessage
	More, Loading, Sending bool
	LoadingOlder           bool
	Unread                 int
	Error                  string
	Revision               uint64
}

// ChatSession belongs to one account and room attachment, even on re-entry.
// The manager lock protects the published snapshot, draft and pending jobs.
type ChatSession struct {
	manager *Manager
	ctx     context.Context
	cancel  context.CancelFunc
	room    Room
	viewer  int64
	session uint64
	jobs    chan chatJob

	snapshot ChatSnapshot
	draft    string
}

type chatJob struct {
	poll  bool
	older bool
	text  string
	done  chan error
}

// SetChatNotifier installs a wake-up callback. It runs on the chat worker,
// outside manager locks; leaving a room never waits for it.
func (m *Manager) SetChatNotifier(notify func()) {
	m.mu.Lock()
	m.chatNotify = notify
	m.mu.Unlock()
}

// Chat returns nil outside a multi-person room with a usable HTTP chat ID.
func (m *Manager) Chat() *ChatSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chat
}

func (m *Manager) stopChatLocked() {
	if c := m.chat; c != nil {
		c.cancel()
		// A queued send can contain private unsent text. Release it even if
		// an old UI page still holds a reference to the closed session.
		close(c.jobs)
		for range c.jobs {
		}
		c.snapshot = ChatSnapshot{}
		c.draft = ""
		m.chat = nil
	}
}

func (m *Manager) resetChatLocked() {
	m.stopChatLocked()
	if m.kind != KindMulti || m.room.Kind != KindMulti || m.userID <= 0 || !validChatRoom(m.room) {
		return
	}
	if m.chatAPI.request == nil && m.chatAPI.matchHTTP == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &ChatSession{
		manager: m, ctx: ctx, cancel: cancel, viewer: m.userID, session: m.session,
		room: Room{Kind: KindMulti, RoomID: m.room.RoomID, ChatRoomID: m.room.ChatRoomID},
		// At most one history request and one send may be outstanding.
		jobs: make(chan chatJob, 2), snapshot: ChatSnapshot{Loading: true},
	}
	m.chat = c
	go c.run(m.chatAPI)
}

func (c *ChatSession) currentLocked() bool {
	m := c.manager
	return m.chat == c && m.userID == c.viewer && m.room.ChatRoomID == c.room.ChatRoomID && m.sameMultiSession(c.room.RoomID, c.session)
}

func (c *ChatSession) Snapshot() ChatSnapshot {
	c.manager.mu.Lock()
	defer c.manager.mu.Unlock()
	return c.snapshot
}

// MarkRead never acknowledges messages that arrived after the view was drawn.
func (c *ChatSession) MarkRead(revision uint64) {
	c.manager.mu.Lock()
	defer c.manager.mu.Unlock()
	if c.snapshot.Revision == revision {
		c.snapshot.Unread = 0
	}
}

func (c *ChatSession) Draft() string {
	c.manager.mu.Lock()
	defer c.manager.mu.Unlock()
	return c.draft
}

// SetDraft keeps unsent input only for this attachment.
func (c *ChatSession) SetDraft(text string) {
	c.manager.mu.Lock()
	defer c.manager.mu.Unlock()
	if c.currentLocked() {
		c.draft = text
	}
}

func (c *ChatSession) LoadOlder() { c.load(true) }
func (c *ChatSession) Refresh()   { c.load(false) }

func (c *ChatSession) load(older bool) {
	c.manager.mu.Lock()
	defer c.manager.mu.Unlock()
	if !c.currentLocked() || c.snapshot.Loading || (older && !c.snapshot.More) {
		return
	}
	c.snapshot.Loading = true
	c.snapshot.LoadingOlder = older
	c.jobs <- chatJob{older: older}
}

// Send blocks until the server rejects the message or its history is checked.
// A missing echo is not proof of failure and must not trigger a resend.
func (c *ChatSession) Send(text string) error {
	if err := validateChatText(text); err != nil {
		return err
	}
	m := c.manager
	m.mu.Lock()
	if !c.currentLocked() {
		m.mu.Unlock()
		return errChatClosed
	}
	if c.snapshot.Sending {
		m.mu.Unlock()
		return errors.New("消息正在发送，请勿重复发送")
	}
	c.snapshot.Sending = true
	done := make(chan error, 1)
	c.jobs <- chatJob{text: text, done: done}
	m.mu.Unlock()
	select {
	case err := <-done:
		return err
	case <-c.ctx.Done():
		return errChatClosed
	}
}

// A single worker serializes paging, polls and sends so an in-flight refresh
// cannot consume a send's echo. Neither network I/O nor merging holds a lock.
type chatWorker struct {
	*ChatSession
	api      multiAPI
	messages []ChatMessage
	seen     map[chatKey]bool
	cursors  map[string]bool
	cursor   string
	ready    bool
	lastText string
	retryAt  time.Time
}

func (c *ChatSession) run(api multiAPI) {
	w := chatWorker{ChatSession: c, api: api, seen: make(map[chatKey]bool), cursors: make(map[string]bool)}
	delay := chatInterval
	timer := time.NewTimer(delay)
	defer timer.Stop()
	var job chatJob
	for c.ctx.Err() == nil {
		var sendErr, loadErr error
		var unread int
		if job.done != nil {
			unread, sendErr, loadErr = w.send(job.text)
		} else {
			unread, _, loadErr = w.history(job.older, "")
		}
		if !w.publish(job, unread, sendErr, loadErr) {
			return
		}
		if loadErr != nil {
			delay = min(delay*2, 30*time.Second)
		} else {
			delay = chatInterval
		}
		timer.Reset(delay)
		select {
		case <-c.ctx.Done():
			return
		case job = <-c.jobs:
		case <-timer.C:
			// Polls are silent and must not block a scroll-triggered history job.
			select {
			case job = <-c.jobs:
			default:
				job = chatJob{poll: true}
			}
		}
	}
}

func (w *chatWorker) publish(job chatJob, unread int, sendErr, loadErr error) bool {
	m := w.manager
	m.mu.Lock()
	if m.chat != w.ChatSession {
		m.mu.Unlock()
		return false
	}
	if !w.currentLocked() || sendErr == errChatSwitched || loadErr == errChatSwitched {
		m.stopChatLocked()
		m.chatAPI = multiAPI{}
		notify := m.chatNotify
		m.mu.Unlock()
		if notify != nil {
			notify()
		}
		return false
	}
	s := &w.snapshot
	previous := *s
	if job.done != nil {
		s.Sending = false
		if sendErr == nil && w.draft == job.text {
			w.draft = ""
		}
		job.done <- sendErr
	} else if !job.poll {
		s.Loading, s.LoadingOlder = false, false
	}
	if len(s.Messages) != len(w.messages) {
		s.Messages = slices.Clip(w.messages)
		s.Revision++
		s.Unread += unread
	}
	s.More = w.cursor != ""
	switch loadErr {
	case nil:
		if job.done == nil || sendErr == nil || sendErr == errChatUnknown {
			s.Error = ""
		}
	case errChatCursor, errChatAccount:
		s.Error = loadErr.Error()
	default:
		s.Error = "聊天记录加载失败，请稍后刷新"
	}
	notify := m.chatNotify
	changed := previous.Revision != s.Revision || previous.Error != s.Error || previous.More != s.More
	m.mu.Unlock()
	if notify != nil && (!job.poll || changed) {
		notify()
	}
	return true
}

func (w *chatWorker) checkAccount() error {
	id, err := chatViewer(w.ctx, w.api)
	if err != nil {
		return err
	}
	if id != w.viewer {
		return errChatSwitched
	}
	return nil
}

func (w *chatWorker) history(older bool, echo string) (unread int, confirmed bool, err error) {
	if !w.ready {
		if err := w.checkAccount(); err != nil {
			return 0, false, err
		}
	}
	var cursor string
	if older {
		cursor = w.cursor
	}
	page, err := w.api.chatHistory(w.ctx, w.room.RoomID, w.viewer, cursor, 50)
	if err != nil {
		if err == errChatCursor && older {
			w.cursor = ""
		}
		return 0, false, err
	}
	if !w.ready || older {
		w.cursor = ""
		if page.More {
			if w.cursors[page.Cursor] {
				return 0, false, errChatCursor
			}
			w.cursors[page.Cursor] = true
			w.cursor = page.Cursor
		}
	}
	var latest int64
	if n := len(w.messages); n > 0 {
		latest = w.messages[n-1].SentAt
	}
	fresh := page.Messages[:0]
	for _, msg := range page.Messages {
		// Keep the conversation and member recommendations, not activity
		// notifications. Filtering before merging also keeps badges in sync.
		if msg.Sender <= 0 || (msg.Kind != 0 && msg.Kind != 2) {
			continue
		}
		k := msg.key()
		if w.seen[k] {
			continue
		}
		w.seen[k] = true
		fresh = append(fresh, msg)
		if !w.ready || older || msg.SentAt < latest {
			continue
		}
		if msg.Sender != w.viewer {
			unread++
		}
		if echo != "" && msg.Sender == w.viewer && msg.Kind == 0 && msg.Text == echo {
			confirmed = true
		}
	}
	w.ready = true
	// Appending beyond the clipped published prefix is safe. Inserting older
	// records requires new storage so prior snapshots remain immutable.
	if len(w.messages) == 0 {
		w.messages = fresh
	} else if len(fresh) > 0 && fresh[0].SentAt < latest {
		merged := make([]ChatMessage, 0, len(w.messages)+len(fresh))
		previous := w.messages
		for _, msg := range fresh {
			for len(previous) > 0 && previous[0].SentAt <= msg.SentAt {
				merged = append(merged, previous[0])
				previous = previous[1:]
			}
			merged = append(merged, msg)
		}
		w.messages = append(merged, previous...)
	} else {
		w.messages = append(w.messages, fresh...)
	}
	return unread, confirmed, nil
}

func (w *chatWorker) send(text string) (unread int, sendErr, loadErr error) {
	if !w.ready {
		return 0, errors.New("请先刷新聊天记录，再发送消息"), nil
	}
	if time.Now().Before(w.retryAt) && (w.lastText == "" || text == w.lastText) {
		return 0, errChatRate, nil
	}
	if err := w.checkAccount(); err != nil {
		return 0, err, nil
	}
	var data struct {
		Status              string
		MultiLtRoomSnapshot multiSnapshotJSON
	}
	err := w.api.matchRequest(w.ctx, matchPath+"/status/get", nil, &data)
	raw := &data.MultiLtRoomSnapshot
	if err != nil || (data.Status != "" && data.Status != "RECONNECT_SUCCESS") || raw.RoomID != w.room.RoomID || string(raw.MultiRoomInfoDTO.ChatRoomID) != w.room.ChatRoomID {
		return 0, errChatRoom, nil
	}
	w.manager.mu.Lock()
	current := w.currentLocked()
	w.manager.mu.Unlock()
	if !current {
		return 0, errChatClosed, nil
	}
	err = w.api.sendChat(w.ctx, w.room, text)
	switch err {
	case errChatRate:
		w.retryAt = time.Now().Add(chatInterval)
		w.lastText = ""
		return 0, err, nil
	case errChatRejected, errChatContent:
		return 0, err, nil
	}
	// History may lag the send acknowledgement. Only the read is repeated.
	unread, confirmed, loadErr := w.history(false, text)
	if err == nil && loadErr == nil && !confirmed {
		select {
		case <-w.ctx.Done():
			return 0, errChatClosed, nil
		case <-time.After(time.Second):
		}
		var extra int
		extra, confirmed, loadErr = w.history(false, text)
		unread += extra
	}
	w.retryAt = time.Now().Add(chatInterval)
	w.lastText = text
	if err != nil || !confirmed {
		return unread, errChatUnknown, loadErr
	}
	return unread, nil, nil
}
