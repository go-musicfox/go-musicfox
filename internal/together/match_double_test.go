package together

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/together/mini"
)

const doubleMatchStatus = `{"code":200,"data":{"inRoom":true,"roomInfo":{"roomId":"pair","creatorId":7,"roomUsers":[{"userId":7},{"userId":8}]}}}`

func TestDoubleMatchRequiresBothListeners(t *testing.T) {
	var accepted, success bool
	api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
		switch path {
		case doubleSongPath + "/start":
			var intention struct{ ResourceID, ResourceType string }
			if json.Unmarshal([]byte(params["userMatchIntention"]), &intention) != nil || intention.ResourceID != "23" || intention.ResourceType != "song" {
				t.Fatal("incorrect song intention")
			}
			return 200, []byte(matchStartJSON)
		case doubleSongPath + "/ack":
			if accepted || params["roomId"] != "pair" || params["agree"] != "true" {
				t.Fatal("wrong or duplicate acceptance")
			}
			accepted = true
			return 200, []byte(`{"code":200,"data":{"result":true}}`)
		case matchDoublePath:
			if !success {
				t.Fatal("ACK alone must not join the room")
			}
			return 200, []byte(doubleMatchStatus)
		default:
			t.Fatal(path)
			return 0, nil
		}
	}}
	room, err := api.matchDouble(t.Context(), 23, func(ctx context.Context, stamp int64, expected string) (string, error) {
		if _, ok := ctx.Deadline(); !ok || stamp != 123 || accepted != (expected == "pair") {
			t.Fatal("incorrect notification stage")
		}
		success = accepted
		return "pair", nil
	})
	if err != nil || !success || room.RoomID != "pair" || room.Kind != KindDouble || room.CreatorID != 7 || len(room.Users) != 2 {
		t.Fatal(room, err)
	}
}

func TestDoubleMatchCancellationScope(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		wantCancel, wantExit bool
	}{
		{"rejected", false, false}, {"cancel", true, false}, {"timeout", true, false}, {"failed", true, false},
		{"ack-rejected", false, false}, {"late-ack", false, true}, {"other-room", false, false}, {"wrong-success", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var cancelled, exited bool
			api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
				switch path {
				case doubleSongPath + "/start":
					if tc.name == "rejected" {
						return 200, []byte(`{"code":200,"data":{"success":false}}`)
					}
					if tc.name == "cancel" {
						cancel()
					}
					return 200, []byte(matchStartJSON)
				case doubleSongPath + "/cancel":
					if cancelled {
						t.Fatal("duplicate cancellation")
					}
					cancelled = true
					return 200, []byte(`{"code":200,"data":{"result":true}}`)
				case doubleSongPath + "/ack":
					if tc.name == "late-ack" {
						cancel()
					}
					if tc.name == "ack-rejected" {
						return 200, []byte(`{"code":200,"data":{"result":false}}`)
					}
					return 200, []byte(`{"code":200,"data":{"result":true}}`)
				case matchDoublePath:
					if tc.name == "late-ack" {
						return 200, []byte(doubleMatchStatus)
					}
					return 200, []byte(`{"code":200,"data":{"inRoom":true,"roomInfo":{"roomId":"other"}}}`)
				case "/api/listen/together/end/v2":
					if exited || params["roomId"] != "pair" {
						t.Fatal("wrong or duplicate exit")
					}
					exited = true
					return 200, []byte(`{"code":200}`)
				default:
					t.Fatal(path)
					return 0, nil
				}
			}}
			room, err := api.matchDouble(ctx, 23, func(_ context.Context, _ int64, expected string) (string, error) {
				switch tc.name {
				case "timeout":
					return "", context.DeadlineExceeded
				case "failed":
					return "", mini.ErrMatchFailed
				case "wrong-success":
					if expected != "" {
						return "other", nil
					}
				case "cancel", "late-ack", "ack-rejected":
					if ctx.Err() != nil || expected != "" {
						t.Fatal("waited after cancellation or rejection")
					}
				}
				return "pair", nil
			})
			if err == nil || room.RoomID != "" || cancelled != tc.wantCancel || exited != tc.wantExit {
				t.Fatalf("err=%v cancelled=%t exited=%t", err, cancelled, exited)
			}
		})
	}
}

func TestManagerMatchDoubleCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := matchManager(t)
		http.DefaultTransport = matchRoomTransport(func(req *http.Request) (*http.Response, error) {
			body := `{"code":200}`
			switch path := req.URL.Path; {
			case strings.HasSuffix(path, "/sync/playlist/get"):
				body = `{"code":200,"data":{"playlist":{"displayList":{"result":["9","10"]}}}}`
			case strings.HasSuffix(path, "/status/get"):
				body = doubleMatchStatus
			case strings.HasSuffix(path, "/heartbeat"), strings.HasSuffix(path, "/end/v2"):
			default:
				t.Errorf("unexpected request: %s", path)
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})
		attempt, err := m.startMatch(7, 23, func(multiAPI, context.Context, int64) (Room, RoomSnapshot, error) {
			return Room{RoomID: "pair", Kind: KindDouble, CreatorID: 7}, RoomSnapshot{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		<-attempt.Done()
		assertLocalPlayback(t, m, p)
		if _, err := m.StartMatch(7, 23, KindMulti); !errors.Is(err, ErrMatchBusy) {
			t.Fatal("overlapping multi match")
		}
		if err := m.FinishMatch(attempt, 7); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		snap, ok := m.Snapshot()
		if !ok || snap.Kind != KindDouble || snap.OnlineCount != 2 || snap.SongID != 9 || p.starts != 1 || !slices.Equal(playlistIDs(p.songs), []int64{9, 10}) {
			t.Fatalf("wrong double-room playback: %+v %+v", snap, p)
		}
		if _, err := m.StartMatch(7, 23, KindDouble); !errors.Is(err, ErrMatchBusy) {
			t.Fatal("replaced active room")
		}
		m.Close()
	})
}

func TestManagerMatchDoubleDelayedPlaylist(t *testing.T) {
	for _, user := range []int64{7, 8} {
		synctest.Test(t, func(t *testing.T) {
			m, p, _ := matchManager(t)
			polls := 0
			http.DefaultTransport = matchRoomTransport(func(req *http.Request) (*http.Response, error) {
				body := `{"code":200}`
				switch path := req.URL.Path; {
				case strings.HasSuffix(path, "/sync/playlist/get"):
					polls++
					switch polls {
					case 1:
						body = `{"code":500}`
					case 2:
						body = `{"code":200,"data":{"playCommand":{"targetSongId":"-1"}}}`
					default:
						body = `{"code":200,"data":{"playlist":{"displayList":{"result":["9","10"]}}}}`
					}
				case strings.HasSuffix(path, "/status/get"):
					body = doubleMatchStatus
				case strings.HasSuffix(path, "/heartbeat"), strings.HasSuffix(path, "/end/v2"):
				default:
					t.Errorf("unexpected room write: %s", path)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			m.mu.Lock()
			m.attachDoubleLocked(Room{RoomID: "pair", CreatorID: 7}, user)
			m.startLocked(true)
			m.mu.Unlock()
			done := m.Done()
			synctest.Wait()
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if p.starts != 0 || p.passed != time.Minute || p.loaded != 1 {
				t.Fatalf("empty sync changed local playback: %+v", p)
			}
			for i := range 3 {
				if i > 0 {
					p.passed += 2 * time.Second
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if p.loaded != 9 || p.starts != 1 || len(p.seeks) != 0 || p.passed != time.Duration(2*i)*time.Second {
					t.Fatalf("user %d poll %d: %+v", user, polls, p)
				}
			}
			m.Close()
			select {
			case <-done:
			default:
				t.Fatal("retry still active after leaving the room")
			}
		})
	}
}

func TestManagerMatchDoubleSwitchAccount(t *testing.T) {
	m, p, _ := matchManager(t)
	var exited bool
	m.multi.request = func(path string, params map[string]string) (float64, []byte) {
		if path == matchDoublePath {
			return 200, []byte(doubleMatchStatus)
		}
		if path != "/api/listen/together/end/v2" || params["roomId"] != "pair" {
			t.Errorf("unexpected cleanup: %s", path)
		}
		exited = true
		return 200, []byte(`{"code":200}`)
	}
	a, err := m.startMatch(7, 23, func(multiAPI, context.Context, int64) (Room, RoomSnapshot, error) {
		return Room{RoomID: "pair", Kind: KindDouble}, RoomSnapshot{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.Done():
	case <-time.After(time.Second):
		t.Fatal("no match result")
	}
	if err := m.FinishMatch(a, 8); !errors.Is(err, ErrMatchLogin) {
		t.Fatal(err)
	}
	<-a.released
	if !exited {
		t.Fatal("unclaimed double room not cleaned up")
	}
	assertLocalPlayback(t, m, p)
}
