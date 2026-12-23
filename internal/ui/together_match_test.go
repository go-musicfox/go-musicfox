package ui

import (
	"context"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/reporter"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/track"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/netease"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func newMatchTestApp(t *testing.T) (*model.App, *Netease, *CurPlaylist) {
	t.Helper()
	previous := util.GetGlobalCookieJar()
	jar, _ := cookiejar.New(nil)
	util.SetGlobalCookieJar(jar)
	t.Cleanup(func() { util.SetGlobalCookieJar(previous) })
	app, n := newTogetherUITestApp(t)
	n.player.netease = n
	songs := []structs.Song{{Id: 11, Name: "在播歌曲"}, {Id: 22, Name: "目标歌曲", Artists: []structs.Artist{{Name: "歌手乙"}}}}
	n.player.InitSongManager(0, songs)
	menu := NewCurPlaylist(newBaseMenu(n), songs)
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "歌曲列表"})
	app.Options().UnknownMsgHandler = n.PlaybackPageMsgHandle
	return app, n, menu
}

type roomStartupFetcher struct {
	rankPlaybackFetcher
	started, resume chan struct{}
}

func (f roomStartupFetcher) FetchPlayableInfo(ctx context.Context, id int64) (*netease.PlayableInfo, error) {
	close(f.started)
	<-f.resume
	return f.rankPlaybackFetcher.FetchPlayableInfo(ctx, id)
}

func TestTogetherMatchSearchLoading(t *testing.T) {
	// Playback writes a snapshot, so isolate the database from the user's queue.
	if root := os.Getenv("MUSICFOX_MATCH_TEST_ROOT"); root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTogetherMatchSearchLoading$", "-test.v", "-test.timeout=10s")
		cmd.Env = append(os.Environ(), "MUSICFOX_MATCH_TEST_ROOT="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("room startup: %v\n%s", err, out)
		}
		t.Log(string(out))
		return
	} else {
		apputils.SetupPureRoot(root)
	}
	storage.DBManager = &storage.LocalDBManager{}
	if _, err := storage.DBManager.GetDBFromCache(storage.PlayerSnapshot{}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []together.RoomKind{together.KindMulti, together.KindDouble} {
		t.Run(matchTitle(kind), func(t *testing.T) {
			var app *model.App
			var n *Netease
			if kind == together.KindMulti {
				app, n, _ = newMultiroomControlTestApp(t)
			} else {
				app, n = newTogetherUITestApp(t)
				n.player.netease = n
				n.player.Player = &multiroomControlAudio{}
				n.player.InitSongManager(0, []structs.Song{{Id: 1, Name: "房间歌曲"}})
				if _, ok := n.together.Resume(2); !ok {
					t.Fatal("missing double room")
				}
			}
			configs.AppConfig.Player.MaxPlayErrCount = 1
			n.player.reporter = reporter.NewService()
			n.search = NewSearchPage(n)
			n.search.wordsInput.SetValue("关键词")
			n.search.searchType = StSingleSong
			n.search.result = []structs.Song{{Id: 11, Name: "第一首"}, {Id: 22, Name: "目标歌曲"}}
			main := app.MustMain()
			menu := NewSearchResultMenu(newBaseMenu(n), StSingleSong)
			main.EnterMenu(menu, &model.MenuItem{Title: "搜索结果"})
			main.SetSelectedIndex(1)
			// Match completion starts the room loop before the UI switches pages.
			type matched struct{}
			app.Options().UnknownMsgHandler = func(msg tea.Msg, _ *model.App) (model.Page, tea.Cmd) {
				if _, ok := msg.(matched); ok {
					return n.openTogetherRoom()
				}
				return nil, nil
			}
			fetch := roomStartupFetcher{started: make(chan struct{}), resume: make(chan struct{})}
			n.trackManager = track.NewManager(track.WithFetcher(fetch), track.WithDownloadDir(t.TempDir()))
			done := make(chan struct{})
			go func() { defer close(done); n.player.StartPlay() }()
			<-fetch.started
			app.Update(matched{})
			close(fetch.resume)
			<-done
			if _, ok := app.CurPage().(*TogetherRoomPage); !ok {
				t.Fatal("match did not open the room")
			}
			app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			view := ansi.Strip(app.View().Content)
			t.Log(view)
			if main.CurMenu() != menu || main.SelectedIndex() != 1 || !strings.Contains(view, "目标歌曲") || strings.Contains(view, app.Options().LoadingText) {
				t.Fatal("returning from a matched room lost the search selection or left it loading")
			}
			// A later room sync must not overwrite or clear the menu's own progress.
			tips := model.NewMenuTips(main, nil)
			tips.DisplayTips("搜索下一页")
			defer tips.Recover()
			n.trackManager = track.NewManager(track.WithFetcher(rankPlaybackFetcher{}), track.WithDownloadDir(t.TempDir()))
			n.player.StartPlay()
			if !strings.Contains(ansi.Strip(app.View().Content), "搜索下一页") {
				t.Fatal("room sync cleared the search menu's own loading state")
			}
		})
	}
}

