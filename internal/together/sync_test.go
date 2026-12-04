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

func TestSyncJoinAcceptsInitialZeroSequence(t *testing.T) {
	player := &fakePlayer{songs: []structs.Song{{Id: 1}}, state: types.Stopped}
	m := syncManager(player)
	state := SyncState{Command: PlayCommand{CommandType: "PLAY", PlayStatus: "PLAY", TargetSongID: "1", UserID: 9}}
	m.applySync(state)
	m.applySync(state)
	if player.loaded != 1 || player.starts != 1 || len(player.seeks) != 1 {
		t.Fatalf("initial zero-sequence playback not applied exactly once: %+v", player)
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
