package together

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestRemotePlayStartsSelectedButUnloadedSong(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, state: types.Stopped}
	m := New(player)
	m.applyRemote(PlayCommand{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "1"})
	if player.loaded != 1 || player.starts != 1 || player.state != types.Playing {
		t.Fatalf("remote PLAY did not load selected song: %+v", player)
	}
}

func TestRemoteSeekBackToBeginning(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Playing, passed: 8 * time.Second}
	m := New(player)
	m.applyRemote(PlayCommand{CommandType: "seek", PlayStatus: "PLAY", TargetSongID: "1", Progress: 0})
	if player.passed != 0 {
		t.Fatalf("remote seek to zero left progress at %s", player.passed)
	}
}

func syncManager(player *fakePlayer) *Manager {
	m := New(player)
	m.userID = 7
	m.loadSongs = func(ids []int64) ([]structs.Song, _struct.ResCode) {
		songs := make([]structs.Song, 0, len(ids))
		for _, id := range ids {
			songs = append(songs, structs.Song{Id: id})
		}
		return songs, _struct.Success
	}
	return m
}

func TestSyncRemoteStartsAfterJoiningIdleRoom(t *testing.T) {
	player := &fakePlayer{state: types.Stopped}
	m := syncManager(player)
	m.applySync(SyncState{})
	state, err := parseSyncState([]byte(`{"data":{"playCommand":{"commandType":"PLAY","playStatus":"PLAY","targetSongId":"2","progress":4000,"serverSeq":1,"userId":9},"playlist":{"displayList":{"result":["2","3"]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m.applySync(state)
	if player.loaded != 2 || player.state != types.Playing || player.passed != 4*time.Second {
		t.Fatalf("remote playback was not followed: %+v", player)
	}
	m.applySync(state)
	if player.starts != 1 || len(player.seeks) != 1 {
		t.Fatalf("unchanged poll restarted playback: %+v", player)
	}
}

func TestSyncJoinAlreadyPlayingAndPauseResumeSwitch(t *testing.T) {
	player := &fakePlayer{state: types.Stopped}
	m := syncManager(player)
	state := SyncState{
		Command:  PlayCommand{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "2", Progress: 12000, ServerSeq: 4, UserID: 9},
		Playlist: PlaylistSnapshot{DisplayIDs: []int64{1, 2}},
	}
	m.applySync(state)
	if player.loaded != 2 || player.passed != 12*time.Second || player.state != types.Playing {
		t.Fatalf("joining active playback failed: %+v", player)
	}
	for _, command := range []PlayCommand{
		{CommandType: "PAUSE", PlayStatus: "PAUSE", TargetSongID: "2", Progress: 13000, ServerSeq: 5, UserID: 9},
		{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "2", Progress: 13000, ServerSeq: 6, UserID: 9},
		{CommandType: "GOTO", PlayStatus: "PLAY", TargetSongID: "1", Progress: 0, ServerSeq: 7, UserID: 9},
	} {
		state.Command = command
		m.applySync(state)
		wantState := types.Playing
		if command.PlayStatus == "PAUSE" {
			wantState = types.Paused
		}
		if player.state != wantState || player.passed != time.Duration(command.Progress)*time.Millisecond || player.loaded != player.CurSong().Id {
			t.Fatalf("command %+v not followed: %+v", command, player)
		}
	}
	if player.starts != 2 {
		t.Fatalf("pause/resume unnecessarily restarted song: starts=%d", player.starts)
	}
}

func TestSyncPlaylistUpdatePreservesPlayingSong(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, index: 1, loaded: 2, state: types.Playing}
	m := syncManager(player)
	m.applySync(SyncState{Playlist: PlaylistSnapshot{DisplayIDs: []int64{3, 1, 2}}})
	if player.CurSong().Id != 2 || player.loaded != 2 || player.starts != 0 {
		t.Fatalf("playlist refresh changed current track: %+v", player)
	}
}

func TestRemoteSwitchDefersPauseAndSeekUntilLoaded(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, loaded: 1, state: types.Playing, passed: time.Second, async: true}
	m := syncManager(player)
	m.applyRemote(PlayCommand{CommandType: "GOTO", PlayStatus: "PAUSE", TargetSongID: "2", Progress: 9000})
	if player.state != types.Playing || player.passed != time.Second || len(player.seeks) != 0 {
		t.Fatalf("remote command affected previous audio: %+v", player)
	}
	m.applyPending()
	if len(player.seeks) != 0 {
		t.Fatal("seek applied before target audio loaded")
	}
	player.loaded, player.state, player.passed = 2, types.Playing, 0
	m.applyPending()
	if player.state != types.Paused || player.passed != 9*time.Second || m.pending != nil {
		t.Fatalf("pending remote state not applied: %+v", player)
	}
}

func TestSyncIgnoresOwnAndStaleCommands(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Playing}
	m := syncManager(player)
	m.applySync(SyncState{Command: PlayCommand{CommandType: "PAUSE", TargetSongID: "1", ServerSeq: 3, UserID: 7}})
	m.applySync(SyncState{Command: PlayCommand{CommandType: "PAUSE", TargetSongID: "1", ServerSeq: 2, UserID: 9}})
	if player.state != types.Playing || len(player.seeks) != 0 {
		t.Fatalf("own or stale command was replayed: %+v", player)
	}
}

func TestMultiStartsSelectedButUnloadedSong(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 2}}, state: types.Stopped, async: true}
	m := syncManager(player)
	m.applyMulti(Room{RoomID: "multi", Kind: KindMulti}, RoomSnapshot{SongID: 2, Progress: 8 * time.Second, Playing: true})
	if player.starts != 1 || len(player.seeks) != 0 {
		t.Fatalf("multi playback not queued before seek: %+v", player)
	}
	player.loaded, player.state = 2, types.Playing
	m.applyPending()
	if player.passed != 8*time.Second {
		t.Fatalf("multi playback not synchronized after loading: %+v", player)
	}
}

func TestMultiLoadedTrackAndRestart(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1, Name: "one", Artists: []structs.Artist{{Name: "artist"}}, Duration: time.Minute}},
		loaded: 1, state: types.Playing, passed: 10 * time.Second,
	}
	m := New(player)
	m.loadSongs = func([]int64) ([]structs.Song, _struct.ResCode) {
		t.Fatal("already loaded room song requested again")
		return nil, _struct.UnknownError
	}
	poll := func(info string) RoomSnapshot {
		t.Helper()
		room, snapshot, err := parseMultiSnapshot([]byte(`{"data":{"multiLtRoomSnapshot":{"roomId":"multi","roomPlaySongInfo":` + info + `}}}`))
		if err != nil {
			t.Fatal(err)
		}
		m.applyMulti(room, snapshot)
		got, _ := m.Snapshot()
		return got
	}
	s := poll(`{"playSong":{"songId":1,"songBizId":"21"}}`)
	if s.SongName != "one" || s.Artists != "artist" || s.Duration != time.Minute || s.Progress != 10*time.Second || len(player.seeks) != 0 {
		t.Fatalf("loaded song missing from room, or sought without timing: %+v seeks=%v", s, player.seeks)
	}
	s = poll(`{"playSong":{"songId":1,"songBizId":"22","songRcmdUid":9},"playedTime":0,"songDuration":58000}`)
	if s.SongName != "one" || s.Duration != 58*time.Second || s.RecommenderID != 9 || s.Progress != 0 || player.passed != 0 || player.starts != 0 {
		t.Fatalf("new recommendation of same song not synchronized: %+v player=%+v", s, player)
	}
}

func TestMultiSwitchDoesNotLeakOldTrack(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1, Name: "old", Duration: time.Minute}}, loaded: 1, state: types.Playing, passed: 30 * time.Second, async: true}
	m := syncManager(player)
	room := Room{RoomID: "multi", Kind: KindMulti}
	m.applyMulti(room, RoomSnapshot{SongID: 1, Playing: true, Artists: "old artist"})
	next := RoomSnapshot{SongID: 2, Playing: true, Progress: 3 * time.Second}
	m.loadSongs = func([]int64) ([]structs.Song, _struct.ResCode) { return nil, _struct.UnknownError }
	m.applyMulti(room, next)
	s, _ := m.Snapshot()
	if s.SongID != 2 || s.SongName != "" || s.Artists != "" || s.Duration != 0 || s.Progress != 3*time.Second {
		t.Fatalf("failed song load kept stale metadata or timing: %+v", s)
	}
	m.loadSongs = func([]int64) ([]structs.Song, _struct.ResCode) {
		return []structs.Song{{Id: 2, Name: "new", Artists: []structs.Artist{{Name: "new artist"}}, Duration: 2 * time.Minute}}, _struct.Success
	}
	m.applyMulti(room, next)
	next.Progress = 7 * time.Second
	m.applyMulti(room, next)
	s, _ = m.Snapshot()
	if s.SongName != "new" || s.Artists != "new artist" || s.Duration != 2*time.Minute || s.Progress != 7*time.Second || player.starts != 1 || len(player.seeks) != 0 {
		t.Fatalf("bad metadata or playback during load: %+v player=%+v", s, player)
	}
	player.loaded, player.passed = 2, 0
	m.applyPending()
	if player.passed != 7*time.Second || len(player.seeks) != 1 {
		t.Fatalf("pending load applied outdated progress: %+v", player)
	}
}

func TestSyncJoinAcceptsInitialZeroSequence(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, state: types.Stopped}
	m := syncManager(player)
	state := SyncState{Command: PlayCommand{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "1", UserID: 9}}
	m.applySync(state)
	m.applySync(state)
	if player.loaded != 1 || player.starts != 1 || len(player.seeks) != 0 {
		t.Fatalf("initial zero-sequence playback should start once without rewinding: %+v", player)
	}
}

func TestSyncSmallDriftPreservesPlaybackControls(t *testing.T) {
	p := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Playing, passed: time.Second}
	m := syncManager(p)
	for _, tc := range []struct {
		command string
		target  int64
		state   types.State
		want    time.Duration
		seeks   int
	}{
		{"PAUSE", 501, types.Paused, time.Second, 0},
		{"RESUME", 1499, types.Playing, time.Second, 0},
		{"PLAY", 1500, types.Playing, 1500 * time.Millisecond, 1},
		{"seek", 1400, types.Playing, 1400 * time.Millisecond, 2},
		{"PLAY", 0, types.Playing, 0, 3},
	} {
		m.applyRemote(PlayCommand{CommandType: tc.command, TargetSongID: "1", Progress: tc.target})
		if p.state != tc.state || p.passed != tc.want || len(p.seeks) != tc.seeks || m.lastProgress != tc.want {
			t.Fatalf("%s to %dms: player=%+v, sync baseline=%v", tc.command, tc.target, p, m.lastProgress)
		}
	}
}

func TestMultiStartupSkipsRedundantSeek(t *testing.T) {
	p := &fakePlayer{state: types.Stopped, async: true}
	m := syncManager(p)
	room := Room{RoomID: "multi", Kind: KindMulti}
	snapshot := RoomSnapshot{SongID: 2, Playing: true, progressKnown: true}
	m.applyMulti(room, snapshot)
	p.loaded, p.state, p.passed = 2, types.Playing, 180*time.Millisecond
	m.applyPending()
	if p.starts != 1 || len(p.seeks) != 0 || p.passed != 180*time.Millisecond {
		t.Fatalf("startup rewound a streaming song: %+v", p)
	}
	snapshot.Progress = 5 * time.Second
	m.applyMulti(room, snapshot)
	if len(p.seeks) != 1 || p.passed != snapshot.Progress {
		t.Fatalf("room drift was not corrected: %+v", p)
	}
}

func TestSyncOptionalProgress(t *testing.T) {
	for _, tc := range []struct {
		command, progress string
		want              time.Duration
		state             types.State
	}{
		{"PLAY", "", 8 * time.Second, types.Playing},
		{"PAUSE", `,"progress":null`, 8 * time.Second, types.Paused},
		{"RESUME", `,"progress":"invalid"`, 8 * time.Second, types.Playing},
		{"PLAY", `,"progress":0`, 0, types.Playing},
		{"seek", `,"progress":"0"`, 0, types.Playing},
		{"seek", `,"progress":"2500"`, 2500 * time.Millisecond, types.Playing},
	} {
		p := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Playing, passed: 8 * time.Second}
		m := syncManager(p)
		s, err := parseSyncState([]byte(`{"data":{"playCommand":{"targetSongId":"1","userId":9,"commandType":"` + tc.command + `"` + tc.progress + `}}}`))
		if err != nil {
			t.Fatal(err)
		}
		m.applySync(s)
		if p.state != tc.state || p.passed != tc.want || (len(p.seeks) == 0) != (tc.want == 8*time.Second) {
			t.Fatalf("%s%s: %+v", tc.command, tc.progress, p)
		}
	}
}

func TestSyncBufferingKeepsPositionUntilAudioStarts(t *testing.T) {
	p := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Buffering}
	m := syncManager(p)
	m.applyRemote(PlayCommand{CommandType: "PLAY", TargetSongID: "1", Progress: 12000})
	pause, err := parseSyncState([]byte(`{"data":{"playCommand":{"commandType":"PAUSE","userId":9}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m.applySync(pause)
	if p.starts != 0 || len(p.seeks) != 0 || p.state != types.Buffering {
		t.Fatalf("buffering was interrupted: %+v", p)
	}
	p.state = types.Playing
	m.applyPending()
	if p.state != types.Paused || p.passed != 12*time.Second || len(p.seeks) != 1 {
		t.Fatalf("lost pending position: %+v", p)
	}
}

func TestSyncPendingSmallSeekSurvivesUntimedPause(t *testing.T) {
	p := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Buffering}
	m := syncManager(p)
	m.applyRemote(PlayCommand{CommandType: "seek", TargetSongID: "1", Progress: 250})
	m.applyRemote(PlayCommand{CommandType: "PAUSE", progressMissing: true})
	p.state = types.Playing
	m.applyPending()
	if p.state != types.Paused || p.passed != 250*time.Millisecond || len(p.seeks) != 1 {
		t.Fatalf("untimed pause dropped a pending explicit seek: %+v", p)
	}
}

func TestSyncInterruptedStartupDoesNotReplayPendingCommand(t *testing.T) {
	for _, state := range []types.State{types.Interrupted, types.Paused} {
		p := &fakePlayer{songs: []structs.Song{{Id: 1}}, loaded: 1, state: types.Buffering}
		m := syncManager(p)
		m.applyRemote(PlayCommand{CommandType: "PLAY", TargetSongID: "1", Progress: 11000})
		p.state = state
		m.applyPending()
		p.state, p.passed = types.Playing, time.Second
		m.applyPending()
		if p.passed != time.Second || len(p.seeks) != 0 {
			t.Fatalf("stale command replayed after %d: %+v", state, p)
		}
	}
}

func TestRemotePauseDuringLoadDoesNotRestartTarget(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, loaded: 1, state: types.Playing, async: true}
	m := syncManager(player)
	m.applyRemote(PlayCommand{CommandType: "GOTO", PlayStatus: "PLAY", TargetSongID: "2", Progress: 9000})
	m.applyRemote(PlayCommand{CommandType: "PAUSE", PlayStatus: "PAUSE", TargetSongID: "2", Progress: 10000})
	if player.starts != 1 || len(player.seeks) != 0 {
		t.Fatalf("pause during load restarted target or sought old audio: %+v", player)
	}
	player.loaded, player.state, player.passed = 2, types.Playing, 0
	m.applyPending()
	if player.state != types.Paused || player.passed != 10*time.Second {
		t.Fatalf("latest command during load not applied: %+v", player)
	}
}

func TestSyncSongLookupFailureDoesNotConsumeCommand(t *testing.T) {
	player := &fakePlayer{state: types.Stopped}
	m := syncManager(player)
	load := m.loadSongs
	m.loadSongs = func([]int64) ([]structs.Song, _struct.ResCode) { return nil, _struct.UnknownError }
	state := SyncState{Command: PlayCommand{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "2", ServerSeq: 1, UserID: 9}}
	m.applySync(state)
	if m.commandSeen {
		t.Fatal("failed song lookup consumed remote command")
	}
	m.loadSongs = load
	m.applySync(state)
	if player.loaded != 2 || player.state != types.Playing {
		t.Fatalf("command was not followed after song lookup recovered: %+v", player)
	}
}

func TestRemotePendingDoesNotEchoSlowLoad(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, loaded: 1, state: types.Playing, async: true}
	m := syncManager(player)
	m.active, m.room.RoomID = true, "room"
	m.applyRemote(PlayCommand{CommandType: "GOTO", PlayStatus: "PLAY", TargetSongID: "2", Progress: 9000})
	m.suppressUntil = time.Now().Add(-time.Second)
	m.monitorLocal()
	if m.clientSeq != 0 {
		t.Fatal("pending remote load echoed as a local command")
	}
	player.loaded = 2
	m.applyPending()
	if !time.Now().Before(m.suppressUntil) {
		t.Fatal("remote apply did not restart echo suppression")
	}
}

func TestRemotePendingCancelledByLocalSelection(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}, {Id: 2}}, loaded: 1, state: types.Playing, async: true}
	m := syncManager(player)
	m.applyRemote(PlayCommand{CommandType: "GOTO", PlayStatus: "PAUSE", TargetSongID: "2", Progress: 9000})
	player.index = 0
	m.applyPending()
	if m.pending != nil || len(player.seeks) != 0 || player.state != types.Playing {
		t.Fatalf("cancelled remote load affected local selection: %+v", player)
	}
}

