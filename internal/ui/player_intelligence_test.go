package ui

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	audio "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/reporter"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func newIntelligenceTestApp(t *testing.T, userID int64) (*model.App, *Netease, *rankPlaybackAudio) {
	t.Helper()
	app, n := newFormPageTestApp(t)
	n.user = &structs.User{UserId: userID, MyLikePlaylistID: 42}
	n.login = NewLoginPage(n)
	n.coverRenderer = &CoverRenderer{}
	engine := &rankPlaybackAudio{}
	dir := t.TempDir()
	n.trackManager = track.NewManager(track.WithFetcher(rankPlaybackFetcher{}), track.WithDownloadDir(dir), track.WithDownloadLyricDir(dir))
	n.player = &Player{netease: n, Player: engine, playlistManager: playlist.NewPlaylistManager(), reporter: reporter.NewService()}
	configs.AppConfig.Player.MaxPlayErrCount = 1
	previousLocale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(previousLocale) })
	return app, n, engine
}

func pressIntelligence(app *model.App, n *Netease) model.Page {
	h := &EventHandler{netease: n, keyToOperateMap: map[string]keybindings.OperateType{"P": keybindings.OpIntelligence}}
	_, page, _ := h.KeyMsgHandle(tea.KeyPressMsg{Code: 'P', Text: "P"}, app)
	return page
}

