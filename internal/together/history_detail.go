package together

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// RoomHistoryDetail keeps visit statistics separate from the room-wide song list.
type RoomHistoryDetail struct {
	Record       RoomRecord
	Check        RoomCheck
	ReportLoaded bool
	CommonLikes  int
	Recommended  int
	SongIDs      []int64
	SongsLoaded  bool
}

const historyAPI = "/api/listen/together/"

func FetchRoomHistoryDetail(ctx context.Context, record RoomRecord, viewer int64) RoomHistoryDetail {
	return newMatchAPI().historyDetail(ctx, record, viewer)
}

func (api multiAPI) historyDetail(ctx context.Context, record RoomRecord, viewer int64) RoomHistoryDetail {
	d := RoomHistoryDetail{Record: record}
	if record.RoomID == "" || viewer <= 0 {
		return d
	}
	params := map[string]string{"roomId": record.RoomID}
	if record.Kind == KindMulti {
		if record.subjectID > 0 {
			params["userSubjectId"] = strconv.FormatInt(record.subjectID, 10)
		}
		var report struct {
			User               struct{ UserID roomNumber }
			TotalRcmdSongCount roomNumber
		}
		if api.matchRequest(ctx, historyAPI+"multi/record", params, &report) == nil && report.User.UserID.value == viewer {
			d.ReportLoaded = true
			d.Recommended = report.TotalRcmdSongCount.count(0)
		}
		delete(params, "userSubjectId")
	} else {
		var report struct {
			RoomID                string
			UserID, AnotherUserID roomNumber
			CanInvite             bool
			CommonLikedSongCount  roomNumber
		}
		if api.matchRequest(ctx, historyAPI+"record/get", params, &report) == nil && report.RoomID == record.RoomID && report.UserID.value == viewer {
			d.ReportLoaded = true
			d.CommonLikes = report.CommonLikedSongCount.count(0)
			d.Record.canInvite = record.canInvite && report.CanInvite && len(record.Members) == 1 && record.Members[0].UserID == report.AnotherUserID.value
		}
	}
	if !d.ReportLoaded {
		d.Record.canInvite = false
	}
	// The service returns an explicit null for rooms with no songs.
	var songs struct{ SongIDs json.RawMessage }
	var ids []string
	if api.matchRequest(ctx, historyAPI+"room/songs/list", params, &songs) == nil && json.Unmarshal(songs.SongIDs, &ids) == nil {
		d.SongIDs = parseIDs(ids)
		d.SongsLoaded = len(d.SongIDs) == len(ids)
	}
	// The landing page echoes its input UID. It is not proof of an invitation.
	d.Check = api.historyCheck(ctx, record, viewer)
	return d
}

func (api multiAPI) historyCheck(ctx context.Context, record RoomRecord, uid int64) RoomCheck {
	params := map[string]string{"roomId": record.RoomID}
	if record.Kind == KindMulti {
		params["inviterUid"] = strconv.FormatInt(uid, 10)
		var landing struct {
			RoomStatus string
			Inviter    struct{ UID roomNumber }
		}
		if api.matchRequest(ctx, historyAPI+"multi/landing/info/get", params, &landing) != nil || landing.Inviter.UID.value != uid {
			return RoomCheck{}
		}
		return RoomCheck{Status: landing.RoomStatus, Joinable: landing.RoomStatus == "AVAILABLE"}
	}
	var check RoomCheck
	if api.matchRequest(ctx, historyAPI+"room/check", params, &check) != nil {
		return RoomCheck{}
	}
	check.Joinable = check.Joinable && check.Status == "AVAILABLE"
	return check
}

// Invitees excludes the viewer and never expands a visit to room-wide followers.
func (r RoomRecord) Invitees(viewer int64) []RoomUser {
	if !r.canInvite || r.RoomID == "" || viewer <= 0 || (r.Kind == KindDouble && r.ltType <= 0) {
		return nil
	}
	var users []RoomUser
	seen := make(map[int64]bool)
	for _, user := range r.Members {
		if user.UserID > 0 && user.UserID != viewer && !seen[user.UserID] && user.Nickname != "" {
			users = append(users, user)
			seen[user.UserID] = true
		}
	}
	return users
}

