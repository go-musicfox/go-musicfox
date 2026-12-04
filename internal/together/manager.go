package together

import (
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// Player is the subset of the playback controller used to sync Listen Together.
type Player interface {
	CurSong() structs.Song
	CurSongIndex() int
	PlayingSongID() int64
	Playlist() []structs.Song
	State() types.State
	PassedTime() time.Duration
	Seek(time.Duration)
	Pause()
	Resume()
	InitSongManager(int, []structs.Song)
	StartPlay()
}

// Manager owns one Listen Together room session, its heartbeat and poll loop.
type Manager struct {
	loadSongs func([]int64) ([]structs.Song, _struct.ResCode)
	player    Player
	multi     multiAPI
	requestMu sync.Mutex

	mu            sync.Mutex
	room          Room
	snapshot      RoomSnapshot
	kind          RoomKind
	userID        int64
	host          bool
	active        bool
	clientSeq     int64
	playlistVer   int64
	lastServerSeq int64
	commandSeen   bool
	pending       *PlayCommand
	lastSongID    int64
	lastState     types.State
	lastProgress  time.Duration
	lastPlaylist  string
	multiSongID   int64
	suppressUntil time.Time
	session       uint64
	skippedBizID  string

	stopCh chan struct{}
	doneCh chan struct{}
}

// New creates a Listen Together manager bound to the player.
func New(player Player) *Manager {
	return &Manager{player: player, loadSongs: fetchSongs}
}

// Create creates a double or multi-person room.
func (m *Manager) Create(userID int64, kind RoomKind) (Room, _struct.ResCode) {
	if kind == KindMulti {
		songID := m.player.CurSong().Id
		if songID <= 0 {
			ids := playlistIDs(m.player.Playlist())
			if len(ids) > 0 {
				songID = ids[0]
			}
		}
		room, snapshot, code := CreateMultiRoom(songID)
		if code != _struct.Success {
			return Room{}, code
		}
		m.mu.Lock()
		m.session++
		m.skippedBizID = ""
		m.room = room
		m.snapshot = snapshot
		m.kind = KindMulti
		m.userID = userID
		m.host = true
		m.clientSeq = 1
		m.mu.Unlock()
		m.start()
		return room, _struct.Success
	}

	room, code := CreateRoom()
	if code != _struct.Success {
		return Room{}, code
	}
	room.Kind = KindDouble
	m.mu.Lock()
	m.session++
	m.skippedBizID = ""
	m.room = room
	m.kind = KindDouble
	m.userID = userID
	m.host = true
	m.clientSeq = 1
	m.playlistVer = 1
	m.mu.Unlock()

	m.publishPlaylist()
	m.start()
	return room, _struct.Success
}

// Join accepts an invitation and starts syncing the room.
func (m *Manager) Join(invite Invite, userID int64) _struct.ResCode {
	roomID := invite.RoomID
	if invite.Kind == KindMulti {
		room, snapshot, code := JoinMultiRoom(invite.RoomID, invite.InviterUID)
		if code != _struct.Success {
			return code
		}
		m.mu.Lock()
		m.session++
		m.skippedBizID = ""
		m.room = room
		m.snapshot = snapshot
		m.kind = KindMulti
		m.userID = userID
		m.host = room.CreatorID == userID
		m.mu.Unlock()
		m.start()
		return _struct.Success
	}
	check, checkCode := FetchRoomCheck(roomID)
	notJoinable := checkCode == _struct.Success && !check.Joinable
	if notJoinable {
		slog.Warn("together room not joinable, trying accept anyway",
			"room_id", roomID, "status", check.Status, "message", check.Message)
	}
	if code := Accept(roomID, invite.InviterID); code != _struct.Success {
		if notJoinable {
			return RoomUnavailable
		}
		return code
	}
	room := Room{RoomID: roomID, Kind: KindDouble}
	if status, code := FetchStatus(); code == _struct.Success && status.Room.RoomID != "" {
		room = status.Room
	}
	m.mu.Lock()
	m.session++
	m.skippedBizID = ""
	m.room = room
	m.kind = KindDouble
	m.userID = userID
	m.host = room.CreatorID == userID
	m.clientSeq = 1
	m.mu.Unlock()

	m.pollSync()
	m.start()
	return _struct.Success
}

// Resume attaches to the account's current room after a restart.
func (m *Manager) Resume(userID int64) (Room, bool) {
	status, code := FetchStatus()
	if code == _struct.Success && status.InRoom && status.Room.RoomID != "" {
		status.Room.Kind = KindDouble
		m.mu.Lock()
		m.session++
		m.skippedBizID = ""
		m.room = status.Room
		m.kind = KindDouble
		m.userID = userID
		m.host = status.Room.CreatorID == userID
		m.clientSeq = 1
		m.mu.Unlock()
		m.pollSync()
		m.start()
		return status.Room, true
	}

	room, snapshot, code := FetchMultiStatus()
	if code != _struct.Success || room.RoomID == "" {
		return Room{}, false
	}
	m.mu.Lock()
	m.session++
	m.skippedBizID = ""
	m.room = room
	m.snapshot = snapshot
	m.kind = KindMulti
	m.userID = userID
	m.host = room.CreatorID == userID
	m.mu.Unlock()
	m.start()
	return room, true
}

// Leave ends the room and stops the heartbeat.
func (m *Manager) Leave() _struct.ResCode {
	m.mu.Lock()
	roomID := m.room.RoomID
	kind := m.kind
	m.session++
	m.skippedBizID = ""
	m.room = Room{}
	m.snapshot = RoomSnapshot{}
	m.mu.Unlock()
	m.stop()
	if roomID == "" {
		return _struct.Success
	}
	var code _struct.ResCode
	if kind == KindMulti {
		code = ExitMultiRoom(roomID)
	} else {
		code = EndRoom(roomID)
	}
	m.mu.Lock()
	m.room = Room{}
	m.snapshot = RoomSnapshot{}
	m.lastServerSeq = 0
	m.commandSeen = false
	m.pending = nil
	m.multiSongID = 0
	m.suppressUntil = time.Time{}
	m.active = false
	m.mu.Unlock()
	return code
}

// Close stops the session and best-effort ends the room.
func (m *Manager) Close() {
	code := m.Leave()
	if code != _struct.Success {
		slog.Debug("listen together room cleanup failed", "code", code)
	}
}

// Active reports whether a session loop is running.
func (m *Manager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

// RoomInfo returns the current room snapshot.
func (m *Manager) RoomInfo() (Room, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.room, m.room.RoomID != ""
}

func (m *Manager) start() {
	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return
	}
	m.active = true
	m.lastSongID = m.player.CurSong().Id
	m.lastState = m.player.State()
	m.lastProgress = m.player.PassedTime()
	m.lastPlaylist = playlistHash(m.player.Playlist())
	if m.snapshot.RoomID == "" {
		m.snapshot = m.buildSnapshotLocked()
	}
	m.stopCh = make(chan struct{})
	m.doneCh = make(chan struct{})
	stop, done := m.stopCh, m.doneCh
	m.mu.Unlock()

	go m.loop(stop, done)
}

func (m *Manager) stop() {
	m.mu.Lock()
	stop, done := m.stopCh, m.doneCh
	m.active = false
	m.stopCh, m.doneCh = nil, nil
	m.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if done != nil {
		<-done
	}
}

func (m *Manager) loop(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	poll := time.NewTicker(2 * time.Second)
	heartbeat := time.NewTicker(5 * time.Second)
	playback := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	defer heartbeat.Stop()
	defer playback.Stop()

	if m.kind == KindMulti {
		m.pollMulti()
	} else {
		m.pollSync()
	}
	m.heartbeat()
	for {
		select {
		case <-stop:
			return
		case <-playback.C:
			m.applyPending()
		case <-poll.C:
			if m.kind == KindMulti {
				m.pollMulti()
			} else {
				m.pollSync()
				m.monitorLocal()
			}
		case <-heartbeat.C:
			m.heartbeat()
		}
	}
}

func (m *Manager) pollSync() {
	m.mu.Lock()
	roomID := m.room.RoomID
	m.mu.Unlock()
	if roomID == "" {
		return
	}

	state, code := FetchSync(roomID)
	if code != _struct.Success {
		return
	}
	m.applySync(state)
}

func (m *Manager) applySync(state SyncState) {
	m.mu.Lock()
	host, userID := m.host, m.userID
	cmd := state.Command
	fresh := !m.commandSeen || cmd.ServerSeq > m.lastServerSeq
	m.mu.Unlock()
	if !host && len(state.Playlist.DisplayIDs) > 0 {
		m.applyPlaylist(state.Playlist.DisplayIDs)
	}
	if !fresh || cmd.CommandType == "" {
		return
	}
	if cmd.UserID != userID && !m.applyRemote(cmd) {
		return
	}
	m.mu.Lock()
	m.lastServerSeq = cmd.ServerSeq
	m.commandSeen = true
	m.mu.Unlock()
}

func (m *Manager) applyRemote(cmd PlayCommand) bool {
	cmd.CommandType = strings.ToUpper(cmd.CommandType)
	cmd.PlayStatus = strings.ToUpper(cmd.PlayStatus)
	m.mu.Lock()
	m.suppressUntil = time.Now().Add(3 * time.Second)
	loading := m.pending != nil && m.pending.TargetSongID == cmd.TargetSongID
	if loading {
		m.pending = &cmd
	} else {
		m.pending = nil
	}
	m.mu.Unlock()
	if loading {
		m.applyPending()
		return true
	}

	target, _ := strconv.ParseInt(cmd.TargetSongID, 10, 64)
	playlist := m.player.Playlist()
	if target > 0 {
		index := indexOfSong(playlist, target)
		if index < 0 {
			if songs, code := m.loadSongs([]int64{target}); code == _struct.Success && len(songs) > 0 {
				playlist = append(playlist, songs[0])
				index = len(playlist) - 1
			}
		}
		if index < 0 {
			return false
		}
		if m.player.CurSong().Id != target || m.player.PlayingSongID() != target || m.player.State() == types.Stopped || m.player.State() == types.Unknown {
			m.player.InitSongManager(index, playlist)
			// StartPlay only queues loading. Apply progress and pause after the
			// audio backend has actually started the target, not the selected row.
			m.mu.Lock()
			m.pending = &cmd
			m.mu.Unlock()
			m.player.StartPlay()
			m.applyPending()
			return true
		}
	}
	m.applyPlayback(cmd)
	return true
}

func (m *Manager) applyPending() {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return
	}
	target, _ := strconv.ParseInt(m.pending.TargetSongID, 10, 64)
	if m.player.CurSong().Id != target {
		m.pending = nil
		m.mu.Unlock()
		return
	}
	if m.player.PlayingSongID() != target || m.player.State() != types.Playing {
		m.mu.Unlock()
		return
	}
	cmd := *m.pending
	m.pending = nil
	m.suppressUntil = time.Now().Add(3 * time.Second)
	m.mu.Unlock()
	m.applyPlayback(cmd)
}

