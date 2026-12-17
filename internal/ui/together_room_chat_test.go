package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/together"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
)

// Exercise the same HTTP/session boundary as a restored multi room without
// touching the user's cookies, system clipboard or the music service.
type roomChatFixture struct {
	mu                       sync.Mutex
	changed                  chan struct{}
	newMessage, reject, sent bool
	writes                   int
	historyTest              *testing.T
	olderGate                <-chan struct{}
}

func (f *roomChatFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body string
	switch {
	case strings.HasSuffix(r.URL.Path, "/nuser/account/get"):
		body = `{"code":200,"profile":{"userId":2}}`
	case strings.HasSuffix(r.URL.Path, "/multi/match/status/get"):
		body = `{"code":200,"data":{"status":"RECONNECT_SUCCESS","multiLtRoomSnapshot":{"roomId":"ui_chat","multiRoomInfoDTO":{"creatorId":1,"chatRoomId":"12345","roomBizType":1},"multiLtRoomUserAgg":{"onlineNums":2,"onlineUserInfos":[{"uid":1,"nickname":"小树"},{"uid":2,"nickname":"一叶"}]}}}}`
	case strings.HasSuffix(r.URL.Path, "/status/get"):
		body = `{"code":200,"data":{"inRoom":false}}`
	case strings.HasSuffix(r.URL.Path, "/chatroom/send"):
		f.writes++
		if f.reject {
			body = `{"code":407,"message":"private response should not leak"}`
		} else {
			f.sent = true
			body = `{"code":200,"data":{"success":true}}`
		}
	case strings.HasSuffix(r.URL.Path, "/msg/history"):
		var records strings.Builder
		for i := 1; i <= 22; i++ {
			fmt.Fprintf(&records, `{"roomId":"ui_chat","sendUid":1,"nickname":"小树","msgId":%d,"msgType":0,"sendTime":%d,"imChatRoomMsgBody":{"text":"聊天记录 %02d"}},`, i, 1700000000000+i, i)
		}
		records.WriteString(`{"sendUid":1,"nickname":"小树","msgId":23,"msgType":2,"sendTime":1700000000023,"resourceInfo":{"title":"雨后车站","resourceId":42}},` +
			`{"msgId":24,"msgType":3,"sendTime":1700000000024,"imChatRoomMsgBody":{"text":"一叶加入了房间"}},` +
			`{"sendUid":2,"nickname":"一叶","msgId":25,"msgType":0,"sendTime":1700000000025,"imChatRoomMsgBody":{"text":"这首歌很适合晚上听"}},` +
			`{"sendUid":1,"nickname":"小树\u001b[31m","msgId":26,"msgType":0,"sendTime":1700000000026,"imChatRoomMsgBody":{"text":"\u001b[31m晚安\u001b[0m"}}`)
		if f.newMessage {
			records.WriteString(`,{"sendUid":1,"nickname":"小树","msgId":27,"msgType":0,"sendTime":1700000000027,"imChatRoomMsgBody":{"text":"刚收到的消息"}}`)
		}
		if f.sent {
			fmt.Fprintf(&records, `,{"sendUid":2,"nickname":"一叶","msgId":28,"msgType":0,"sendTime":%d,"imChatRoomMsgBody":{"text":"q t 好"}}`, time.Now().UnixMilli())
		}
		body = `{"code":200,"data":{"records":[` + records.String() + `],"page":{"more":false}}}`
		if f.historyTest != nil {
			page := togetherOperationPayload(f.historyTest, r)["page"].(string)
			if strings.Contains(page, `"cursor":"older"`) {
				if f.olderGate != nil {
					select {
					case <-f.olderGate:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				}
				body = `{"code":200,"data":{"records":[{"sendUid":1,"msgId":99,"msgType":0,"sendTime":1699999999000,"imChatRoomMsgBody":{"text":"更早的一条"}}],"page":{"more":false}}}`
			} else {
				body = `{"code":200,"data":{"records":[` + records.String() + `],"page":{"more":true,"cursor":"older"}}}`
			}
		}
	case strings.HasSuffix(r.URL.Path, "/wait/song/list"):
		body = `{"code":200,"data":{"songLists":[],"page":{"more":false}}}`
	default:
		body = `{"code":200,"data":{"success":true}}`
	}
	return &http.Response{StatusCode: http.StatusOK, Request: r, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func (f *roomChatFixture) waitFor(t *testing.T, session *together.ChatSession, count int) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		s := session.Snapshot()
		if len(s.Messages) == count && !s.Loading {
			return
		}
		select {
		case <-f.changed:
		case <-deadline.C:
			t.Fatalf("history count=%d want %d, state=%q", len(s.Messages), count, s.Error)
		}
	}
}

func newChatUI(t *testing.T) (*model.App, *TogetherRoomPage, *roomChatFixture) {
	t.Helper()
	return newChatUIWithFixture(t, &roomChatFixture{})
}

func newChatUIWithFixture(t *testing.T, f *roomChatFixture) (*model.App, *TogetherRoomPage, *roomChatFixture) {
	t.Helper()
	a, n := newTogetherUITestApp(t)
	prev, transport := util.GetGlobalCookieJar(), http.DefaultTransport
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse("https://music.163.com")
	jar.SetCookies(u, []*http.Cookie{{Name: "MUSIC_U", Value: "offline"}})
	util.SetGlobalCookieJar(jar)
	f.changed = make(chan struct{}, 1)
	http.DefaultTransport = f
	t.Cleanup(func() { n.together.Close(); http.DefaultTransport = transport; util.SetGlobalCookieJar(prev) })
	n.together.SetChatNotifier(func() {
		select {
		case f.changed <- struct{}{}:
		default:
		}
	})
	n.player.Player = &multiroomControlAudio{}
	n.player.netease = n
	n.player.InitSongManager(0, []structs.Song{{Id: 11, Name: "本地曲目", Duration: time.Minute}})
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("could not resume multi room")
	}
	p := n.newTogetherRoomPage(false)
	if p.chat == nil {
		t.Fatal("missing chat in supported multi room")
	}
	f.waitFor(t, p.chat.session, 25)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, p })
	a.Update(a.MustMain().Msg())
	a.View()
	return a, p, f
}

