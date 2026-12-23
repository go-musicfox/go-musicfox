package together

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestPlayedSongsPreservesRecentRecommendations(t *testing.T) {
	m, player := roomOperationManager()
	calls := 0
	m.multi.request = func(path string, data map[string]string) (float64, []byte) {
		calls++
		want := map[string]string{"roomId": "room", "sort": "2", "page": `{"size":100,"cursor":""}`}
		if calls != 1 || path != "/api/listen/together/multi/match/played/song/list" || !reflect.DeepEqual(data, want) {
			t.Fatalf("unexpected played request #%d: %s %v", calls, path, data)
		}
		return 200, []byte(`{"code":200,"data":{"songLists":[
			{"songInfo":{"resourceId":12,"bizId":"101"}},
			{"songInfo":{"resourceId":34,"bizId":"102"},"playing":true},
			{"songInfo":{"resourceId":"12","bizId":9007199254740993,"title":"latest","artistName":["A","B"],"coverUrl":"cover","zanCnt":"7","upCnt":2},"nickname":"Alice","rcmdUid":"8","selfRcmd":true,"playEnd":"1700000000123","liked":true,"playing":false},
			{"songInfo":{"resourceId":12,"bizId":"9007199254740993","title":"duplicate"},"playEnd":1700000000123},
			{"songInfo":{"resourceId":34,"bizId":"104","zanCnt":15},"rcmdUid":9,"playEnd":1700000000000},
			{"songInfo":{"resourceId":12,"bizId":"103"},"playEnd":1699999999000}
		],"page":{"more":true,"cursor":"repeated"}}}`)
	}
	page, code := m.PlayedSongs()
	if code != _struct.Success || len(page.Entries) != 3 || page.HasMore || page.Cursor != "" {
		t.Fatalf("played page = %+v, code=%v", page, code)
	}
	first, second, last := page.Entries[0], page.Entries[1], page.Entries[2]
	if first.BizID != "9007199254740993" || first.Song.Id != 12 || first.Song.Name != "latest" || second.BizID != "104" || second.Song.Id != 34 || last.BizID != "103" || last.Song.Id != 12 {
		t.Fatalf("wrong recommendations or order: %+v", page.Entries)
	}
	if first.Song.ArtistName() != "A,B" || first.Song.PicUrl != "cover" || first.Recommender != "Alice" || first.UserID != 8 || !first.SelfRecommended || second.UserID != 9 {
		t.Fatalf("missing song or recommender metadata: %+v", page.Entries)
	}
	if first.PlayEnd.UnixMilli() != 1700000000123 || !first.Liked || first.LikeCount != 7 || first.UpCount != 2 || second.PlayEnd.UnixMilli() != 1700000000000 || second.Liked || second.LikeCount != 15 {
		t.Fatalf("incorrect play times or likes: %+v", page.Entries)
	}
	if player.loaded != 12 || player.starts != 0 || len(player.songs) != 2 {
		t.Fatal("reading played recommendations changed personal playback")
	}
}

func TestPlayedSongsEmptyPage(t *testing.T) {
	m, _ := roomOperationManager()
	m.multi.request = func(string, map[string]string) (float64, []byte) {
		return 200, []byte(`{"code":200,"data":{"songLists":[],"page":{"more":false,"cursor":"ignored"}}}`)
	}
	page, code := m.PlayedSongs()
	if code != _struct.Success || len(page.Entries) != 0 || page.HasMore || page.Cursor != "" {
		t.Fatalf("empty played page = %+v, code=%v", page, code)
	}
}

func TestPlayedSongsRejectsMalformedResponses(t *testing.T) {
	for _, body := range []string{
		`broken`,
		`{"code":302,"data":{"songLists":[],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":null,"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[]}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12}}],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":102},"playEnd":"invalid"}],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":102}},{"songInfo":{"resourceId":0,"bizId":103}}],"page":{"more":false}}}`,
	} {
		m, _ := roomOperationManager()
		m.multi.request = func(string, map[string]string) (float64, []byte) { return 200, []byte(body) }
		if page, code := m.PlayedSongs(); code == _struct.Success || len(page.Entries) != 0 {
			t.Fatalf("accepted malformed played response: %s", body)
		}
	}
}