func (m *Manager) applyPlayback(cmd PlayCommand) {
	progress := time.Duration(cmd.Progress) * time.Millisecond
	// Zero is a valid seek target, including a remote restart of a track.
	m.player.Seek(progress)
	if cmd.PlayStatus == "PAUSE" || cmd.CommandType == "PAUSE" {
		m.player.Pause()
	} else if cmd.PlayStatus == "PLAY" || cmd.CommandType == "PLAY" || cmd.CommandType == "RESUME" {
		m.player.Resume()
	}
	target, _ := strconv.ParseInt(cmd.TargetSongID, 10, 64)
	m.rememberApplied(target, progress)
}

func (m *Manager) rememberApplied(songID int64, progress time.Duration) {
	m.mu.Lock()
	m.lastSongID = m.player.CurSong().Id
	m.lastState = m.player.State()
	m.lastProgress = progress
	if songID > 0 {
		m.lastSongID = songID
	}
	m.mu.Unlock()
}

func (m *Manager) monitorLocal() {
	m.mu.Lock()
	if !m.active || m.pending != nil || time.Now().Before(m.suppressUntil) {
		m.mu.Unlock()
		return
	}
	roomID := m.room.RoomID
	host := m.host
	lastSongID, lastState, lastProgress := m.lastSongID, m.lastState, m.lastProgress
	lastPlaylist, version := m.lastPlaylist, m.playlistVer
	m.mu.Unlock()
	if roomID == "" {
		return
	}

	song := m.player.CurSong()
	state := m.player.State()
	progress := m.player.PassedTime()

	var command string
	switch {
	case song.Id != lastSongID:
		command = "GOTO"
	case state != lastState:
		if state == types.Playing {
			command = "PLAY"
		} else {
			command = "PAUSE"
		}
	case absDuration(progress-lastProgress) > 3*time.Second:
		command = "seek"
	}
	if command != "" {
		m.sendCommand(command, song.Id, state, progress)
		m.mu.Lock()
		m.lastSongID, m.lastState, m.lastProgress = song.Id, state, progress
		m.clientSeq++
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		m.lastProgress = progress
		m.mu.Unlock()
	}

	if host {
		if hash := playlistHash(m.player.Playlist()); hash != lastPlaylist {
			m.mu.Lock()
			m.lastPlaylist = hash
			m.playlistVer = version + 1
			m.mu.Unlock()
			m.publishPlaylist()
		}
	}
}

