package together

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func roomOperationManager() (*Manager, *fakePlayer) {
	player := &fakePlayer{songs: []structs.Song{{Id: 12}, {Id: 34}}, loaded: 12, state: types.Playing}
	m := New(player)
	m.kind = KindMulti
	m.session = 1
	m.room = Room{RoomID: "room", Kind: KindMulti}
	m.snapshot = RoomSnapshot{RoomID: "room", Kind: KindMulti, SongID: 12, SongBizID: "101"}
	m.multi.checkToken = func() string { return "test-token" }
	return m, player
}

func roomOperationStatus(room string, songID int64, bizID string) []byte {
	return []byte(fmt.Sprintf(`{"code":200,"data":{"multiLtRoomSnapshot":{"roomId":%q,"roomPlaySongInfo":{"playSong":{"songId":%d,"songBizId":%q}}}}}`, room, songID, bizID))
}

func TestRequestSkipChecksLatestRecommendationAndDoesNotPlay(t *testing.T) {
	m, player := roomOperationManager()
	var operations int
	m.multi.request = func(path string, data map[string]string) (float64, []byte) {
		if path == "/api/listen/together/multi/match/status/get" {
			return 200, roomOperationStatus("room", 12, "101")
		}
		operations++
		want := map[string]string{"roomId": "room", "songId": "12", "bizId": "101", "operate": "4", "checkToken": "test-token"}
		if path != "/api/listen/together/multi/match/song/operate" || !reflect.DeepEqual(data, want) {
			t.Fatalf("request = %s %v", path, data)
		}
		return 200, []byte(`{"code":200,"data":{"failedCode":0,"result":true}}`)
	}
	for range 2 {
		if message, code := m.RequestSkip(); code != _struct.Success || message != "" {
			t.Fatalf("skip = %q %v", message, code)
		}
	}
	if operations != 1 || player.loaded != 12 || player.index != 0 || player.starts != 0 || len(player.seeks) != 0 || player.state != types.Playing || len(player.songs) != 2 {
		t.Fatalf("skip changed playback or duplicated vote: operations=%d player=%+v", operations, player)
	}
}

func TestRequestSkipDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	for _, test := range []struct {
		name, body string
		want       []string
	}{
		{"token", "", []string{"stage=token"}},
		{"status", "", []string{"stage=status"}},
		{"rejected", `{"code":200,"data":{"failedCode":5,"failedMsg":"暂时不能切歌","result":false,"checkToken":"test-token"}}`,
			[]string{"stage=operate", "code=200", "failedCode=5", "failedMsg=暂时不能切歌", "result=false"}},
		{"unexpected result", `{"code":200,"data":{"failedCode":0,"result":{"cookie":"private-value"},"failedMsg":"echo test-token"}}`,
			[]string{"stage=operate", "failedCode=0", "result=object", "client_success=false"}},
		{"transport", "private-value", []string{"stage=operate", "valid_json=false"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs.Reset()
			m, _ := roomOperationManager()
			if test.name == "token" {
				m.multi.checkToken = func() string { return "" }
			}
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				if strings.HasSuffix(path, "/status/get") {
					if test.name == "status" {
						return 520, []byte("private-value")
					}
					return 200, roomOperationStatus("room", 12, "101")
				}
				return 200, []byte(test.body)
			}
			wantMessage := ""
			if test.name == "token" {
				wantMessage = ErrCheckToken.Error()
			}
			if message, code := m.RequestSkip(); code == _struct.Success || message != wantMessage {
				t.Fatalf("skip failure: got %q %v, want %q", message, code, wantMessage)
			}
			got := logs.String()
			if strings.Contains(got, "test-token") || strings.Contains(got, "private-value") {
				t.Fatal("skip diagnostics leaked private data")
			}
			for _, field := range test.want {
				if !strings.Contains(got, field) {
					t.Errorf("missing %q in %q", field, got)
				}
			}
		})
	}
}

