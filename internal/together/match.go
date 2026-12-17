package together

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/together/mini"
)

const (
	matchPath        = "/api/listen/together/multi/match"
	doubleSongPath   = "/api/listen/together/song/match"
	matchDoublePath  = "/api/listen/together/status/get"
	matchIMTokenPath = "/api/middle/im/token/get"
)

var (
	ErrMatchBusy     = errors.New("已有一起听房间或正在匹配，请先退出或取消")
	ErrMatchLogin    = errors.New("请先登录网易云音乐再匹配")
	ErrMatchRejected = errors.New("网易云匹配失败")
	errMatchSong     = errors.New("请选择可匹配的网易云歌曲")
	errMatchResponse = errors.New("网易云返回的匹配信息不完整，请稍后重试")
	safeMatchMessage = regexp.MustCompile(`^[\p{Han}A-Za-z _，。！：、,.:!？?（）()-]{1,100}$`)
)

// Keep context errors discoverable without exposing transport details to the UI.
type matchContextError struct{ error }

func (e matchContextError) Unwrap() error { return e.error }
func (e matchContextError) Error() string {
	if e.error == context.Canceled {
		return "已取消匹配"
	}
	return "匹配超时，请稍后重试"
}

func matchConnectionError(ctx context.Context, err error, message string) error {
	if ctx.Err() != nil {
		return matchContextError{ctx.Err()}
	}
	if errors.Is(err, context.Canceled) {
		return matchContextError{context.Canceled}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return matchContextError{context.DeadlineExceeded}
	}
	return errors.New(message)
}

func matchError(path string, code int, body []byte) error {
	switch code {
	case 301, 302, 401, 20001:
		return ErrMatchLogin
	case 520:
		return errors.New("无法连接网易云，请检查网络后重试")
	}
	var reason string
	// Never surface any fields from the IM credential response.
	if path != matchIMTokenPath {
		var resp struct {
			Message, Msg string
			Data         struct{ Message, FailedType, Toast string }
		}
		_ = json.Unmarshal(body, &resp)
		for _, message := range []string{resp.Data.Message, resp.Data.Toast, resp.Message, resp.Msg, resp.Data.FailedType} {
			if safeMatchMessage.MatchString(message) {
				reason = message
				break
			}
		}
	}
	if code == 493 && reason == "" {
		reason = "该歌曲无法多人一起听"
		if path == doubleSongPath+"/start" {
			reason = "该歌曲无法双人一起听"
		}
	}
	if reason == "" || reason == "匹配失败" {
		if code == 200 {
			return ErrMatchRejected
		}
		return fmt.Errorf("%w（%d）", ErrMatchRejected, code)
	}
	if code != 200 {
		reason += fmt.Sprintf("（%d）", code)
	}
	return fmt.Errorf("%w：%s", ErrMatchRejected, reason)
}

func (api multiAPI) matchCall(ctx context.Context, path string, params map[string]string) (int, []byte, error) {
	if ctx.Err() != nil {
		return 0, nil, matchContextError{ctx.Err()}
	}
	if api.request != nil {
		status, data := api.request(path, params)
		return int(status), data, nil
	}
	return api.matchHTTP.request(ctx, path, params)
}

func (api multiAPI) matchRequest(ctx context.Context, path string, params map[string]string, result any) error {
	code, body, err := api.matchCall(ctx, path, params)
	if err != nil {
		return err
	}
	var resp struct {
		Code int
		Data json.RawMessage
	}
	decodeErr := json.Unmarshal(body, &resp)
	if decodeErr == nil && resp.Code != 0 && resp.Code != 200 {
		code = resp.Code
	}
	if code != 200 {
		return matchError(path, code, body)
	}
	if decodeErr != nil || resp.Code != 200 {
		return errMatchResponse
	}
	if result == nil && (len(resp.Data) == 0 || string(resp.Data) == "true" || string(resp.Data) == "null") {
		return nil
	}
	var outcome struct{ Success *bool }
	if json.Unmarshal(resp.Data, &outcome) != nil || string(resp.Data) == "null" {
		return errMatchResponse
	}
	if outcome.Success != nil && !*outcome.Success {
		return matchError(path, code, body)
	}
	if result != nil && json.Unmarshal(resp.Data, result) != nil {
		return errMatchResponse
	}
	return nil
}

