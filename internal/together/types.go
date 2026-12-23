// Package together implements the Netease Listen Together room protocol.
package together

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// RoomUser is one participant in a Listen Together room.
type RoomUser struct {
	UserID    int64
	Nickname  string
	AvatarURL string
}

// RoomUnavailable is returned when the server reports a room that cannot be joined.
const RoomUnavailable _struct.ResCode = 100

// CheckTokenUnavailable distinguishes a failed prerequisite from a rejected room operation.
const CheckTokenUnavailable _struct.ResCode = 101

// RoomKind distinguishes the two Listen Together room types.
type RoomKind int

const (
	KindDouble RoomKind = iota
	KindMulti
)

// Room is a Listen Together room snapshot.
type Room struct {
	RoomID     string
	CreatorID  int64
	ChatRoomID string
	Kind       RoomKind
	Users      []RoomUser
}

// RoomSnapshot is the latest room view used by the status bar and detail page.
type RoomSnapshot struct {
	RoomID        string
	Kind          RoomKind
	CreatorID     int64
	RoomBizType   int
	Members       []RoomUser
	OnlineCount   int
	ChatAvailable bool
	ChatUnread    int
	SongID        int64
	SongBizID     string
	RecommenderID int64
	WaitSongCount int // -1 when the server did not report a count.
	NextSongIDs   []int64
	SongName      string
	Artists       string
	Duration      time.Duration
	Progress      time.Duration
	Playing       bool

	progressKnown bool // Distinguish a restart at zero from missing timing data.
}

// RoomQueueEntry identifies one recommendation, including repeated songs.
type RoomQueueEntry struct {
	BizID           string
	Song            structs.Song
	Recommender     string
	UserID          int64
	Uped            bool
	UpCount         int64
	SelfRecommended bool
	PlayEnd         time.Time
	LikeCount       int64
	Liked           bool
	Playing         bool
}

// RoomQueuePage is one server-ordered page of waiting or played recommendations.
type RoomQueuePage struct {
	Entries []RoomQueueEntry
	Cursor  string
	HasMore bool
}

// Invite is a parsed Listen Together share link.
type Invite struct {
	URL        string
	Short      bool
	RoomID     string
	InviterID  string
	InviterUID string
	Kind       RoomKind
}

// Status reports whether the account is currently in a room.
type Status struct {
	InRoom bool
	State  string
	Room   Room
}

// PlayCommand is the latest playback command broadcast for a room.
type PlayCommand struct {
	CommandType  string
	Progress     int64
	PlayStatus   string
	FormerSongID string
	TargetSongID string
	ClientSeq    int64
	ServerSeq    int64
	UserID       int64

	progressMissing bool // A command without timing must not rewind the track.
	explicitSeek    bool // A later untimed pause can inherit a queued seek.
}

// PlaylistVersion tracks one client's playlist version.
type PlaylistVersion struct {
	UserID  int64
	Version int64
}

// PlaylistSnapshot is the room playlist state returned by sync/playlist/get.
type PlaylistSnapshot struct {
	DisplayIDs []int64
	RandomIDs  []int64
	Changed    bool
	Versions   []PlaylistVersion
}

// SyncState combines the latest command and playlist snapshot.
type SyncState struct {
	Command  PlayCommand
	Playlist PlaylistSnapshot
}

// Optional room metadata may be a number, a decimal string, or unavailable.
// Keep a reported zero distinct from a missing or malformed value.
type roomNumber struct {
	value int64
	valid bool
}

func (n *roomNumber) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		data = data[1 : len(data)-1]
	}
	value, err := strconv.ParseInt(string(data), 10, 64)
	*n = roomNumber{}
	if err == nil && value >= 0 {
		*n = roomNumber{value: value, valid: true}
	}
	return nil
}

func (n roomNumber) count(fallback int) int {
	if !n.valid || int64(int(n.value)) != n.value {
		return fallback
	}
	return int(n.value)
}

// Chatroom IDs may be quoted or numeric. Invalid optional chat metadata
// must not prevent a playback session from opening.
type chatRoomID string

