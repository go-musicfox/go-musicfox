package ui

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
)

func mockHeardList(t *testing.T, response func() string) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/multi/match/played/song/list") {
			return previous.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response())), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestTogetherHeardSwitchRefreshAndStaleResponses(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.started = true
	const waiting = `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":7,"bizId":"31","title":"正在排队"}}],"page":{"more":false}}}`
	mockQueuePages(t, func(string) string { return waiting })
	response := `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":7,"bizId":"29","title":"夜曲","artistName":["周杰伦"],"zanCnt":8},"liked":true,"nickname":"听友甲","playEnd":1700000000000}],"page":{"more":false,"cursor":"stale"}}}`
	mockHeardList(t, func() string { return response })
	late := p.load(false)()
	x, y := frameworkTextPosition(t, p.View(a), "我听过")
	_, load := p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if load == nil || !strings.Contains(ansi.Strip(p.View(a)), "正在读取已播记录") {
		t.Fatal("click did not show the loading state")
	}
	p.Update(late, a)
	if _, more := p.Update(load(), a); more != nil {
		t.Fatal("the played endpoint must not auto-page")
	}
	view := ansi.Strip(p.View(a))
	for _, want := range []string{"夜曲 - 周杰伦 " + symbol.Get(symbol.RoomThumbActive) + " 8 听友甲", time.UnixMilli(1700000000000).Format("15:04")} {
		if !strings.Contains(view, want) || strings.Contains(view, "正在排队") {
			t.Fatalf("expected %q in heard tab:\n%s", want, view)
		}
	}
	if p.focus >= roomEntry {
		t.Fatal("opening history highlighted a song without user input")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	p.snapshot.SongBizID = "previous"
	if !p.updateSnapshot() {
		t.Fatal("a song change should refresh the heard list")
	}
	response = strings.Replace(response, `"songLists":[`, `"songLists":[{"songInfo":{"resourceId":7,"bizId":"30","title":"另一条推荐"},"playEnd":1700000001000},`, 1)
	p.Update(p.load(false)(), a)
	if p.focus != roomEntry+1 || len(p.queue.Entries) != 2 || p.queue.Entries[1].BizID != "29" {
		t.Fatal("new recommendation shifted the selected occurrence")
	}
	if page, _ := p.Update(roomTickMsg{page: p, idle: true}, a); page != p {
		t.Fatal("reading history triggered the idle page")
	}
	response = `{"code":500}`
	_, retry := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
	p.Update(retry(), a)
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "加载失败") || !strings.Contains(view, "夜曲") {
		t.Fatal("failed refresh discarded the previous list")
	}
	response = `{"code":200,"data":{"songLists":[],"page":{"more":false}}}`
	_, retry = p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
	p.Update(retry(), a)
	if !strings.Contains(ansi.Strip(p.View(a)), "暂无已播歌曲") {
		t.Fatal("successful empty response left stale songs")
	}
	late = p.load(false)()
	_, load = p.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, a)
	p.Update(load(), a)
	p.Update(late, a)
	if p.heardOpen || !strings.Contains(ansi.Strip(p.View(a)), "正在排队") {
		t.Fatal("late heard response overwrote the waiting list")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherHeardRefreshKeepsVisibleRows(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.started, p.heardOpen = true, true
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 28})
	response := `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":7,"bizId":"29","title":"夜曲"}},{"songInfo":{"resourceId":8,"bizId":"28","title":"晴天","zanCnt":2}}],"page":{"more":false}}}`
	mockHeardList(t, func() string { return response })
	p.Update(p.load(false)(), a)
	p.View(a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	x, y := frameworkTextPosition(t, p.View(a), "晴天")
	p.Update(tea.MouseMotionMsg{X: x, Y: y}, a)
	check := func(stage, likes string) {
		t.Helper()
		view := ansi.Strip(p.View(a))
		line := strings.Split(view, "\n")[y]
		t.Logf("%s: %s", stage, strings.TrimSpace(line))
		if !strings.Contains(line, "夜曲") || !strings.Contains(line, "晴天 "+symbol.Get(symbol.RoomThumb)+" "+likes+" 系统推荐") || p.at(x, y) != roomEntry+1 || p.hover != roomEntry+1 || p.focus != roomEntry {
			t.Fatalf("%s: history moved or lost highlighting:\n%s", stage, view)
		}
	}
	_, read := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
	check("manual refresh", "2")
	stale := read().(roomDataMsg)
	stale.bizID = "previous"
	_, read = p.Update(stale, a)
	check("stale response", "2")
	if strings.Contains(ansi.Strip(p.View(a)), "已播记录已刷新") {
		t.Fatal("discarded response acknowledged as a completed refresh")
	}
	response = strings.Replace(response, `"zanCnt":2`, `"zanCnt":3`, 1)
	p.Update(read(), a)
	check("updated metadata", "3")
	p.snapshot.SongID = 0
	check("between songs", "3")
	p.snapshot.SongID, p.snapshot.SongName = 123, "下一首"
	check("next song", "3")
	p.snapshot.SongBizID = "previous"
	if !p.updateSnapshot() {
		t.Fatal("missing song transition")
	}
	read = p.load(false)
	check("automatic refresh", "3")
	response = `{"code":500}`
	p.Update(read(), a)
	if !p.queueFailed {
		t.Fatal("missing refresh failure")
	}
	check("failed refresh", "3")
}

