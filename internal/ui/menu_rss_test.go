package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestRSSSongsToFeedSong(t *testing.T) {
	SetupI18n("zh")
	feed := rss.Feed{
		Title: "Example Show",
		Image: "https://example.com/cover.jpg",
		Episodes: []rss.Episode{{
			GUID:          "ep-1",
			Title:         "Episode One",
			Link:          "https://example.com/episodes/1",
			PublishedAt:   time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
			Duration:      90 * time.Second,
			EnclosureURL:  "https://example.com/audio/ep1.m4a",
			EnclosureType: "audio/mp4",
			Transcripts: []rss.Transcript{{
				URL:      "https://example.com/ep1.vtt",
				Type:     "text/vtt",
				Language: "en",
			}},
			ChaptersURL:  "https://example.com/ep1.chapters.json",
			ChaptersType: "application/json+chapters",
			SimpleChapters: []rss.Chapter{{
				StartTime: 5,
				Title:     "Intro",
			}},
		}},
	}
	songs := rssSongsFromFeed("https://example.com/feed.xml", feed, "Fallback")
	if len(songs) != 1 {
		t.Fatalf("songs = %d", len(songs))
	}
	song := songs[0]
	if song.Id >= 0 || song.Name != "Episode One" || song.Duration != 90*time.Second {
		t.Fatalf("unexpected song: %+v", song)
	}
	if song.RSS == nil || song.RSS.FeedURL != "https://example.com/feed.xml" || song.RSS.GUID != "ep-1" || song.RSS.Format != audioformat.M4A {
		t.Fatalf("unexpected RSS ref: %+v", song.RSS)
	}
	if len(song.RSS.Transcripts) != 1 || song.RSS.Transcripts[0].URL != "https://example.com/ep1.vtt" ||
		song.RSS.ChaptersURL != "https://example.com/ep1.chapters.json" || len(song.RSS.SimpleChapters) != 1 {
		t.Fatalf("unexpected RSS content metadata: %+v", song.RSS)
	}
	if song.Album.Name != "Example Show" || song.PicUrl != "https://example.com/cover.jpg" || song.Artists[0].Name != "Example Show" {
		t.Fatalf("unexpected metadata: %+v", song)
	}
	if song.PublishTime == 0 {
		t.Fatal("publish time was not copied")
	}
}

func TestRSSMenuMarksUnsupportedFormat(t *testing.T) {
	SetupI18n("zh")
	previous := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Player.Engine = types.BeepPlayer
	t.Cleanup(func() { configs.AppConfig = previous })

	song := structsSongForRSS("m4a", "ep-1")
	menus := rssEpisodeMenuItems([]structs.Song{song})
	if len(menus) != 1 {
		t.Fatalf("menus = %d", len(menus))
	}
	if !strings.Contains(menus[0].Subtitle, "m4a") || !strings.Contains(menus[0].Subtitle, model.T(MsgRSSUnsupportedTag)) {
		t.Fatalf("unexpected subtitle: %q", menus[0].Subtitle)
	}
	if !rssFormatUnsupported(audioformat.M4A) {
		t.Fatal("beep must reject m4a")
	}
	configs.AppConfig.Player.Engine = types.OsxPlayer
	if rssFormatUnsupported(audioformat.M4A) {
		t.Fatal("osx must support m4a")
	}
	if rssFormatUnsupported(audioformat.Unknown) {
		t.Fatal("unknown format must not be blocked")
	}
}

func structsSongForRSS(format, guid string) structs.Song {
	return structs.Song{
		Id:   -1,
		Name: "Episode",
		RSS:  &structs.RSSRef{FeedURL: "https://example.com/feed.xml", GUID: guid, Format: format},
	}
}

func TestRSSAddPageRenders(t *testing.T) {
	SetupI18n("zh")
	app, n := newFormPageTestApp(t)
	page := NewRSSAddPage(n)
	view := page.View(app)
	if view == "" || len(view) == 0 {
		t.Fatal("RSS add page rendered empty")
	}
}

func TestBroadcastMenuIncludesRSS(t *testing.T) {
	SetupI18n("zh")
	menu := NewBroadcastMenu(newBaseMenu(&Netease{}))
	for i, item := range menu.MenuViews() {
		if item.Title != model.T(MsgRSSMenuTitle) {
			continue
		}
		if _, ok := menu.SubMenu(nil, i).(*RSSSubscriptionMenu); !ok {
			t.Fatalf("RSS entry points to %T", menu.SubMenu(nil, i))
		}
		return
	}
	t.Fatal("RSS entry missing from broadcast menu")
}

