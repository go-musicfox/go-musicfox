package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func newQueueMutationTestApp(t *testing.T) (*model.App, *TogetherRoomPage, *[]map[string]any, *bool) {
	t.Helper()
	app, n, _ := newMultiroomControlTestApp(t)
	withTogetherOperationFixture(t, n)
	previous := http.DefaultTransport
	writes := new([]map[string]any)
	fail := new(bool)
	uped, removed := false, false
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/multi/match/wait/song/list"):
			entries := []any{map[string]any{"songInfo": map[string]any{"resourceId": 2, "bizId": "103", "title": "Same song", "artistName": []string{"Artist"}, "upCnt": 2, "uped": true}, "rcmdUid": 3, "nickname": "Other"}}
			if !removed {
				entries = append([]any{map[string]any{"songInfo": map[string]any{"resourceId": 2, "bizId": "102", "title": "Same song", "artistName": []string{"Artist"}, "upCnt": 0, "uped": uped}, "rcmdUid": 2, "nickname": "Me", "selfRcmd": true}}, entries...)
			}
			encoded, _ := json.Marshal(map[string]any{"code": 200, "data": map[string]any{"songLists": entries, "page": map[string]any{"more": false, "cursor": ""}}})
			body = string(encoded)
		case strings.HasSuffix(r.URL.Path, "/multi/match/song/operate"):
			payload := togetherOperationPayload(t, r)
			*writes = append(*writes, payload)
			if payload["roomId"] != "multi_room" || payload["songId"] != "2" || payload["bizId"] != "102" || payload["checkToken"] != "test-token" {
				t.Fatalf("wrong recommendation targeted: %+v", payload)
			}
			if *fail {
				body = `{"code":200,"data":{"failedCode":1,"result":false,"message":"操作被拒绝"}}`
			} else {
				if payload["operate"] == "2" {
					uped = true
				} else if payload["operate"] == "7" {
					removed = true
				} else {
					t.Fatalf("unexpected operation: %+v", payload)
				}
				body = `{"code":200,"data":{"failedCode":0,"result":true}}`
			}
		}
		if body == "" {
			return previous.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { n.together.Close(); http.DefaultTransport = previous })
	p := n.newTogetherRoomPage(false)
	p.keys = map[string]keybindings.OperateType{"m": keybindings.OpActionOfSelected, "c": keybindings.OpCurPlaylist}
	app.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, p })
	app.Update(app.MustMain().Msg())
	p.started = true
	p.Update(p.load(false)(), app)
	p.View(app)
	return app, p, writes, fail
}

func chooseRoomAction(t *testing.T, a *model.App, action string) {
	t.Helper()
	if !a.HasPopup() {
		t.Fatal("expected actions on room page")
	}
	// The confirmation question and its button both contain “确定”.
	lines := strings.Split(ansi.Strip(a.View().Content), "\n")
	x, y, w, h, _ := a.TopModalBounds()
	for row := y + h - 1; row >= y; row-- {
		line := ansi.Cut(lines[row], x, x+w)
		if pos := strings.Index(line, action); pos >= 0 {
			a.Update(tea.MouseClickMsg{X: x + ansi.StringWidth(line[:pos]), Y: row, Button: tea.MouseLeft})
			return
		}
	}
	t.Fatalf("popup action %q not found", action)
}

func dispatchQueueChange(t *testing.T, a *model.App, p *TogetherRoomPage) {
	t.Helper()
	next, cmd := p.Update(p.Msg(), a)
	if cmd == nil || next != p {
		t.Fatal("no inline operation scheduled")
	}
	next, refresh := p.Update(cmd(), a)
	if next != p || a.CurPage() != p {
		t.Fatal("queue operation changed page")
	}
	if refresh != nil {
		p.Update(refresh(), a)
	}
	p.View(a)
}

func TestTogetherQueueUpvoteAndDeleteOwnOccurrence(t *testing.T) {
	a, p, writes, _ := newQueueMutationTestApp(t)
	open := func(button tea.MouseButton) {
		x, y := frameworkTextPosition(t, p.View(a), "Same song")
		a.Update(tea.MouseClickMsg{X: x, Y: y, Button: button})
	}
	open(tea.MouseRight)
	chooseRoomAction(t, a, "删除我的推荐")
	if !a.HasPopup() || len(*writes) != 0 {
		t.Fatal("delete did not require confirmation")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if p.busy || a.HasPopup() || len(*writes) != 0 {
		t.Fatal("default confirmation deleted recommendation")
	}
	open(tea.MouseLeft)
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	dispatchQueueChange(t, a, p)
	if len(*writes) != 1 || (*writes)[0]["operate"] != "2" || !p.queue.Entries[0].Uped {
		t.Fatal("upvote did not refresh the correct record")
	}
	open(tea.MouseRight)
	if !strings.Contains(ansi.Strip(a.View().Content), "已顶歌") {
		t.Fatal("missing upvote state")
	}
	chooseRoomAction(t, a, "删除我的推荐")
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	dispatchQueueChange(t, a, p)
	if len(*writes) != 2 || (*writes)[1]["operate"] != "7" || len(p.queue.Entries) != 1 || p.queue.Entries[0].BizID != "103" {
		t.Fatal("delete removed wrong duplicate")
	}
	open(tea.MouseLeft)
	if strings.Contains(ansi.Strip(a.View().Content), "删除我的推荐") {
		t.Fatal("other user's delete action exposed")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if p.busy || len(*writes) != 2 {
		t.Fatal("already upvoted record can be upvoted again")
	}
}

func TestTogetherQueueMutationFailurePreservesRows(t *testing.T) {
	a, p, writes, fail := newQueueMutationTestApp(t)
	*fail = true
	var title string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { title = c.Title })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
	for _, remove := range []bool{false, true, false} {
		p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
		if remove {
			chooseRoomAction(t, a, "删除我的推荐")
			chooseRoomAction(t, a, "确定")
		} else {
			a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		dispatchQueueChange(t, a, p)
		if *fail && (len(p.queue.Entries) != 2 || p.queue.Entries[0].Uped || title != "操作被拒绝") {
			t.Fatalf("failure changed rows or lost reason: %q", title)
		}
		if remove {
			*fail = false
		}
	}
	if len(*writes) != 3 || !p.queue.Entries[0].Uped {
		t.Fatal("failed action could not be retried")
	}
}

func TestTogetherQueueKeyboardActionsAndOwnership(t *testing.T) {
	a, p, writes, _ := newQueueMutationTestApp(t)
	a.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	a.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if !a.HasPopup() {
		t.Fatal("keyboard action did not open")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	dispatchQueueChange(t, a, p)
	if len(*writes) != 1 || !p.queue.Entries[0].Uped {
		t.Fatal("keyboard upvote not applied")
	}
	p.scheduleQueueChange(a, p.queue.Entries[1], true)
	p.scheduleQueueChange(a, p.queue.Entries[0], false)
	stale := p.queue.Entries[0]
	stale.BizID = "999"
	p.scheduleQueueChange(a, stale, true)
	if p.busy || a.HasPopup() || len(*writes) != 1 {
		t.Fatal("unavailable operation was accepted")
	}
}

func TestTogetherQueueDeleteConfirmationRejectsChangedRoom(t *testing.T) {
	a, p, writes, _ := newQueueMutationTestApp(t)
	p.queueActions(a, 0)
	chooseRoomAction(t, a, "删除我的推荐")
	p.roomID = "another_room"
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 0 || p.busy {
		t.Fatal("stale confirmation submitted a write")
	}
}
