package together

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func responseCode(code float64, body []byte) _struct.ResCode {
	if codeType := _struct.CheckCode(code); codeType != _struct.Success {
		return codeType
	}
	if business, err := jsonparser.GetFloat(body, "code"); err == nil {
		return _struct.CheckCode(business)
	}
	return _struct.Success
}

// CreateRoom creates a Listen Together room for the current account.
func CreateRoom() (Room, _struct.ResCode) {
	svc := service.ListentogetherRoomCreateService{}
	code, body := svc.ListentogetherRoomCreate()
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Room{}, codeType
	}
	room, err := parseRoom(body)
	if err != nil || room.RoomID == "" {
		return Room{}, _struct.UnknownError
	}
	return room, _struct.Success
}

// FetchStatus returns the account's current room status.
func FetchStatus() (Status, _struct.ResCode) {
	svc := service.ListentogetherStatusService{}
	code, body := svc.ListentogetherStatus()
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Status{}, codeType
	}
	status, err := parseStatus(body)
	if err != nil {
		return Status{}, _struct.UnknownError
	}
	return status, _struct.Success
}

// Accept joins a room using its id and inviter id.
func Accept(roomID, inviterID string) _struct.ResCode {
	svc := service.ListentogetherAcceptService{RoomId: roomID, InviterId: inviterID}
	code, body := svc.ListentogetherAccept()
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return codeType
	}
	var resp struct {
		Data struct {
			Success *bool `json:"success"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err == nil && resp.Data.Success != nil && !*resp.Data.Success {
		return _struct.UnknownError
	}
	return _struct.Success
}

// RoomCheck is the server-side joinability state of a double room.
type RoomCheck struct {
	Joinable bool
	Status   string
	Message  string
}

// FetchRoomCheck reports whether a room can still be joined and why not.
func FetchRoomCheck(roomID string) (RoomCheck, _struct.ResCode) {
	svc := service.ListentogetherRoomCheckService{RoomId: roomID}
	code, body := svc.ListentogetherRoomCheck()
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return RoomCheck{}, codeType
	}
	check, err := parseRoomCheck(body)
	if err != nil {
		return RoomCheck{}, _struct.UnknownError
	}
	return check, _struct.Success
}

func parseRoomCheck(body []byte) (RoomCheck, error) {
	var resp struct {
		Data struct {
			Joinable    *bool  `json:"joinable"`
			Status      string `json:"status"`
			Copywriting string `json:"copywriting"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return RoomCheck{}, err
	}
	if resp.Data.Joinable == nil {
		return RoomCheck{}, fmt.Errorf("missing room joinable state")
	}
	return RoomCheck{
		Joinable: *resp.Data.Joinable,
		Status:   resp.Data.Status,
		Message:  resp.Data.Copywriting,
	}, nil
}

// EndRoom closes a room.
func EndRoom(roomID string) _struct.ResCode {
	svc := service.ListentogetherEndService{RoomId: roomID}
	code, body := svc.ListentogetherEnd()
	return responseCode(code, body)
}

// FetchSync returns the latest command and playlist for a room.
func FetchSync(roomID string) (SyncState, _struct.ResCode) {
	svc := service.ListentogetherSyncPlaylistGetService{RoomId: roomID}
	code, body := svc.ListentogetherSyncPlaylistGet()
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return SyncState{}, codeType
	}
	state, err := parseSyncState(body)
	if err != nil {
		return SyncState{}, _struct.UnknownError
	}
	return state, _struct.Success
}

// ReportPlaylist replaces the room playlist.
func ReportPlaylist(roomID, userID string, version int64, displayList, randomList []int64) _struct.ResCode {
	svc := service.ListentogetherSyncListCommandService{
		RoomId:      roomID,
		CommandType: "REPLACE",
		UserId:      userID,
		Version:     strconv.FormatInt(version, 10),
		RandomList:  joinIDs(randomList),
		DisplayList: joinIDs(displayList),
	}
	code, body := svc.ListentogetherSyncListCommand()
	return responseCode(code, body)
}

// ReportCommand broadcasts a playback command.
func ReportCommand(roomID, commandType, playStatus string, progress int64, targetSongID string, clientSeq int64) _struct.ResCode {
	svc := service.ListentogetherPlayCommandService{
		RoomId:       roomID,
		CommandType:  commandType,
		Progress:     strconv.FormatInt(progress, 10),
		PlayStatus:   playStatus,
		FormerSongId: "-1",
		TargetSongId: targetSongID,
		ClientSeq:    strconv.FormatInt(clientSeq, 10),
	}
	code, body := svc.ListentogetherPlayCommand()
	return responseCode(code, body)
}

// Heartbeat keeps the room connection alive.
func Heartbeat(roomID, songID, playStatus string, progress int64) _struct.ResCode {
	svc := service.ListentogetherHeatbeatService{
		RoomId:     roomID,
		SongId:     songID,
		PlayStatus: playStatus,
		Progress:   strconv.FormatInt(progress, 10),
	}
	code, body := svc.ListentogetherHeatbeat()
	return responseCode(code, body)
}

func joinIDs(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}