func (api multiAPI) matchStatus(ctx context.Context) (string, string, error) {
	var data map[string]json.RawMessage
	if err := api.matchRequest(ctx, matchPath+"/status/get", nil, &data); err != nil {
		return "", "", err
	}
	// The service returns code 200 with data={} when there is no room.
	if len(data) == 0 {
		return "IDLE", "", nil
	}
	var status string
	var snapshot struct{ RoomID string }
	if raw := data["multiLtRoomSnapshot"]; raw != nil && json.Unmarshal(raw, &snapshot) != nil {
		return "", "", errMatchResponse
	}
	if json.Unmarshal(data["status"], &status) != nil || status == "" {
		return "", "", errMatchResponse
	}
	return status, snapshot.RoomID, nil
}

func (api multiAPI) matchPreflight(ctx context.Context) error {
	var double struct {
		InRoom   *bool
		Status   string
		RoomInfo *struct{ RoomID string }
	}
	if err := api.matchRequest(ctx, matchDoublePath, nil, &double); err != nil {
		return err
	}
	if double.InRoom == nil {
		return errMatchResponse
	}
	if *double.InRoom || double.Status == "MATCHING" || (double.RoomInfo != nil && double.RoomInfo.RoomID != "") {
		return ErrMatchBusy
	}
	status, room, err := api.matchStatus(ctx)
	if err != nil {
		return err
	}
	if room != "" || status != "IDLE" {
		return ErrMatchBusy
	}
	return nil
}

func (api multiAPI) runMatch(ctx context.Context, songID int64, kind RoomKind) (Room, RoomSnapshot, error) {
	if songID <= 0 {
		return Room{}, RoomSnapshot{}, errMatchSong
	}
	if err := api.matchPreflight(ctx); err != nil {
		return Room{}, RoomSnapshot{}, err
	}
	var credentials struct{ AccID, Token string }
	if err := api.matchRequest(ctx, matchIMTokenPath, map[string]string{"bizTag": "platform"}, &credentials); err != nil {
		return Room{}, RoomSnapshot{}, err
	}
	if credentials.AccID == "" || credentials.Token == "" {
		return Room{}, RoomSnapshot{}, errMatchResponse
	}
	client, err := mini.Dial(ctx, credentials.AccID, credentials.Token)
	if err != nil {
		return Room{}, RoomSnapshot{}, matchConnectionError(ctx, err, "无法连接网易云匹配通知服务，请稍后重试")
	}
	defer client.Close()
	if kind == KindDouble {
		room, err := api.matchDouble(ctx, songID, client.WaitDouble)
		return room, RoomSnapshot{}, err
	}
	return api.matchSong(ctx, songID, client.Wait)
}

func (api multiAPI) exitMatch(roomID string) error {
	if roomID == "" {
		return errMatchResponse
	}
	var exit struct{ Success bool }
	if err := api.matchRequest(context.Background(), matchPath+"/exit", map[string]string{"roomId": roomID, "exitType": "NORMAL_END"}, &exit); err != nil {
		return err
	}
	if !exit.Success {
		return errors.New("未能确认退出匹配房间，请检查一起听状态")
	}
	return nil
}