func TestRequestSkipRejectsChangedTargets(t *testing.T) {
	for _, target := range []struct {
		name, room, bizID string
		songID            int64
	}{
		{"room", "other", "101", 12},
		{"song", "room", "101", 34},
		{"recommendation of same song", "room", "102", 12},
		{"missing recommendation", "room", "", 12},
	} {
		t.Run(target.name, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				if path != "/api/listen/together/multi/match/status/get" {
					t.Fatal("wrote a skip for a changed target")
				}
				return 200, roomOperationStatus(target.room, target.songID, target.bizID)
			}
			if _, code := m.RequestSkip(); code == _struct.Success {
				t.Fatal("changed target accepted")
			}
		})
	}
}

func TestRecommendSongChecksBusinessResultAndPreservesReason(t *testing.T) {
	for _, test := range []struct {
		name, body, message string
		transport           float64
		success             bool
	}{
		{"confirmed", `{"code":200,"data":{"failedCode":0,"result":true}}`, "", 200, true},
		{"confirmed without optional result", `{"code":200,"data":{"failedCode":0}}`, "", 200, true},
		{"missing failedCode", `{"code":200,"data":{"result":true,"message":"未确认"}}`, "未确认", 200, false},
		{"false result", `{"code":200,"data":{"failedCode":0,"result":false,"message":"拒绝推荐"}}`, "拒绝推荐", 200, false},
		{"failedCode", `{"code":200,"data":{"failedCode":5,"message":"推歌太频繁"}}`, "推歌太频繁", 200, false},
		{"business error", `{"code":302,"message":"请登录"}`, "请登录", 200, false},
		{"transport error", `{"code":500,"message":"网络失败"}`, "网络失败", 520, false},
		{"missing code", `{"data":{"failedCode":0,"message":"未确认"}}`, "未确认", 200, false},
		{"malformed", `broken`, "", 200, false},
		{"malformed failedCode", `{"code":200,"data":{"failedCode":"0","message":"格式错误"}}`, "格式错误", 200, false},
		{"malformed result", `{"code":200,"data":{"failedCode":0,"result":"false","message":"格式错误"}}`, "格式错误", 200, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, player := roomOperationManager()
			requests := 0
			m.multi.request = func(path string, data map[string]string) (float64, []byte) {
				requests++
				want := map[string]string{"roomId": "room", "songId": "34", "bizId": "0", "operate": "1", "checkToken": "test-token"}
				if path != "/api/listen/together/multi/match/song/operate" || !reflect.DeepEqual(data, want) {
					t.Fatalf("request = %s %v", path, data)
				}
				return test.transport, []byte(test.body)
			}
			message, code := m.RecommendSong(34)
			if (code == _struct.Success) != test.success || message != test.message || requests != 1 {
				t.Fatalf("recommend = %q %v, requests=%d", message, code, requests)
			}
			if player.loaded != 12 || player.index != 0 || player.starts != 0 || len(player.songs) != 2 {
				t.Fatalf("recommend changed personal playback: %+v", player)
			}
		})
	}
}

func TestRoomOperationsRejectInvalidContextBeforeNetwork(t *testing.T) {
	for _, test := range []struct {
		name string
		kind RoomKind
		room string
		id   int64
	}{
		{"zero ID", KindMulti, "room", 0},
		{"negative ID", KindMulti, "room", -1},
		{"double room", KindDouble, "room", 12},
		{"no room", KindMulti, "", 12},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.kind, m.room.RoomID = test.kind, test.room
			m.multi.checkToken = func() string { t.Fatal("unexpected token request"); return "" }
			m.multi.request = func(string, map[string]string) (float64, []byte) { t.Fatal("unexpected request"); return 0, nil }
			if _, code := m.RecommendSong(test.id); code == _struct.Success {
				t.Fatal("invalid recommendation accepted")
			}
			if _, code := m.UpvoteSong(test.id, "102"); code == _struct.Success {
				t.Fatal("invalid upvote accepted")
			}
			if _, code := m.RemoveRecommendedSong(test.id, "102"); code == _struct.Success {
				t.Fatal("invalid removal accepted")
			}
			if test.kind != KindMulti || test.room == "" {
				if _, code := m.RequestSkip(); code == _struct.Success {
					t.Fatal("invalid skip accepted")
				}
				if _, code := m.WaitingSongs(""); code == _struct.Success {
					t.Fatal("invalid queue request accepted")
				}
				if m.MultiSessionID() != 0 {
					t.Fatal("multi session exposed outside a multi room")
				}
				if _, code := m.PlayedSongs(); code == _struct.Success {
					t.Fatal("invalid played request accepted")
				}
			}
		})
	}
}