var (
	ErrHistoryInvite      = errors.New("请使用该房间的有效邀请链接")
	ErrHistoryUnavailable = errors.New("无法确认该房间仍可加入，请刷新后重试")
	ErrHistoryNotify      = errors.New("已创建新房间，但未确认邀请发送成功，可复制链接分享")
)

func historyPreflight(ctx context.Context, viewer int64) (multiAPI, error) {
	api := newMatchAPI()
	id, err := chatViewer(ctx, api)
	if err != nil || id != viewer {
		return api, ErrMatchLogin
	}
	return api, api.matchPreflight(ctx)
}

// JoinHistory requires a real invitation, never a guessed UID from the report.
func (m *Manager) JoinHistory(ctx context.Context, record RoomRecord, invite Invite, viewer int64) error {
	if record.RoomID == "" || record.RoomID != invite.RoomID || record.Kind != invite.Kind {
		return ErrHistoryInvite
	}
	sender := invite.InviterID
	if invite.Kind == KindMulti {
		sender = invite.InviterUID
	}
	uid, err := strconv.ParseInt(sender, 10, 64)
	if err != nil || uid <= 0 || uid == viewer {
		return ErrHistoryInvite
	}
	if !m.reserveRoom() {
		return ErrMatchBusy
	}
	defer m.lifecycle.Unlock()
	api, err := historyPreflight(ctx, viewer)
	if err != nil {
		return err
	}
	if !api.historyCheck(ctx, record, uid).Joinable {
		return ErrHistoryUnavailable
	}
	if invite.Kind == KindMulti {
		token, err := api.token(ctx)
		if err != nil {
			return err
		}
		var ack struct {
			Success             bool
			MultiLtRoomSnapshot multiSnapshotJSON
		}
		if api.matchRequest(ctx, matchPath+"/ack", map[string]string{
			"roomId": record.RoomID, "inviterUid": sender, "agree": "true", "checkToken": token,
		}, &ack) != nil || !ack.Success || ack.MultiLtRoomSnapshot.RoomID != record.RoomID {
			return ErrHistoryUnavailable
		}
		room, snapshot, err := ack.MultiLtRoomSnapshot.room()
		if err != nil {
			return ErrHistoryUnavailable
		}
		m.attachMulti(room, snapshot, viewer, false)
		return nil
	}
	if api.matchRequest(ctx, historyAPI+"play/invitation/accept", map[string]string{
		"roomId": record.RoomID, "inviterId": sender, "refer": "inbox_invite",
	}, nil) != nil {
		return ErrHistoryUnavailable
	}
	var status struct {
		InRoom   bool
		RoomInfo roomJSON
	}
	if api.matchRequest(ctx, matchDoublePath, nil, &status) != nil || !status.InRoom || status.RoomInfo.RoomID != record.RoomID {
		return ErrHistoryUnavailable
	}
	m.attachDouble(status.RoomInfo.room(), viewer)
	return nil
}

// Reinvite creates a new room. A failed notification does not discard the room.
func (m *Manager) Reinvite(ctx context.Context, record RoomRecord, viewer int64) error {
	users := record.Invitees(viewer)
	if len(users) == 0 {
		return ErrHistoryInvite
	}
	if !m.reserveRoom() {
		return ErrMatchBusy
	}
	defer m.lifecycle.Unlock()
	api, err := historyPreflight(ctx, viewer)
	if err != nil {
		return err
	}
	ids := make([]int64, len(users))
	for i, user := range users {
		ids[i] = user.UserID
	}
	room, code := m.createRoom(ctx, viewer, record.Kind, ids)
	if code == CheckTokenUnavailable {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrCheckToken
	}
	if code != _struct.Success {
		return errors.New("创建房间失败")
	}
	if record.Kind == KindDouble {
		if err := api.matchRequest(ctx, historyAPI+"invite/message/send", map[string]string{
			"roomId": room.RoomID, "acceptorId": strconv.FormatInt(ids[0], 10), "ltType": strconv.Itoa(record.ltType),
		}, nil); err != nil {
			return ErrHistoryNotify
		}
	}
	return nil
}