func TestTogetherMatchKeyboardAndCancellation(t *testing.T) {
	for _, key := range []string{"m", "M"} {
		for _, mode := range []string{"匹配双人一起听", "匹配多人一起听"} {
			t.Run(key+"/"+mode, func(t *testing.T) {
				app, n, menu := newMatchTestApp(t)
				main := app.MustMain()
				main.SetSelectedIndex(1)
				h := playbackEntryHandler(t, n, nil)
				h.KeyMsgHandle(tea.KeyPressMsg{Code: rune(key[0]), Text: key}, app)
				actions, ok := main.CurMenu().(*ActionMenu)
				if !ok {
					t.Fatalf("%s opened %T", key, main.CurMenu())
				}
				for i, item := range actions.MenuViews() {
					if strings.Contains(item.Title, "用这首歌"+mode) {
						main.SetSelectedIndex(i)
						app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
						app.Update(main.Msg())
						break
					}
				}
				match := n.match
				if match == nil || !app.HasPopup() || main.CurMenu() != menu || n.localPlaybackLocked() {
					t.Fatal("matching did not preserve the local menu and controls")
				}
				want := "在播歌曲"
				if key == "m" {
					want = "目标歌曲 - 歌手乙"
				}
				if match.title != want || n.player.CurSong().Id != 11 {
					t.Fatalf("%s targeted %q, current song %d", key, match.title, n.player.CurSong().Id)
				}
				for _, width := range []int{80, 34} {
					app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
					view := ansi.Strip(app.View().Content)
					if !strings.Contains(view, mode) || !strings.Contains(view, want) || !strings.Contains(view, "取消匹配") {
						t.Fatalf("missing match details:\n%s", view)
					}
					if width == 80 {
						t.Log("\n" + view)
					}
				}
				app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
				if app.HasPopup() || n.match != nil {
					t.Fatal("Escape did not cancel matching")
				}
				showConfirmPopup(app, "新弹窗", "保留", nil)
				app.Update(match.next())
				if !strings.Contains(ansi.Strip(app.View().Content), "新弹窗") || n.together.Active() || n.player.CurSong().Id != 11 {
					t.Fatal("late result took over the next popup or player")
				}
			})
		}
	}
}

func TestTogetherMatchContextUsesClickedRowAndCancelsByMouse(t *testing.T) {
	for _, mode := range []string{"匹配双人一起听", "匹配多人一起听"} {
		t.Run(mode, func(t *testing.T) {
			app, n, menu := newMatchTestApp(t)
			app.Update(tea.WindowSizeMsg{Width: 110, Height: 55})
			// The keyboard selection is deliberately a non-matchable resource.
			menu.songs[0].DirectURL = "https://example.invalid/live"
			x, y := frameworkTextPosition(t, app.View().Content, "目标歌曲")
			app.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
			x, y = frameworkTextPosition(t, app.View().Content, "用这首歌"+mode)
			app.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if n.match == nil || n.match.title != "目标歌曲 - 歌手乙" || !strings.Contains(ansi.Strip(app.View().Content), mode) {
				t.Fatalf("wrong right-click target:\n%s", ansi.Strip(app.View().Content))
			}
			x, y = frameworkTextPosition(t, app.View().Content, "取消匹配")
			app.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if app.HasPopup() || n.match != nil || n.together.Active() || app.MustMain().SelectedIndex() != 1 {
				t.Fatal("mouse cancellation did not return to clicked row")
			}
		})
	}
}

func TestTogetherMatchLoginAndFailureKeepSelection(t *testing.T) {
	app, n, menu := newMatchTestApp(t)
	n.login, n.coverRenderer = NewLoginPage(n), &CoverRenderer{}
	user := n.user
	n.user = nil
	var login model.Page
	for _, item := range menu.ContextMenuItems(app, 1) {
		if strings.HasPrefix(item.ID, "sel:") && strings.Contains(item.Label, "用这首歌匹配双人一起听") {
			login, _ = menu.ContextMenuAction(app, 1, item)
			break
		}
	}
	if login != n.login || n.login.AfterLogin == nil || n.match != nil {
		t.Fatal("missing login gate")
	}
	n.user = user
	app.MustMain().SetSelectedIndex(0)
	n.login.AfterLogin()
	if n.match == nil || n.match.kind != together.KindDouble || n.match.title != "目标歌曲 - 歌手乙" {
		t.Fatal("lost song or room kind during login")
	}
	var message string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { message = strings.ReplaceAll(c.Text, "\n", "") })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	select {
	case <-n.match.attempt.Done():
	case <-time.After(time.Second):
		t.Fatal("empty credentials did not end the attempt")
	}
	app.Update(n.match)
	if app.HasPopup() || n.match != nil || message != model.T(MsgTogetherNeedLogin) || n.player.CurSong().Id != 11 || len(n.player.Playlist()) != 2 {
		t.Fatalf("expired session replaced playback or lost error: %q", message)
	}
}

func TestTogetherMatchMenuAndUnsupportedResources(t *testing.T) {
	_, n, _ := newMatchTestApp(t)
	for _, song := range []structs.Song{{}, {Id: -1}, {Id: 7, UnMatched: true}, {Id: 8, DirectURL: "live"}, {Id: 9, DjRadioEpisodeId: 1}, {Id: 10, RSS: &structs.RSSRef{}}} {
		for _, item := range songActionsFor(n, song, true) {
			if strings.Contains(item.title.Title, "用这首歌匹配") {
				t.Fatalf("match offered for unsupported song: %+v", song)
			}
		}
	}
	for _, mode := range []string{"匹配双人一起听", "匹配多人一起听"} {
		t.Run(mode, func(t *testing.T) {
			app, n, _ := newMatchTestApp(t)
			menu := NewTogetherMenu(newBaseMenu(n))
			menu.buildMenus()
			for i, item := range menu.MenuViews() {
				if item.Title == mode {
					menu.Action(app, i)
					break
				}
			}
			if n.match == nil || n.match.title != "在播歌曲" || matchTitle(n.match.kind) != mode {
				t.Fatal("together menu did not use current track")
			}
			app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if n.match != nil || app.HasPopup() {
				t.Fatal("Enter did not activate cancel")
			}
		})
	}
}