func TestRequestSkipRetriesOnlyExplicitlyAndResetsOnNewBizID(t *testing.T) {
	m, _ := roomOperationManager()
	writes := 0
	bizID := "101"
	m.multi.request = func(path string, data map[string]string) (float64, []byte) {
		if path == "/api/listen/together/multi/match/status/get" {
			return 200, roomOperationStatus("room", 12, bizID)
		}
		writes++
		if writes == 1 {
			return 200, []byte(`{"code":200,"data":{"failedCode":5,"message":"稍后重试"}}`)
		}
		if data["bizId"] != bizID {
			t.Fatalf("wrong recommendation: %v", data)
		}
		return 200, []byte(`{"code":200,"data":{"failedCode":0}}`)
	}
	if message, code := m.RequestSkip(); code == _struct.Success || message != "稍后重试" || writes != 1 {
		t.Fatalf("failure retried or reason lost: %q %v %d", message, code, writes)
	}
	if _, code := m.RequestSkip(); code != _struct.Success || writes != 2 {
		t.Fatalf("explicit retry failed: %v %d", code, writes)
	}
	bizID = "102"
	m.snapshot.SongBizID = bizID
	if _, code := m.RequestSkip(); code != _struct.Success || writes != 3 {
		t.Fatalf("same song with new recommendation rejected: %v %d", code, writes)
	}
}

func TestWaitingSongsPreservesRecommendationOrderAndMetadata(t *testing.T) {
	m, player := roomOperationManager()
	m.multi.request = func(path string, data map[string]string) (float64, []byte) {
		var page struct {
			Size   int    `json:"size"`
			Cursor string `json:"cursor"`
		}
		if err := json.Unmarshal([]byte(data["page"]), &page); err != nil {
			t.Fatal(err)
		}
		if path != "/api/listen/together/multi/match/wait/song/list" || data["roomId"] != "room" || page.Size <= 20 || page.Cursor != "previous" {
			t.Fatalf("queue request = %s %v", path, data)
		}
		return 200, []byte(`{"code":200,"data":{"songLists":[
			{"songInfo":{"resourceId":12,"bizId":"101","title":"current"}},
			{"songInfo":{"resourceId":"12","bizId":102,"title":"same music","artistName":["A","B"],"coverUrl":"cover","uped":false,"upCnt":"3"},"rcmdUid":"7","nickname":"Alice","uped":true,"selfRcmd":true},
			{"songInfo":{"resourceId":34,"bizId":"103","title":"other","uped":true,"upCnt":4},"rcmdUid":8,"nickname":"Bob","uped":false},
			{"songInfo":{"resourceId":12,"bizId":"104","title":"same music again","uped":"unknown","upCnt":-1},"uped":true}
		],"page":{"more":true,"cursor":"next"}}}`)
	}
	page, code := m.WaitingSongs("previous")
	if code != _struct.Success || !page.HasMore || page.Cursor != "next" || len(page.Entries) != 3 {
		t.Fatalf("queue = %+v %v", page, code)
	}
	if page.Entries[0].BizID != "102" || page.Entries[1].BizID != "103" || page.Entries[2].BizID != "104" || page.Entries[0].Song.Id != 12 || page.Entries[2].Song.Id != 12 {
		t.Fatalf("recommendation order/dedup = %+v", page.Entries)
	}
	entry := page.Entries[0]
	if entry.Song.Name != "same music" || entry.Song.ArtistName() != "A,B" || entry.Song.PicUrl != "cover" || entry.Recommender != "Alice" || entry.UserID != 7 {
		t.Fatalf("metadata = %+v", entry)
	}
	if entry.Uped || entry.UpCount != 3 || !entry.SelfRecommended || !page.Entries[1].Uped || page.Entries[1].UpCount != 4 || page.Entries[1].SelfRecommended || !page.Entries[2].Uped || page.Entries[2].UpCount != 0 {
		t.Fatalf("recommendation votes = %+v", page.Entries)
	}
	if player.loaded != 12 || player.starts != 0 || len(player.songs) != 2 {
		t.Fatalf("queue read changed player: %+v", player)
	}
}

