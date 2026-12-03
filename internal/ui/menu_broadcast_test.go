package ui

import (
	"testing"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestBroadcastChannelListPaginationDeduplicates(t *testing.T) {
	menu := NewBroadcastChannelListMenu(baseMenu{}, 0, 0)
	pages := []ne.BroadcastChannelPage{
		{
			Channels:  []structs.BroadcastChannel{{ID: 1, Name: "A"}, {ID: 2, Name: "B"}},
			HasMore:   true,
			Total:     3,
			LastID:    2,
			LastScore: 100,
		},
		{
			// The API may repeat earlier entries; only the new id is appended.
			Channels:  []structs.BroadcastChannel{{ID: 2, Name: "B"}, {ID: 3, Name: "C"}},
			HasMore:   true,
			Total:     3,
			LastID:    3,
			LastScore: 90,
		},
	}
	menu.fetch = func(_, _, _, _ int64) (ne.BroadcastChannelPage, _struct.ResCode) {
		page := pages[0]
		pages = pages[1:]
		return page, _struct.Success
	}

	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("first page failed: %v", code)
	}
	if !menu.hasMore {
		t.Fatal("expected more pages after the first load")
	}
	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("second page failed: %v", code)
	}
	if len(menu.channels) != 3 {
		t.Fatalf("duplicate channel kept: %+v", menu.channels)
	}
	if menu.channels[2].ID != 3 {
		t.Fatalf("new channel missing: %+v", menu.channels)
	}
	if !menu.hasMore || menu.lastID != 3 {
		t.Fatalf("cursor not advanced: hasMore=%v lastID=%d", menu.hasMore, menu.lastID)
	}
}

func TestBroadcastChannelListPaginationStopsWhenStuck(t *testing.T) {
	menu := NewBroadcastChannelListMenu(baseMenu{}, 0, 0)
	menu.fetch = func(_, _, _, _ int64) (ne.BroadcastChannelPage, _struct.ResCode) {
		// Same page and same cursor every time.
		return ne.BroadcastChannelPage{
			Channels:  []structs.BroadcastChannel{{ID: 1, Name: "A"}},
			HasMore:   true,
			LastID:    1,
			LastScore: 10,
		}, _struct.Success
	}

	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("first page failed: %v", code)
	}
	if !menu.hasMore {
		t.Fatal("first page should allow more")
	}
	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("second page failed: %v", code)
	}
	if menu.hasMore {
		t.Fatal("stuck cursor must stop pagination")
	}
	if len(menu.channels) != 1 {
		t.Fatalf("duplicate channel appended: %+v", menu.channels)
	}
}

func TestBroadcastChannelListPaginationStopsOnEmptyPage(t *testing.T) {
	menu := NewBroadcastChannelListMenu(baseMenu{}, 0, 0)
	menu.fetch = func(_, _, _, _ int64) (ne.BroadcastChannelPage, _struct.ResCode) {
		return ne.BroadcastChannelPage{HasMore: true, LastID: 0, LastScore: -1}, _struct.Success
	}
	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("load failed: %v", code)
	}
	if menu.hasMore {
		t.Fatal("empty page must stop pagination")
	}
}

func TestBroadcastChannelDetailMenusForUnavailableChannel(t *testing.T) {
	SetupI18n("zh")
	channel := &structs.BroadcastChannel{ID: 1069201, Name: "24小时资讯热点", RegionName: "网络台"}
	menu := NewBroadcastChannelDetailMenu(baseMenu{}, channel)
	menu.infoErr = "广播电台已下架"
	menu.info = structs.BroadcastChannelInfo{ID: channel.ID, ChannelName: channel.Name}

	menu.buildMenus()

	if len(menu.menus) != 2 {
		t.Fatalf("unexpected menu count: %d", len(menu.menus))
	}
	if menu.menus[0].Title != "广播电台已下架" {
		t.Fatalf("unavailable reason not shown: %+v", menu.menus[0])
	}
	if menu.menus[1].Title != model.T(MsgBroadcastSubscribe) {
		t.Fatalf("subscription action missing: %+v", menu.menus[1])
	}
	if _, ok := menu.liveSong(); ok {
		t.Fatal("unavailable channel must not yield a playable live song")
	}
}
