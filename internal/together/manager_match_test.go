package together

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// All ordinary room traffic (heartbeat, polling and leave) must also stay offline.
type matchRoomTransport func(*http.Request) (*http.Response, error)

func (f matchRoomTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func matchManager(t *testing.T) (*Manager, *fakePlayer, *[]string) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = matchRoomTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"code":200}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/multi/match/heartbeat"), strings.HasSuffix(r.URL.Path, "/multi/match/exit"):
		case strings.HasSuffix(r.URL.Path, "/multi/match/status/get"):
			body = string(roomOperationStatus("matched", 30, "303"))
		default:
			t.Errorf("unexpected room request: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, state: types.Playing, loaded: 1, passed: time.Minute}
	m := syncManager(player)
	var exits []string
	m.multi.request = func(path string, params map[string]string) (float64, []byte) {
		switch path {
		case matchPath + "/exit":
			exits = append(exits, params["roomId"])
			return 200, []byte(`{"code":200,"data":{"success":true}}`)
		case matchPath + "/wait/song/list":
			if params["roomId"] != "matched" {
				t.Errorf("wrong queue room: %v", params)
			}
			return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":20,"bizId":"202"}},{"songInfo":{"resourceId":21,"bizId":"203"}}],"page":{"more":false}}}`)
		default:
			t.Errorf("unexpected match request: %s", path)
			return 500, nil
		}
	}
	t.Cleanup(func() {
		m.Close()
		http.DefaultTransport = previous
	})
	return m, player, &exits
}

func matchedRoom(_ multiAPI, _ context.Context, songID int64) (Room, RoomSnapshot, error) {
	if songID != 2 {
		return Room{}, RoomSnapshot{}, errors.New("wrong seed song")
	}
	return Room{RoomID: "matched", Kind: KindMulti, CreatorID: 5}, RoomSnapshot{
		RoomID: "matched", Kind: KindMulti, SongID: 20, SongBizID: "202", NextSongIDs: []int64{21},
		Progress: 8 * time.Second, Playing: true, OnlineCount: 3,
	}, nil
}

func assertLocalPlayback(t *testing.T, m *Manager, p *fakePlayer) {
	t.Helper()
	if _, ok := m.RoomInfo(); ok || m.Active() || p.loaded != 1 || p.starts != 0 || p.state != types.Playing || p.passed != time.Minute || len(p.seeks) != 0 || !slices.Equal(playlistIDs(p.songs), []int64{1, 2}) {
		t.Fatalf("match took over local room or playback: %+v", p)
	}
}

func TestManagerMatchInvalidInputAndPreflight(t *testing.T) {
	m, p, _ := matchManager(t)
	if _, err := m.StartMatch(0, 2, KindMulti); !errors.Is(err, ErrMatchLogin) {
		t.Fatalf("missing login: %v", err)
	}
	if _, err := m.StartMatch(7, -1, KindMulti); !errors.Is(err, errMatchSong) {
		t.Fatalf("invalid song: %v", err)
	}
	m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
		if path != matchDoublePath {
			t.Errorf("unexpected request with existing room: %s", path)
		}
		return 200, []byte(`{"code":200,"data":{"inRoom":true}}`)
	}
	a, err := m.StartMatch(7, 2, KindMulti)
	if err != nil {
		t.Fatal(err)
	}
	<-a.Done()
	if err := m.FinishMatch(a, 7); !errors.Is(err, ErrMatchBusy) {
		t.Fatalf("existing room: %v", err)
	}
	assertLocalPlayback(t, m, p)
}

func TestManagerMatchFailureReleasesReservation(t *testing.T) {
	m, p, exits := matchManager(t)
	for _, failure := range []error{ErrMatchRejected, context.DeadlineExceeded} {
		a, err := m.startMatch(7, 2, func(multiAPI, context.Context, int64) (Room, RoomSnapshot, error) {
			return Room{}, RoomSnapshot{}, failure
		})
		if err != nil {
			t.Fatal(err)
		}
		<-a.Done()
		if err := m.FinishMatch(a, 7); !errors.Is(err, failure) || len(*exits) != 0 {
			t.Fatalf("failure=%v, result=%v, exits=%v", failure, err, *exits)
		}
		assertLocalPlayback(t, m, p)
	}
}

func TestManagerMatchCommitAndSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, exits := matchManager(t)
		a, err := m.startMatch(7, 2, matchedRoom)
		if err != nil {
			t.Fatal(err)
		}
		<-a.Done()
		assertLocalPlayback(t, m, p)
		if _, err := m.StartMatch(7, 2, KindMulti); !errors.Is(err, ErrMatchBusy) {
			t.Fatalf("uncommitted ACK lost reservation: %v", err)
		}
		if err := m.FinishMatch(a, 7); err != nil {
			t.Fatal(err)
		}
		a.Cancel()
		synctest.Wait()
		snapshot, ok := m.Snapshot()
		if !ok || !m.Active() || snapshot.Kind != KindMulti || snapshot.RoomID != "matched" || snapshot.OnlineCount != 3 || snapshot.SongID != 20 || snapshot.SongBizID != "202" {
			t.Fatalf("missing ACK snapshot: %+v", snapshot)
		}
		if p.loaded != 20 || p.starts != 1 || p.passed != 8*time.Second || !slices.Equal(playlistIDs(p.songs), []int64{20, 21}) {
			t.Fatalf("did not sync the room song and queue: %+v", p)
		}
		if err := m.FinishMatch(a, 7); !errors.Is(err, context.Canceled) {
			t.Fatalf("ACK committed twice: %v", err)
		}
		if _, err := m.StartMatch(7, 2, KindMulti); !errors.Is(err, ErrMatchBusy) {
			t.Fatalf("active room replaced: %v", err)
		}
		page, code := m.WaitingSongs("")
		if code != _struct.Success || len(page.Entries) != 1 || page.Entries[0].Song.Id != 21 {
			t.Fatalf("wrong waiting queue: %+v %v", page, code)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if p.loaded != 30 || p.starts != 2 || len(*exits) != 0 {
			t.Fatalf("lost normal room sync after ACK: player=%+v exits=%v", p, *exits)
		}
	})
}

