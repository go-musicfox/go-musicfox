package together

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/go-musicfox/go-musicfox/internal/together/mini"
)

// The double-room ACK is only our acceptance. The server sends a separate
// success notice once both listeners have accepted the same room.
func (api multiAPI) matchDouble(ctx context.Context, songID int64, wait func(context.Context, int64, string) (string, error)) (_ Room, err error) {
	if ctx.Err() != nil {
		return Room{}, matchContextError{ctx.Err()}
	}
	intention, _ := json.Marshal(map[string]string{"resourceId": strconv.FormatInt(songID, 10), "resourceType": "song"})
	var start matchStart
	if err := api.matchRequest(context.WithoutCancel(ctx), doubleSongPath+"/start", map[string]string{"userMatchIntention": string(intention)}, &start); err != nil {
		return Room{}, err
	}
	if !start.Success {
		return Room{}, errMatchResponse
	}
	var expected string
	defer func() {
		if err != nil {
			if cleanupErr := api.cleanupDoubleMatch(expected); cleanupErr != nil {
				err = fmt.Errorf("%w；清理匹配失败：%w", err, cleanupErr)
			}
		}
	}()
	if start.StartMatchTimeMills <= 0 {
		return Room{}, errMatchResponse
	}
	waiting, cancel := start.waitContext(ctx)
	defer cancel()
	for {
		if waiting.Err() != nil {
			return Room{}, matchContextError{waiting.Err()}
		}
		roomID, err := wait(waiting, start.StartMatchTimeMills, expected)
		if errors.Is(err, mini.ErrMatchFailed) {
			return Room{}, ErrMatchRejected
		}
		if err != nil || waiting.Err() != nil {
			return Room{}, matchConnectionError(waiting, err, "匹配通知连接中断，请稍后重试")
		}
		if roomID == "" || (expected != "" && roomID != expected) {
			return Room{}, errMatchResponse
		}
		if expected != "" {
			break
		}
		expected = roomID
		var ack struct{ Result bool }
		if err := api.matchRequest(context.WithoutCancel(waiting), doubleSongPath+"/ack", map[string]string{
			"roomId": expected, "agree": "true",
		}, &ack); err != nil {
			return Room{}, err
		}
		if !ack.Result {
			return Room{}, ErrMatchRejected
		}
	}
	room, err := api.doubleMatchRoom(waiting, expected)
	if err != nil {
		return Room{}, err
	}
	if room.RoomID == "" {
		return Room{}, errors.New("网易云未确认加入匹配到的双人房")
	}
	return room, nil
}

func (api multiAPI) doubleMatchRoom(ctx context.Context, expected string) (Room, error) {
	var status struct {
		InRoom   bool
		RoomInfo roomJSON
	}
	if err := api.matchRequest(ctx, matchDoublePath, nil, &status); err != nil {
		return Room{}, err
	}
	if !status.InRoom || status.RoomInfo.RoomID != expected {
		return Room{}, nil
	}
	return status.RoomInfo.room(), nil
}

// After an ACK, never cancel account-wide or leave a different session.
func (api multiAPI) cleanupDoubleMatch(expected string) error {
	ctx := context.Background()
	if expected == "" {
		var cancel struct{ Result bool }
		if err := api.matchRequest(ctx, doubleSongPath+"/cancel", nil, &cancel); err != nil {
			return err
		}
		if !cancel.Result {
			return errors.New("未能确认取消双人匹配")
		}
		return nil
	}
	room, err := api.doubleMatchRoom(ctx, expected)
	if err != nil || room.RoomID == "" {
		return err
	}
	return api.matchRequest(ctx, "/api/listen/together/end/v2", map[string]string{"roomId": expected}, nil)
}
