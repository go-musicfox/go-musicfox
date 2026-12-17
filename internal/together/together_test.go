package together

import (
	"strings"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestParseSyncState(t *testing.T) {
	body := []byte(`{
		"code": 200,
		"data": {
			"playCommand": {
				"clientSeq": 2, "serverSeq": 99, "userId": 42,
				"commandType": "GOTO", "playStatus": "PLAY",
				"progress": 1200, "formerSongId": "-1", "targetSongId": "347230"
			},
			"playlist": {
				"displayList": {"changed": true, "result": ["347230", "65766"]},
				"randomList": {"result": ["65766", "347230"]},
				"version": [{"userId": 42, "version": 3}]
			}
		}
	}`)
	state, err := parseSyncState(body)
	if err != nil {
		t.Fatal(err)
	}
	if state.Command.ServerSeq != 99 || state.Command.TargetSongID != "347230" || state.Command.UserID != 42 {
		t.Fatalf("unexpected command: %+v", state.Command)
	}
	if !sameIDs(state.Playlist.DisplayIDs, []int64{347230, 65766}) {
		t.Fatalf("unexpected display ids: %+v", state.Playlist.DisplayIDs)
	}
	if !sameIDs(state.Playlist.RandomIDs, []int64{65766, 347230}) {
		t.Fatalf("unexpected random ids: %+v", state.Playlist.RandomIDs)
	}
	if len(state.Playlist.Versions) != 1 || state.Playlist.Versions[0].Version != 3 {
		t.Fatalf("unexpected versions: %+v", state.Playlist.Versions)
	}
}

func TestParseStatusAndRoom(t *testing.T) {
	body := []byte(`{"code":200,"data":{"inRoom":true,"status":"CONNECTED","roomInfo":{
		"roomId":"abc","creatorId":7,"roomUsers":[{"userId":7,"nickname":"host"},{"userId":8,"nickname":"guest"}]
	}}}`)
	status, err := parseStatus(body)
	if err != nil {
		t.Fatal(err)
	}
	if !status.InRoom || status.Room.RoomID != "abc" || status.Room.CreatorID != 7 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(status.Room.Users) != 2 || status.Room.Users[1].Nickname != "guest" {
		t.Fatalf("unexpected users: %+v", status.Room.Users)
	}
}

type fakePlayer struct {
	songs  []structs.Song
	index  int
	state  types.State
	passed time.Duration
	seeks  []time.Duration
	loaded int64
	async  bool
	starts int
}

func (f *fakePlayer) CurSong() structs.Song {
	if f.index < 0 || f.index >= len(f.songs) {
		return structs.Song{}
	}
	return f.songs[f.index]
}
func (f *fakePlayer) CurSongIndex() int                       { return f.index }
func (f *fakePlayer) PlayingSongID() int64                    { return f.loaded }
func (f *fakePlayer) Playlist() []structs.Song                { return f.songs }
func (f *fakePlayer) State() types.State                      { return f.state }
func (f *fakePlayer) PassedTime() time.Duration               { return f.passed }
func (f *fakePlayer) Seek(d time.Duration)                    { f.seeks = append(f.seeks, d); f.passed = d }
func (f *fakePlayer) Pause()                                  { f.state = types.Paused }
func (f *fakePlayer) Resume()                                 { f.state = types.Playing }
func (f *fakePlayer) InitSongManager(i int, s []structs.Song) { f.index = i; f.songs = s }
func (f *fakePlayer) StartPlay() {
	f.starts++
	if !f.async {
		f.loaded = f.CurSong().Id
		f.state = types.Playing
		f.passed = 0
	}
}

func TestApplyRemoteGOTO(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, state: types.Paused}
	m := New(player)
	m.applyRemote(PlayCommand{
		CommandType: "GOTO", PlayStatus: "PLAY", Progress: 5000,
		TargetSongID: "2", ServerSeq: 1, UserID: 9,
	})
	if player.index != 1 || player.CurSong().Id != 2 {
		t.Fatalf("target not selected: index=%d song=%+v", player.index, player.CurSong())
	}
	if player.State() != types.Playing {
		t.Fatalf("state = %v", player.State())
	}
	if len(player.seeks) != 1 || player.seeks[0] != 5*time.Second {
		t.Fatalf("seek not applied: %+v", player.seeks)
	}
}

func TestApplyRemotePause(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, index: 0, loaded: 1, state: types.Playing}
	m := New(player)
	m.applyRemote(PlayCommand{
		CommandType: "PAUSE", PlayStatus: "PAUSE", Progress: 7000,
		TargetSongID: "1", ServerSeq: 2, UserID: 9,
	})
	if player.State() != types.Paused {
		t.Fatalf("state = %v", player.State())
	}
	if len(player.seeks) != 1 || player.seeks[0] != 7*time.Second {
		t.Fatalf("seek not applied: %+v", player.seeks)
	}
}