func TestWaitingSongsRejectsIncompletePaginationAndMalformedEntries(t *testing.T) {
	for _, body := range []string{
		`{"code":200,"data":{"songLists":[],"page":{"more":true}}}`,
		`{"code":200,"data":{"songLists":[],"page":{"more":true,"cursor":"old"}}}`,
		`{"code":200,"data":{"songLists":[],"page":{}}}`,
		`{"code":200,"data":{"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":null,"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":0,"bizId":"2"}}],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12}}],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":9223372036854775808,"bizId":"2"}}],"page":{"more":false}}}`,
		`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":1.5}}],"page":{"more":false}}}`,
		`{"code":302,"message":"login"}`,
	} {
		t.Run(body, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.multi.request = func(string, map[string]string) (float64, []byte) { return 200, []byte(body) }
			if page, code := m.WaitingSongs("old"); code == _struct.Success {
				t.Fatalf("accepted incomplete or invalid page: %+v", page)
			}
		})
	}
}

func TestWaitingSongsEmptyCompletePage(t *testing.T) {
	m, _ := roomOperationManager()
	m.multi.request = func(string, map[string]string) (float64, []byte) {
		return 200, []byte(`{"code":200,"data":{"songLists":[],"page":{"more":false}}}`)
	}
	page, code := m.WaitingSongs("")
	if code != _struct.Success || page.HasMore || len(page.Entries) != 0 {
		t.Fatalf("empty page = %+v %v", page, code)
	}
}

func TestLateRoomResultsDoNotRestoreDepartedSession(t *testing.T) {
	for _, operation := range []string{"skip", "recommend", "queue"} {
		t.Run(operation, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				m.mu.Lock()
				m.room, m.snapshot = Room{}, RoomSnapshot{}
				m.session++
				m.skippedBizID = ""
				m.mu.Unlock()
				switch path {
				case "/api/listen/together/multi/match/status/get":
					return 200, roomOperationStatus("room", 12, "101")
				case "/api/listen/together/multi/match/wait/song/list":
					return 200, []byte(`{"code":200,"data":{"songLists":[],"page":{"more":false}}}`)
				default:
					return 200, []byte(`{"code":200,"data":{"failedCode":0}}`)
				}
			}
			var code _struct.ResCode
			switch operation {
			case "skip":
				_, code = m.RequestSkip()
			case "recommend":
				_, code = m.RecommendSong(34)
			case "queue":
				_, code = m.WaitingSongs("")
			}
			if code == _struct.Success || m.room.RoomID != "" || m.skippedBizID != "" {
				t.Fatalf("late %s restored old state: %v %+v", operation, code, m.snapshot)
			}
		})
	}
}

