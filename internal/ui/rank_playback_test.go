package ui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	audio "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/reporter"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
	neteaseutils "github.com/go-musicfox/go-musicfox/utils/netease"
)

type rankPlaybackAudio struct {
	audio.Player
	pauses  int
	resumes int
	music   audio.URLMusic
	state   types.State
}

func (p *rankPlaybackAudio) PlayedTime() time.Duration { return 0 }
func (p *rankPlaybackAudio) Pause()                    { p.pauses++ }
func (p *rankPlaybackAudio) Resume()                   { p.resumes++ }
func (p *rankPlaybackAudio) CurMusic() audio.URLMusic  { return p.music }
func (p *rankPlaybackAudio) State() types.State {
	if p.state == types.Unknown {
		return types.Playing
	}
	return p.state
}

type rankPlaybackFetcher struct{ track.Fetcher }

func (rankPlaybackFetcher) FetchPlayableInfo(context.Context, int64) (*neteaseutils.PlayableInfo, error) {
	return nil, errors.New("audio output is intentionally unavailable in this queue test")
}

// Playback persists snapshots; isolate paths and asynchronous persistence from
// the parent test process and the user's musicfox database.
func TestRankPlayback(t *testing.T) {
	root := os.Getenv("MUSICFOX_RANK_PLAYBACK_TEST_ROOT")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRankPlayback$", "-test.v")
		cmd.Env = append(os.Environ(), "MUSICFOX_RANK_PLAYBACK_TEST_ROOT="+t.TempDir())
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("rank playback tests failed: %v\n%s", err, output)
		} else {
			t.Log(string(output))
		}
		return
	}
	apputils.SetupPureRoot(root)
	storage.DBManager = &storage.LocalDBManager{}
	// Open the database before playlist persistence starts its goroutines.
	if _, err := storage.DBManager.GetDBFromCache(storage.PlayerSnapshot{}); err != nil {
		t.Fatal(err)
	}

	newPlayer := func(t *testing.T) (*model.App, *Netease, *rankPlaybackAudio) {
		app, n := newFormPageTestApp(t)
		engine := &rankPlaybackAudio{}
		dir := t.TempDir()
		n.trackManager = track.NewManager(track.WithFetcher(rankPlaybackFetcher{}), track.WithDownloadDir(dir), track.WithDownloadLyricDir(dir))
		n.player = &Player{netease: n, Player: engine, playlistManager: playlist.NewPlaylistManager(), reporter: reporter.NewService()}
		configs.AppConfig.Player.MaxPlayErrCount = 1
		return app, n, engine
	}

	t.Run("first page queues full rank and advances beyond page boundary", func(t *testing.T) {
		app, n, _ := newPlayer(t)
		calls := 0
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(101)
			}
			calls++
			switch calls {
			case 1:
				return rankMenuSongs(1, 50)
			case 2:
				return rankMenuSongs(51, 100)
			default:
				return rankMenuSongs(101, 101)
			}
		})
		menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
		app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Rank"})
		menu.Action(app, 49)
		if len(n.player.Playlist()) != 101 || n.player.CurSong().Id != 50 {
			t.Fatalf("first-page play queue=%d current=%d, want full rank and selected song 50", len(n.player.Playlist()), n.player.CurSong().Id)
		}
		n.player.NextSong(false)
		if n.player.CurSong().Id != 51 {
			t.Fatalf("natural next stopped at browser page boundary: %d", n.player.CurSong().Id)
		}
		app.MustMain().BackMenu()
		n.player.NextSong(false)
		if n.player.CurSong().Id != 52 || calls != 3 {
			t.Fatalf("leaving rank broke continuation: current=%d requests=%d", n.player.CurSong().Id, calls)
		}
		if len(menu.MenuViews()) != 101 || menu.BottomOutHook() != nil {
			t.Fatal("completed rank menu and queue disagree")
		}
	})

	t.Run("failure is atomic and retry uses same snapshot", func(t *testing.T) {
		app, n, engine := newPlayer(t)
		calls := 0
		fail := true
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(101)
			}
			calls++
			switch calls {
			case 1:
				return rankMenuSongs(1, 50)
			case 2, 4:
				return rankMenuSongs(51, 100)
			default:
				if fail {
					return `{"code":500}`
				}
				return rankMenuSongs(101, 101)
			}
		})
		n.player.InitSongManager(0, []structs.Song{{Id: 900}})
		menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
		app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Rank"})
		menu.Action(app, 3)
		if len(n.player.Playlist()) != 1 || n.player.CurSong().Id != 900 || len(menu.Songs()) != 50 || engine.pauses != 0 {
			t.Fatal("failed completion replaced or stopped playback, or partially published menu songs")
		}
		fail = false
		menu.Action(app, 3)
		if len(n.player.Playlist()) != 101 || n.player.CurSong().Id != 4 || calls != 5 {
			t.Fatalf("retry queue=%d current=%d requests=%d", len(n.player.Playlist()), n.player.CurSong().Id, calls)
		}
		before := calls
		menu.Action(app, 3)
		if engine.pauses != 2 || calls != before {
			t.Fatal("same-song pause unexpectedly reloaded the rank")
		}
	})

	t.Run("local search keeps selected song and full queue", func(t *testing.T) {
		app, n, _ := newPlayer(t)
		calls := 0
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(51)
			}
			calls++
			if calls <= 2 {
				return rankMenuSongs(1, 50)
			}
			return rankMenuSongs(51, 51)
		})
		menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
		app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Rank"})
		search := NewLocalSearchMenu(n)
		search.Search(menu, "榜单歌曲07")
		app.MustMain().EnterMenu(search, &model.MenuItem{Title: "Search"})
		playOrToggle(n, search.RealDataIndex(0))
		if len(n.player.Playlist()) != 51 || n.player.CurSong().Id != 7 {
			t.Fatalf("search playback queue=%d current=%d", len(n.player.Playlist()), n.player.CurSong().Id)
		}
	})

	t.Run("append whole rank and append single song retain distinct semantics", func(t *testing.T) {
		app, n, _ := newPlayer(t)
		calls := 0
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/toplist/") {
				return `{"code":200,"data":[{"list":[{"id":19723756,"name":"Rank"}]}]}`
			}
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(51)
			}
			calls++
			if calls%2 == 1 {
				return rankMenuSongs(1, 50)
			}
			return rankMenuSongs(51, 51)
		})
		n.player.InitSongManager(0, []structs.Song{{Id: 900}, {Id: 901}})
		ranks := NewRanksMenu(newBaseMenu(n))
		main := app.MustMain()
		main.EnterMenu(ranks, &model.MenuItem{Title: "Ranks"})
		appendSongsToCurPlaylist(n, true)
		main.Update(main.Msg(), app)
		queue := n.player.Playlist()
		if len(queue) != 53 || queue[0].Id != 900 || queue[1].Id != 1 || queue[51].Id != 51 || queue[52].Id != 901 {
			t.Fatalf("whole rank append-next did not include all songs in order: %+v", queue)
		}
		main.EnterMenu(nil, nil)
		before := calls
		appendSongsToCurPlaylist(n, false)
		main.Update(main.Msg(), app)
		queue = n.player.Playlist()
		if len(queue) != 54 || queue[53].Id != 1 || calls != before {
			t.Fatal("append single song completed or appended the whole rank")
		}

		// A failed whole-rank append must leave both queue order and selection intact.
		main.BackMenu()
		beforeQueue := n.player.Playlist()
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(51)
			}
			calls++
			if calls == before+1 {
				return rankMenuSongs(1, 50)
			}
			return `{"code":500}`
		})
		appendSongsToCurPlaylist(n, false)
		main.Update(main.Msg(), app)
		if !reflect.DeepEqual(n.player.Playlist(), beforeQueue) || n.player.CurSong().Id != 900 {
			t.Fatal("failed whole-rank append changed existing queue")
		}
	})

	t.Run("missing page preserves selection and playback modes use whole rank", func(t *testing.T) {
		app, n, _ := newPlayer(t)
		calls := 0
		rankMenuNetwork(t, func(path string) string {
			if strings.Contains(path, "/playlist/") {
				return rankMenuDetail(101)
			}
			calls++
			switch calls {
			case 1:
				return rankMenuSongs(2, 50)
			case 2:
				return `{"code":200,"songs":[]}`
			default:
				return rankMenuSongs(101, 101)
			}
		})
		menu := NewRankDetailMenu(newBaseMenu(n), 19723756)
		app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Rank"})
		menu.Action(app, 48)
		if len(n.player.Playlist()) != 50 || n.player.CurSong().Id != 50 {
			t.Fatal("missing songs shifted the selected track")
		}
		n.player.NextSong(false)
		if n.player.CurSong().Id != 101 || calls != 3 {
			t.Fatal("unavailable page hid the last ranked song")
		}
		n.player.SetMode(types.PmListLoop)
		n.player.NextSong(false)
		if n.player.CurSong().Id != 2 {
			t.Fatal("list loop did not wrap the whole rank")
		}
		n.player.SetMode(types.PmListRandom)
		seen := map[int64]bool{n.player.CurSong().Id: true}
		for range 49 {
			song, err := n.player.playlistManager.NextSong(true)
			if err != nil || seen[song.Id] {
				t.Fatalf("shuffle repeated or truncated the rank: id=%d err=%v", song.Id, err)
			}
			seen[song.Id] = true
		}
		if !seen[101] {
			t.Fatal("shuffle omitted the last ranked song")
		}
	})
}