func TestRefreshSnapshotReportsOnlyCurrentRoom(t *testing.T) {
	m, player, _ := matchManager(t)
	m.kind = KindMulti
	m.room = Room{RoomID: "other", Kind: KindMulti}
	if m.RefreshSnapshot() || player.loaded != 1 {
		t.Fatal("refresh applied a different room's status")
	}
	m.room.RoomID = "matched"
	if !m.RefreshSnapshot() || player.loaded != 30 {
		t.Fatal("refresh did not apply the current room's status")
	}
}

func TestManagerMatchCancelLateACKAndClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, exits := matchManager(t)
		ack := make(chan struct{})
		a, err := m.startMatch(7, 2, func(api multiAPI, ctx context.Context, id int64) (Room, RoomSnapshot, error) {
			<-ack
			return matchedRoom(api, ctx, id)
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.FinishMatch(a, 7); !errors.Is(err, ErrMatchBusy) {
			t.Fatalf("early finish: %v", err)
		}
		if _, code := m.Create(7, KindMulti); code == _struct.Success {
			t.Fatal("created a room during match")
		}
		if code := m.Join(Invite{RoomID: "other"}, 7); code == _struct.Success {
			t.Fatal("joined another room during match")
		}
		if _, ok := m.Resume(7); ok {
			t.Fatal("resumed during match")
		}
		m.RefreshSnapshot()
		assertLocalPlayback(t, m, p)
		closed := make(chan struct{})
		go func() {
			m.Close()
			close(closed)
		}()
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("Close returned while ACK was in flight")
		default:
		}
		if _, err := m.StartMatch(8, 2, KindMulti); !errors.Is(err, ErrMatchBusy) {
			t.Fatalf("started match during cleanup: %v", err)
		}
		close(ack)
		<-closed
		<-a.Done()
		if err := m.FinishMatch(a, 7); !errors.Is(err, context.Canceled) || !slices.Equal(*exits, []string{"matched"}) {
			t.Fatalf("late ACK: %v, exits=%v", err, *exits)
		}
		assertLocalPlayback(t, m, p)
	})
}

func TestManagerMatchDiscardUnclaimedACK(t *testing.T) {
	for _, action := range []string{"cancel", "switch", "leave"} {
		t.Run(action, func(t *testing.T) {
			m, p, exits := matchManager(t)
			a, err := m.startMatch(7, 2, matchedRoom)
			if err != nil {
				t.Fatal(err)
			}
			<-a.Done()
			// Cleanup must use the original account even when the UI has switched.
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				t.Errorf("old ACK used the new account at %s", path)
				return 500, nil
			}
			switch action {
			case "cancel":
				a.Cancel()
				a.Cancel()
			case "switch":
				if err := m.FinishMatch(a, 8); !errors.Is(err, ErrMatchLogin) {
					t.Fatalf("account mismatch: %v", err)
				}
			case "leave":
				if code := m.Leave(); code != _struct.Success {
					t.Fatalf("leave: %v", code)
				}
			}
			<-a.released
			if !slices.Equal(*exits, []string{"matched"}) {
				t.Fatalf("unexpected cleanup: %v", *exits)
			}
			b, err := m.startMatch(8, 2, func(_ multiAPI, ctx context.Context, _ int64) (Room, RoomSnapshot, error) {
				<-ctx.Done()
				return Room{}, RoomSnapshot{}, ctx.Err()
			})
			if err != nil {
				t.Fatal(err)
			}
			a.Cancel()
			if err := m.FinishMatch(a, 7); !errors.Is(err, context.Canceled) {
				t.Fatalf("stale ACK: %v", err)
			}
			if _, err := m.StartMatch(8, 2, KindMulti); !errors.Is(err, ErrMatchBusy) {
				t.Fatalf("stale ACK displaced new reservation: %v", err)
			}
			b.Cancel()
			<-b.Done()
			if err := m.FinishMatch(b, 8); !errors.Is(err, context.Canceled) {
				t.Fatalf("new attempt not canceled: %v", err)
			}
			assertLocalPlayback(t, m, p)
		})
	}
}

func TestManagerMatchLeaveDuringSongLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := matchManager(t)
		load := m.loadSongs
		loading, ready := make(chan struct{}), make(chan struct{})
		m.loadSongs = func(ids []int64) ([]structs.Song, _struct.ResCode) {
			close(loading)
			<-ready
			return load(ids)
		}
		a, err := m.startMatch(7, 2, matchedRoom)
		if err != nil {
			t.Fatal(err)
		}
		<-a.Done()
		if err := m.FinishMatch(a, 7); err != nil {
			t.Fatal(err)
		}
		<-loading
		go m.Close()
		synctest.Wait()
		close(ready)
		synctest.Wait()
		assertLocalPlayback(t, m, p)
	})
}
