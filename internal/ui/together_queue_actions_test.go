package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func newQueueMutationTestApp(t *testing.T) (*model.App, *Netease, *TogetherQueueMenu, *[]map[string]any, *bool) {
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
	queue := NewTogetherQueueMenu(newBaseMenu(n))
	app.MustMain().EnterMenu(queue, &model.MenuItem{Title: "房间待播歌曲"})
	return app, n, queue, writes, fail
}

func TestTogetherQueueUpvoteAndDeleteOwnOccurrence(t *testing.T) {
	app, _, queue, writes, _ := newQueueMutationTestApp(t)
	own := queue.ContextMenuItems(app, 1)
	if len(own) != 2 || own[0].Label != "顶歌" || own[1].Label != "删除我的推荐" {
		t.Fatalf("own actions=%+v", own)
	}
	other := queue.ContextMenuItems(app, 2)
	if len(other) != 1 || !other[0].Disabled || other[0].Label != "已顶歌" {
		t.Fatalf("other actions=%+v", other)
	}
	queue.ContextMenuAction(app, 1, own[0])
	if len(*writes) != 1 || (*writes)[0]["operate"] != "2" {
		t.Fatalf("upvote writes=%v", *writes)
	}
	own = queue.ContextMenuItems(app, 1)
	if !own[0].Disabled || !strings.Contains(app.MustMain().MenuList()[1].Subtitle, "已顶") {
		t.Fatal("successful upvote state was not refreshed")
	}
	queue.ContextMenuAction(app, 1, own[0])
	if len(*writes) != 1 {
		t.Fatal("disabled upvote submitted again")
	}
	queue.ContextMenuAction(app, 1, own[1])
	if !app.HasPopup() || len(*writes) != 1 {
		t.Fatal("delete did not require confirmation")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 1 {
		t.Fatal("default confirmation deleted recommendation")
	}
	queue.ContextMenuAction(app, 1, own[1])
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 2 || (*writes)[1]["operate"] != "7" {
		t.Fatalf("remove writes=%v", *writes)
	}
	if len(queue.entries) != 1 || queue.entries[0].BizID != "103" || len(app.MustMain().MenuList()) != 2 {
		t.Fatalf("delete removed wrong duplicate: %+v", queue.entries)
	}
}

func TestTogetherQueueMutationFailurePreservesRows(t *testing.T) {
	app, _, queue, writes, fail := newQueueMutationTestApp(t)
	*fail = true
	var title string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { title = c.Title })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	items := queue.ContextMenuItems(app, 1)
	queue.ContextMenuAction(app, 1, items[0])
	if len(*writes) != 1 || len(queue.entries) != 2 || queue.entries[0].Uped || title != "操作被拒绝" {
		t.Fatalf("upvote rejection changed queue: writes=%v entries=%v title=%s", *writes, queue.entries, title)
	}
	queue.ContextMenuAction(app, 1, items[1])
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 2 || len(queue.entries) != 2 || title != "操作被拒绝" {
		t.Fatal("failed delete changed rows")
	}
	*fail = false
	queue.ContextMenuAction(app, 1, items[0])
	if len(*writes) != 3 || !queue.entries[0].Uped {
		t.Fatal("failed action could not be retried")
	}
}

func TestTogetherQueueKeyboardActionsAndOwnership(t *testing.T) {
	app, n, queue, writes, _ := newQueueMutationTestApp(t)
	app.MustMain().SetSelectedIndex(1)
	action(n, false)
	if !app.HasPopup() {
		t.Fatal("keyboard action menu did not open")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 1 || !queue.entries[0].Uped {
		t.Fatal("keyboard upvote not applied")
	}
	// A forged delete action against another user's recommendation must not open confirmation.
	queue.ContextMenuAction(app, 2, model.ContextMenuItem{ID: "queue:remove:103"})
	if app.HasPopup() || len(*writes) != 1 {
		t.Fatal("another user's recommendation can be deleted")
	}
	// A context menu opened for a different business record must not target this row.
	queue.ContextMenuAction(app, 1, model.ContextMenuItem{ID: "queue:remove:103"})
	if app.HasPopup() || len(*writes) != 1 {
		t.Fatal("stale context action targeted another recommendation")
	}
}

func TestTogetherQueueDeleteConfirmationRejectsChangedRoom(t *testing.T) {
	app, _, queue, writes, _ := newQueueMutationTestApp(t)
	queue.ContextMenuAction(app, 1, queue.ContextMenuItems(app, 1)[1])
	queue.roomID = "another_room"
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*writes) != 0 {
		t.Fatal("stale confirmation submitted a write")
	}
}