// Isolate the playback snapshot database from the user's files.
func TestIntelligence(t *testing.T) {
	root := os.Getenv("MUSICFOX_INTELLIGENCE_TEST_ROOT")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestIntelligence$", "-test.v")
		cmd.Env = append(os.Environ(), "MUSICFOX_INTELLIGENCE_TEST_ROOT="+t.TempDir())
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("intelligence tests failed: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	apputils.SetupPureRoot(root)
	storage.DBManager = &storage.LocalDBManager{}
	if _, err := storage.DBManager.GetDBFromCache(storage.PlayerSnapshot{}); err != nil {
		t.Fatal(err)
	}

	for i, menu := range []string{"main menu", "unrelated playlist"} {
		t.Run(menu, func(t *testing.T) {
			app, n, engine := newIntelligenceTestApp(t, int64(101+i))
			likes, details, recommendations := 0, 0, 0
			rankMenuNetwork(t, func(path string) string {
				switch {
				case strings.HasSuffix(path, "/playlist/detail"):
					return `{"code":200,"playlist":{"tracks":[{"id":77,"name":"Unrelated selected song"}]}}`
				case strings.HasSuffix(path, "/song/like/get"):
					likes++
					return `{"code":200,"ids":[11]}`
				case strings.Contains(path, "/song/detail"):
					details++
					return rankMenuSongs(11, 11)
				case strings.HasSuffix(path, "/playmode/intelligence/list"):
					recommendations++
					return `{"code":200,"data":[{"songInfo":{"id":22,"name":"Recommendation"}}]}`
				default:
					t.Fatalf("unexpected request: %s", path)
					return ""
				}
			})
			if i == 1 {
				// A populated favorites cache must bypass the refresh request.
				likelist.RefreshLikeList(n.user.UserId)
				likes = 0
				m := NewPlaylistDetailMenu(newBaseMenu(n), 999)
				app.MustMain().EnterMenu(m, &model.MenuItem{Title: "Other playlist"})
				if app.MustMain().CurMenu() != m {
					t.Fatal("unrelated playlist did not open")
				}
			}
			if page := pressIntelligence(app, n); page != nil {
				t.Fatalf("unexpected page: %T", page)
			}
			queue := n.player.Playlist()
			if len(queue) != 2 || queue[0].Id != 11 || queue[1].Id != 22 || n.player.Mode() != types.PmIntelligent || engine.pauses != 1 {
				t.Fatalf("mode=%v queue=%+v pauses=%d", n.player.Mode(), queue, engine.pauses)
			}
			if likes != 1-i || details != 1 || recommendations != 1 {
				t.Fatalf("requests: likes=%d details=%d recommendations=%d", likes, details, recommendations)
			}
		})
	}

	t.Run("liked playlist selection seeds heartbeat", func(t *testing.T) {
		app, n, engine := newIntelligenceTestApp(t, 401)
		rankMenuNetwork(t, func(path string) string {
			switch {
			case strings.HasSuffix(path, "/song/like/get"):
				return `{"code":200,"ids":[11,55]}`
			case strings.HasSuffix(path, "/playlist/detail"):
				return `{"code":200,"playlist":{"tracks":[{"id":33,"name":"Selected"},{"id":34,"name":"Other"}]}}`
			case strings.HasSuffix(path, "/playmode/intelligence/list"):
				return `{"code":200,"data":[{"songInfo":{"id":44,"name":"Recommendation"}}]}`
			default:
				t.Fatalf("unexpected request: %s", path)
				return ""
			}
		})
		likelist.RefreshLikeList(n.user.UserId)
		engine.music = audio.URLMusic{Song: structs.Song{Id: 55, Name: "Playing liked"}}
		m := NewPlaylistDetailMenu(newBaseMenu(n), 42)
		app.MustMain().EnterMenu(m, &model.MenuItem{Title: "Favorites"})
		if app.MustMain().CurMenu() != m || len(m.Songs()) < 2 {
			t.Fatalf("favorites menu did not open: songs=%+v", m.Songs())
		}
		app.MustMain().SetSelectedIndex(1)
		if page := pressIntelligence(app, n); page != nil {
			t.Fatalf("unexpected page: %T", page)
		}
		queue := n.player.Playlist()
		if len(queue) != 2 || queue[0].Id != 34 || queue[1].Id != 44 || n.player.Mode() != types.PmIntelligent || engine.pauses != 1 || engine.resumes != 0 {
			t.Fatalf("mode=%v queue=%+v pauses=%d resumes=%d", n.player.Mode(), queue, engine.pauses, engine.resumes)
		}
	})

	t.Run("playing liked song keeps progress", func(t *testing.T) {
		app, n, engine := newIntelligenceTestApp(t, 402)
		rankMenuNetwork(t, func(path string) string {
			switch {
			case strings.HasSuffix(path, "/song/like/get"):
				return `{"code":200,"ids":[55]}`
			case strings.HasSuffix(path, "/playmode/intelligence/list"):
				return `{"code":200,"data":[{"songInfo":{"id":66,"name":"Recommendation"}}]}`
			default:
				t.Fatalf("unexpected request: %s", path)
				return ""
			}
		})
		likelist.RefreshLikeList(n.user.UserId)
		engine.music = audio.URLMusic{Song: structs.Song{Id: 55, Name: "Playing liked"}}
		if page := pressIntelligence(app, n); page != nil {
			t.Fatalf("unexpected page: %T", page)
		}
		queue := n.player.Playlist()
		if len(queue) != 2 || queue[0].Id != 55 || queue[1].Id != 66 || n.player.Mode() != types.PmIntelligent || n.player.CurSongIndex() != 0 || engine.pauses != 0 || engine.resumes != 0 {
			t.Fatalf("mode=%v index=%d queue=%+v pauses=%d resumes=%d", n.player.Mode(), n.player.CurSongIndex(), queue, engine.pauses, engine.resumes)
		}
	})

	t.Run("paused seed falls back to random favorite", func(t *testing.T) {
		app, n, engine := newIntelligenceTestApp(t, 403)
		rankMenuNetwork(t, func(path string) string {
			switch {
			case strings.HasSuffix(path, "/song/like/get"):
				return `{"code":200,"ids":[55]}`
			case strings.Contains(path, "/song/detail"):
				return rankMenuSongs(55, 55)
			case strings.HasSuffix(path, "/playmode/intelligence/list"):
				return `{"code":200,"data":[{"songInfo":{"id":66,"name":"Recommendation"}}]}`
			default:
				t.Fatalf("unexpected request: %s", path)
				return ""
			}
		})
		likelist.RefreshLikeList(n.user.UserId)
		engine.music = audio.URLMusic{Song: structs.Song{Id: 55, Name: "Paused liked"}}
		engine.state = types.Paused
		if page := pressIntelligence(app, n); page != nil {
			t.Fatalf("unexpected page: %T", page)
		}
		queue := n.player.Playlist()
		if len(queue) != 2 || queue[0].Id != 55 || n.player.Mode() != types.PmIntelligent || engine.pauses != 1 || engine.resumes != 0 {
			t.Fatalf("mode=%v queue=%+v pauses=%d resumes=%d", n.player.Mode(), queue, engine.pauses, engine.resumes)
		}
	})

	t.Run("unliked playing song uses random favorite", func(t *testing.T) {
		app, n, engine := newIntelligenceTestApp(t, 404)
		rankMenuNetwork(t, func(path string) string {
			switch {
			case strings.HasSuffix(path, "/song/like/get"):
				return `{"code":200,"ids":[11]}`
			case strings.Contains(path, "/song/detail"):
				return rankMenuSongs(11, 11)
			case strings.HasSuffix(path, "/playmode/intelligence/list"):
				return `{"code":200,"data":[{"songInfo":{"id":22,"name":"Recommendation"}}]}`
			default:
				t.Fatalf("unexpected request: %s", path)
				return ""
			}
		})
		likelist.RefreshLikeList(n.user.UserId)
		engine.music = audio.URLMusic{Song: structs.Song{Id: 77, Name: "Playing unliked"}}
		if page := pressIntelligence(app, n); page != nil {
			t.Fatalf("unexpected page: %T", page)
		}
		queue := n.player.Playlist()
		if len(queue) != 2 || queue[0].Id != 11 || queue[1].Id != 22 || n.player.Mode() != types.PmIntelligent || engine.pauses != 1 {
			t.Fatalf("mode=%v queue=%+v pauses=%d", n.player.Mode(), queue, engine.pauses)
		}
	})

	for _, manual := range []bool{false, true} {
		name := "automatic continuation"
		if manual {
			name = "manual continuation"
		}
		t.Run(name, func(t *testing.T) {
			_, n, engine := newIntelligenceTestApp(t, 301)
			p := n.player
			p.SetMode(types.PmIntelligent)
			p.InitSongManager(0, []structs.Song{{Id: 11}, {Id: 22}})
			recommendations := 0
			rankMenuNetwork(t, func(path string) string {
				switch {
				case strings.HasSuffix(path, "/song/like/get"):
					return `{"code":200,"ids":[11]}`
				case strings.HasSuffix(path, "/playmode/intelligence/list"):
					recommendations++
					if recommendations == 1 {
						return `{"code":200,"data":[{"songInfo":{"id":33}},{"songInfo":{"id":44}}]}`
					}
					return `{"code":200,"data":[{"songInfo":{"id":55}}]}`
				default:
					t.Fatalf("unexpected request: %s", path)
					return ""
				}
			})
			p.NextSong(manual)
			if p.CurSong().Id != 22 || recommendations != 0 {
				t.Fatalf("requested recommendations before queue end: song=%d requests=%d", p.CurSong().Id, recommendations)
			}
			for _, id := range []int64{33, 44, 55} {
				p.NextSong(manual)
				if p.CurSong().Id != id {
					t.Fatalf("next song=%d, want %d", p.CurSong().Id, id)
				}
			}
			var ids []int64
			for _, song := range p.Playlist() {
				ids = append(ids, song.Id)
			}
			if !reflect.DeepEqual(ids, []int64{11, 22, 33, 44, 55}) || p.Mode() != types.PmIntelligent || recommendations != 2 || engine.pauses != 4 {
				t.Fatalf("continuation mode=%v queue=%v requests=%d pauses=%d", p.Mode(), ids, recommendations, engine.pauses)
			}
		})
	}

	for i, tc := range []struct {
		name string
		body string
	}{
		{"empty recommendations", `{"code":200,"data":[]}`},
		{"failed recommendations", `{"code":520}`},
		{"expired continuation login", `{"code":301}`},
		{"logged out continuation", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, n, engine := newIntelligenceTestApp(t, int64(310+i))
			p := n.player
			p.SetMode(types.PmIntelligent)
			p.InitSongManager(1, []structs.Song{{Id: 11}, {Id: 22}})
			user := n.user
			if tc.body == "" {
				n.user = nil
			}
			recommendations := 0
			response := tc.body
			rankMenuNetwork(t, func(path string) string {
				switch {
				case strings.HasSuffix(path, "/song/like/get"):
					return `{"code":200,"ids":[11]}`
				case strings.HasSuffix(path, "/playmode/intelligence/list"):
					recommendations++
					return response
				default:
					t.Fatalf("unexpected request: %s", path)
					return ""
				}
			})
			var messages []string
			notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { messages = append(messages, c.Title) })
			t.Cleanup(func() { notify.SetToastHook(nil) })
			before := p.Playlist()
			updatedAt := p.playlistUpdateAt
			page := app.CurPage()
			p.NextSong(false)
			if !reflect.DeepEqual(p.Playlist(), before) || p.CurSongIndex() != 1 || p.Mode() != types.PmIntelligent || engine.pauses != 0 || p.playlistUpdateAt != updatedAt {
				t.Fatalf("failed continuation changed playback: mode=%v queue=%+v pauses=%d", p.Mode(), p.Playlist(), engine.pauses)
			}
			wantRequests := 1
			if tc.body == "" {
				wantRequests = 0
			}
			if recommendations != wantRequests || len(messages) != 1 || app.CurPage() != page || n.login.AfterLogin != nil {
				t.Fatalf("failed continuation requests=%d messages=%v page=%T callback=%v", recommendations, messages, app.CurPage(), n.login.AfterLogin != nil)
			}
			n.user = user
			response = `{"code":200,"data":[{"songInfo":{"id":33}}]}`
			p.NextSong(true)
			if p.CurSong().Id != 33 || p.CurSongIndex() != 2 || recommendations != wantRequests+1 || engine.pauses != 1 {
				t.Fatalf("retry failed: queue=%+v index=%d requests=%d pauses=%d", p.Playlist(), p.CurSongIndex(), recommendations, engine.pauses)
			}
		})
	}

	t.Run("ordered mode does not renew recommendations", func(t *testing.T) {
		_, n, engine := newIntelligenceTestApp(t, 320)
		n.player.SetMode(types.PmOrdered)
		n.player.InitSongManager(0, []structs.Song{{Id: 11}})
		rankMenuNetwork(t, func(path string) string {
			t.Fatalf("ordered mode requested recommendations: %s", path)
			return ""
		})
		n.player.NextSong(false)
		if n.player.CurSong().Id != 11 || n.player.Mode() != types.PmOrdered || engine.pauses != 0 {
			t.Fatalf("ordered mode changed playback: mode=%v queue=%+v pauses=%d", n.player.Mode(), n.player.Playlist(), engine.pauses)
		}
	})

	cases := []struct {
		name  string
		stage string
		body  string
		login bool
	}{
		{"not logged in", "local", "", true},
		{"missing playlist ID", "", "", false},
		{"expired playlist login", "playlist", `{"code":301}`, true},
		{"expired favorites login", "likes", `{"code":301}`, true},
		{"expired song login", "song", `{"code":301}`, true},
		{"expired recommendation login", "recommendation", `{"code":301}`, true},
		{"empty favorites", "likes", `{"code":200,"ids":[]}`, false},
		{"favorites network error", "likes", `{"code":520}`, false},
		{"empty song details", "song", `{"code":200,"songs":[]}`, false},
		{"recommendation network error", "recommendation", `{"code":520}`, false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, n, engine := newIntelligenceTestApp(t, int64(200+i))
			if tc.stage == "local" {
				n.user = nil
			} else if tc.stage == "playlist" || tc.name == "missing playlist ID" {
				n.user.MyLikePlaylistID = 0
			}
			_ = n.player.playlistManager.Initialize(0, []structs.Song{{Id: 99}})
			requests := 0
			rankMenuNetwork(t, func(path string) string {
				requests++
				stage, body := "", ""
				switch {
				case strings.HasSuffix(path, "/user/playlist"):
					stage, body = "playlist", `{"code":200,"playlist":[{"id":42,"name":"Favorites"}]}`
				case strings.HasSuffix(path, "/song/like/get"):
					stage, body = "likes", `{"code":200,"ids":[11]}`
				case strings.Contains(path, "/song/detail"):
					stage, body = "song", rankMenuSongs(11, 11)
				case strings.HasSuffix(path, "/playmode/intelligence/list"):
					stage, body = "recommendation", `{"code":200,"data":[]}`
				default:
					t.Fatalf("unexpected request: %s", path)
				}
				if stage == tc.stage {
					return tc.body
				}
				return body
			})
			var messages []string
			notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { messages = append(messages, c.Title) })
			t.Cleanup(func() { notify.SetToastHook(nil) })
			page := pressIntelligence(app, n)
			if tc.login {
				if page != n.login || n.login.AfterLogin == nil {
					t.Fatalf("login page=%T callback missing=%v", page, n.login.AfterLogin == nil)
				}
				if tc.stage == "local" && requests != 0 {
					t.Fatalf("unauthenticated user made %d requests", requests)
				}
			} else if page != nil {
				t.Fatalf("unexpected page: %T", page)
			}
			if tc.name == "missing playlist ID" {
				if n.user.MyLikePlaylistID != 42 || n.player.CurSong().Id != 11 {
					t.Fatalf("favorites playlist resolution failed: user=%+v song=%+v", n.user, n.player.CurSong())
				}
				return
			}
			if n.player.CurSong().Id != 99 || n.player.Mode() == types.PmIntelligent || engine.pauses != 0 {
				t.Fatalf("failed start changed playback: mode=%v queue=%+v pauses=%d", n.player.Mode(), n.player.Playlist(), engine.pauses)
			}
			if !tc.login && len(messages) != 1 {
				t.Fatalf("missing failure notification: %v", messages)
			}
			if tc.name == "empty favorites" && messages[0] != model.T(MsgIntelligenceEmpty) {
				t.Fatalf("empty favorites message: %v", messages)
			}
			if tc.stage == "local" {
				n.user = &structs.User{UserId: 999, MyLikePlaylistID: 42}
				if page := n.login.AfterLogin(); page != nil || n.player.CurSong().Id != 11 {
					t.Fatalf("login did not resume heartbeat: page=%T queue=%+v", page, n.player.Playlist())
				}
			}
		})
	}
}

func TestIntelligenceLoginScreen(t *testing.T) {
	h := &EventHandler{keyToOperateMap: map[string]keybindings.OperateType{"P": keybindings.OpIntelligence}}
	app, n := newFormPageTestApp(t, func(opts *model.Options) {
		opts.KBControllers = []model.KeyboardController{h}
	})
	h.netease = n
	n.player = &Player{netease: n}
	n.coverRenderer = &CoverRenderer{}
	n.login = NewLoginPage(n)
	app.Update(tea.KeyPressMsg{Code: 'P', Text: "P"})
	if app.CurPage() != n.login {
		t.Fatalf("P did not navigate to login: %T", app.CurPage())
	}
	view := ansi.Strip(n.login.View(app))
	if !strings.Contains(view, model.T(MsgLoginAccountPlaceholder)) || !strings.Contains(view, model.T(MsgLoginQRCodeButton)) {
		t.Fatalf("login controls missing:\n%s", view)
	}
}