func TestRSSSubscriptionMenuContextAndSubMenu(t *testing.T) {
	SetupI18n("zh")
	menu := NewRSSSubscriptionMenu(newBaseMenu(&Netease{}))
	menu.subs = []configs.RSSSubscription{{URL: "https://example.com/feed.xml", Title: "Show"}}

	items := menu.ContextMenuItems(nil, 0)
	if len(items) != 2 || items[0].ID != "rss:refresh" || items[1].ID != "rss:delete" {
		t.Fatalf("unexpected context items: %+v", items)
	}
	feed, ok := menu.SubMenu(nil, 0).(*RSSFeedMenu)
	if !ok || feed.sub.URL != "https://example.com/feed.xml" {
		t.Fatalf("unexpected feed submenu: %#v", menu.SubMenu(nil, 0))
	}
	views := menu.MenuViews()
	if len(views) != 2 || views[1].Title != model.T(MsgRSSAdd) {
		t.Fatalf("add entry must be last: %+v", views)
	}
}

func TestRSSAddPageMouseInteraction(t *testing.T) {
	SetupI18n("zh")
	app, n := newFormPageTestApp(t)
	page := NewRSSAddPage(n)
	_ = page.View(app)

	if page.inputRowY == 0 || page.submitRowY == 0 {
		t.Fatalf("layout rows not recorded: input=%d submit=%d", page.inputRowY, page.submitRowY)
	}
	_, cmd := page.Update(tea.MouseMotionMsg{X: page.inputStartX, Y: page.inputRowY - 1}, app)
	if !page.hoveredInput || page.mousePointer != "text" || cmd == nil {
		t.Fatalf("input hover not handled: hover=%v pointer=%q cmd=%v", page.hoveredInput, page.mousePointer, cmd)
	}
	_, _ = page.Update(tea.MouseClickMsg{X: page.inputStartX, Y: page.inputRowY - 1, Button: tea.MouseLeft}, app)
	if !page.input.Focused() {
		t.Fatal("click must focus the input")
	}

	_, _ = page.Update(tea.MouseMotionMsg{X: page.submitStartX, Y: page.submitRowY - 1}, app)
	if !page.hoveredSubmit || page.mousePointer != "pointer" {
		t.Fatalf("submit hover not handled: hover=%v pointer=%q", page.hoveredSubmit, page.mousePointer)
	}

	page.input.SetValue("")
	_, _ = page.Update(tea.MouseClickMsg{X: page.submitStartX, Y: page.submitRowY - 1, Button: tea.MouseLeft}, app)
	if page.tips == "" {
		t.Fatal("submit click must run validation")
	}

	if page.backBtnEndX > page.backBtnStartX {
		_, _ = page.Update(tea.MouseMotionMsg{X: page.backBtnStartX, Y: page.backBtnRowY - 1}, app)
		if !page.backBtnHovered || page.mousePointer != "pointer" {
			t.Fatalf("back hover not handled: hover=%v pointer=%q", page.backBtnHovered, page.mousePointer)
		}
		_, _ = page.Update(tea.MouseClickMsg{X: page.backBtnStartX, Y: page.backBtnRowY - 1, Button: tea.MouseLeft}, app)
		if page.tips != "" {
			t.Fatal("back click must clear tips")
		}
	}
}

func TestRSSSubscriptionRefreshIsAsync(t *testing.T) {
	SetupI18n("zh")
	app, n := newFormPageTestApp(t)
	menu := NewRSSSubscriptionMenu(newBaseMenu(n))
	menu.subs = []configs.RSSSubscription{{URL: "https://example.com/feed.xml", Title: "Old"}}

	_, cmd := menu.ContextMenuAction(app, 0, model.ContextMenuItem{ID: "rss:refresh"})
	if cmd == nil {
		t.Fatal("refresh must return an async command")
	}
	if !menu.refreshing["https://example.com/feed.xml"] {
		t.Fatal("refresh state was not marked")
	}
	items := menu.ContextMenuItems(app, 0)
	if len(items) == 0 || !items[0].Disabled {
		t.Fatalf("refresh action must be disabled while running: %+v", items)
	}

	n.handleRSSSubscriptionRefresh(rssSubscriptionRefreshMsg{
		menu:    menu,
		feedURL: "https://example.com/feed.xml",
		updated: configs.RSSSubscription{URL: "https://example.com/feed.xml", Title: "New"},
	}, app)
	if menu.refreshing["https://example.com/feed.xml"] {
		t.Fatal("refresh state was not cleared")
	}
	if menu.subs[0].Title != "New" {
		t.Fatalf("subscription not updated: %+v", menu.subs[0])
	}
}

