package together

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/together/mini"
)

const (
	matchStartJSON = `{"code":200,"data":{"success":true,"startMatchTimeMills":123,"maxWaitTimeMills":10000}}`
	matchAckJSON   = `{"code":200,"data":{"success":true,"multiLtRoomSnapshot":{"roomId":"matched","multiRoomInfoDTO":{"creatorId":42,"chatRoomId":"chat"},"multiLtRoomUserAgg":{"onlineUserInfos":[{"uid":42}]},"roomPlaySongInfo":{"playSong":{"songId":8}}}}}`
)

func TestMatchSongAndExit(t *testing.T) {
	var exited bool
	api := multiAPI{checkToken: func() string { return "check" }, request: func(path string, params map[string]string) (float64, []byte) {
		switch path {
		case matchPath:
			if params["songId"] != "7" || params["checkToken"] != "check" {
				t.Fatal("wrong match song or missing token")
			}
			return 200, []byte(matchStartJSON)
		case matchPath + "/ack":
			if params["roomId"] != "matched" || params["inviterUid"] != "0" || params["agree"] != "true" || params["checkToken"] != "check" {
				t.Fatal("wrong match ACK")
			}
			return 200, []byte(matchAckJSON)
		case matchPath + "/exit":
			if params["roomId"] != "matched" || params["exitType"] != "NORMAL_END" || exited {
				t.Fatal("invalid exit")
			}
			exited = true
			return 200, []byte(`{"code":200,"data":{"success":true}}`)
		default:
			t.Fatal(path)
			return 0, nil
		}
	}}
	room, snap, err := api.matchSong(t.Context(), 7, func(ctx context.Context, stamp int64) (string, error) {
		if _, ok := ctx.Deadline(); !ok || stamp != 123 {
			t.Fatal("missing deadline or stale notification cutoff")
		}
		return "matched", nil
	})
	if err != nil || room.RoomID != "matched" || room.Kind != KindMulti || room.CreatorID != 42 || room.ChatRoomID != "chat" || len(room.Users) != 1 || room.Users[0].UserID != 42 || snap.SongID != 8 || snap.RoomID != room.RoomID {
		t.Fatalf("room=%+v snapshot=%+v err=%v", room, snap, err)
	}
	if err := api.exitMatch(room.RoomID); err != nil || !exited {
		t.Fatalf("exit: %v", err)
	}
}

func TestMatchPreflightRejectsUncertainMembership(t *testing.T) {
	for _, tc := range []struct {
		double, multi string
		want          error
	}{
		{`{"inRoom":true}`, "", ErrMatchBusy},
		{`{"inRoom":false,"status":"MATCHING"}`, "", ErrMatchBusy},
		{`{"inRoom":false,"roomInfo":{"roomId":"existing"}}`, "", ErrMatchBusy},
		{`{}`, "", errMatchResponse},
		{`{"inRoom":false}`, `null`, errMatchResponse},
		{`{"inRoom":false}`, `{"status":"MATCHING"}`, ErrMatchBusy},
		{`{"inRoom":false}`, `{"status":"IDLE","multiLtRoomSnapshot":{"roomId":"existing"}}`, ErrMatchBusy},
		{`{"inRoom":false}`, `{"multiLtRoomSnapshot":{"roomId":"existing"}}`, errMatchResponse},
		{`{"inRoom":false}`, `{"status":"RECONNECT_SUCCESS"}`, ErrMatchBusy},
		{`{"inRoom":false}`, `{"success":false}`, ErrMatchRejected},
		{`{"inRoom":false}`, `{}`, ErrMatchLogin},
	} {
		api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
			switch path {
			case matchDoublePath:
				return 200, []byte(`{"code":200,"data":` + tc.double + `}`)
			case matchPath + "/status/get":
				if tc.multi != "" {
					return 200, []byte(`{"code":200,"data":` + tc.multi + `}`)
				}
			case matchIMTokenPath:
				if tc.multi == `{}` && params["bizTag"] == "platform" {
					return 200, []byte(`{"code":301}`)
				}
			}
			t.Fatalf("unexpected request after %v: %s", tc, path)
			return 0, nil
		}}
		if _, _, err := api.runMatch(t.Context(), 7, KindMulti); !errors.Is(err, tc.want) {
			t.Fatalf("preflight %v: %v", tc, err)
		}
	}
}