func TestPlaylistHelpers(t *testing.T) {
	songs := []structs.Song{{Id: 1}, {Id: 0}, {Id: 2}}
	if ids := playlistIDs(songs); !sameIDs(ids, []int64{1, 2}) {
		t.Fatalf("ids = %+v", ids)
	}
	if playlistHash(songs) != "1,2" {
		t.Fatalf("hash = %q", playlistHash(songs))
	}
	if playStatus(types.Playing) != "PLAY" || playStatus(types.Paused) != "PAUSE" {
		t.Fatal("unexpected play status mapping")
	}
}

func TestParseMultiSnapshot(t *testing.T) {
	body := []byte(`{"code":200,"data":{"multiLtRoomSnapshot":{
		"roomId":"room_m",
		"multiRoomInfoDTO":{"creatorId":7,"chatRoomId":"chat_1","roomBizType":2},
		"multiLtRoomUserAgg":{"onlineNums":2,"onlineUserInfos":[
			{"uid":7,"nickname":"host"},{"uid":8,"nickname":"guest"}
		]},
		"roomPlaySongInfo":{"playSong":{"songId":123,"songBizId":"98765432101234567890","songRcmdUid":8},"playedTime":4500,
			"songDuration":200000,"waitSongCount":9,"nextSongs":[{"songId":456},{"songId":789}]}
	}}}`)
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil {
		t.Fatal(err)
	}
	if room.RoomID != "room_m" || room.CreatorID != 7 || room.ChatRoomID != "chat_1" || room.Kind != KindMulti {
		t.Fatalf("unexpected room: %+v", room)
	}
	if snapshot.SongID != 123 || snapshot.SongBizID != "98765432101234567890" || snapshot.Progress != 4500*time.Millisecond || snapshot.OnlineCount != 2 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	if snapshot.CreatorID != 7 || snapshot.RoomBizType != 2 || snapshot.RecommenderID != 8 || snapshot.WaitSongCount != 9 || snapshot.Duration != 200*time.Second || !snapshot.Playing {
		t.Fatalf("missing multi room details: %+v", snapshot)
	}
	if !sameIDs(snapshot.NextSongIDs, []int64{456, 789}) {
		t.Fatalf("next songs = %+v", snapshot.NextSongIDs)
	}
}

func TestMultiRoomOptionalNumbers(t *testing.T) {
	body := []byte(`{"data":{"multiLtRoomSnapshot":{
		"roomId":"abc","multiRoomInfoDTO":{"creatorId":"7","roomBizType":"3"},
		"multiLtRoomUserAgg":{"onlineNums":"12","onlineUserInfos":[{"uid":"7"}]},
		"roomPlaySongInfo":{"playSong":{"songId":"10","songBizId":null,"songRcmdUid":"9007199254740993",
			"songDuration":"4000","waitSongCount":"0"},"playedTime":"5000"}
	}}}`)
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil || room.CreatorID != 7 || len(room.Users) != 1 || room.Users[0].UserID != 7 || snapshot.OnlineCount != 12 {
		t.Fatalf("string member data: %+v %+v %v", room, snapshot, err)
	}
	if snapshot.SongID != 10 || snapshot.RecommenderID != 9007199254740993 || snapshot.WaitSongCount != 0 || snapshot.RoomBizType != 3 || snapshot.Duration != 4*time.Second || snapshot.Progress != snapshot.Duration {
		t.Fatalf("string playback data: %+v", snapshot)
	}
	for _, fields := range []string{
		``,
		`,"waitSongCount":null,"songDuration":null`,
		`,"waitSongCount":-1,"songDuration":"-100"`,
		`,"waitSongCount":"many","songDuration":9223372036854775807`,
	} {
		body := []byte(`{"data":{"multiLtRoomSnapshot":{"roomId":"abc","multiRoomInfoDTO":{"creatorId":null,"roomBizType":{}},"roomPlaySongInfo":{"playSong":{"songId":10,"songBizId":"","songRcmdUid":"unknown"},"playedTime":3000` + fields + `}}}}`)
		_, snapshot, err := parseMultiSnapshot(body)
		if err != nil || snapshot.WaitSongCount != -1 || snapshot.Duration != 0 || snapshot.RecommenderID != 0 || snapshot.Progress != 3*time.Second || !snapshot.Playing {
			t.Fatalf("invalid optional metadata %q disrupted playback: %+v %v", fields, snapshot, err)
		}
	}
}