func TestTogetherChatOverviewAndKeyboardHistory(t *testing.T) {
	a, p, f := newChatUI(t)
	f.mu.Lock()
	f.newMessage = true
	f.mu.Unlock()
	p.chat.session.Refresh()
	f.waitFor(t, p.chat.session, 26)
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "聊天 (1)") || strings.Contains(view, "刚收到的消息") {
		t.Fatal("room overview exposed messages or omitted unread count")
	}
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	p.View(a)
	a.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	p.View(a)
	a.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	if p.chat.input.Value() != "@小树 " {
		t.Fatal("keyboard selected the wrong message")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	if p.chatOpen || strings.Contains(ansi.Strip(p.View(a)), "聊天 (1)") {
		t.Fatal("return left a stale unread badge")
	}
}

func TestTogetherChatInputAndConfirmedDelivery(t *testing.T) {
	a, p, f := newChatUI(t)
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	view := a.View().Content
	for _, hidden := range []string{"系统", "一叶加入了房间", "t 切换", "Enter 消息操作", "Esc 返回"} {
		if strings.Contains(ansi.Strip(view), hidden) {
			t.Fatalf("unexpected chat noise %q", hidden)
		}
	}
	for _, want := range []string{"房主", "推荐《雨后车站》", "我", "晚安", "发送"} {
		if !strings.Contains(ansi.Strip(view), want) {
			t.Fatalf("missing %s:\n%s", want, ansi.Strip(view))
		}
	}
	if strings.Contains(view, "\x1b[31m晚安") || strings.Contains(view, "小树\x1b[31m") || strings.ContainsRune(view, 0) {
		t.Fatal("chat rendered untrusted styling or control characters")
	}
	a.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	a.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	a.Update(tea.PasteMsg{Content: " 好"})
	if !p.chatOpen || p.chat.input.Value() != "q t 好" || a.CurPage() != p || len(p.n.player.Player.(*multiroomControlAudio).calls) != 0 {
		t.Fatal("draft keys escaped into playback or global quit")
	}
	f.mu.Lock()
	f.reject = true
	f.mu.Unlock()
	_, send := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if send == nil || !strings.Contains(ansi.Strip(p.View(a)), "正在发送") {
		t.Fatal("missing sending state")
	}
	if _, second := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a); second != nil {
		t.Fatal("duplicate submit")
	}
	a.Update(send())
	if !p.chat.failed || p.chat.input.Value() != "q t 好" || strings.Contains(p.View(a), "private response") {
		t.Fatal("lost draft or exposed raw response")
	}
	if next := p.n.newTogetherRoomPage(false); next.chat.input.Value() != "q t 好" {
		t.Fatal("failure draft not preserved in room")
	}
	f.mu.Lock()
	f.reject = false
	f.mu.Unlock()
	x, y := frameworkTextPosition(t, p.View(a), "发送 ]")
	_, send = p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if send == nil {
		t.Fatal("send button not clickable")
	}
	a.Update(send())
	if p.chat.failed || p.chat.input.Value() != "" || p.chat.session.Draft() != "" || !strings.Contains(ansi.Strip(p.View(a)), "q t 好") {
		t.Fatalf("confirmation: %s", p.chat.feedback)
	}
	f.mu.Lock()
	writes := f.writes
	f.mu.Unlock()
	if writes != 2 {
		t.Fatal("unexpected automatic resend")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !p.chatOpen || p.chat.input.Focused() {
		t.Fatal("Escape did not defocus input")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if p.chatOpen || a.CurPage() != p {
		t.Fatal("Escape did not restore overview")
	}
}

func TestTogetherChatUnreadAndHistoryAnchor(t *testing.T) {
	a, p, f := newChatUI(t)
	x, y := frameworkTextPosition(t, p.View(a), "聊天")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if !p.chatOpen {
		t.Fatal("chat tab did not open")
	}
	if _, tabY := frameworkTextPosition(t, p.View(a), "房间概览"); tabY != y {
		t.Fatal("switching tabs moved the tab bar")
	}
	a.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	p.View(a)
	c := p.chat
	anchor := c.rows[c.top].text
	f.mu.Lock()
	f.newMessage = true
	f.mu.Unlock()
	c.session.Refresh()
	f.waitFor(t, c.session, 26)
	a.Update(roomChatChanged{})
	view := p.View(a)
	if c.rows[c.top].text != anchor || !strings.Contains(ansi.Strip(view), "1 条新消息") || c.session.Snapshot().Unread != 1 {
		t.Fatalf("history shifted or unread hidden:\n%s", ansi.Strip(view))
	}
	x, y = frameworkTextPosition(t, view, "1 条新消息")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	view = p.View(a)
	if !strings.Contains(ansi.Strip(view), "刚收到的消息") || c.session.Snapshot().Unread != 0 {
		t.Fatal("latest did not clear unread")
	}
	x, y = frameworkTextPosition(t, view, "刚收到的消息")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	chooseRoomAction(t, a, "@ 提及")
	if c.input.Value() != "@小树 " || !c.input.Focused() {
		t.Fatal("mention failed or copied terminal escapes")
	}
	p.n.together.Close()
	if strings.Contains(ansi.Strip(p.View(a)), "刚收到的消息") || c.session.Draft() != "" {
		t.Fatal("room content survived logout")
	}
}

func TestTogetherChatGroupsAndAlignedBodies(t *testing.T) {
	a, p, _ := newChatUI(t)
	a.Update(tea.WindowSizeMsg{Width: 98, Height: 30})
	p.snapshot.SongID, p.snapshot.SongName, p.snapshot.Playing = 7, "失眠飞行", true
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	view := p.View(a)
	lines := strings.Split(ansi.Strip(view), "\n")
	_, consecutiveY := frameworkTextPosition(t, view, "聊天记录 22")
	if strings.Contains(lines[consecutiveY], "小树") || !strings.Contains(lines[consecutiveY+1], "小树") {
		t.Fatal("consecutive messages should share a header until the next activity")
	}
	_, tabY := frameworkTextPosition(t, view, "房间概览")
	_, songY := frameworkTextPosition(t, view, "失眠飞行")
	x, first := frameworkTextPosition(t, view, "这首歌很适合晚上听")
	x2, last := frameworkTextPosition(t, view, "晚安")
	_, input := frameworkTextPosition(t, view, "说点什么")
	if tabY != songY || x != x2 || first != consecutiveY+2 || last != first+1 || input < last+2 {
		t.Fatalf("expected consecutive aligned messages and separate composer:\n%s", ansi.Strip(view))
	}
	if !strings.Contains(view, themePrimaryStyle().Bold(true).Render("小树 · 房主")) {
		t.Fatal("sender should use the theme accent")
	}
	if p.at(x, first) < roomEntry || p.at(x, last) != p.at(x, first)+1 || p.at(x, input-1) != 0 {
		t.Fatal("adjacent messages and composer rule have incorrect hits")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyUp}, a)
	if p.chat.messages[p.chat.selected].Sender != p.userID {
		t.Fatal("up did not select the preceding message")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	if p.chat.browsing {
		t.Fatal("down did not return to latest")
	}
}

func TestTogetherChatCompactRecommendations(t *testing.T) {
	const original = "小树推荐了歌曲：《失眠飞行》"
	text := together.ChatMessage{Sender: 1, Nickname: "小树", Text: original}
	if chatDisplayBody(text) != original {
		t.Fatal("rewrote a listener's text")
	}
	entry := text
	entry.Kind = 2
	if chatDisplayBody(entry) != "推荐《失眠飞行》" || chatBody(entry) != original {
		t.Fatal("recommendation label or original copy changed")
	}
	entry.SongTitle = "一首很长的歌曲名称，不应该占用多行"
	c := roomChat{selected: -1}
	c.layout(together.ChatSnapshot{Messages: []together.ChatMessage{entry, entry, text}}, 34, 15)
	if len(c.rows) < 3 || c.rows[0].index != 0 || c.rows[1].index != 1 || c.rows[1].part != 0 || c.rows[2].index != 2 || c.rows[2].part != 0 {
		t.Fatalf("recommendations and text should occupy consecutive rows: %+v", c.rows)
	}
}

func TestTogetherChatAutoLoadsOlderAtTop(t *testing.T) {
	for _, input := range []tea.Msg{tea.MouseWheelMsg{Button: tea.MouseWheelUp}, tea.KeyPressMsg{Code: tea.KeyHome}} {
		t.Run(fmt.Sprintf("%T", input), func(t *testing.T) {
			gate := make(chan struct{})
			a, p, f := newChatUIWithFixture(t, &roomChatFixture{historyTest: t, olderGate: gate})
			release := sync.OnceFunc(func() { close(gate) })
			defer release()
			a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
			view := ansi.Strip(p.View(a))
			c := p.chat
			if !c.session.Snapshot().More || strings.Contains(view, "加载更早的消息") || c.top == 0 {
				t.Fatalf("unexpected initial history view:\n%s", view)
			}
			for c.top > 0 {
				before := c.top
				a.Update(input)
				if c.top >= before {
					t.Fatal("scroll did not approach the oldest message")
				}
			}
			loading := ansi.Strip(p.View(a))
			_, y := frameworkTextPosition(t, loading, "聊天记录 01")
			if !strings.Contains(loading, "正在加载历史消息…") || strings.Contains(view, "正在加载历史消息…") {
				t.Fatalf("wrong history loading feedback:\n%s", loading)
			}
			release()
			f.waitFor(t, c.session, 26)
			view = ansi.Strip(p.View(a))
			_, afterY := frameworkTextPosition(t, view, "聊天记录 01")
			if y != afterY || strings.Contains(view, "正在加载历史消息…") || c.session.Snapshot().More || c.rows[c.top].text != "聊天记录 01" {
				t.Fatalf("automatic pagination moved the reading position:\n%s", view)
			}
			a.Update(input)
			if !strings.Contains(ansi.Strip(p.View(a)), "更早的一条") {
				t.Fatal("older message not accessible")
			}
		})
	}
}

func TestTogetherChatOlderPageKeepsVisibleMessage(t *testing.T) {
	m := func(id string) together.ChatMessage {
		return together.ChatMessage{ID: id, Text: id, Sender: 8, Nickname: "甲"}
	}
	c := roomChat{selected: -1}
	s := together.ChatSnapshot{Messages: []together.ChatMessage{m("first"), m("second"), m("third")}, Revision: 1}
	c.layout(s, 40, 2)
	c.top, c.browsing, c.selected = 0, true, 1
	s.Messages = append([]together.ChatMessage{m("older"), m("older still")}, s.Messages...)
	s.Revision++
	c.layout(s, 40, 2)
	if c.rows[c.top].text != "first" || c.messages[c.selected].Text != "second" {
		t.Fatal("prepending history moved the selection or viewport")
	}
	c.layout(s, 16, 3)
	if c.rows[c.top].text != "first" {
		t.Fatal("resize lost the visible anchor")
	}
}

func TestTogetherChatUnsupportedRoomKeepsOverview(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.Update(tea.KeyPressMsg{Code: 't', Text: "t"}, a)
	if p.chatOpen || strings.Contains(ansi.Strip(p.View(a)), "聊天") {
		t.Fatal("room without chat metadata exposed chat")
	}
}

func TestTogetherChatInputLimitsIdleAndResize(t *testing.T) {
	a, p, _ := newChatUI(t)
	p.started = true
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, IdleSeconds: 1}
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	x, y := frameworkTextPosition(t, p.View(a), "说点什么")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	a.Update(tea.PasteMsg{Content: strings.Repeat("𠀀", 50) + "a"})
	if _, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a); cmd != nil || !p.chat.failed {
		t.Fatal("oversized text submitted")
	}
	if !strings.Contains(ansi.Strip(p.View(a)), "101/100") {
		t.Fatal("UTF-16 counter not shown")
	}
	a.Update(p.n.filterPlaybackIdle(roomTickMsg{page: p}, time.Now().Add(time.Hour)))
	if a.CurPage() != p || !p.chat.input.Focused() {
		t.Fatal("typing interrupted by idle playback")
	}
	for _, size := range [][2]int{{96, 28}, {46, 18}, {23, 9}, {8, 5}, {1, 1}, {0, 0}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := ansi.Strip(p.View(a))
		if size[1] == 0 && view == "" {
			continue
		}
		rows := strings.Split(view, "\n")
		if len(rows) != size[1] {
			t.Fatalf("%v height %d", size, len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > size[0] {
				t.Fatalf("%v overflow %q", size, row)
			}
		}
	}
}

func TestTogetherChatPlaybackReturn(t *testing.T) {
	a, p, f := newChatUI(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowSongInfo: true}
	activatePageTestSymbols(t, map[string]string{"roomChat": "[聊]"})
	f.mu.Lock()
	f.newMessage = true
	f.mu.Unlock()
	p.chat.session.Refresh()
	f.waitFor(t, p.chat.session, 26)
	player := p.n.playbackPage(a.MustMain())
	view := player.View(a)
	x, y := frameworkTextPosition(t, view, "[聊] 1")
	if strings.Contains(ansi.Strip(view), "刚收到的消息") {
		t.Fatal("playback exposed content")
	}
	next, _ := player.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	room, ok := next.(*TogetherRoomPage)
	if !ok || !room.chatOpen || !strings.Contains(ansi.Strip(room.View(a)), "刚收到的消息") {
		t.Fatal("player did not open chat directly")
	}
	back, _ := room.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, a)
	if _, ok := back.(*playbackpage.Page); !ok || strings.Contains(ansi.Strip(back.View(a)), "[聊] 1") {
		t.Fatal("return to playback failed to clear badge")
	}
}