func TestWaitingMutationsFindExactRecommendationOnLaterPage(t *testing.T) {
	for _, operation := range []string{"2", "7"} {
		t.Run(operation, func(t *testing.T) {
			m, player := roomOperationManager()
			m.userID = 7
			var requests []string
			m.multi.checkToken = func() string {
				requests = append(requests, "token")
				return "test-token"
			}
			m.multi.request = func(path string, data map[string]string) (float64, []byte) {
				switch path {
				case "/api/listen/together/multi/match/status/get":
					requests = append(requests, "status")
					return 200, roomOperationStatus("room", 12, "101")
				case "/api/listen/together/multi/match/wait/song/list":
					var page struct{ Cursor string }
					if err := json.Unmarshal([]byte(data["page"]), &page); err != nil {
						t.Fatal(err)
					}
					requests = append(requests, "page:"+page.Cursor)
					if page.Cursor == "" {
						return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":"102"},"rcmdUid":8}],"page":{"more":true,"cursor":"next"}}}`)
					}
					if page.Cursor != "next" {
						t.Fatalf("unexpected cursor: %q", page.Cursor)
					}
					return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":12,"bizId":"103"},"rcmdUid":7,"selfRcmd":false}],"page":{"more":false}}}`)
				default:
					requests = append(requests, "write")
					want := map[string]string{"roomId": "room", "songId": "12", "bizId": "103", "operate": operation, "checkToken": "test-token"}
					if path != "/api/listen/together/multi/match/song/operate" || !reflect.DeepEqual(data, want) {
						t.Fatalf("request = %s %v", path, data)
					}
					return 200, []byte(`{"code":200,"data":{"failedCode":0,"result":true}}`)
				}
			}
			mutate := m.UpvoteSong
			if operation == "7" {
				mutate = m.RemoveRecommendedSong
			}
			if message, code := mutate(12, "103"); code != _struct.Success || message != "" {
				t.Fatalf("mutation = %q %v", message, code)
			}
			if !reflect.DeepEqual(requests, []string{"token", "status", "page:", "page:next", "status", "write"}) {
				t.Fatalf("request order = %v", requests)
			}
			if player.loaded != 12 || player.index != 0 || player.starts != 0 || len(player.seeks) != 0 || player.state != types.Playing || len(player.songs) != 2 {
				t.Fatalf("mutation changed local playback: %+v", player)
			}
		})
	}
}

func TestWaitingMutationsRejectUnavailableOrUnownedRecommendations(t *testing.T) {
	for _, test := range []struct {
		name, room, current, entries, target string
		userID                               int64
	}{
		{"other room", "other", "101", ``, "102", 7},
		{"currently playing", "room", "102", ``, "102", 7},
		{"removed", "room", "101", ``, "102", 7},
		{"same song different recommendation", "room", "101", `{"songInfo":{"resourceId":12,"bizId":"103"},"rcmdUid":7}`, "102", 7},
		{"same recommendation wrong song", "room", "101", `{"songInfo":{"resourceId":34,"bizId":"102"},"rcmdUid":7}`, "102", 7},
		{"other account claims self", "room", "101", `{"songInfo":{"resourceId":12,"bizId":"102"},"rcmdUid":8,"selfRcmd":true}`, "102", 7},
		{"missing recommender", "room", "101", `{"songInfo":{"resourceId":12,"bizId":"102"},"selfRcmd":true}`, "102", 7},
		{"unknown current account", "room", "101", `{"songInfo":{"resourceId":12,"bizId":"102"},"rcmdUid":0,"selfRcmd":true}`, "102", 0},
		{"missing recommendation ID", "room", "101", ``, "", 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.userID = test.userID
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				switch path {
				case "/api/listen/together/multi/match/status/get":
					return 200, roomOperationStatus(test.room, 12, test.current)
				case "/api/listen/together/multi/match/wait/song/list":
					return 200, []byte(`{"code":200,"data":{"songLists":[` + test.entries + `],"page":{"more":false}}}`)
				default:
					t.Fatal("wrote a removal for an unavailable or unowned recommendation")
					return 0, nil
				}
			}
			if _, code := m.RemoveRecommendedSong(12, test.target); code == _struct.Success {
				t.Fatal("invalid removal accepted")
			}
		})
	}
}