func TestMultiRoomProgressBounds(t *testing.T) {
	for _, tc := range []struct {
		info    string
		playing bool
	}{
		{`{"songDuration":60000,"playedTime":1000}`, false},
		{`{"playSong":{"songId":1},"startTime":9223372036854775807}`, true},
		{`{"playSong":{"songId":1},"playedTime":-1}`, true},
	} {
		_, snapshot, err := parseMultiSnapshot([]byte(`{"data":{"multiLtRoomSnapshot":{"roomId":"room","roomPlaySongInfo":` + tc.info + `}}}`))
		if err != nil || snapshot.Playing != tc.playing || snapshot.Progress != 0 || snapshot.Duration != 0 {
			t.Fatalf("invalid timing for %s: %+v %v", tc.info, snapshot, err)
		}
	}
}

func TestMultiShareLinkRoundTrip(t *testing.T) {
	link := BuildShareLink(KindMulti, "room_m", 42)
	invite, ok := ParseInvite(link)
	if !ok || invite.Kind != KindMulti || invite.RoomID != "room_m" || invite.InviterUID != "42" {
		t.Fatalf("unexpected invite: %+v, ok=%v", invite, ok)
	}
}

func TestSnapshotFallsBackToPlayer(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1, Name: "song", Artists: []structs.Artist{{Name: "artist"}}, Duration: time.Minute}}, state: types.Playing, passed: 3 * time.Second}
	m := New(player)
	room, err := parseRoom([]byte(`{"data":{"roomInfo":{"roomId":"double","creatorId":"1","roomUsers":[{"userId":"1","nickname":"a"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m.room = room
	snapshot, ok := m.Snapshot()
	if !ok || snapshot.RoomID != "double" || snapshot.CreatorID != 1 || snapshot.OnlineCount != 1 || len(snapshot.Members) != 1 || snapshot.Members[0].UserID != 1 || snapshot.WaitSongCount != -1 {
		t.Fatalf("unexpected room: %+v, ok=%v", snapshot, ok)
	}
	if snapshot.SongID != 1 || snapshot.SongName != "song" || snapshot.Artists != "artist" || !snapshot.Playing || snapshot.Progress != 3*time.Second || snapshot.Duration != time.Minute {
		t.Fatalf("unexpected playback: %+v", snapshot)
	}
	player.state, player.passed = types.Paused, 4*time.Second
	if snapshot, _ = m.Snapshot(); snapshot.Playing || snapshot.Progress != 4*time.Second {
		t.Fatalf("stale local playback: %+v", snapshot)
	}
}

func TestRoomSummaryWithoutPlayer(t *testing.T) {
	m := New(nil)
	if _, ok := m.RoomSummary(); ok || m.RefreshSnapshot() {
		t.Fatal("reported a room outside a session")
	}
	m.room = Room{RoomID: "double", CreatorID: 5, Users: []RoomUser{{UserID: 5}}}
	summary, ok := m.RoomSummary()
	if !ok || summary.Kind != KindDouble || summary.RoomID != "double" || summary.CreatorID != 5 || summary.OnlineCount != 1 || len(summary.Members) != 1 || &summary.Members[0] != &m.room.Users[0] {
		t.Fatalf("missing or copied double room members: %+v", summary)
	}
	m.room = Room{RoomID: "multi", Kind: KindMulti, CreatorID: 7}
	m.snapshot = RoomSnapshot{OnlineCount: 9, Members: []RoomUser{{UserID: 7}}}
	summary, ok = m.RoomSummary()
	if !ok || summary.Kind != KindMulti || summary.RoomID != "multi" || summary.CreatorID != 7 || summary.OnlineCount != 9 || len(summary.Members) != 1 || &summary.Members[0] != &m.snapshot.Members[0] {
		t.Fatalf("missing or copied multi room members: %+v", summary)
	}
}

func TestParseRoomCheck(t *testing.T) {
	check, err := parseRoomCheck([]byte(`{"code":200,"data":{"joinable":false,"status":"FULL","copywriting":"一起听已失效，可邀请好友进入新的一起听"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if check.Joinable || check.Status != "FULL" || !strings.Contains(check.Message, "已失效") {
		t.Fatalf("unexpected room check: %+v", check)
	}
	check, err = parseRoomCheck([]byte(`{"code":200,"data":{"joinable":true,"status":"AVAILABLE"}}`))
	if err != nil || !check.Joinable {
		t.Fatalf("expected joinable room: %+v err=%v", check, err)
	}
}
