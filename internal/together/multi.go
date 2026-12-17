package together

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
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
		OnlineNums      roomNumber `json:"onlineNums"`
		OnlineUserInfos []struct {
			UID      roomNumber `json:"uid"`
			Nickname string     `json:"nickname"`
			Avatar   string     `json:"avatar"`
		} `json:"onlineUserInfos"`
	} `json:"multiLtRoomUserAgg"`
	MultiRoomInfoDTO struct {
		CreatorID   roomNumber `json:"creatorId"`
		ChatRoomID  chatRoomID `json:"chatRoomId"`
		RoomBizType roomNumber `json:"roomBizType"`
	} `json:"multiRoomInfoDTO"`
	RoomPlaySongInfo struct {
		PlaySong struct {
			SongID        roomNumber      `json:"songId"`
			SongBizID     json.RawMessage `json:"songBizId"`
			RecommenderID roomNumber      `json:"songRcmdUid"`
			SongDuration  roomNumber      `json:"songDuration"`
			WaitSongCount roomNumber      `json:"waitSongCount"`
		} `json:"playSong"`
		PlayedTime    roomNumber `json:"playedTime"`
		StartTime     roomNumber `json:"startTime"`
		SongDuration  roomNumber `json:"songDuration"`
		WaitSongCount roomNumber `json:"waitSongCount"`
		NextSongs     []struct {
			SongID roomNumber `json:"songId"`
		} `json:"nextSongs"`
	} `json:"roomPlaySongInfo"`
}

func (raw *multiSnapshotJSON) room() (Room, RoomSnapshot, error) {
	if raw.RoomID == "" {
		return Room{}, RoomSnapshot{}, fmt.Errorf("missing multi room snapshot")
	}
	info := &raw.RoomPlaySongInfo
	snapshot := RoomSnapshot{
		RoomID:        raw.RoomID,
		Kind:          KindMulti,
		CreatorID:     raw.MultiRoomInfoDTO.CreatorID.value,
		RoomBizType:   raw.MultiRoomInfoDTO.RoomBizType.count(0),
		OnlineCount:   raw.MultiLtRoomUserAgg.OnlineNums.count(0),
		SongID:        info.PlaySong.SongID.value,
		RecommenderID: info.PlaySong.RecommenderID.value,
		WaitSongCount: info.WaitSongCount.count(info.PlaySong.WaitSongCount.count(-1)),
		Playing:       info.PlaySong.SongID.value > 0,
	}
	var bizID roomIDJSON
	if data := info.PlaySong.SongBizID; len(data) > 0 && bizID.UnmarshalJSON(data) == nil {
		snapshot.SongBizID = string(bizID)
	}
	if snapshot.Playing {
		duration := info.SongDuration.value
		if duration == 0 {
			duration = info.PlaySong.SongDuration.value
		}
		if duration <= math.MaxInt64/int64(time.Millisecond) {
			snapshot.Duration = time.Duration(duration) * time.Millisecond
		}
		if info.StartTime.value > 0 {
			snapshot.Progress = time.Duration(max(0, time.Now().UnixMilli()-info.StartTime.value)) * time.Millisecond
			snapshot.progressKnown = true
		} else if info.PlayedTime.valid && info.PlayedTime.value <= math.MaxInt64/int64(time.Millisecond) {
			snapshot.Progress = time.Duration(info.PlayedTime.value) * time.Millisecond
			snapshot.progressKnown = true
		}
		snapshot.clampProgress()
	}
	if snapshot.OnlineCount == 0 {
		snapshot.OnlineCount = len(raw.MultiLtRoomUserAgg.OnlineUserInfos)
	}
	for _, user := range raw.MultiLtRoomUserAgg.OnlineUserInfos {
		snapshot.Members = append(snapshot.Members, RoomUser{UserID: user.UID.value, Nickname: user.Nickname, AvatarURL: user.Avatar})
	}
	for _, song := range info.NextSongs {
		if id := song.SongID.value; id > 0 && id != snapshot.SongID {
			snapshot.NextSongIDs = append(snapshot.NextSongIDs, id)
		}
	}
	return Room{
		RoomID:     raw.RoomID,
		CreatorID:  snapshot.CreatorID,
		ChatRoomID: string(raw.MultiRoomInfoDTO.ChatRoomID),
		Kind:       KindMulti,
		Users:      snapshot.Members,
	}, snapshot, nil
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
	return resp.Data.MultiLtRoomSnapshot.room()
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

func createMultiRoom(songID int64, invitees []int64) (Room, RoomSnapshot, _struct.ResCode) {
	if songID <= 0 {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	checkToken := fetchMultiCheckToken()
	users := "[" + joinIDs(invitees) + "]"
	if len(invitees) > 0 && checkToken == "" {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
	code, body := multiRequest("/api/listen/together/multi/room/create", map[string]string{
		"type":       "1",
		"songId":     strconv.FormatInt(songID, 10),
		"groupIds":   "[]",
		"inviteUids": users,
		"checkToken": checkToken,
	})
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return Room{}, RoomSnapshot{}, codeType
	}
	room, snapshot, err := parseMultiSnapshot(body)
	if len(invitees) > 0 && (err != nil || !multiRoomSuccess(body)) {
		return Room{}, RoomSnapshot{}, _struct.UnknownError
	}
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
