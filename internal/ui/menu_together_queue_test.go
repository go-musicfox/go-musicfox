package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type togetherQueueTestSource struct {
	room    togetherpkg.Room
	fetch   func(string) (togetherpkg.RoomQueuePage, _struct.ResCode)
	cursors []string
}

func (s *togetherQueueTestSource) RoomInfo() (togetherpkg.Room, bool) {
	return s.room, s.room.RoomID != ""
}

func (s *togetherQueueTestSource) WaitingSongs(cursor string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
	s.cursors = append(s.cursors, cursor)
	return s.fetch(cursor)
}

func (s *togetherQueueTestSource) UpvoteSong(int64, string) (string, _struct.ResCode) {
	return "", _struct.Success
}

func (s *togetherQueueTestSource) RemoveRecommendedSong(int64, string) (string, _struct.ResCode) {
	return "", _struct.Success
}

func newTogetherQueueTestMenu(t *testing.T) (*TogetherQueueMenu, *togetherQueueTestSource) {
	t.Helper()
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })
	source := &togetherQueueTestSource{room: togetherpkg.Room{RoomID: "queue_room", Kind: togetherpkg.KindMulti}}
	menu := NewTogetherQueueMenu(newBaseMenu(&Netease{user: &structs.User{UserId: 1}}))
	menu.source = source
	return menu, source
}

func queueTestEntry(bizID string, songID int64, name, artist, recommender string) togetherpkg.RoomQueueEntry {
	return togetherpkg.RoomQueueEntry{
		BizID: bizID,
		Song: structs.Song{
			Id:      songID,
			Name:    name,
			Artists: []structs.Artist{{Name: artist}},
		},
		Recommender: recommender,
	}
}

func TestTogetherQueueFirstPageIsReadOnlyAndSanitized(t *testing.T) {
	menu, source := newTogetherQueueTestMenu(t)
	source.fetch = func(cursor string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		return togetherpkg.RoomQueuePage{
			Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("a", 7, "\x1b[4m歌曲\x1b[0m\n标题", "歌手\x07", "推荐\x1b[31m者\x1b[0m")},
			Cursor:  "next",
			HasMore: true,
		}, _struct.Success
	}
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok {
		t.Fatal("could not enter queue")
	}
	views := menu.MenuViews()
	if len(views) != 2 || views[0].Title != "刷新待播列表" || views[1].Title != "歌曲 标题" {
		t.Fatalf("unexpected queue rows: %+v", views)
	}
	if views[1].Subtitle != "歌手 · 推荐者：推荐者 · 顶歌 0" {
		t.Fatalf("song details = %q", views[1].Subtitle)
	}
	if !reflect.DeepEqual(source.cursors, []string{""}) {
		t.Fatalf("first page cursors = %v", source.cursors)
	}
	if menu.IsPlayable() || menu.IsLocatable() {
		t.Fatal("room queue must not participate in local playback")
	}
	if _, ok := any(menu).(SongsMenu); ok {
		t.Fatal("room queue exposes local song actions")
	}
}

func TestTogetherQueuePaginationKeepsSeparateRecommendations(t *testing.T) {
	menu, source := newTogetherQueueTestMenu(t)
	first := queueTestEntry("a", 7, "同一首歌", "歌手", "甲")
	second := queueTestEntry("b", 7, "同一首歌", "歌手", "乙")
	source.fetch = func(cursor string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		switch cursor {
		case "":
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{first}, Cursor: "page2", HasMore: true}, _struct.Success
		case "page2":
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{first, second}, Cursor: "page3", HasMore: true}, _struct.Success
		case "page3":
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{first, second}, Cursor: "page4", HasMore: true}, _struct.Success
		default:
			return togetherpkg.RoomQueuePage{}, _struct.Success
		}
	}
	menu.BeforeEnterMenuHook()(nil)
	if hook := menu.BottomOutHook(); hook == nil {
		t.Fatal("missing second page hook")
	} else if ok, _ := hook(nil); !ok {
		t.Fatal("second page failed")
	}
	views := menu.MenuViews()
	if len(views) != 3 || !strings.Contains(views[1].Subtitle, "甲") || !strings.Contains(views[2].Subtitle, "乙") {
		t.Fatalf("recommendations were merged or repeated: %+v", views)
	}
	menu.BottomOutHook()(nil)
	if hook := menu.BottomOutHook(); hook == nil {
		t.Fatal("duplicate-only page swallowed the server's more flag")
	} else {
		hook(nil)
	}
	if !reflect.DeepEqual(source.cursors, []string{"", "page2", "page3", "page4"}) || menu.BottomOutHook() != nil {
		t.Fatalf("incorrect pagination: cursors=%v", source.cursors)
	}
}

