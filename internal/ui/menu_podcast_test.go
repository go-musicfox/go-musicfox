package ui

import (
	"testing"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestPodcastListPaginationDeduplicates(t *testing.T) {
	menu := NewPodcastListMenu(baseMenu{}, "3", "情感")
	pages := []ne.PodcastListPage{
		{Radios: []structs.DjRadio{{Id: 1}, {Id: 2}}, HasMore: true, Total: 3},
		{Radios: []structs.DjRadio{{Id: 2}, {Id: 3}}, HasMore: true, Total: 3},
	}
	menu.fetch = func(string, int, int) (ne.PodcastListPage, _struct.ResCode) {
		page := pages[0]
		pages = pages[1:]
		return page, _struct.Success
	}

	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("first page failed: %v", code)
	}
	if code := menu.loadNext(); code != _struct.Success {
		t.Fatalf("second page failed: %v", code)
	}
	if len(menu.radios) != 3 {
		t.Fatalf("duplicate podcast kept: %+v", menu.radios)
	}
	if menu.offset != 4 {
		t.Fatalf("offset must advance by returned items: %d", menu.offset)
	}
}

func TestPodcastListPaginationStopsOnDuplicatePage(t *testing.T) {
	menu := NewPodcastListMenu(baseMenu{}, "3", "情感")
	menu.fetch = func(string, int, int) (ne.PodcastListPage, _struct.ResCode) {
		return ne.PodcastListPage{Radios: []structs.DjRadio{{Id: 1}}, HasMore: true}, _struct.Success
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
		t.Fatal("duplicate-only page must stop pagination")
	}
	if len(menu.radios) != 1 {
		t.Fatalf("duplicate podcast appended: %+v", menu.radios)
	}
}

func TestPodcastRecommendLoadsOnceWithLimit(t *testing.T) {
	menu := NewPodcastRecommendMenu(baseMenu{})
	gotLimit := 0
	menu.fetch = func(limit int) ([]structs.DjRadio, _struct.ResCode) {
		gotLimit = limit
		return []structs.DjRadio{{Id: 1}, {Id: 2}}, _struct.Success
	}

	if code := menu.load(); code != _struct.Success {
		t.Fatalf("load failed: %v", code)
	}
	if gotLimit != podcastRecommendLimit {
		t.Fatalf("unexpected recommendation limit: %d", gotLimit)
	}
	if len(menu.radios) != 2 || len(menu.menus) != 2 {
		t.Fatalf("recommendations not applied: %+v", menu.radios)
	}
}