func TestMultiFinishedSongDoesNotResumeOrSeekBeforeSwitch(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1, Name: "one", Duration: time.Minute}},
		loaded: 1, state: types.Playing, passed: 58 * time.Second,
	}
	m := syncManager(player)
	room := Room{RoomID: "multi", Kind: KindMulti}
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: 58 * time.Second, Playing: true, progressKnown: true})

	// Local audio finishes before the server transitions to the next track.
	player.state, player.passed = types.Stopped, time.Minute
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: 55 * time.Second, Playing: true, progressKnown: true})
	if player.state != types.Stopped || player.starts != 0 || len(player.seeks) != 0 {
		t.Fatalf("finished room song was revived or sought: %+v", player)
	}

	// Once the server advances to the next track, playback starts normally.
	m.applyMulti(room, RoomSnapshot{SongID: 2, SongBizID: "22", Duration: time.Minute, Progress: 0, Playing: true, progressKnown: true})
	if player.loaded != 2 || player.state != types.Playing || player.starts != 1 {
		t.Fatalf("next room song did not start after waiting: %+v", player)
	}
}

func TestMultiFinishedSongRestartsOnNewBizID(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1, Name: "one", Duration: time.Minute}},
		loaded: 1, state: types.Playing, passed: 58 * time.Second,
	}
	m := syncManager(player)
	room := Room{RoomID: "multi", Kind: KindMulti}
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: 58 * time.Second, Playing: true, progressKnown: true})

	player.state, player.passed = types.Stopped, time.Minute
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "22", Duration: time.Minute, Progress: 0, Playing: true, progressKnown: true})
	if player.state != types.Playing || player.starts != 1 || player.passed != 0 {
		t.Fatalf("new recommendation of same song did not restart after stop: %+v", player)
	}
}

