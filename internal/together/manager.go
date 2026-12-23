package together

import (
	"context"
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
	// Room operations share an SDK that reassigns its cookie jar on each request.
	requestMu sync.Mutex

	// Serialize room transitions, not the background wait for a match.
	lifecycle sync.Mutex
	multiSync sync.Mutex

	mu            sync.Mutex
	match         *Match
	chat          *ChatSession
	chatAPI       multiAPI
	chatNotify    func()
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
	multiBizID    string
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

// reserveRoom holds lifecycle until the caller has installed a room or a match.
func (m *Manager) reserveRoom() bool {
	if !m.lifecycle.TryLock() {
		return false
	}
	m.mu.Lock()
	busy := m.match != nil || m.active || m.room.RoomID != ""
	m.mu.Unlock()
	if busy {
		m.lifecycle.Unlock()
	}
	return !busy
}

// Create creates a double or multi-person room.
func (m *Manager) Create(userID int64, kind RoomKind) (Room, _struct.ResCode) {
	if !m.reserveRoom() {
		return Room{}, RoomUnavailable
	}
	defer m.lifecycle.Unlock()
	return m.createRoom(context.Background(), userID, kind, nil)
}

func (m *Manager) createRoom(ctx context.Context, userID int64, kind RoomKind, invitees []int64) (Room, _struct.ResCode) {
	if kind == KindMulti {
		songID := m.player.CurSong().Id
		if songID <= 0 {
			ids := playlistIDs(m.player.Playlist())
			if len(ids) > 0 {
				songID = ids[0]
			}
		}
		room, snapshot, code := createMultiRoom(ctx, songID, invitees)
		if code != _struct.Success {
			return Room{}, code
		}
		if len(invitees) > 0 && room.CreatorID != userID {
			return Room{}, RoomUnavailable
		}
		m.attachMulti(room, snapshot, userID, true)
		return room, _struct.Success
	}

	room, code := CreateRoom()
	if code != _struct.Success {
		return Room{}, code
	}
	if len(invitees) > 0 && room.CreatorID != userID {
		return Room{}, RoomUnavailable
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
	if !m.reserveRoom() {
		return RoomUnavailable
	}
	defer m.lifecycle.Unlock()
	roomID := invite.RoomID
	if invite.Kind == KindMulti {
		room, snapshot, code := JoinMultiRoom(invite.RoomID, invite.InviterUID)
		if code != _struct.Success {
			return code
		}
		m.attachMulti(room, snapshot, userID, false)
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
	m.attachDouble(room, userID)
	return _struct.Success
}

func (m *Manager) attachDouble(room Room, userID int64) {
	m.mu.Lock()
	m.attachDoubleLocked(room, userID)
	m.mu.Unlock()
	m.pollSync()
	m.start()
}

func (m *Manager) attachDoubleLocked(room Room, userID int64) {
	m.session++
	m.skippedBizID = ""
	m.room = room
	m.kind = KindDouble
	m.userID = userID
	m.host = room.CreatorID == userID
	m.clientSeq = 1
}

// Resume attaches to the account's current room after a restart.
func (m *Manager) Resume(userID int64) (Room, bool) {
	if !m.reserveRoom() {
		return Room{}, false
	}
	defer m.lifecycle.Unlock()
	status, code := FetchStatus()
	if code == _struct.Success && status.InRoom && status.Room.RoomID != "" {
		m.attachDouble(status.Room, userID)
		return status.Room, true
	}

	room, snapshot, code := FetchMultiStatus()
	if code != _struct.Success || room.RoomID == "" {
		return Room{}, false
	}
	m.attachMulti(room, snapshot, userID, false)
	return room, true
}

func (m *Manager) attachMulti(room Room, snapshot RoomSnapshot, userID int64, created bool) {
	// The SDK has initialized the login during create/join/resume. Pin it
	// before starting the room loop, never from a background chat request.
	api := m.multi
	if api.request == nil && api.matchHTTP == nil {
		api = newMatchAPI()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attachMultiLocked(room, snapshot, userID, api)
	if created {
		m.host = true
		m.clientSeq = 1
	}
	m.startLocked(false)
}

func (m *Manager) attachMultiLocked(room Room, snapshot RoomSnapshot, userID int64, api multiAPI) {
	m.session++
	m.skippedBizID = ""
	m.room = room
	m.snapshot = snapshot
	m.kind = KindMulti
	m.userID = userID
	m.host = room.CreatorID == userID
	m.multiSongID = 0
	m.multiBizID = ""
	m.pending = nil
	m.chatAPI = api
	m.resetChatLocked()
}

// Leave ends the room and stops the heartbeat.
func (m *Manager) Leave() _struct.ResCode {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	if a := m.match; a != nil {
		a.Cancel()
		m.mu.Unlock()
		<-a.released
		if a.cleanupErr != nil {
			return _struct.UnknownError
		}
		return _struct.Success
	}
	roomID := m.room.RoomID
	kind := m.kind
	m.session++
	m.skippedBizID = ""
	m.room = Room{}
	m.snapshot = RoomSnapshot{}
	m.chatAPI = multiAPI{}
	m.resetChatLocked()
	m.mu.Unlock()
	m.stop()
	if roomID == "" {
		return _struct.Success
	}
	var code _struct.ResCode
	if kind == KindMulti {
		// Also drain a manual refresh that was loading songs outside the loop.
		m.multiSync.Lock()
		m.requestMu.Lock()
		code = ExitMultiRoom(roomID)
		m.requestMu.Unlock()
		m.multiSync.Unlock()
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
	m.multiBizID = ""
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

// Done closes when the current room ends. Outside a room it is nil.
func (m *Manager) Done() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopCh
}

// RoomInfo returns the current room snapshot.
func (m *Manager) RoomInfo() (Room, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.room, m.room.RoomID != ""
}

func (m *Manager) start() {
	m.mu.Lock()
	m.startLocked(false)
	m.mu.Unlock()
}

func (m *Manager) startLocked(matched bool) {
	m.active = true
	if m.kind == KindDouble {
		m.lastSongID = m.player.CurSong().Id
		m.lastState = m.player.State()
		m.lastProgress = m.player.PassedTime()
		m.lastPlaylist = playlistHash(m.player.Playlist())
	}
	m.stopCh = make(chan struct{})
	m.doneCh = make(chan struct{})
	go m.loop(m.stopCh, m.doneCh, matched)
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

func (m *Manager) loop(stop <-chan struct{}, done chan<- struct{}, matched bool) {
	defer close(done)
	poll := time.NewTicker(2 * time.Second)
	heartbeat := time.NewTicker(5 * time.Second)
	playback := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	defer heartbeat.Stop()
	defer playback.Stop()

	initializing := matched && m.kind == KindDouble
	if m.kind == KindMulti {
		m.refreshSnapshot(matched)
	} else if initializing {
		initializing = !m.syncDoubleMatch()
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
				m.RefreshSnapshot()
			} else if initializing {
				initializing = !m.syncDoubleMatch()
			} else {
				m.pollSync()
				m.monitorLocal()
			}
		case <-heartbeat.C:
			m.heartbeat()
		}
	}
}

// A matched room has a server-generated playlist, including for its creator.
// Do not publish the local queue or wait for the other listener to press play.
func (m *Manager) syncDoubleMatch() bool {
	room, ok := m.RoomInfo()
	if !ok {
		return false
	}
	state, code := FetchSync(room.RoomID)
	if code != _struct.Success {
		slog.Debug("double match sync unavailable", "code", code)
		return false
	}
	ids := state.Playlist.DisplayIDs
	cmd := state.Command
	target, _ := strconv.ParseInt(cmd.TargetSongID, 10, 64)
	if target <= 0 {
		if len(ids) == 0 {
			slog.Debug("double match waiting for playlist")
			return false
		}
		cmd.TargetSongID = strconv.FormatInt(ids[0], 10)
	}
	if current, ok := m.RoomInfo(); !ok || current.RoomID != room.RoomID || !m.applyPlaylist(ids) {
		return false
	}
	if cmd.CommandType == "" {
		cmd.CommandType = "PLAY"
	}
	if !m.applyRemote(cmd) {
		return false
	}
	if state.Command.CommandType != "" {
		m.mu.Lock()
		m.lastServerSeq, m.commandSeen = cmd.ServerSeq, true
		m.mu.Unlock()
	}
	return true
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
	if room, ok := m.RoomInfo(); ok && room.RoomID == roomID {
		m.applySync(state)
	}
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
	cmd.explicitSeek = cmd.CommandType == "SEEK" && !cmd.progressMissing
	m.mu.Lock()
	m.suppressUntil = time.Now().Add(3 * time.Second)
	if m.pending != nil && cmd.TargetSongID == "" {
		cmd.TargetSongID = m.pending.TargetSongID
	}
	loading := m.pending != nil && m.pending.TargetSongID == cmd.TargetSongID
	if loading {
		if cmd.progressMissing {
			cmd.Progress, cmd.progressMissing = m.pending.Progress, m.pending.progressMissing
			cmd.explicitSeek = m.pending.explicitSeek
		}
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
			if songs, code := m.loadSongs([]int64{target}); code == _struct.Success && len(songs) > 0 && songs[0].Id == target {
				playlist = append(playlist, songs[0])
				index = len(playlist) - 1
			}
		}
		if index < 0 || m.leaving() {
			return false
		}
		state := m.player.State()
		sameTrack := m.player.CurSong().Id == target && m.player.PlayingSongID() == target
		if sameTrack && state == types.Buffering {
			m.mu.Lock()
			m.pending = &cmd
			m.mu.Unlock()
			return true
		}
		if !sameTrack || state == types.Stopped || state == types.Unknown || state == types.Interrupted {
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
	if m.pending == nil || (m.session > 0 && m.room.RoomID == "") {
		m.mu.Unlock()
		return
	}
	target, _ := strconv.ParseInt(m.pending.TargetSongID, 10, 64)
	if m.player.CurSong().Id != target {
		m.pending = nil
		m.mu.Unlock()
		return
	}
	if m.player.PlayingSongID() != target {
		m.mu.Unlock()
		return
	}
	state := m.player.State()
	if state != types.Playing {
		if state == types.Interrupted || state == types.Paused {
			// Local interruption or pause supersedes the pending remote start.
			m.pending = nil
		}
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
	// Startup and pause/resume snapshots can lag the local clock slightly.
	// Do not turn that drift into a full media download. Explicit seeks win.
	const syncTolerance = 500 * time.Millisecond
	progress := time.Duration(cmd.Progress) * time.Millisecond
	seek := cmd.explicitSeek
	if !seek {
		current := m.player.PassedTime()
		seek = !cmd.progressMissing && absDuration(current-progress) >= syncTolerance
		if !seek {
			progress = current
		}
	}
	if seek {
		m.player.Seek(progress)
	}
	if cmd.PlayStatus == "PAUSE" || cmd.CommandType == "PAUSE" {
		m.player.Pause()
	} else if cmd.PlayStatus == "PLAY" || cmd.CommandType == "PLAY" || cmd.CommandType == "RESUME" {
		m.player.Resume()
	}
	target, _ := strconv.ParseInt(cmd.TargetSongID, 10, 64)
	state := m.player.State()
	slog.Debug("room playback applied", "song_id", target, "command", cmd.CommandType, "seq", cmd.ServerSeq,
		"seek", seek, "position", progress, "state", state)
	if target <= 0 {
		target = m.player.CurSong().Id
	}
	m.mu.Lock()
	m.lastSongID, m.lastState, m.lastProgress = target, state, progress
	m.mu.Unlock()
}

func (m *Manager) monitorLocal() {
	m.mu.Lock()
	if !m.active || m.pending != nil {
		m.mu.Unlock()
		return
	}
	roomID := m.room.RoomID
	host := m.host
	lastSongID, lastState, lastProgress := m.lastSongID, m.lastState, m.lastProgress
	lastPlaylist, version := m.lastPlaylist, m.playlistVer
	suppressed := time.Now().Before(m.suppressUntil)
	m.mu.Unlock()
	if roomID == "" {
		return
	}

	song := m.player.CurSong()
	state := m.player.State()
	if state == types.Buffering || state == types.Interrupted || state == types.Stopped {
		return
	}
	if song.Id > 0 && m.player.PlayingSongID() != song.Id {
		return
	}
	progress := m.player.PassedTime()
	if suppressed {
		// Sample normal playback during echo suppression. Otherwise the first
		// unsuppressed poll mistakes four seconds of playback for a seek.
		if song.Id == lastSongID && state == lastState && absDuration(progress-lastProgress) <= 3*time.Second {
			m.mu.Lock()
			m.lastProgress = progress
			m.mu.Unlock()
		}
		return
	}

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

func (m *Manager) leaving() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.session > 0 && m.room.RoomID == ""
}

func (m *Manager) applyPlaylist(ids []int64) bool {
	if len(ids) == 0 || sameIDs(playlistIDs(m.player.Playlist()), ids) {
		return true
	}
	songs, code := m.loadSongs(ids)
	if code != _struct.Success || len(songs) == 0 || m.leaving() {
		return false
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
	return true
}

func (m *Manager) heartbeat() {
	m.mu.Lock()
	roomID, kind, session := m.room.RoomID, m.kind, m.session
	m.mu.Unlock()
	if roomID == "" {
		return
	}
	if kind == KindMulti {
		m.requestMu.Lock()
		_ = MultiHeartbeat(roomID)
		m.requestMu.Unlock()
		return
	}
	song := m.player.CurSong()
	_ = Heartbeat(roomID, strconv.FormatInt(song.Id, 10), playStatus(m.player.State()), m.player.PassedTime().Milliseconds())
	m.refreshDouble(roomID, session)
}

// RoomSummary returns cached room data without querying the player. The slices
// belong to the manager and must be treated as read-only.
func (m *Manager) RoomSummary() (RoomSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.room.RoomID == "" {
		return RoomSnapshot{}, false
	}
	snapshot := m.snapshot
	if m.room.Kind == KindDouble {
		snapshot = RoomSnapshot{WaitSongCount: -1}
	}
	snapshot.RoomID = m.room.RoomID
	snapshot.Kind = m.room.Kind
	if m.chat != nil {
		snapshot.ChatAvailable = true
		snapshot.ChatUnread = m.chat.snapshot.Unread
	}
	if snapshot.CreatorID == 0 {
		snapshot.CreatorID = m.room.CreatorID
	}
	if snapshot.CreatorID == 0 && m.host {
		snapshot.CreatorID = m.userID
	}
	if len(snapshot.Members) == 0 {
		snapshot.Members = m.room.Users
	}
	if snapshot.OnlineCount == 0 {
		snapshot.OnlineCount = len(snapshot.Members)
	}
	return snapshot, true
}

func (s *RoomSnapshot) clampProgress() {
	s.Progress = max(0, s.Progress)
	if s.Duration > 0 {
		s.Progress = min(s.Progress, s.Duration)
	}
}

func (s *RoomSnapshot) fillSong(name, artists string, duration time.Duration) {
	if s.SongName == "" {
		s.SongName = name
	}
	if s.Artists == "" {
		s.Artists = artists
	}
	if s.Duration <= 0 {
		s.Duration = duration
	}
	s.clampProgress()
}

func (s *RoomSnapshot) needsSong() bool {
	return s.SongID > 0 && (s.SongName == "" || s.Artists == "" || s.Duration <= 0)
}

func (s *RoomSnapshot) fillFromSong(song *structs.Song) {
	if s.SongID != song.Id {
		return
	}
	artists := s.Artists
	if artists == "" {
		artists = song.ArtistName()
	}
	s.fillSong(song.Name, artists, song.Duration)
}

// Snapshot adds current playback details to the room summary.
func (m *Manager) Snapshot() (RoomSnapshot, bool) {
	snapshot, ok := m.RoomSummary()
	if !ok {
		return RoomSnapshot{}, false
	}
	if snapshot.Kind == KindDouble || snapshot.needsSong() {
		song := m.player.CurSong()
		if snapshot.Kind == KindDouble {
			snapshot.SongID = song.Id
			snapshot.Progress = m.player.PassedTime()
			snapshot.Playing = m.player.State() == types.Playing
		}
		snapshot.fillFromSong(&song)
	}
	return snapshot, true
}

// RefreshSnapshot reports whether the server refreshed the current session.
func (m *Manager) RefreshSnapshot() bool {
	return m.refreshSnapshot(false)
}

func (m *Manager) refreshSnapshot(matched bool) bool {
	m.mu.Lock()
	kind, roomID, session := m.kind, m.room.RoomID, m.session
	m.mu.Unlock()
	if roomID == "" {
		return false
	}
	if kind == KindMulti {
		return m.refreshMulti(roomID, session, matched)
	}
	return m.refreshDouble(roomID, session)
}

func (m *Manager) refreshDouble(roomID string, session uint64) bool {
	status, code := FetchStatus()
	if code != _struct.Success || !status.InRoom || status.Room.RoomID != roomID {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session != session || m.room.RoomID != roomID {
		return false
	}
	if status.Room.CreatorID == 0 {
		status.Room.CreatorID = m.room.CreatorID
	}
	m.room = status.Room
	return true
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

func (m *Manager) refreshMulti(roomID string, session uint64, matched bool) bool {
	m.multiSync.Lock()
	defer m.multiSync.Unlock()
	m.mu.Lock()
	room, snapshot := m.room, m.snapshot
	valid := m.sameMultiSession(roomID, session)
	m.mu.Unlock()
	if !valid {
		return false
	}
	// The ACK already contains a confirmed snapshot, possibly for a different
	// song than the one used to start the match.
	if !matched || snapshot.SongID <= 0 {
		var code _struct.ResCode
		m.requestMu.Lock()
		room, snapshot, code = FetchMultiStatus()
		m.requestMu.Unlock()
		if code != _struct.Success || room.RoomID != roomID {
			return false
		}
	}
	m.applyMulti(room, snapshot)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sameMultiSession(roomID, session)
}

func (m *Manager) applyMulti(room Room, snapshot RoomSnapshot) {
	var currentID int64
	var curID int64
	var passed time.Duration
	hasProgress := snapshot.progressKnown || snapshot.Progress > 0
	if snapshot.SongID > 0 {
		currentID = m.player.PlayingSongID()
		curID = m.player.CurSong().Id
		if currentID == snapshot.SongID && (curID == 0 || curID == snapshot.SongID) {
			passed = m.player.PassedTime()
			if !hasProgress {
				snapshot.Progress = passed
			}
		}
	}
	m.mu.Lock()
	if m.room.RoomID == "" && m.session > 0 {
		m.mu.Unlock()
		return
	}
	if room.CreatorID == 0 && room.RoomID == m.room.RoomID {
		room.CreatorID = m.room.CreatorID
	}
	chatChanged := m.room.ChatRoomID != room.ChatRoomID || m.room.RoomID != room.RoomID
	m.room = room
	if chatChanged {
		m.resetChatLocked()
	}
	if snapshot.SongID > 0 && snapshot.SongID == m.snapshot.SongID {
		snapshot.fillSong(m.snapshot.SongName, m.snapshot.Artists, m.snapshot.Duration)
	}
	m.snapshot = snapshot
	if snapshot.SongBizID != m.skippedBizID {
		m.skippedBizID = ""
	}
	previousSongID := m.multiSongID
	previousBizID := m.multiBizID
	session := m.session
	if snapshot.SongID <= 0 {
		m.multiSongID = 0
		m.multiBizID = ""
		m.pending = nil
	} else if m.pending != nil {
		if m.pending.TargetSongID != strconv.FormatInt(snapshot.SongID, 10) {
			m.pending = nil
		} else if hasProgress {
			m.pending.Progress = snapshot.Progress.Milliseconds()
		}
	}
	pending := m.pending != nil
	m.mu.Unlock()

	if snapshot.SongID <= 0 {
		return
	}
	sameTrack := currentID == snapshot.SongID && (curID == 0 || curID == snapshot.SongID)
	restarted := snapshot.SongID == previousSongID && snapshot.SongBizID != "" && previousBizID != "" && snapshot.SongBizID != previousBizID
	if !sameTrack {
		// The player already advanced past an unchanged snapshot; wait for
		// the room status to catch up instead of restarting the old song.
		if snapshot.SongID == previousSongID && !restarted {
			return
		}
		ids := append([]int64{snapshot.SongID}, snapshot.NextSongIDs...)
		songs, code := m.loadSongs(ids)
		if code != _struct.Success || len(songs) == 0 || songs[0].Id != snapshot.SongID {
			return
		}
		snapshot.fillFromSong(&songs[0])
		m.mu.Lock()
		if m.session != session || m.room.RoomID != room.RoomID {
			m.mu.Unlock()
			return
		}
		m.snapshot = snapshot
		m.mu.Unlock()
		m.player.InitSongManager(0, songs)
		m.applyRemote(PlayCommand{
			CommandType:     "PLAY",
			PlayStatus:      "PLAY",
			TargetSongID:    strconv.FormatInt(snapshot.SongID, 10),
			Progress:        snapshot.Progress.Milliseconds(),
			progressMissing: !hasProgress,
		})
		m.mu.Lock()
		m.multiSongID = snapshot.SongID
		m.multiBizID = snapshot.SongBizID
		m.mu.Unlock()
		return
	}
	if snapshot.needsSong() {
		song := m.player.CurSong()
		snapshot.fillFromSong(&song)
	}
	m.mu.Lock()
	if m.session != session || m.room.RoomID != room.RoomID {
		m.mu.Unlock()
		return
	}
	m.snapshot = snapshot
	m.multiSongID = snapshot.SongID
	m.multiBizID = snapshot.SongBizID
	m.mu.Unlock()
	if pending {
		m.applyPending()
		return
	}
	switch m.player.State() {
	case types.Buffering:
		if hasProgress || restarted {
			cmd := PlayCommand{
				CommandType:     "PLAY",
				PlayStatus:      "PLAY",
				TargetSongID:    strconv.FormatInt(snapshot.SongID, 10),
				Progress:        snapshot.Progress.Milliseconds(),
				progressMissing: !hasProgress,
			}
			m.mu.Lock()
			m.pending = &cmd
			m.mu.Unlock()
		}
		return
	case types.Stopped, types.Unknown, types.Interrupted:
		// The current room song already finished playing locally; wait for
		// the room status to advance instead of reviving or seeking it.
		if snapshot.SongID == previousSongID && !restarted {
			return
		}
		m.applyRemote(PlayCommand{
			CommandType:     "PLAY",
			PlayStatus:      "PLAY",
			TargetSongID:    strconv.FormatInt(snapshot.SongID, 10),
			Progress:        snapshot.Progress.Milliseconds(),
			progressMissing: !hasProgress,
		})
		return
	case types.Paused:
		m.player.Resume()
	}
	if hasProgress && absDuration(passed-snapshot.Progress) > 3*time.Second {
		if snapshot.Duration > 0 && snapshot.Progress >= snapshot.Duration && passed >= snapshot.Duration {
			return
		}
		m.player.Seek(snapshot.Progress)
	}
}

func playStatus(state types.State) string {
	if state == types.Playing || state == types.Buffering {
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