func TestUpvoteAlreadyUpedDoesNotWrite(t *testing.T) {
	m, _ := roomOperationManager()
	m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
		switch path {
		case "/api/listen/together/multi/match/status/get":
			return 200, roomOperationStatus("room", 12, "101")
		case "/api/listen/together/multi/match/wait/song/list":
			return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":34,"bizId":"102","uped":true},"rcmdUid":8}],"page":{"more":false}}}`)
		default:
			t.Fatal("wrote an already confirmed upvote")
			return 0, nil
		}
	}
	for range 2 {
		if message, code := m.UpvoteSong(34, "102"); code != _struct.Success || message != "" {
			t.Fatalf("confirmed vote = %q %v", message, code)
		}
	}
}

func TestWaitingMutationsPreserveFailureAndRetryOnlyExplicitly(t *testing.T) {
	for _, operation := range []string{"2", "7"} {
		for _, failure := range []struct{ name, body string }{
			{"business", `{"code":200,"data":{"failedCode":5,"message":"稍后重试"}}`},
			{"false result", `{"code":200,"data":{"failedCode":0,"result":false,"message":"稍后重试"}}`},
			{"null result", `{"code":200,"data":{"failedCode":0,"result":null,"message":"稍后重试"}}`},
			{"malformed result", `{"code":200,"data":{"failedCode":0,"result":"true","message":"稍后重试"}}`},
			{"missing failedCode", `{"code":200,"data":{"result":true,"message":"稍后重试"}}`},
		} {
			t.Run(operation+"/"+failure.name, func(t *testing.T) {
				m, _ := roomOperationManager()
				m.userID = 7
				writes := 0
				m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/listen/together/multi/match/status/get":
						return 200, roomOperationStatus("room", 12, "101")
					case "/api/listen/together/multi/match/wait/song/list":
						return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":34,"bizId":"102"},"rcmdUid":7}],"page":{"more":false}}}`)
					default:
						writes++
						if writes == 1 {
							return 200, []byte(failure.body)
						}
						return 200, []byte(`{"code":200,"data":{"failedCode":0}}`)
					}
				}
				mutate := m.UpvoteSong
				if operation == "7" {
					mutate = m.RemoveRecommendedSong
				}
				if message, code := mutate(34, "102"); code == _struct.Success || message != "稍后重试" || writes != 1 {
					t.Fatalf("failure retried or reason lost: %q %v %d", message, code, writes)
				}
				if message, code := mutate(34, "102"); code != _struct.Success || message != "" || writes != 2 {
					t.Fatalf("explicit retry = %q %v %d", message, code, writes)
				}
			})
		}
	}
}

func TestWaitingMutationsRejectDepartedSessions(t *testing.T) {
	for _, operation := range []string{"2", "7"} {
		for _, leaveAt := range []string{"token", "status", "page", "write"} {
			t.Run(operation+"/"+leaveAt, func(t *testing.T) {
				m, _ := roomOperationManager()
				m.userID = 7
				depart := func(stage string) {
					if stage == leaveAt {
						m.mu.Lock()
						m.room, m.snapshot = Room{}, RoomSnapshot{}
						m.session++
						m.mu.Unlock()
					}
				}
				m.multi.checkToken = func() string { depart("token"); return "test-token" }
				writes := 0
				m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/listen/together/multi/match/status/get":
						depart("status")
						return 200, roomOperationStatus("room", 12, "101")
					case "/api/listen/together/multi/match/wait/song/list":
						depart("page")
						return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":34,"bizId":"102"},"rcmdUid":7}],"page":{"more":false}}}`)
					default:
						writes++
						depart("write")
						return 200, []byte(`{"code":200,"data":{"failedCode":0,"result":true}}`)
					}
				}
				mutate := m.UpvoteSong
				if operation == "7" {
					mutate = m.RemoveRecommendedSong
				}
				if _, code := mutate(34, "102"); code == _struct.Success || m.room.RoomID != "" || m.snapshot.RoomID != "" || (leaveAt != "write" && writes != 0) {
					t.Fatalf("departed session accepted: code=%v room=%+v writes=%d", code, m.room, writes)
				}
			})
		}
	}
}