func TestMultiDoesNotResumeOldSongWhileNextSongLoads(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1, Duration: time.Minute}, {Id: 2, Duration: time.Minute}},
		loaded: 1, state: types.Playing, passed: 59 * time.Second,
	}
	m := syncManager(player)
	room := Room{RoomID: "multi", Kind: KindMulti}
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: 59 * time.Second, Playing: true, progressKnown: true})

	// NextSong(false) selected song 2 and paused song 1 while resolving song 2's URL.
	player.index = 1
	player.state = types.Paused
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: 54 * time.Second, Playing: true, progressKnown: true})
	if player.state != types.Paused || player.index != 1 || len(player.seeks) != 0 || player.starts != 0 {
		t.Fatalf("stale snapshot touched old track while next track loaded: %+v", player)
	}
}

func TestMultiDoesNotSeekBackAtClampedEnd(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1, Duration: time.Minute}},
		loaded: 1, state: types.Playing, passed: 64 * time.Second,
	}
	m := syncManager(player)
	room := Room{RoomID: "multi", Kind: KindMulti}
	m.applyMulti(room, RoomSnapshot{SongID: 1, SongBizID: "21", Duration: time.Minute, Progress: time.Minute, Playing: true, progressKnown: true})
	if len(player.seeks) != 0 || player.passed != 64*time.Second {
		t.Fatalf("clamped end-of-track snapshot sought backwards: %+v", player)
	}
}

func TestMonitorLocalIgnoresStoppedAndUnloadedTransition(t *testing.T) {
	player := &fakePlayer{
		songs:  []structs.Song{{Id: 1}, {Id: 2}},
		index:  1,
		loaded: 1,
		state:  types.Playing,
		passed: time.Minute,
	}
	m := syncManager(player)
	m.active, m.room.RoomID = true, "room"
	m.lastSongID, m.lastState, m.lastProgress = 1, types.Playing, 59*time.Second
	m.monitorLocal()
	if m.clientSeq != 0 {
		t.Fatalf("reported command before newly selected track loaded: clientSeq=%d", m.clientSeq)
	}
	player.index = 0
	player.state = types.Stopped
	m.monitorLocal()
	if m.clientSeq != 0 {
		t.Fatalf("reported command on natural track stop: clientSeq=%d", m.clientSeq)
	}
}
