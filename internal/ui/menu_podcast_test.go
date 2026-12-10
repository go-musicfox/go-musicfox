package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/composer"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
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

func TestPodcastSubscriptionActionsFromListsAndCurrentEpisode(t *testing.T) {
	app, n := newFormPageTestApp(t)
	radio := structs.DjRadio{Id: 7, Name: "Podcast"}
	for _, menu := range []Menu{
		&PodcastRecommendMenu{baseMenu: newBaseMenu(n), radios: []structs.DjRadio{radio}, menus: []model.MenuItem{{Title: radio.Name}}},
		&PodcastListMenu{baseMenu: newBaseMenu(n), radios: []structs.DjRadio{radio}, menus: []model.MenuItem{{Title: radio.Name}}},
		&SearchResultMenu{baseMenu: newBaseMenu(n), result: []structs.Voicelist{{ID: 7, Name: "Podcast"}}, menus: []model.MenuItem{{Title: radio.Name}}},
	} {
		got, ok := podcastAt(menu, 0)
		if !ok || got.Id != radio.Id {
			t.Fatalf("podcast not resolved from %T: %+v", menu, got)
		}
		if _, ok := podcastAt(menu, -1); ok {
			t.Fatalf("negative index resolved in %T", menu)
		}
	}
	song := structs.Song{Id: 42, DjRadioEpisodeId: 99, DjRadio: radio}
	n.player = &Player{playlistManager: playlist.NewPlaylistManager()}
	if err := n.player.playlistManager.Initialize(0, []structs.Song{song}); err != nil {
		t.Fatal(err)
	}
	menu := NewDjRadioDetailMenu(newBaseMenu(n), radio.Id)
	menu.songs = []structs.Song{song}
	menu.menus = []model.MenuItem{{Title: "Episode"}}
	menu.fetch = func(*service.DjProgramService) (float64, []byte) {
		return 200, []byte(`{"code":200,"programs":[{"id":99,"mainSong":{"id":42},"radio":{"id":7,"name":"Podcast"}}],"count":1}`)
	}
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Podcast"})
	for _, selected := range []bool{true, false} {
		found := map[string]bool{}
		for _, action := range buildSongActions(n, selected) {
			for _, title := range []string{"收藏播客", "取消收藏播客", "下载口播文本"} {
				if strings.HasSuffix(action.title.Title, title) {
					found[title] = true
				}
			}
			if strings.Contains(action.title.Title, "专辑") || strings.Contains(action.title.Title, "歌手") || strings.Contains(action.title.Title, "喜欢") {
				t.Fatalf("podcast exposed music action: %s", action.title.Title)
			}
		}
		if len(found) != 3 {
			t.Fatalf("missing podcast actions (selected=%v): %+v", selected, found)
		}
	}
}

func TestPodcastSearchResultActionsExposePodcastOperations(t *testing.T) {
	app, n := newFormPageTestApp(t)
	n.search = NewSearchPage(n)
	cases := []struct {
		name       string
		searchType SearchType
		result     any
	}{
		{"voicelist", StVoicelist, []structs.Voicelist{{ID: 7, Name: "Podcast"}}},
		{"djradio", StRadio, []structs.DjRadio{{Id: 7, Name: "Podcast"}}},
	}
	for _, tc := range cases {
		n.search.searchType = tc.searchType
		n.search.result = tc.result
		n.search.wordsInput.SetValue("podcast")

		menu := NewSearchResultMenu(newBaseMenu(n), tc.searchType)
		app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "播客搜索"})
		if app.MustMain().CurMenu() != menu {
			t.Fatalf("%s: search result menu not entered: %T", tc.name, app.MustMain().CurMenu())
		}

		var titles []string
		for _, action := range actionItemsForMenu(n, menu.GetMenuKey(), false, 0) {
			titles = append(titles, action.title.Title)
		}
		joined := strings.Join(titles, "\n")
		for _, want := range []string{"收藏播客", "取消收藏播客"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("%s: missing %q in actions: %v", tc.name, want, titles)
			}
		}
		for _, unwanted := range []string{"所属专辑", "所属歌手", "收藏专辑", "收藏歌手", "歌单评论", "添加到喜欢"} {
			if strings.Contains(joined, unwanted) {
				t.Fatalf("%s: podcast search exposed %q: %v", tc.name, unwanted, titles)
			}
		}
	}
}

func TestPodcastSearchResultShareAndWebTargets(t *testing.T) {
	radio := structs.DjRadio{Id: 7, Name: "Podcast", PicUrl: "cover", Dj: structs.User{Nickname: "Host"}}
	cases := map[string]any{
		"voicelist": []structs.Voicelist{{ID: 7, Name: "Podcast", CoverURL: "cover", Creator: "Host"}},
		"djradio":   []structs.DjRadio{radio},
	}
	for name, result := range cases {
		menu := &SearchResultMenu{result: result}
		item := menu.ItemToShare(0)
		got, ok := item.(structs.DjRadio)
		if !ok || got.Id != radio.Id || got.Name != radio.Name || got.PicUrl != radio.PicUrl {
			t.Fatalf("%s: share item = %#v", name, item)
		}
		if url := webURLOfItem(got); url != "https://music.163.com/djradio?id=7" {
			t.Fatalf("%s: web url = %q", name, url)
		}
		text, err := composer.NewShareService().Share(got)
		if err != nil || !strings.Contains(text, "Podcast") || !strings.Contains(text, "Host") {
			t.Fatalf("%s: share text = %q, err = %v", name, text, err)
		}
		if menu.ItemToShare(1) != nil {
			t.Fatalf("%s: out-of-range item must not be shared", name)
		}
	}
}

