package together

import (
	"errors"
	"testing"
)

func TestRoomHistoryReportPermission(t *testing.T) {
	record := RoomRecord{Kind: KindDouble, RoomID: "past", Members: []RoomUser{{UserID: 8, Nickname: "听友"}}, ltType: 1, canInvite: true}
	for _, allowed := range []bool{false, true} {
		api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
			if params["roomId"] != "past" {
				t.Fatal("wrong room")
			}
			switch path {
			case historyAPI + "record/get":
				if allowed {
					return 200, []byte(`{"code":200,"data":{"roomId":"past","userId":7,"anotherUserId":8,"canInvite":true,"commonLikedSongCount":4}}`)
				}
				return 200, []byte(`{"code":200,"data":{"roomId":"past","userId":7,"anotherUserId":9,"canInvite":true}}`)
			case historyAPI + "room/check":
				return 200, []byte(`{"code":200,"data":{"status":"EXPIRED","joinable":true}}`)
			case historyAPI + "room/songs/list":
				return 200, []byte(`{"code":200,"data":{"songIds":["33","2","33"]}}`)
			default:
				t.Fatal(path)
				return 0, nil
			}
		}}
		detail := api.historyDetail(t.Context(), record, 7)
		if !detail.ReportLoaded || detail.Check.Joinable || (len(detail.Record.Invitees(7)) == 1) != allowed || len(detail.SongIDs) != 3 || detail.SongIDs[2] != 33 || (allowed && detail.CommonLikes != 4) {
			t.Fatal(detail)
		}
	}
}

func TestRoomHistoryEmptySongs(t *testing.T) {
	for _, tc := range []struct {
		data string
		ok   bool
	}{{`{"songIds":null}`, true}, {`{"songIds":[]}`, true}, {`{}`, false}} {
		api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
			if path == historyAPI+"room/songs/list" {
				return 200, []byte(`{"code":200,"data":` + tc.data + `}`)
			}
			return 500, nil
		}}
		d := api.historyDetail(t.Context(), RoomRecord{RoomID: "old"}, 7)
		if d.SongsLoaded != tc.ok || len(d.SongIDs) != 0 || d.Check.Joinable {
			t.Fatal(tc.data, d)
		}
	}
}

func TestRoomHistoryInvitationGuard(t *testing.T) {
	r := RoomRecord{Kind: KindMulti, RoomID: "old", canInvite: true, Members: []RoomUser{{UserID: 7, Nickname: "我"}, {UserID: 8, Nickname: "同伴"}, {UserID: 8, Nickname: "同伴"}, {Nickname: "匿名"}}}
	if users := r.Invitees(7); len(users) != 1 || users[0].UserID != 8 {
		t.Fatal(users)
	}
	m := &Manager{active: true, room: Room{RoomID: "current"}}
	for _, inv := range []Invite{{Kind: KindDouble, RoomID: "old", InviterID: "8"}, {Kind: KindMulti, RoomID: "wrong", InviterUID: "8"}, {Kind: KindMulti, RoomID: "old", InviterUID: "7"}} {
		if err := m.JoinHistory(t.Context(), r, inv, 7); !errors.Is(err, ErrHistoryInvite) {
			t.Fatal(err)
		}
	}
	if err := m.JoinHistory(t.Context(), r, Invite{Kind: KindMulti, RoomID: "old", InviterUID: "8"}, 7); !errors.Is(err, ErrMatchBusy) {
		t.Fatal(err)
	}
	if err := m.Reinvite(t.Context(), r, 7); !errors.Is(err, ErrMatchBusy) {
		t.Fatal(err)
	}
	if room, _ := m.RoomInfo(); room.RoomID != "current" {
		t.Fatal("existing room changed")
	}
}
