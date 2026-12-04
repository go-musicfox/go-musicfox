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
		"multiRoomInfoDTO":{"creatorId":7,"chatRoomId":"chat_1"},
		"multiLtRoomUserAgg":{"onlineNums":2,"onlineUserInfos":[
			{"uid":7,"nickname":"host"},{"uid":8,"nickname":"guest"}
		]},
		"roomPlaySongInfo":{"playSong":{"songId":123,"songBizId":"98765432101234567890"},"playedTime":4500,
			"songDuration":200000,"nextSongs":[{"songId":456},{"songId":789}]}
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
	if !sameIDs(snapshot.NextSongIDs, []int64{456, 789}) {
		t.Fatalf("next songs = %+v", snapshot.NextSongIDs)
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
	player := &fakePlayer{songs: []structs.Song{{Id: 1, Name: "song", Album: structs.Album{Name: "album"}}}, state: types.Playing, passed: 3 * time.Second}
	m := New(player)
	m.mu.Lock()
	m.room = Room{RoomID: "double", Kind: KindDouble, Users: []RoomUser{{UserID: 1, Nickname: "a"}}}
	m.mu.Unlock()
	snapshot, ok := m.Snapshot()
	if !ok || snapshot.RoomID != "double" || snapshot.SongID != 1 || snapshot.Progress != 3*time.Second {
		t.Fatalf("unexpected snapshot: %+v, ok=%v", snapshot, ok)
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