func (m *Manager) sendCommand(command string, songID int64, state types.State, progress time.Duration) {
	m.mu.Lock()
	roomID := m.room.RoomID
	clientSeq := m.clientSeq
	m.mu.Unlock()
	if roomID == "" {
		return
	}
	_ = ReportCommand(roomID, command, playStatus(state), progress.Milliseconds(), strconv.FormatInt(songID, 10), clientSeq)
}

func (m *Manager) publishPlaylist() {
	m.mu.Lock()
	if m.kind == KindMulti {
		m.mu.Unlock()
		return
	}
	roomID := m.room.RoomID
	userID := m.userID
	version := m.playlistVer
	m.mu.Unlock()
	if roomID == "" {
		return
	}
	ids := playlistIDs(m.player.Playlist())
	_ = ReportPlaylist(roomID, strconv.FormatInt(userID, 10), version, ids, ids)
}

func (m *Manager) applyPlaylist(ids []int64) {
	if len(ids) == 0 {
		return
	}
	current := playlistIDs(m.player.Playlist())
	if sameIDs(current, ids) {
		return
	}
	songs, code := m.loadSongs(ids)
	if code != _struct.Success || len(songs) == 0 {
		return
	}
	index := indexOfSong(songs, m.player.CurSong().Id)
	if index < 0 {
		index = 0
	}
	m.player.InitSongManager(index, songs)
	m.mu.Lock()
	m.lastPlaylist = playlistHash(songs)
	m.lastSongID = m.player.CurSong().Id
	m.lastState = m.player.State()
	m.lastProgress = m.player.PassedTime()
	m.mu.Unlock()
}