func TestPlayedSongsChecksLatestSessionAndCurrentRecommendation(t *testing.T) {
	for _, change := range []string{"room", "rejoin", "current"} {
		t.Run(change, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.multi.request = func(string, map[string]string) (float64, []byte) {
				m.mu.Lock()
				defer m.mu.Unlock()
				switch change {
				case "room":
					m.room.RoomID = "other"
				case "rejoin":
					m.session++
				case "current":
					m.snapshot.SongBizID = "102"
				}
				return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":102},"playEnd":1700000000000}],"page":{"more":false}}}`)
			}
			page, code := m.PlayedSongs()
			if (code == _struct.Success) != (change == "current") || len(page.Entries) != 0 {
				t.Fatalf("stale played page = %+v, code=%v", page, code)
			}
		})
	}
}

func TestRecommendSongInSessionRejectsStaleSelection(t *testing.T) {
	for _, change := range []string{"none", "zero", "rejoin", "during token", "during write"} {
		t.Run(change, func(t *testing.T) {
			m, _ := roomOperationManager()
			session := m.MultiSessionID()
			switch change {
			case "zero":
				session = 0
			case "rejoin":
				m.session++
			}
			m.multi.checkToken = func() string {
				if change == "rejoin" || change == "zero" {
					t.Fatal("requested token for stale selection")
				}
				if change == "during token" {
					m.session++
				}
				return "test-token"
			}
			writes := 0
			m.multi.request = func(path string, data map[string]string) (float64, []byte) {
				writes++
				if change == "during write" {
					m.session++
				}
				if path != "/api/listen/together/multi/match/song/operate" || data["songId"] != "34" || data["bizId"] != "0" || data["operate"] != "1" {
					t.Fatalf("wrong re-recommendation: %s %v", path, data)
				}
				return 200, []byte(`{"code":200,"data":{"failedCode":0}}`)
			}
			_, code := m.RecommendSongInSession(34, session)
			wantWrites := 0
			if change == "none" || change == "during write" {
				wantWrites = 1
			}
			if (code == _struct.Success) != (change == "none") || writes != wantWrites {
				t.Fatalf("recommendation code=%v, writes=%d", code, writes)
			}
		})
	}
}

// TestLiveRoomPlayedSongs reads one page in an already active room. Never
// attach a room loop, join, leave, or report identifiers and response bodies.
func TestLiveRoomPlayedSongs(t *testing.T) {
	if os.Getenv("MUSICFOX_LIVE_ROOM_PLAYED") != "readonly" {
		t.Skip("set MUSICFOX_LIVE_ROOM_PLAYED=readonly to inspect the current multi room")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	api := liveRoomAPI(t)
	var state struct {
		Status              string
		MultiLtRoomSnapshot multiSnapshotJSON
	}
	if err := api.matchRequest(ctx, matchPath+"/status/get", nil, &state); err != nil {
		t.Fatal("cannot read multi room status")
	}
	if state.Status != "RECONNECT_SUCCESS" {
		t.Skip("no active multi room")
	}
	room, snapshot, err := state.MultiLtRoomSnapshot.room()
	if err != nil {
		t.Fatal("cannot confirm current multi room")
	}
	m := &Manager{kind: KindMulti, room: room, snapshot: snapshot, session: 1}
	m.multi.request = func(path string, params map[string]string) (float64, []byte) {
		if path != matchPath+"/played/song/list" || params["roomId"] != room.RoomID {
			t.Fatal("unexpected live room request")
		}
		status, body, err := api.matchCall(ctx, path, params)
		if err != nil {
			t.Fatal("cannot read played songs")
		}
		return float64(status), body
	}
	page, code := m.PlayedSongs()
	if code != _struct.Success || len(page.Entries) > 100 {
		t.Fatal("invalid played page")
	}
	if status, id, err := api.matchStatus(ctx); err != nil || status != "RECONNECT_SUCCESS" || id != room.RoomID {
		t.Fatal("room changed while reading played songs")
	}
	var previous time.Time
	for i := range page.Entries {
		entry := &page.Entries[i]
		if entry.PlayEnd.IsZero() || (!previous.IsZero() && entry.PlayEnd.After(previous)) || entry.Playing || entry.BizID == snapshot.SongBizID {
			t.Fatal("invalid playback order or current recommendation in history")
		}
		previous = entry.PlayEnd
	}
	t.Logf("played recommendations=%d", len(page.Entries))
}