func TestMatchRejectionDoesNotExposeCredentials(t *testing.T) {
	for _, tc := range []struct {
		status     float64
		body, want string
	}{
		{493, `{"code":493,"message":"请求被拒绝","data":{"token":"private","accId":"123"}}`, "请求被拒绝（493）"},
		{200, `{"code":493}`, "该歌曲无法多人一起听（493）"},
		{200, `{"code":494,"message":"匹配失败"}`, "匹配失败（494）"},
		{200, `{"code":200,"data":{"success":false,"failedType":"SONG_UNAVAILABLE"}}`, "SONG_UNAVAILABLE"},
		{200, `{"code":494,"message":"\u001b[31mprivate"}`, "494"},
	} {
		api := multiAPI{checkToken: func() string { return "fixture" }, request: func(path string, params map[string]string) (float64, []byte) {
			if path != matchPath {
				t.Fatalf("unexpected write after rejection: %s", path)
			}
			return tc.status, []byte(tc.body)
		}}
		_, _, err := api.matchSong(t.Context(), 7, nil)
		if !errors.Is(err, ErrMatchRejected) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if err := matchError(matchIMTokenPath, 500, []byte(`{"message":"private"}`)); strings.Contains(err.Error(), "private") {
		t.Fatal("exposed IM credentials")
	}
}

func TestMatchAbortedBeforeAck(t *testing.T) {
	for _, reason := range []error{context.Canceled, context.DeadlineExceeded, mini.ErrMatchFailed, nil} {
		ctx, cancel := context.WithCancel(t.Context())
		var cancelled bool
		api := multiAPI{checkToken: func() string { return "token" }, request: func(path string, params map[string]string) (float64, []byte) {
			switch path {
			case matchPath:
				return 200, []byte(matchStartJSON)
			case matchPath + "/cancel":
				cancelled = true
				return 200, []byte(`{"code":200}`)
			default:
				t.Fatal("unexpected ACK or exit:", path)
				return 0, nil
			}
		}}
		_, _, err := api.matchSong(ctx, 7, func(context.Context, int64) (string, error) {
			if reason == nil {
				cancel()
			}
			return "matched", reason
		})
		cancel()
		want := reason
		if reason == mini.ErrMatchFailed {
			want = ErrMatchRejected
		} else if reason == nil {
			want = context.Canceled
		}
		if !errors.Is(err, want) || !cancelled {
			t.Fatalf("reason %v: cancelled=%v err=%v", reason, cancelled, err)
		}
	}
}

func TestMatchCancelledDuringSubmission(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		var cancelled bool
		api := multiAPI{checkToken: func() string { return "token" }, request: func(path string, params map[string]string) (float64, []byte) {
			switch path {
			case matchPath:
				cancel()
				if !accepted {
					return 493, []byte(`{"code":493}`)
				}
				return 200, []byte(matchStartJSON)
			case matchPath + "/cancel":
				cancelled = true
				return 200, []byte(`{"code":200}`)
			default:
				t.Fatal("unexpected request:", path)
				return 0, nil
			}
		}}
		_, _, err := api.matchSong(ctx, 7, nil)
		cancel()
		if !errors.Is(err, context.Canceled) || cancelled != accepted {
			t.Fatalf("accepted=%t cancelled=%t err=%v", accepted, cancelled, err)
		}
	}
}

func TestMatchLostOrLateAck(t *testing.T) {
	const reconnected = `{"code":200,"data":{"status":"RECONNECT_SUCCESS","multiLtRoomSnapshot":{"roomId":"matched"}}}`
	for _, tc := range []struct {
		ack, status string
		exit        bool
	}{
		{"", reconnected, true},
		{"", `{"code":200,"data":{"status":"MATCHING","multiLtRoomSnapshot":{"roomId":"matched"}}}`, false},
		{"", `{"code":200,"data":{}}`, false},
		{`{"code":200,"data":{"success":true,"multiLtRoomSnapshot":{"roomId":"other"}}}`, `{"code":200,"data":{"status":"RECONNECT_SUCCESS","multiLtRoomSnapshot":{"roomId":"other"}}}`, false},
		{matchAckJSON, "", true},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		var exited, queried bool
		api := multiAPI{checkToken: func() string { return "token" }, request: func(path string, params map[string]string) (float64, []byte) {
			switch path {
			case matchPath:
				return 200, []byte(matchStartJSON)
			case matchPath + "/ack":
				if tc.ack == matchAckJSON {
					cancel()
				}
				return 200, []byte(tc.ack)
			case matchPath + "/status/get":
				queried = true
				return 200, []byte(tc.status)
			case matchPath + "/exit":
				if params["roomId"] != "matched" || exited {
					t.Fatal("wrong or duplicate exit")
				}
				exited = true
				return 200, []byte(`{"code":200,"data":{"success":true}}`)
			default:
				t.Fatal("unexpected account-wide cleanup:", path)
				return 0, nil
			}
		}}
		room, snap, err := api.matchSong(ctx, 7, func(context.Context, int64) (string, error) { return "matched", nil })
		cancel()
		if err == nil || room.RoomID != "" || snap.RoomID != "" || exited != tc.exit || queried != (tc.status != "") || (tc.ack == matchAckJSON && !errors.Is(err, context.Canceled)) {
			t.Fatalf("%v: exit=%t query=%t err=%v", tc, exited, queried, err)
		}
	}
}