func (m *Manager) heartbeat() {
	m.mu.Lock()
	roomID := m.room.RoomID
	kind := m.kind
	m.mu.Unlock()
	if roomID == "" {
		return
	}
	if kind == KindMulti {
		_ = MultiHeartbeat(roomID)
		return
	}
	song := m.player.CurSong()
	_ = Heartbeat(roomID, strconv.FormatInt(song.Id, 10), playStatus(m.player.State()), m.player.PassedTime().Milliseconds())
	if status, code := FetchStatus(); code == _struct.Success && status.InRoom && status.Room.RoomID != "" {
		status.Room.Kind = KindDouble
		m.mu.Lock()
		m.room = status.Room
		m.mu.Unlock()
	}
}

func (m *Manager) buildSnapshotLocked() RoomSnapshot {
	song := m.player.CurSong()
	return RoomSnapshot{
		RoomID:      m.room.RoomID,
		Kind:        m.room.Kind,
		Members:     m.room.Users,
		OnlineCount: len(m.room.Users),
		SongID:      song.Id,
		SongName:    song.Name,
		Artists:     song.ArtistName(),
		Progress:    m.player.PassedTime(),
		Playing:     m.player.State() == types.Playing,
	}
}

// Snapshot returns the latest room view for the status bar and detail page.
func (m *Manager) Snapshot() (RoomSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.room.RoomID == "" {
		return RoomSnapshot{}, false
	}
	snapshot := m.snapshot
	if m.room.Kind == KindDouble || snapshot.RoomID == "" {
		snapshot = m.buildSnapshotLocked()
	}
	if len(snapshot.Members) == 0 {
		snapshot.Members = m.room.Users
		snapshot.OnlineCount = len(snapshot.Members)
	}
	return snapshot, true
}

