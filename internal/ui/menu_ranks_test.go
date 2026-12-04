package ui

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

type rankMenuTransport func(*http.Request) (*http.Response, error)

func (f rankMenuTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func rankMenuNetwork(t *testing.T, respond func(string) string) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = rankMenuTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(respond(r.URL.Path))), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func rankMenuDetail(count int) string {
	ids := make([]string, count)
	for i := range ids {
		ids[i] = fmt.Sprintf(`{"id":%d}`, i+1)
	}
	return `{"code":200,"playlist":{"id":19723756,"name":"飙升榜","trackIds":[` + strings.Join(ids, ",") + `]}}`
}

func rankMenuSongs(first, last int) string {
	var songs []string
	for i := last; i >= first; i-- {
		songs = append(songs, fmt.Sprintf(`{"id":%d,"name":"榜单歌曲%02d","dt":180000,"ar":[{"id":2,"name":"歌手"}],"al":{"id":3,"name":"专辑"}}`, i, i))
	}
	return `{"code":200,"songs":[` + strings.Join(songs, ",") + `]}`
}

func TestRankMenuPaginationAndLegacyActions(t *testing.T) {
	app, n := newFormPageTestApp(t)
	locale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(locale) })
	calls := 0
	rankMenuNetwork(t, func(path string) string {
		switch {
		case strings.Contains(path, "/toplist/detail/v2"):
			return `{"code":200,"data":[{"name":"官方榜","list":[{"id":19723756,"name":"飙升榜","updateFrequency":"每天更新"}]}]}`
		case strings.Contains(path, "/playlist/"):
			return rankMenuDetail(51)
		case strings.Contains(path, "/song/detail"):
			calls++
			if calls == 1 {
				return rankMenuSongs(1, 50)
			}
			return rankMenuSongs(51, 51)
		default:
			t.Fatalf("unexpected endpoint %q", path)
			return ""
		}
	})
	ranks := NewRanksMenu(newBaseMenu(n))
	main := app.MustMain()
	main.EnterMenu(ranks, &model.MenuItem{Title: "排行榜"})
	if main.CurMenu() != ranks || ranks.MenuViews()[0].Subtitle != "[每天更新]" {
		t.Fatalf("rank list not entered: %T %+v", main.CurMenu(), ranks.MenuViews())
	}
	if ranks.SubMenu(app, -1) != nil || ranks.SubMenu(app, 1) != nil {
		t.Fatal("out-of-range rank selection must not open a menu")
	}
	main.EnterMenu(nil, nil)
	menu, ok := main.CurMenu().(*PlaylistDetailMenu)
	if !ok || menu.PlaylistId() != 19723756 || !menu.IsPlayable() || menu.GetMenuKey() != "playlist_detail_19723756" {
		t.Fatalf("rank lost playlist behavior: %T", main.CurMenu())
	}
	if len(menu.Songs()) != 50 || menu.Songs()[0].Id != 1 || menu.Songs()[49].Id != 50 {
		t.Fatalf("first page is not in rank order: %+v", menu.Songs())
	}
	view := ansi.Strip(main.View(app))
	if !strings.Contains(view, "飙升榜") || !strings.Contains(view, "榜单歌曲01") {
		t.Fatalf("rank detail did not render title and songs:\n%s", view)
	}
	foundComment := false
	for _, action := range actionItemsForMenu(n, menu.GetMenuKey(), false, 0) {
		if strings.Contains(action.title.Title, model.T(MsgCommentOpenPlaylist)) {
			foundComment = true
		}
	}
	if !foundComment {
		t.Fatal("rank detail lost playlist comments")
	}
	t.Log("FIRST PAGE\n" + view)
	for range 50 {
		_, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if len(menu.Songs()) != 51 || menu.Songs()[50].Id != 51 || menu.BottomOutHook() != nil || calls != 2 {
		t.Fatalf("keyboard pagination failed: songs=%d requests=%d more=%v", len(menu.Songs()), calls, menu.BottomOutHook() != nil)
	}
	t.Log("LAST PAGE\n" + ansi.Strip(main.View(app)))
	main.BackMenu()
	if main.CurMenu() != ranks || main.MenuTitle().Title != "排行榜" {
		t.Fatal("back navigation did not restore the rank list")
	}
}

