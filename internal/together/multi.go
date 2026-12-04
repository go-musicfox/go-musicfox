package together

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/go-musicfox/netease-music/util"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const multiCheckTokenURL = "https://ac.dun.163yun.com/v3/b?pn=YD00000558929251"

var multiCheckTokenPattern = regexp.MustCompile(`null\(\[(\d+),\d+,"([^"]+)"\]\)`)

type multiSnapshotJSON struct {
	RoomID             string `json:"roomId"`
	MultiLtRoomUserAgg struct {
		OnlineNums      int `json:"onlineNums"`
		OnlineUserInfos []struct {
			UID      int64  `json:"uid"`
			Nickname string `json:"nickname"`
			Avatar   string `json:"avatar"`
		} `json:"onlineUserInfos"`
	} `json:"multiLtRoomUserAgg"`
	MultiRoomInfoDTO struct {
		CreatorID   int64  `json:"creatorId"`
		ChatRoomID  string `json:"chatRoomId"`
		RoomBizType int    `json:"roomBizType"`
	} `json:"multiRoomInfoDTO"`
	RoomPlaySongInfo struct {
		PlaySong struct {
			SongID    int64      `json:"songId"`
			SongBizID roomIDJSON `json:"songBizId"`
		} `json:"playSong"`
		PlayedTime   int64 `json:"playedTime"`
		StartTime    int64 `json:"startTime"`
		SongDuration int64 `json:"songDuration"`
		NextSongs    []struct {
			SongID int64 `json:"songId"`
		} `json:"nextSongs"`
		Version int64 `json:"version"`
	} `json:"roomPlaySongInfo"`
}

func (raw multiSnapshotJSON) snapshot() RoomSnapshot {
	progress := time.Duration(raw.RoomPlaySongInfo.PlayedTime) * time.Millisecond
	if raw.RoomPlaySongInfo.StartTime > 0 {
		progress = time.Duration(time.Now().UnixMilli()-raw.RoomPlaySongInfo.StartTime) * time.Millisecond
	}
	if duration := time.Duration(raw.RoomPlaySongInfo.SongDuration) * time.Millisecond; duration > 0 && progress > duration {
		progress = duration
	}
	snapshot := RoomSnapshot{
		RoomID:      raw.RoomID,
		Kind:        KindMulti,
		OnlineCount: raw.MultiLtRoomUserAgg.OnlineNums,
		SongID:      raw.RoomPlaySongInfo.PlaySong.SongID,
		SongBizID:   string(raw.RoomPlaySongInfo.PlaySong.SongBizID),
		Progress:    progress,
		Playing:     true,
	}
	if snapshot.OnlineCount == 0 {
		snapshot.OnlineCount = len(raw.MultiLtRoomUserAgg.OnlineUserInfos)
	}
	for _, user := range raw.MultiLtRoomUserAgg.OnlineUserInfos {
		snapshot.Members = append(snapshot.Members, RoomUser{UserID: user.UID, Nickname: user.Nickname, AvatarURL: user.Avatar})
	}
	for _, song := range raw.RoomPlaySongInfo.NextSongs {
		if song.SongID > 0 && song.SongID != snapshot.SongID {
			snapshot.NextSongIDs = append(snapshot.NextSongIDs, song.SongID)
		}
	}
	return snapshot
}

func parseMultiSnapshot(body []byte) (Room, RoomSnapshot, error) {
	var resp struct {
		Data struct {
			MultiLtRoomSnapshot multiSnapshotJSON `json:"multiLtRoomSnapshot"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Room{}, RoomSnapshot{}, err
	}
	raw := resp.Data.MultiLtRoomSnapshot
	if raw.RoomID == "" {
		return Room{}, RoomSnapshot{}, fmt.Errorf("missing multi room snapshot")
	}
	snapshot := raw.snapshot()
	room := Room{
		RoomID:     raw.RoomID,
		CreatorID:  raw.MultiRoomInfoDTO.CreatorID,
		ChatRoomID: raw.MultiRoomInfoDTO.ChatRoomID,
		Kind:       KindMulti,
		Users:      snapshot.Members,
	}
	return room, snapshot, nil
}

func fetchMultiCheckToken() string {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest(http.MethodGet, multiCheckTokenURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if jar := util.GetGlobalCookieJar(); jar != nil {
		for _, cookie := range jar.Cookies(req.URL) {
			req.AddCookie(cookie)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	match := multiCheckTokenPattern.FindStringSubmatch(string(body))
	if len(match) != 3 || match[1] != "200" {
		return ""
	}
	return match[2]
}

func multiRequest(path string, data map[string]string) (float64, []byte) {
	code, body, _ := util.CreateRequest("POST", "https://music.163.com"+path, data, &util.Options{Crypto: "eapi", Url: path})
	return code, body
}

// CreateMultiRoom creates a multi-person Listen Together room.
func CreateMultiRoom(songID int64) (Room, RoomSnapshot, _struct.ResCode) {
	checkToken := fetchMultiCheckToken()
	if songID <= 0 {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	code, body := multiRequest("/api/listen/together/multi/room/create", map[string]string{
		"type":       "1",
		"songId":     strconv.FormatInt(songID, 10),
		"groupIds":   "[]",
		"inviteUids": "[]",
		"checkToken": checkToken,
	})
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Room{}, RoomSnapshot{}, codeType
	}
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil {
		if multiRoom, multiSnapshot, code := FetchMultiStatus(); code == _struct.Success {
			return multiRoom, multiSnapshot, _struct.Success
		}
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	return room, snapshot, _struct.Success
}

// JoinMultiRoom accepts an invitation to a multi-person room.
func JoinMultiRoom(roomID, inviterUID string) (Room, RoomSnapshot, _struct.ResCode) {
	checkToken := fetchMultiCheckToken()
	if checkToken == "" {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	code, body := multiRequest("/api/listen/together/multi/match/ack", map[string]string{
		"roomId":     roomID,
		"inviterUid": inviterUID,
		"agree":      "true",
		"checkToken": checkToken,
	})
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Room{}, RoomSnapshot{}, codeType
	}
	if !multiRoomSuccess(body) {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil {
		if multiRoom, multiSnapshot, code := FetchMultiStatus(); code == _struct.Success {
			return multiRoom, multiSnapshot, _struct.Success
		}
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	return room, snapshot, _struct.Success
}

func multiRoomSuccess(body []byte) bool {
	var resp struct {
		Data struct {
			Success *bool `json:"success"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return false
	}
	return resp.Data.Success == nil || *resp.Data.Success
}

// FetchMultiStatus returns the account's multi-person room snapshot.
func FetchMultiStatus() (Room, RoomSnapshot, _struct.ResCode) {
	code, body := multiRequest("/api/listen/together/multi/match/status/get", nil)
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Room{}, RoomSnapshot{}, codeType
	}
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	return room, snapshot, _struct.Success
}

// MultiHeartbeat keeps a multi-person room alive.
func MultiHeartbeat(roomID string) _struct.ResCode {
	code, body := multiRequest("/api/listen/together/multi/match/heartbeat", map[string]string{"roomId": roomID})
	return responseCode(code, body)
}

// ExitMultiRoom leaves a multi-person room.
func ExitMultiRoom(roomID string) _struct.ResCode {
	code, body := multiRequest("/api/listen/together/multi/match/exit", map[string]string{
		"roomId":   roomID,
		"exitType": "NORMAL_END",
	})
	return responseCode(code, body)
}
