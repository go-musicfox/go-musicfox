package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
)

func queueTestEntry(bizID string, songID int64, name, artist, recommender string) together.RoomQueueEntry {
	return together.RoomQueueEntry{
		BizID:       bizID,
		Song:        structs.Song{Id: songID, Name: name, Artists: []structs.Artist{{Name: artist}}},
		Recommender: recommender,
	}
}

func mockQueuePages(t *testing.T, fetch func(cursor string) string) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/multi/match/wait/song/list") {
			return previous.RoundTrip(r)
		}
		payload := togetherOperationPayload(t, r)
		var page struct{ Cursor string }
		if err := json.Unmarshal([]byte(payload["page"].(string)), &page); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fetch(page.Cursor))), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestTogetherQueueFirstPageIsReadOnlyAndSanitized(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	entry := queueTestEntry("1", 7, "\x1b[4m歌曲\x1b[0m\n标题", "歌手\x07", "推荐\x1b[31m者\x1b[0m")
	entry.Uped, entry.UpCount = true, 3
	p.applyQueue(together.RoomQueuePage{Entries: []together.RoomQueueEntry{entry}}, false)
	view := p.View(a)
	if strings.Contains(view, "\x1b[4m歌曲") || strings.Contains(view, "\x1b[31m者") || !strings.Contains(ansi.Strip(view), "歌曲 标题 - 歌手 "+symbol.Get(symbol.RoomThumbActive)+" 3 推荐者") {
		t.Fatal("incorrect queue text or terminal styling")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	next, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if next != p || !a.HasPopup() {
		t.Fatal("Enter should open inline actions, not play the song")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherQueuePaginationKeepsSeparateRecommendations(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	var cursors []string
	mockQueuePages(t, func(cursor string) string {
		cursors = append(cursors, cursor)
		const first = `{"songInfo":{"resourceId":7,"bizId":"2","title":"同一首歌"},"nickname":"甲"}`
		const second = `{"songInfo":{"resourceId":7,"bizId":"3","title":"同一首歌"},"nickname":"乙"}`
		switch cursor {
		case "":
			return `{"code":200,"data":{"songLists":[` + first + `],"page":{"cursor":"p2","more":true}}}`
		case "p2":
			return `{"code":200,"data":{"songLists":[` + first + `,` + second + `],"page":{"cursor":"p3","more":true}}}`
		case "p3":
			return `{"code":200,"data":{"songLists":[` + second + `],"page":{"cursor":"p4","more":true}}}`
		case "p4":
			return `{"code":200,"data":{"songLists":[],"page":{"more":false}}}`
		}
		t.Fatal("unexpected cursor")
		return ""
	})
	_, load := p.Update(p.load(false)(), a)
	view := ansi.Strip(p.View(a))
	if load == nil || !strings.Contains(view, "同一首歌") || strings.Contains(view, "加载更多") {
		t.Fatalf("first page should be visible during automatic loading:\n%s", view)
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if !a.HasPopup() {
		t.Fatal("loading the next page blocked actions on a visible song")
	}
	a.DismissPopup()
	_, load = p.Update(load(), a)
	view = ansi.Strip(p.View(a))
	if strings.Count(view, "同一首歌") != 2 || !strings.Contains(view, "甲") || !strings.Contains(view, "乙") {
		t.Fatal("failed to distinguish duplicate songs and overlapping pages")
	}
	for range 2 {
		if load == nil {
			t.Fatal("duplicate-only page swallowed continuation")
		}
		_, load = p.Update(load(), a)
	}
	view = ansi.Strip(p.View(a))
	if load != nil || p.focus != roomEntry || !reflect.DeepEqual(cursors, []string{"", "p2", "p3", "p4"}) || strings.Contains(view, "加载更多") || !strings.Contains(view, "待播歌曲  2 首") {
		t.Fatalf("cursor handling: %v", cursors)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherQueueFailedPageCanBeRetried(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	var cursors []string
	mockQueuePages(t, func(cursor string) string {
		cursors = append(cursors, cursor)
		switch len(cursors) {
		case 1, 3, 5:
			return `{"code":500}`
		case 2:
			return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":2,"bizId":"10","title":"第一首"}}],"page":{"cursor":"p2","more":true}}}`
		case 4:
			return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":3,"bizId":"11","title":"第二首"}}],"page":{"more":false}}}`
		default:
			return `{"code":200,"data":{"songLists":[],"page":{"more":false}}}`
		}
	})
	refresh := func() {
		t.Helper()
		_, cmd := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
		for cmd != nil {
			_, cmd = p.Update(cmd(), a)
		}
	}
	p.Update(p.load(false)(), a)
	if !strings.Contains(ansi.Strip(p.View(a)), "待播歌曲加载失败") {
		t.Fatal("initial failure hid retry")
	}
	refresh()
	failed := p.View(a)
	if !strings.Contains(ansi.Strip(failed), "第一首") {
		t.Fatal("failed continuation discarded loaded songs")
	}
	x, y := frameworkTextPosition(t, failed, "加载失败，点击重试")
	click := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
	_, cmd := p.Update(click, a)
	if _, again := p.Update(click, a); again != nil || cmd == nil {
		t.Fatal("retry should schedule exactly one request")
	}
	p.Update(cmd(), a)
	refresh()
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "第一首") || !strings.Contains(view, "第二首") {
		t.Fatal("failed refresh lost loaded pages")
	}
	refresh()
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "暂无待播歌曲") || strings.Contains(view, "第一首") || !reflect.DeepEqual(cursors, []string{"", "", "p2", "p2", "", ""}) {
		t.Fatalf("bad refresh/retry: %v", cursors)
	}
}

func TestTogetherQueueStopsCursorCycleAndResumes(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	var requests int
	mockQueuePages(t, func(cursor string) string {
		requests++
		switch requests {
		case 1, 3:
			return `{"code":200,"data":{"songLists":[],"page":{"cursor":"a","more":true}}}`
		case 2:
			return `{"code":200,"data":{"songLists":[],"page":{"cursor":"b","more":true}}}`
		case 4:
			if cursor != "b" {
				t.Fatal("retry lost the last valid cursor")
			}
			return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":7,"bizId":"4","title":"最后一首"}}],"page":{"more":false}}}`
		default:
			t.Fatal("cursor cycle was not stopped")
			return ""
		}
	})
	for cmd := p.load(false); cmd != nil; {
		_, cmd = p.Update(cmd(), a)
	}
	if requests != 3 || !strings.Contains(ansi.Strip(p.View(a)), "加载失败，点击重试") {
		t.Fatal("expected retry after a repeated cursor")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	_, retry := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if retry == nil {
		t.Fatal("retry not accessible from the keyboard")
	}
	p.Update(retry(), a)
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "最后一首") || strings.Contains(view, "重试") {
		t.Fatal(view)
	}
}

func TestTogetherQueueRefreshKeepsVisibleRows(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.started = true
	p.applyQueue(together.RoomQueuePage{Entries: []together.RoomQueueEntry{
		queueTestEntry("21", 1, "原推荐", "甲", ""),
		queueTestEntry("22", 2, "选中歌曲", "乙", ""),
	}}, false)
	p.focusQueue(1)
	second := `{"code":500}`
	mockQueuePages(t, func(cursor string) string {
		if cursor == "next" {
			return second
		}
		return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":3,"bizId":"23","title":"新推荐"}},{"songInfo":{"resourceId":4,"bizId":"24","title":"新增歌曲"}}],"page":{"cursor":"next","more":true}}}`
	})
	checkOld := func(stage string) {
		t.Helper()
		view := ansi.Strip(p.View(a))
		if !strings.Contains(view, "原推荐") || !strings.Contains(view, "选中歌曲") || strings.Contains(view, "新推荐") || p.focus != roomEntry+1 {
			t.Fatalf("%s: refresh replaced the visible list too early:\n%s", stage, view)
		}
		for _, line := range strings.Split(view, "\n") {
			if strings.Contains(line, "原推荐") {
				t.Logf("%s: %s", stage, strings.TrimSpace(line))
			}
		}
	}
	p.snapshot.WaitSongCount++
	p.Update(roomTickMsg{page: p}, a)
	checkOld("count changed")
	// A response from the previous song must trigger a new read without
	// clearing the grid while that request is pending.
	_, read := p.Update(roomDataMsg{page: p, version: p.queueVersion, bizID: "old-song"}, a)
	checkOld("stale response")
	_, next := p.Update(read(), a)
	checkOld("first page")
	p.Update(next(), a)
	checkOld("failed continuation")
	if !strings.Contains(ansi.Strip(p.View(a)), "加载失败") {
		t.Fatal("refresh failure was hidden")
	}
	second = `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":2,"bizId":"22","title":"选中歌曲"}}],"page":{"more":false}}}`
	_, refresh := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
	checkOld("manual refresh")
	_, next = p.Update(refresh(), a)
	checkOld("pending next page")
	p.Update(next(), a)
	view := ansi.Strip(p.View(a))
	if strings.Contains(view, "原推荐") || !strings.Contains(view, "新推荐") || !strings.Contains(view, "选中歌曲") || p.focus != roomEntry+2 {
		t.Fatalf("completed refresh did not preserve selection:\n%s", view)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherQueueRefreshEmptyPageWithContinuation(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.applyQueue(together.RoomQueuePage{Entries: []together.RoomQueueEntry{queueTestEntry("21", 1, "原推荐", "甲", "")}}, false)
	mockQueuePages(t, func(cursor string) string {
		if cursor == "" {
			return `{"code":200,"data":{"songLists":[],"page":{"cursor":"more","more":true}}}`
		}
		return `{"code":200,"data":{"songLists":[],"page":{"more":false}}}`
	})
	_, next := p.Update(p.load(false)(), a)
	if next == nil || !strings.Contains(ansi.Strip(p.View(a)), "原推荐") {
		t.Fatal("an empty intermediate page cleared the grid")
	}
	p.Update(next(), a)
	if view := ansi.Strip(p.View(a)); strings.Contains(view, "原推荐") || !strings.Contains(view, "暂无待播歌曲") {
		t.Fatalf("completed empty refresh retained old entries:\n%s", view)
	}
}

func TestTogetherQueueRefreshSupersedesContinuation(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	mockQueuePages(t, func(cursor string) string {
		if cursor == "next" {
			return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":3,"bizId":"6","title":"过期歌曲"}}],"page":{"more":false}}}`
		}
		return `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":2,"bizId":"5","title":"当前推荐"}}],"page":{"cursor":"next","more":true}}}`
	})
	_, load := p.Update(p.load(false)(), a)
	late := load()
	_, fresh := p.Update(p.load(false)(), a)
	if _, cmd := p.Update(late, a); cmd != nil || fresh == nil || strings.Contains(ansi.Strip(p.View(a)), "过期歌曲") {
		t.Fatal("late page replaced a newer request with the same cursor")
	}
}

func TestTogetherQueueDiscardsResponseAfterRoomChange(t *testing.T) {
	for _, state := range []string{"left", "switched", "logged_out"} {
		t.Run(state, func(t *testing.T) {
			a, n, _ := newMultiroomControlTestApp(t)
			withTogetherOperationFixture(t, n)
			p := n.newTogetherRoomPage(false)
			result := p.load(false)()
			switch state {
			case "left":
				n.together.Close()
			case "switched":
				p.roomID = "different"
			case "logged_out":
				n.user = nil
			}
			next, _ := p.Update(result, a)
			if next != a.MustMain() || strings.Contains(ansi.Strip(p.View(a)), "Waiting song") {
				t.Fatal("stale response reached a different session")
			}
		})
	}
}