func TestTogetherHeardLayoutAndSelection(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	var rows []together.RoomQueueEntry
	for i := range 100 {
		e := queueTestEntry(fmt.Sprint(i+1), 17, fmt.Sprintf("已播%02d", i), "歌手", "推荐\x1b[31m人\n甲")
		e.PlayEnd = time.Unix(1700000000-int64(i*100), 0)
		rows = append(rows, e)
	}
	p.applyQueue(together.RoomQueuePage{Entries: rows}, false)
	p.View(a)
	p.focusQueue(47)
	p.View(a)
	previous := p.offset
	key := tea.KeyPressMsg{Code: 'w', Text: "w"}
	p.Update(key, a)
	p.busy = false
	p.applyQueue(together.RoomQueuePage{Entries: rows}, false)
	for _, size := range [][2]int{{12, 6}, {28, 14}, {52, 28}, {80, 24}, {100, 28}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := ansi.Strip(p.View(a))
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatalf("width %d overflow: %q", size[0], line)
			}
		}
		if size[0] >= 80 && !strings.Contains(view, "推荐人 甲") {
			t.Fatalf("missing sanitized metadata:\n%s", view)
		}
		if size[0] >= 52 {
			const cols = 2
			left, top := frameworkTextPosition(t, view, "已播00")
			t.Logf("width %d:\n%s", size[0], strings.Join(strings.Split(view, "\n")[top:top+2], "\n"))
			for i := range 6 {
				x, y := frameworkTextPosition(t, view, fmt.Sprintf("已播%02d", i))
				if y != top+i/cols || (x == left) != (i%cols == 0) || p.at(x, y) != roomEntry+roomAction(i) {
					t.Fatalf("incorrect %d-column layout or mouse target:\n%s", cols, view)
				}
			}
		}
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyRight}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	if p.focus != roomEntry+3 {
		t.Fatal("arrow keys did not follow the two-column grid")
	}
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, a)
	p.applyQueue(together.RoomQueuePage{Entries: append([]together.RoomQueueEntry{queueTestEntry("101", 18, "最新", "歌手", "我")}, rows[:99]...)}, false)
	_, anchored := frameworkTextPosition(t, p.View(a), "已播06")
	_, heading := frameworkTextPosition(t, p.View(a), "最近已播")
	if anchored != heading+2 {
		t.Fatal("a new song pushed the previous first visible occurrence off the top row")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnd}, a)
	x, y := frameworkTextPosition(t, p.View(a), "已播98")
	p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}, a)
	if !a.HasPopup() || p.focus != roomEntry+99 {
		t.Fatal("right click after scrolling opened the wrong occurrence")
	}
	a.DismissPopup()
	p.Update(key, a)
	if p.focus != roomEntry+47 || p.offset != previous || p.heardOpen {
		t.Fatal("waiting selection or scroll position lost")
	}
	p.Update(key, a)
	if p.focus != roomEntry+99 || !p.heardOpen {
		t.Fatal("heard selection lost")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherHeardChatInput(t *testing.T) {
	a, p, _ := newChatUI(t)
	a.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	a.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	a.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if !p.chatOpen || p.chat.input.Value() != "w" {
		t.Fatal("heard shortcut intercepted the chat draft")
	}
	x, y := frameworkTextPosition(t, p.View(a), "我听过")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if p.chatOpen || !p.heardOpen || p.chat.input.Focused() || p.chat.input.Value() != "w" {
		t.Fatal("switching tabs lost the draft or kept chat focus")
	}
}