func TestUpvoteRejectsUnavailableRecommendations(t *testing.T) {
	for _, test := range []struct{ name, current, entries string }{
		{"current", "102", `{"songInfo":{"resourceId":12,"bizId":"102","uped":true}}`},
		{"removed", "101", ``},
		{"other recommendation of same song", "101", `{"songInfo":{"resourceId":12,"bizId":"103","uped":true}}`},
		{"wrong song", "101", `{"songInfo":{"resourceId":34,"bizId":"102","uped":true}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, _ := roomOperationManager()
			m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
				switch path {
				case "/api/listen/together/multi/match/status/get":
					return 200, roomOperationStatus("room", 12, test.current)
				case "/api/listen/together/multi/match/wait/song/list":
					return 200, []byte(`{"code":200,"data":{"songLists":[` + test.entries + `],"page":{"more":false}}}`)
				default:
					t.Fatal("wrote an upvote for an unavailable recommendation")
					return 0, nil
				}
			}
			if _, code := m.UpvoteSong(12, "102"); code == _struct.Success {
				t.Fatal("unavailable upvote accepted")
			}
		})
	}
}

func TestWaitingMutationsPreserveReadFailureMessages(t *testing.T) {
	for _, operation := range []string{"2", "7"} {
		for _, failAt := range []string{"status", "page"} {
			t.Run(operation+"/"+failAt, func(t *testing.T) {
				m, _ := roomOperationManager()
				m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/listen/together/multi/match/status/get":
						if failAt == "status" {
							return 200, []byte(`{"code":500,"message":"状态不可用"}`)
						}
						return 200, roomOperationStatus("room", 12, "101")
					case "/api/listen/together/multi/match/wait/song/list":
						return 200, []byte(`{"code":500,"data":{"message":"列表不可用"}}`)
					default:
						t.Fatal("wrote after failed validation")
						return 0, nil
					}
				}
				mutate := m.UpvoteSong
				if operation == "7" {
					mutate = m.RemoveRecommendedSong
				}
				want := "状态不可用"
				if failAt == "page" {
					want = "列表不可用"
				}
				if message, code := mutate(34, "102"); code == _struct.Success || message != want {
					t.Fatalf("read failure = %q %v", message, code)
				}
			})
		}
	}
}

func TestWaitingMutationsRejectChangesDuringQueueScan(t *testing.T) {
	for _, operation := range []string{"2", "7"} {
		for _, change := range []string{"server playback", "local playback", "server room", "departed session", "status failure"} {
			t.Run(operation+"/"+change, func(t *testing.T) {
				m, _ := roomOperationManager()
				m.userID = 7
				statuses := 0
				m.multi.request = func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/listen/together/multi/match/status/get":
						statuses++
						if statuses > 1 {
							switch change {
							case "server playback":
								return 200, roomOperationStatus("room", 34, "102")
							case "server room":
								return 200, roomOperationStatus("other", 12, "101")
							case "departed session":
								m.mu.Lock()
								m.room, m.snapshot = Room{}, RoomSnapshot{}
								m.session++
								m.mu.Unlock()
							case "status failure":
								return 200, []byte(`{"code":500,"message":"播放状态不可用"}`)
							}
						}
						return 200, roomOperationStatus("room", 12, "101")
					case "/api/listen/together/multi/match/wait/song/list":
						if change == "local playback" {
							m.mu.Lock()
							m.snapshot.SongID, m.snapshot.SongBizID = 34, "102"
							m.mu.Unlock()
						}
						return 200, []byte(`{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":34,"bizId":"102"},"rcmdUid":7}],"page":{"more":false}}}`)
					default:
						t.Fatal("wrote a mutation after target or room changed")
						return 0, nil
					}
				}
				mutate := m.UpvoteSong
				if operation == "7" {
					mutate = m.RemoveRecommendedSong
				}
				message, code := mutate(34, "102")
				if code == _struct.Success || (change == "status failure" && message != "播放状态不可用") {
					t.Fatalf("changed target accepted or reason lost: %q %v", message, code)
				}
			})
		}
	}
}