func TestUserCollectionIncludesRSSPodcasts(t *testing.T) {
	SetupI18n("zh")
	menu := NewUserCollectionMenu(newBaseMenu(&Netease{}))
	for i, item := range menu.MenuViews() {
		if item.Title != "RSS 播客" {
			continue
		}
		rssMenu, ok := menu.SubMenu(nil, i).(*RSSSubscriptionMenu)
		if !ok {
			t.Fatalf("unexpected RSS collection menu: %#v", menu.SubMenu(nil, i))
		}
		views := rssMenu.MenuViews()
		if len(views) != 1 || views[0].Title != model.T(MsgRSSAdd) {
			t.Fatalf("unexpected empty collection view: %+v", views)
		}
		return
	}
	t.Fatal("RSS podcast entry missing from user collection")
}

func TestRSSFeedRefreshIsAsync(t *testing.T) {
	SetupI18n("zh")
	app, n := newFormPageTestApp(t)
	sub := configs.RSSSubscription{URL: "https://example.com/feed.xml", Title: "Old"}
	menu := NewRSSFeedMenu(newBaseMenu(n), sub)
	menu.songs = []structs.Song{{Id: -1, Name: "Episode"}}

	_, cmd := menu.ContextMenuAction(app, 0, model.ContextMenuItem{ID: "rss:refresh"})
	if cmd == nil || !menu.refreshing {
		t.Fatalf("feed refresh must be async: cmd=%v refreshing=%v", cmd, menu.refreshing)
	}
	if items := menu.ContextMenuItems(app, 0); len(items) == 0 || !items[0].Disabled {
		t.Fatalf("feed refresh must be disabled while running: %+v", items)
	}

	n.handleRSSFeedRefresh(rssFeedRefreshMsg{
		menu:    menu,
		feed:    rss.Feed{Title: "New"},
		updated: configs.RSSSubscription{URL: sub.URL, Title: "New"},
	}, app)
	if menu.refreshing {
		t.Fatal("feed refresh state was not cleared")
	}
	if menu.sub.Title != "New" {
		t.Fatalf("feed metadata not updated: %+v", menu.sub)
	}
}

func TestRSSContentActionsAndTranscriptPreference(t *testing.T) {
	SetupI18n("zh")
	transcript, ok := preferredRSSTranscript([]structs.RSSTranscript{
		{URL: "https://example.com/a.html", Type: "text/html"},
		{URL: "https://example.com/a.vtt", Type: "text/vtt"},
		{URL: "https://example.com/a.txt", Type: "text/plain"},
	})
	if !ok || transcript.URL != "https://example.com/a.txt" {
		t.Fatalf("unexpected preferred transcript: %+v ok=%v", transcript, ok)
	}

	song := structsSongForRSS("mp3", "ep")
	song.Name = "Episode"
	song.RSS.Transcripts = []structs.RSSTranscript{{URL: "https://example.com/a.txt", Type: "text/plain"}}
	song.RSS.SimpleChapters = []structs.RSSChapter{{StartTime: 1, Title: "Intro"}}
	items := buildRSSSongActions(&Netease{}, song, false)
	titles := make([]string, 0, len(items))
	for _, item := range items {
		titles = append(titles, item.title.Title)
	}
	joined := strings.Join(titles, "\n")
	if !strings.Contains(joined, model.T(MsgRSSTranscriptTitle)) || !strings.Contains(joined, model.T(MsgRSSChaptersTitle)) {
		t.Fatalf("content actions missing: %v", titles)
	}
}

func TestRSSContentPageShowsLoading(t *testing.T) {
	SetupI18n("zh")
	app, n := newFormPageTestApp(t)
	song := structsSongForRSS("mp3", "ep")
	page := NewRSSTranscriptPage(n, song, structs.RSSTranscript{URL: "https://example.com/a.txt", Type: "text/plain"})
	_ = page.View(app)
	next, cmd := page.Update(rssContentStartMsg{}, app)
	if next != page || !page.loading || cmd == nil {
		t.Fatalf("content page did not enter loading: next=%T loading=%v cmd=%v", next, page.loading, cmd)
	}
	if view := page.View(app); !strings.Contains(view, model.T(MsgRSSContentLoading)) {
		t.Fatalf("content loading prompt missing: %q", view)
	}
}