func TestPodcastEpisodeWebTargets(t *testing.T) {
	episode := structs.Song{Id: 42, DjRadioEpisodeId: 99, DjRadio: structs.DjRadio{Id: 7}}
	menu := &DjRadioDetailMenu{songs: []structs.Song{episode}}
	if got, ok := selectedItem(menu, 0).(structs.Song); !ok || got.Id != episode.Id {
		t.Fatalf("selected item = %#v", selectedItem(menu, 0))
	}
	if url := webURLOfItem(selectedItem(menu, 0)); url != "https://music.163.com/m/program?id=99" {
		t.Fatalf("episode web url = %q", url)
	}
	if url := webURLOfItem(structs.Song{Id: 42}); url != "https://music.163.com/#/song?id=42" {
		t.Fatalf("song web url = %q", url)
	}
	if url := webURLOfItem(selectedItem(menu, 1)); url != "" {
		t.Fatalf("out-of-range url = %q", url)
	}
}

func TestPodcastProgramRequestsStayNewestFirstAcrossPages(t *testing.T) {
	menu := NewDjRadioDetailMenu(baseMenu{}, 7)
	menu.limit = 1
	var requests []service.DjProgramService
	menu.fetch = func(svc *service.DjProgramService) (float64, []byte) {
		requests = append(requests, *svc)
		if svc.Offset == "1" {
			return 200, []byte(`{"count":2,"programs":[{"id":2,"createTime":1700000000000,"mainSong":{"id":22}}]}`)
		}
		return 200, []byte(`{"count":2,"programs":[{"id":3,"createTime":1800000000000,"mainSong":{"id":33}}]}`)
	}
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok {
		t.Fatal("initial page failed")
	}
	if ok, _ := menu.BottomOutHook()(nil); !ok {
		t.Fatal("second page failed")
	}
	if len(menu.songs) != 2 || menu.songs[0].Id != 33 || menu.songs[1].Id != 22 {
		t.Fatalf("program order changed: %+v", menu.songs)
	}
	if ok, _ := menu.Reload(); !ok {
		t.Fatal("reload failed")
	}
	for i, offset := range []string{"0", "1", "0"} {
		if requests[i].Asc != "false" || requests[i].Offset != offset || requests[i].RID != "7" {
			t.Fatalf("request %d is not newest-first: %+v", i, requests[i])
		}
	}
}

func TestPodcastCollectionEntryAndRefresh(t *testing.T) {
	app, n := newFormPageTestApp(t)
	n.user = &structs.User{UserId: 1, Nickname: "Test"}
	entry := NewBroadcastMenu(newBaseMenu(n))
	found := false
	for i, item := range entry.MenuViews() {
		if item.Title == "我的播客收藏" {
			_, found = entry.SubMenu(app, i).(*DjSubListMenu)
		}
	}
	if !found {
		t.Fatal("podcast collection is not reachable from the broadcast menu")
	}
	calls := 0
	rankMenuNetwork(t, func(path string) string {
		if !strings.Contains(path, "/djradio/get/subed") {
			t.Fatalf("unexpected endpoint %s", path)
		}
		calls++
		if calls == 1 {
			return `{"code":200,"count":1,"djRadios":[{"id":7,"name":"Podcast"}]}`
		}
		return `{"code":200,"count":0,"djRadios":[]}`
	})
	menu := NewDjSubListMenu(newBaseMenu(n))
	if ok, _ := menu.BeforeEnterMenuHook()(app.MustMain()); !ok || len(menu.radios) != 1 || menu.total != 1 {
		t.Fatalf("collection not loaded: %+v", menu)
	}
	if menu.BottomOutHook() != nil {
		t.Fatal("short collection should not request more pages")
	}
	if ok, _ := menu.BeforeEnterMenuHook()(app.MustMain()); !ok || len(menu.radios) != 0 || len(menu.menus) != 0 {
		t.Fatalf("collection stayed stale after subscription change: %+v", menu)
	}
}

func TestPodcastCollectionPaginatesAndUnauthenticatedSubscribeDoesNotWrite(t *testing.T) {
	app, n := newFormPageTestApp(t)
	n.login = NewLoginPage(n)
	n.coverRenderer = &CoverRenderer{}
	calls := 0
	rankMenuNetwork(t, func(path string) string {
		calls++
		if !strings.Contains(path, "/djradio/get/subed") {
			t.Fatalf("unexpected write endpoint %s", path)
		}
		if calls == 1 {
			var radios []string
			for i := 1; i <= 50; i++ {
				radios = append(radios, fmt.Sprintf(`{"id":%d,"name":"Podcast%d"}`, i, i))
			}
			return `{"code":200,"count":51,"djRadios":[` + strings.Join(radios, ",") + `]}`
		}
		return `{"code":200,"count":51,"djRadios":[{"id":51,"name":"Last"}]}`
	})
	if page := subscribePodcast(n, structs.DjRadio{Id: 7}, true); page != n.login || calls != 0 {
		t.Fatalf("unauthenticated subscription performed a request: page=%T calls=%d", page, calls)
	}
	n.user = &structs.User{UserId: 1}
	menu := NewDjSubListMenu(newBaseMenu(n))
	if ok, _ := menu.BeforeEnterMenuHook()(app.MustMain()); !ok {
		t.Fatal("first collection page failed")
	}
	hook := menu.BottomOutHook()
	if hook == nil {
		t.Fatal("full first collection page stopped early")
	}
	if ok, _ := hook(app.MustMain()); !ok || len(menu.radios) != 51 || menu.radios[50].Id != 51 || menu.offset != 51 || calls != 2 {
		t.Fatalf("collection pagination failed: count=%d offset=%d calls=%d", len(menu.radios), menu.offset, calls)
	}
	if menu.BottomOutHook() != nil {
		t.Fatal("collection did not stop at total")
	}
}