// The cancel endpoint is account-wide. Once ACK has been sent, only leave a
// room confirmed by that ACK or by an exact match in the reconnect response.
func (api multiAPI) cleanupMatch(expected string, confirmed bool) error {
	if expected == "" {
		return api.matchRequest(context.Background(), matchPath+"/cancel", nil, nil)
	}
	if !confirmed {
		status, room, err := api.matchStatus(context.Background())
		if err != nil {
			return err
		}
		if status != "RECONNECT_SUCCESS" || room != expected {
			return nil
		}
	}
	return api.exitMatch(expected)
}

type matchStart struct {
	Success             bool
	StartMatchTimeMills int64
	MaxWaitTimeMills    int64
}

func (start matchStart) waitContext(ctx context.Context) (context.Context, context.CancelFunc) {
	limit := time.Minute
	if start.MaxWaitTimeMills > 0 {
		limit = time.Duration(min(start.MaxWaitTimeMills, 110000))*time.Millisecond + 10*time.Second
	}
	return context.WithTimeout(ctx, limit)
}

// The notification stream must be logged in before submitting the song.
func (api multiAPI) matchSong(ctx context.Context, songID int64, wait func(context.Context, int64) (string, error)) (_ Room, _ RoomSnapshot, err error) {
	token, err := api.matchToken(ctx)
	if err != nil {
		return Room{}, RoomSnapshot{}, err
	}
	var start matchStart
	if ctx.Err() != nil {
		return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
	}
	// Once sent, let this bounded request finish: only a successful submission
	// authorizes account-wide cancellation if the user stopped meanwhile.
	if err := api.matchRequest(context.WithoutCancel(ctx), matchPath, map[string]string{"songId": strconv.FormatInt(songID, 10), "checkToken": token}, &start); err != nil {
		if ctx.Err() != nil {
			return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
		}
		return Room{}, RoomSnapshot{}, err
	}
	if !start.Success {
		return Room{}, RoomSnapshot{}, errMatchResponse
	}
	var expected string
	var confirmed bool
	defer func() {
		if err != nil {
			if cleanupErr := api.cleanupMatch(expected, confirmed); cleanupErr != nil {
				err = fmt.Errorf("%w；清理匹配失败：%w", err, cleanupErr)
			}
		}
	}()
	if ctx.Err() != nil {
		return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
	}
	if start.StartMatchTimeMills <= 0 {
		return Room{}, RoomSnapshot{}, errMatchResponse
	}
	waiting, cancel := start.waitContext(ctx)
	defer cancel()
	room, err := wait(waiting, start.StartMatchTimeMills)
	if errors.Is(err, mini.ErrMatchFailed) {
		return Room{}, RoomSnapshot{}, ErrMatchRejected
	}
	if err != nil || waiting.Err() != nil {
		return Room{}, RoomSnapshot{}, matchConnectionError(waiting, err, "匹配通知连接中断，请稍后重试")
	}
	if room == "" {
		return Room{}, RoomSnapshot{}, errMatchResponse
	}
	token, err = api.matchToken(ctx)
	if err != nil {
		return Room{}, RoomSnapshot{}, err
	}
	if ctx.Err() != nil {
		return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
	}
	expected = room
	var ack struct {
		Success             bool
		MultiLtRoomSnapshot multiSnapshotJSON
	}
	// Let an in-flight ACK settle before reconciling membership. Aborting its
	// socket immediately could let status/get race ahead of the server's join.
	if err := api.matchRequest(context.WithoutCancel(ctx), matchPath+"/ack", map[string]string{
		"roomId": room, "inviterUid": "0", "agree": "true", "checkToken": token,
	}, &ack); err != nil {
		if ctx.Err() != nil {
			return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
		}
		return Room{}, RoomSnapshot{}, err
	}
	raw := ack.MultiLtRoomSnapshot
	if !ack.Success || raw.RoomID != room {
		return Room{}, RoomSnapshot{}, errors.New("网易云未确认加入匹配到的房间")
	}
	confirmed = true
	if ctx.Err() != nil {
		return Room{}, RoomSnapshot{}, matchContextError{ctx.Err()}
	}
	return raw.room()
}