func TestRankMenuPaginationFailureRetriesWithoutReplacingSongs(t *testing.T) {
	_, n := newFormPageTestApp(t)
	calls := 0
	failRefresh := false
	rankMenuNetwork(t, func(path string) string {
		if strings.Contains(path, "/playlist/") {
			if failRefresh {
				return `{"code":500}`
			}
			return rankMenuDetail(51)
		}
		calls++
		switch calls {
		case 1:
			return rankMenuSongs(1, 50)
		case 2:
			return `{"code":500}`
		default:
			return rankMenuSongs(51, 51)
		}
	})
	menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok {
		t.Fatal("first page failed")
	}
	if ok, _ := menu.BottomOutHook()(nil); ok || menu.rank.offset != 50 || len(menu.Songs()) != 50 {
		t.Fatal("failed next page modified the existing list or cursor")
	}
	if ok, _ := menu.BottomOutHook()(nil); !ok || len(menu.Songs()) != 51 || menu.Songs()[50].Id != 51 {
		t.Fatal("failed next page could not be retried")
	}
	before := append([]structs.Song(nil), menu.Songs()...)
	failRefresh = true
	if ok, _ := menu.BeforeEnterMenuHook()(nil); ok || !reflect.DeepEqual(menu.Songs(), before) || menu.rank.offset != 51 {
		t.Fatal("failed refresh discarded the last successfully loaded snapshot")
	}
}

func TestRankMenuSkipsUnavailablePageAndHandlesEmptyRank(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprint(empty), func(t *testing.T) {
			_, n := newFormPageTestApp(t)
			calls := 0
			rankMenuNetwork(t, func(path string) string {
				if strings.Contains(path, "/playlist/") {
					if empty {
						return rankMenuDetail(0)
					}
					return rankMenuDetail(51)
				}
				calls++
				if calls == 1 {
					return `{"code":200,"songs":[]}`
				}
				return rankMenuSongs(51, 51)
			})
			menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
			if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok || menu.BottomOutHook() != nil {
				t.Fatal("rank did not reach its final page")
			}
			if empty {
				if len(menu.Songs()) != 0 || calls != 0 {
					t.Fatal("empty rank requested song details")
				}
			} else if len(menu.Songs()) != 1 || menu.Songs()[0].Id != 51 || calls != 2 {
				t.Fatal("unavailable first page hid later available songs")
			}
		})
	}
}

func TestRankMenuRefreshReplacesSnapshot(t *testing.T) {
	_, n := newFormPageTestApp(t)
	refreshed := false
	rankMenuNetwork(t, func(path string) string {
		if strings.Contains(path, "/playlist/") {
			if refreshed {
				return `{"code":200,"playlist":{"id":19723756,"name":"飙升榜","trackIds":[{"id":99}]}}`
			}
			return rankMenuDetail(51)
		}
		if refreshed {
			return rankMenuSongs(99, 99)
		}
		return rankMenuSongs(1, 50)
	})
	menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok {
		t.Fatal("first page failed")
	}
	refreshed = true
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok || len(menu.Songs()) != 1 || menu.Songs()[0].Id != 99 || menu.BottomOutHook() != nil {
		t.Fatal("refresh did not replace songs and pagination with the new rank snapshot")
	}
}

func TestRankMenuLeavesOrdinaryPlaylistLoadingUnchanged(t *testing.T) {
	_, n := newFormPageTestApp(t)
	rankMenuNetwork(t, func(path string) string {
		if !strings.Contains(path, "/playlist/") || strings.Contains(path, "/v4/") {
			t.Fatalf("ordinary playlist used a rank endpoint: %s", path)
		}
		return `{"code":200,"playlist":{"id":7,"trackIds":[{"id":1},{"id":2}],"tracks":[{"id":1,"name":"Original playlist song"}]}}`
	})
	menu := NewPlaylistDetailMenu(newBaseMenu(n), 7)
	if ok, _ := menu.BeforeEnterMenuHook()(nil); !ok || len(menu.Songs()) != 1 || menu.Songs()[0].Name != "Original playlist song" || menu.BottomOutHook() != nil {
		t.Fatal("ordinary playlist no longer uses its existing song loading behavior")
	}
}