func (id *chatRoomID) UnmarshalJSON(data []byte) error {
	*id = ""
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*id = chatRoomID(value)
	} else {
		var number roomIDJSON
		if number.UnmarshalJSON(data) == nil {
			*id = chatRoomID(number)
		}
	}
	return nil
}

type roomJSON struct {
	RoomID     string     `json:"roomId"`
	ChatRoomID chatRoomID `json:"chatRoomId"`
	CreatorID  roomNumber `json:"creatorId"`
	RoomUsers  []struct {
		UserID    roomNumber `json:"userId"`
		Nickname  string     `json:"nickname"`
		AvatarURL string     `json:"avatarUrl"`
	} `json:"roomUsers"`
}

func (r roomJSON) room() Room {
	room := Room{RoomID: r.RoomID, CreatorID: r.CreatorID.value, ChatRoomID: string(r.ChatRoomID)}
	for _, user := range r.RoomUsers {
		room.Users = append(room.Users, RoomUser{
			UserID:    user.UserID.value,
			Nickname:  user.Nickname,
			AvatarURL: user.AvatarURL,
		})
	}
	return room
}

type commandJSON struct {
	CommandType  string     `json:"commandType"`
	Progress     roomNumber `json:"progress"`
	PlayStatus   string     `json:"playStatus"`
	FormerSongID string     `json:"formerSongId"`
	TargetSongID string     `json:"targetSongId"`
	ClientSeq    int64      `json:"clientSeq"`
	ServerSeq    int64      `json:"serverSeq"`
	UserID       int64      `json:"userId"`
}

type idListJSON struct {
	Changed bool     `json:"changed"`
	Result  []string `json:"result"`
}

type playlistJSON struct {
	DisplayList idListJSON  `json:"displayList"`
	RandomList  *idListJSON `json:"randomList"`
	Version     []struct {
		UserID  int64 `json:"userId"`
		Version int64 `json:"version"`
	} `json:"version"`
}

func parseIDs(values []string) []int64 {
	ids := make([]int64, 0, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(value, 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func parseSyncState(body []byte) (SyncState, error) {
	var resp struct {
		Data struct {
			PlayCommand commandJSON  `json:"playCommand"`
			Playlist    playlistJSON `json:"playlist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SyncState{}, err
	}
	state := SyncState{
		Command: PlayCommand{
			CommandType:     resp.Data.PlayCommand.CommandType,
			Progress:        resp.Data.PlayCommand.Progress.value,
			progressMissing: !resp.Data.PlayCommand.Progress.valid,
			PlayStatus:      resp.Data.PlayCommand.PlayStatus,
			FormerSongID:    resp.Data.PlayCommand.FormerSongID,
			TargetSongID:    resp.Data.PlayCommand.TargetSongID,
			ClientSeq:       resp.Data.PlayCommand.ClientSeq,
			ServerSeq:       resp.Data.PlayCommand.ServerSeq,
			UserID:          resp.Data.PlayCommand.UserID,
		},
		Playlist: PlaylistSnapshot{
			DisplayIDs: parseIDs(resp.Data.Playlist.DisplayList.Result),
			Changed:    resp.Data.Playlist.DisplayList.Changed,
		},
	}
	if resp.Data.Playlist.RandomList != nil {
		state.Playlist.RandomIDs = parseIDs(resp.Data.Playlist.RandomList.Result)
	}
	for _, version := range resp.Data.Playlist.Version {
		state.Playlist.Versions = append(state.Playlist.Versions, PlaylistVersion{
			UserID:  version.UserID,
			Version: version.Version,
		})
	}
	return state, nil
}

func parseStatus(body []byte) (Status, error) {
	var resp struct {
		Data struct {
			InRoom   bool      `json:"inRoom"`
			Status   string    `json:"status"`
			RoomInfo *roomJSON `json:"roomInfo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Status{}, err
	}
	status := Status{InRoom: resp.Data.InRoom, State: resp.Data.Status}
	if resp.Data.RoomInfo != nil {
		status.Room = resp.Data.RoomInfo.room()
	}
	return status, nil
}

func parseRoom(body []byte) (Room, error) {
	var resp struct {
		Data struct {
			RoomInfo roomJSON `json:"roomInfo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Room{}, err
	}
	return resp.Data.RoomInfo.room(), nil
}
