package together

import (
	"context"
	"encoding/json"
	"time"
)

// RoomRecord represents one visit. Separate visits can share a room ID.
type RoomRecord struct {
	Kind        RoomKind
	Started     time.Time
	Duration    time.Duration
	Songs       int
	MemberCount int
	Members     []RoomUser
	RoomID      string
	Ended       time.Time
	subjectID   int64
	ltType      int
	canInvite   bool
}

type RoomHistoryPage struct {
	Records    []RoomRecord
	NextCursor int64
	Limited    bool
}

// FetchRoomHistory reads the signed-in account's history without attaching to a room.
func FetchRoomHistory(ctx context.Context, cursor int64) (RoomHistoryPage, error) {
	return newMatchAPI().roomHistory(ctx, cursor)
}

func (api multiAPI) roomHistory(ctx context.Context, cursor int64) (RoomHistoryPage, error) {
	// The first cursor is an empty string; subsequent cursors are JSON integers.
	page := struct {
		Size   int `json:"size"`
		Cursor any `json:"cursor"`
	}{50, ""}
	if cursor != 0 {
		page.Cursor = cursor
	}
	params, _ := json.Marshal(page)
	var data struct {
		Records    []roomRecordJSON
		VIP        *bool
		HasMore    *bool
		NextCursor int64
	}
	if err := api.matchRequest(ctx, "/api/listen/together/full/records", map[string]string{"page": string(params)}, &data); err != nil {
		return RoomHistoryPage{}, err
	}
	if data.Records == nil || data.HasMore == nil || data.VIP == nil {
		return RoomHistoryPage{}, errMatchResponse
	}
	var out RoomHistoryPage
	// The official list replaces the last non-member row with a membership notice.
	if !*data.VIP {
		if len(data.Records) > 0 {
			data.Records = data.Records[:len(data.Records)-1]
			out.Limited = true
		}
	} else if *data.HasMore {
		if data.NextCursor <= 0 || data.NextCursor == cursor {
			return RoomHistoryPage{}, errMatchResponse
		}
		out.NextCursor = data.NextCursor
	}
	out.Records = make([]RoomRecord, 0, len(data.Records))
	for _, row := range data.Records {
		if !row.Hide && row.StartTime > 0 {
			out.Records = append(out.Records, row.record())
		}
	}
	return out, nil
}

type roomRecordJSON struct {
	RecordRoomType string
	RoomID         string
	UserSubjectID  roomNumber
	UserID         roomNumber
	EndTime        int64
	LtType         int
	CanInvite      bool
	LockIdentify   bool
	StartTime      int64
	Duration       int64
	TotalSong      int
	Hide           bool
	Nick           string
	NewUnmaskFlag  *bool
	MatchPlayInfo  struct {
		MaskDisplay struct{ PeerDisplayName string }
	}
	MultiGroupTo struct {
		GroupMemberNum int
		GroupMembers   []struct {
			UID      roomNumber
			Nickname string
		}
	}
}

func (r *roomRecordJSON) record() RoomRecord {
	record := RoomRecord{
		Started:   time.UnixMilli(r.StartTime),
		Duration:  time.Duration(r.Duration) * time.Millisecond,
		Songs:     r.TotalSong,
		RoomID:    r.RoomID,
		subjectID: r.UserSubjectID.value,
		ltType:    r.LtType,
		canInvite: r.CanInvite && !r.LockIdentify,
	}
	if r.EndTime >= r.StartTime {
		record.Ended = time.UnixMilli(r.EndTime)
	}
	if r.RecordRoomType == "multi_room" {
		record.Kind = KindMulti
		record.MemberCount = r.MultiGroupTo.GroupMemberNum
		record.Members = make([]RoomUser, 0, len(r.MultiGroupTo.GroupMembers))
		for _, member := range r.MultiGroupTo.GroupMembers {
			record.Members = append(record.Members, RoomUser{UserID: member.UID.value, Nickname: member.Nickname})
		}
	} else {
		peer := RoomUser{UserID: r.UserID.value, Nickname: r.Nick}
		if r.LockIdentify || (r.NewUnmaskFlag != nil && !*r.NewUnmaskFlag) {
			peer = RoomUser{Nickname: r.MatchPlayInfo.MaskDisplay.PeerDisplayName}
		}
		record.Members = []RoomUser{peer}
	}
	return record
}