func TestTogetherQueueFailedPageCanBeRetried(t *testing.T) {
	menu, source := newTogetherQueueTestMenu(t)
	var notices []notify.NotifyContent
	notify.SetToastHook(func(content notify.NotifyContent, _ notify.ToastLevel) { notices = append(notices, content) })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	attempts := 0
	source.fetch = func(cursor string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		if cursor == "" {
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("a", 1, "第一首", "", "甲")}, Cursor: "next", HasMore: true}, _struct.Success
		}
		attempts++
		if attempts == 1 {
			return togetherpkg.RoomQueuePage{}, _struct.NetworkError
		}
		return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("b", 2, "第二首", "", "乙")}}, _struct.Success
	}
	menu.BeforeEnterMenuHook()(nil)
	if ok, _ := menu.BottomOutHook()(nil); ok {
		t.Fatal("failed page reported success")
	}
	if len(menu.MenuViews()) != 2 || menu.MenuViews()[1].Title != "第一首" || menu.BottomOutHook() == nil {
		t.Fatalf("failure discarded loaded rows or next page: %+v", menu.MenuViews())
	}
	if len(notices) != 1 || !strings.Contains(notices[0].Title, "待播列表加载失败") {
		t.Fatalf("missing failure notification: %+v", notices)
	}
	if ok, _ := menu.BottomOutHook()(nil); !ok {
		t.Fatal("page retry failed")
	}
	if len(menu.MenuViews()) != 3 || menu.MenuViews()[2].Title != "第二首" || !reflect.DeepEqual(source.cursors, []string{"", "next", "next"}) {
		t.Fatalf("retry lost cursor or rows: cursors=%v rows=%+v", source.cursors, menu.MenuViews())
	}
}

func TestTogetherQueueEmptyAndFirstPageRetry(t *testing.T) {
	menu, source := newTogetherQueueTestMenu(t)
	attempts := 0
	source.fetch = func(string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		attempts++
		if attempts == 1 {
			return togetherpkg.RoomQueuePage{}, _struct.NetworkError
		}
		return togetherpkg.RoomQueuePage{}, _struct.Success
	}
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok {
		t.Fatal("failed first page must leave refresh accessible")
	}
	if views := menu.MenuViews(); len(views) != 2 || !strings.Contains(views[1].Title, "加载失败") {
		t.Fatalf("missing retry state: %+v", views)
	}
	menu.BeforeEnterMenuHook()(nil)
	if views := menu.MenuViews(); len(views) != 2 || views[1].Title != "暂无待播歌曲" || menu.BottomOutHook() != nil {
		t.Fatalf("missing empty state: %+v", views)
	}
}

func TestTogetherQueueRefreshReplacesRowsOnlyOnSuccess(t *testing.T) {
	app, _ := newFormPageTestApp(t)
	menu, source := newTogetherQueueTestMenu(t)
	attempts := 0
	source.fetch = func(string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		attempts++
		switch attempts {
		case 1:
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("old", 1, "旧歌曲", "", "甲")}, Cursor: "old_next", HasMore: true}, _struct.Success
		case 2:
			return togetherpkg.RoomQueuePage{}, _struct.NetworkError
		default:
			return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("new", 2, "新歌曲", "", "乙")}}, _struct.Success
		}
	}
	menu.BeforeEnterMenuHook()(nil)
	menu.Action(app, 0)
	if menu.MenuViews()[1].Title != "旧歌曲" || menu.BottomOutHook() == nil {
		t.Fatalf("failed refresh discarded loaded queue: %+v", menu.MenuViews())
	}
	menu.Action(app, 0)
	if views := menu.MenuViews(); len(views) != 2 || views[1].Title != "新歌曲" || menu.BottomOutHook() != nil {
		t.Fatalf("refresh did not replace queue: %+v", views)
	}
	if !reflect.DeepEqual(source.cursors, []string{"", "", ""}) {
		t.Fatalf("refresh used old cursor: %v", source.cursors)
	}
}

func TestTogetherQueueRejectsStaleRoomAndLogout(t *testing.T) {
	for _, state := range []string{"left", "switched", "logged_out"} {
		t.Run(state, func(t *testing.T) {
			menu, source := newTogetherQueueTestMenu(t)
			source.fetch = func(string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
				return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("a", 1, "旧房间歌曲", "", "甲")}, Cursor: "next", HasMore: true}, _struct.Success
			}
			menu.BeforeEnterMenuHook()(nil)
			hook := menu.BottomOutHook()
			switch state {
			case "left":
				source.room = togetherpkg.Room{}
			case "switched":
				source.room.RoomID = "other_room"
			case "logged_out":
				menu.netease.user = nil
			}
			if ok, _ := hook(nil); ok {
				t.Fatal("stale queue page reported success")
			}
			if !reflect.DeepEqual(source.cursors, []string{""}) {
				t.Fatalf("stale room fetched next page: %v", source.cursors)
			}
			for _, item := range menu.MenuViews() {
				if item.Title == "旧房间歌曲" {
					t.Fatal("old room songs remain visible")
				}
			}
			if state != "switched" {
				menu.BeforeEnterMenuHook()(nil)
				if len(source.cursors) != 1 {
					t.Fatal("refresh fetched without login or room")
				}
			}
		})
	}
}

func TestTogetherQueueDiscardsResponseAfterLeavingRoom(t *testing.T) {
	menu, source := newTogetherQueueTestMenu(t)
	source.fetch = func(string) (togetherpkg.RoomQueuePage, _struct.ResCode) {
		source.room = togetherpkg.Room{}
		return togetherpkg.RoomQueuePage{Entries: []togetherpkg.RoomQueueEntry{queueTestEntry("a", 1, "旧房间歌曲", "", "甲")}}, _struct.Success
	}
	menu.BeforeEnterMenuHook()(nil)
	for _, item := range menu.MenuViews() {
		if item.Title == "旧房间歌曲" {
			t.Fatal("response from a room left during the request is visible")
		}
	}
	if len(menu.MenuViews()) != 2 || menu.MenuViews()[1].Title != "当前不在多人一起听房间" {
		t.Fatalf("missing room exit state: %+v", menu.MenuViews())
	}
}