// RefreshSnapshot pulls the latest room state immediately.
func (m *Manager) RefreshSnapshot() {
	m.mu.Lock()
	kind := m.kind
	m.mu.Unlock()
	if kind == KindMulti {
		m.pollMulti()
		return
	}
	if status, code := FetchStatus(); code == _struct.Success && status.InRoom {
		m.mu.Lock()
		if status.Room.RoomID != "" {
			status.Room.Kind = KindDouble
			m.room = status.Room
		}
		m.snapshot = m.buildSnapshotLocked()
		m.mu.Unlock()
	}
}

// ShareLink returns the platform invite link for the current room.
func (m *Manager) ShareLink() string {
	m.mu.Lock()
	roomID, userID, kind := m.room.RoomID, m.userID, m.kind
	m.mu.Unlock()
	if roomID == "" {
		return ""
	}
	return BuildShareLink(kind, roomID, userID)
}

func (m *Manager) pollMulti() {
	m.mu.Lock()
	roomID, session := m.room.RoomID, m.session
	m.mu.Unlock()
	room, snapshot, code := FetchMultiStatus()
	if code != _struct.Success || room.RoomID == "" {
		return
	}
	m.mu.Lock()
	valid := m.sameMultiSession(roomID, session) && room.RoomID == roomID
	m.mu.Unlock()
	if !valid {
		return
	}
	m.applyMulti(room, snapshot)
}

func (m *Manager) applyMulti(room Room, snapshot RoomSnapshot) {
	m.mu.Lock()
	if m.room.RoomID == "" && m.session > 0 {
		m.mu.Unlock()
		return
	}
	m.room = room
	if snapshot.SongID > 0 && snapshot.SongName == "" {
		snapshot.SongName = m.snapshot.SongName
		snapshot.Artists = m.snapshot.Artists
	}
	m.snapshot = snapshot
	if snapshot.SongBizID != m.skippedBizID {
		m.skippedBizID = ""
	}
	previousSongID := m.multiSongID
	currentID := m.player.PlayingSongID()
	m.mu.Unlock()

	if snapshot.SongID <= 0 {
		return
	}
	if snapshot.SongID != currentID {
		// The player already advanced past an unchanged snapshot; wait for
		// the room status to catch up instead of restarting the old song.
		if snapshot.SongID == previousSongID {
			return
		}
		ids := append([]int64{snapshot.SongID}, snapshot.NextSongIDs...)
		if songs, code := m.loadSongs(ids); code == _struct.Success && len(songs) > 0 {
			m.player.InitSongManager(0, songs)
			m.applyRemote(PlayCommand{
				CommandType: "PLAY", PlayStatus: "PLAY",
				TargetSongID: strconv.FormatInt(snapshot.SongID, 10), Progress: snapshot.Progress.Milliseconds(),
			})
			m.mu.Lock()
			m.multiSongID = snapshot.SongID
			m.snapshot.SongName = songs[0].Name
			m.snapshot.Artists = songs[0].ArtistName()
			m.mu.Unlock()
		}
		return
	}
	m.mu.Lock()
	m.multiSongID = snapshot.SongID
	m.mu.Unlock()
	if m.player.State() != types.Playing {
		m.player.Resume()
	}
	if snapshot.Progress > 0 && absDuration(m.player.PassedTime()-snapshot.Progress) > 3*time.Second {
		m.player.Seek(snapshot.Progress)
	}
}

func playStatus(state types.State) string {
	if state == types.Playing {
		return "PLAY"
	}
	return "PAUSE"
}

func fetchSongs(ids []int64) ([]structs.Song, _struct.ResCode) {
	return ne.FetchSongsByIDs(ids)
}

func playlistIDs(songs []structs.Song) []int64 {
	ids := make([]int64, 0, len(songs))
	for _, song := range songs {
		if song.Id > 0 {
			ids = append(ids, song.Id)
		}
	}
	return ids
}

func playlistHash(songs []structs.Song) string {
	ids := playlistIDs(songs)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}

func sameIDs(left, right []int64) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func indexOfSong(songs []structs.Song, id int64) int {
	for i, song := range songs {
		if song.Id == id {
			return i
		}
	}
	return -1
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}
