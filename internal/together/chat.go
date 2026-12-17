package together

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	chatHistoryPath = matchPath + "/msg/history"
	chatSendPath    = "/api/middle/im/chatroom/send"
)

var (
	errChatResponse = errors.New("聊天服务返回的信息不完整")
	errChatCursor   = errors.New("聊天记录分页异常")
	errChatRejected = errors.New("发送失败，服务器拒绝了消息")
	errChatRate     = errors.New("发送过于频繁，请稍后再试")
	errChatContent  = errors.New("发送失败，消息内容未通过审核")
	errChatAccount  = errors.New("无法确认当前聊天账号，请重新登录")
)

// ChatMessage is a visible room record. SentAt is in milliseconds.
// Kind distinguishes text (0), interactions (1), songs (2) and notices (3).
// Text and Nickname are untrusted and must be sanitized before rendering.
type ChatMessage struct {
	ID, Nickname, Text string
	Sender, SentAt     int64
	Kind, Interaction  int
	SongID             int64
	SongTitle          string
}

type chatPage struct {
	Messages []ChatMessage
	Cursor   string
	More     bool
}

func chatViewer(ctx context.Context, api multiAPI) (int64, error) {
	code, body, err := api.matchCall(ctx, "/api/nuser/account/get", nil)
	var account struct {
		Code    int
		Profile struct{ UserID roomNumber }
	}
	if err != nil || code != 200 || json.Unmarshal(body, &account) != nil || account.Code != 200 || account.Profile.UserID.value <= 0 {
		return 0, errChatAccount
	}
	return account.Profile.UserID.value, nil
}

func chatRejection(code int) error {
	switch code {
	case 405, 429:
		return errChatRate
	case 407:
		return errChatContent
	default:
		return errChatRejected
	}
}

// Never propagate service messages or JSON errors: they can contain chat text.
func (api multiAPI) chatRequest(ctx context.Context, path string, params map[string]string) (json.RawMessage, error) {
	code, body, err := api.matchCall(ctx, path, params)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code int
		Data json.RawMessage
	}
	if code >= 400 && code < 500 && code != 408 {
		return nil, chatRejection(code)
	}
	if code != 200 {
		return nil, errChatResponse
	}
	if json.Unmarshal(body, &resp) != nil || resp.Code == 0 {
		return nil, errChatResponse
	}
	if resp.Code != 200 {
		return nil, chatRejection(resp.Code)
	}
	var result struct {
		Success *bool
		Code    *int
	}
	if bytes.Equal(resp.Data, []byte("true")) {
		return resp.Data, nil
	}
	if bytes.Equal(resp.Data, []byte("false")) {
		return nil, errChatRejected
	}
	if json.Unmarshal(resp.Data, &result) != nil || bytes.Equal(resp.Data, []byte("null")) {
		return nil, errChatResponse
	}
	if result.Code != nil && *result.Code != 200 && *result.Code != 0 {
		return nil, chatRejection(*result.Code)
	}
	if result.Success != nil && !*result.Success {
		return nil, errChatRejected
	}
	return resp.Data, nil
}

func (api multiAPI) chatHistory(ctx context.Context, roomID string, viewer int64, cursor string, size int) (chatPage, error) {
	if roomID == "" || viewer <= 0 || size < 1 || size > 50 {
		return chatPage{}, errors.New("invalid chat history request")
	}
	page, err := json.Marshal(struct {
		Size   int    `json:"size"`
		Cursor string `json:"cursor,omitempty"`
	}{size, cursor})
	if err != nil {
		return chatPage{}, err
	}
	data, err := api.chatRequest(ctx, chatHistoryPath, map[string]string{"roomId": roomID, "direction": "0", "page": string(page)})
	if err != nil {
		return chatPage{}, err
	}
	var history struct {
		Records []json.RawMessage
		Page    struct {
			Cursor string
			More   bool
		}
	}
	if json.Unmarshal(data, &history) != nil || history.Records == nil {
		return chatPage{}, errChatResponse
	}
	out := chatPage{Cursor: history.Page.Cursor, More: history.Page.More}
	if out.More && (out.Cursor == "" || out.Cursor == cursor) {
		return chatPage{}, errChatCursor
	}
	for _, raw := range history.Records {
		if message, ok := parseChatRecord(raw, roomID, viewer); ok {
			out.Messages = append(out.Messages, message)
		}
	}
	out.Messages = mergeChat(out.Messages, nil)
	return out, nil
}

func decodeChatObject(data json.RawMessage, dst any) bool {
	if len(data) > 0 && data[0] == '"' {
		var text string
		if json.Unmarshal(data, &text) != nil {
			return false
		}
		data = []byte(text)
	}
	return json.Unmarshal(data, dst) == nil
}

func parseChatRecord(raw json.RawMessage, roomID string, viewer int64) (ChatMessage, bool) {
	var r struct {
		RoomID            string
		MsgID, ID         chatRoomID
		SendUID, SendTime roomNumber
		MsgType           roomNumber
		InteractType      roomNumber
		Nickname          string
		OnlyCanSeeUserIDs []roomNumber
		ImChatRoomMsgBody json.RawMessage
		ResourceInfo      json.RawMessage
	}
	if json.Unmarshal(raw, &r) != nil || (r.RoomID != "" && r.RoomID != roomID) || !r.SendTime.valid || !r.MsgType.valid {
		return ChatMessage{}, false
	}
	// Room-generated interactions and notices can omit sendUid. Never
	// attribute these records to the viewer, or accept unsigned user text.
	if !r.SendUID.valid && r.MsgType.value != 1 && r.MsgType.value != 3 {
		return ChatMessage{}, false
	}
	if len(r.OnlyCanSeeUserIDs) > 0 && !slices.ContainsFunc(r.OnlyCanSeeUserIDs, func(id roomNumber) bool { return id.valid && id.value == viewer }) {
		return ChatMessage{}, false
	}
	m := ChatMessage{ID: string(r.MsgID), Sender: r.SendUID.value, SentAt: r.SendTime.value, Nickname: r.Nickname, Kind: r.MsgType.count(-1), Interaction: r.InteractType.count(-1)}
	if m.ID == "" || m.ID == "0" {
		m.ID = string(r.ID)
		if m.ID == "0" {
			m.ID = ""
		}
	}
	var body struct {
		Text, Msg, MainStateText string
		MsgRichText              struct{ ContentTextList []struct{ Text string } }
	}
	if decodeChatObject(r.ImChatRoomMsgBody, &body) {
		switch {
		case body.Text != "":
			m.Text = body.Text
		case body.Msg != "":
			m.Text = body.Msg
		case body.MainStateText != "":
			m.Text = body.MainStateText
		default:
			var b strings.Builder
			for _, part := range body.MsgRichText.ContentTextList {
				b.WriteString(part.Text)
			}
			m.Text = b.String()
		}
	}
	var resource struct {
		ResourceID roomNumber
		Title      string
	}
	if decodeChatObject(r.ResourceInfo, &resource) {
		m.SongID, m.SongTitle = resource.ResourceID.value, resource.Title
	}
	return m, true
}

// Exact IDs take precedence. Without an ID, preserve distinct messages sent
// in the same millisecond, even across overlapping pages.
type chatKey struct {
	id, text           string
	sender, time, song int64
	kind, interaction  int
}

func (m ChatMessage) key() chatKey {
	if m.ID != "" {
		return chatKey{id: m.ID}
	}
	return chatKey{text: m.Text, sender: m.Sender, time: m.SentAt, song: m.SongID, kind: m.Kind, interaction: m.Interaction}
}

func compareChat(a, b ChatMessage) int { return cmp.Compare(a.SentAt, b.SentAt) }

func mergeChat(previous, incoming []ChatMessage) []ChatMessage {
	messages := append(previous, incoming...)
	if len(messages) < 2 {
		return messages
	}
	seen := make(map[chatKey]bool, len(messages))
	messages = slices.DeleteFunc(messages, func(m ChatMessage) bool {
		k := m.key()
		if seen[k] {
			return true
		}
		seen[k] = true
		return false
	})
	slices.SortStableFunc(messages, compareChat)
	return messages
}

func validChatRoom(room Room) bool {
	return room.RoomID != "" && room.ChatRoomID != "" && room.ChatRoomID[0] != '0' && strings.Trim(room.ChatRoomID, "0123456789") == ""
}

// ChatTextUnits counts the UTF-16 units used by the 100-unit message limit.
func ChatTextUnits(text string) int {
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
	}
	return units
}

func validateChatText(text string) error {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return errors.New("请输入有效的聊天内容")
	}
	if ChatTextUnits(text) > 100 {
		return errors.New("消息不能超过 100 个 UTF-16 单位")
	}
	return nil
}

func (api multiAPI) sendChat(ctx context.Context, room Room, text string) error {
	if !validChatRoom(room) {
		return errors.New("聊天室编号无效")
	}
	if err := validateChatText(text); err != nil {
		return err
	}
	kind := "MULTI_MATCH_SONG"
	if room.Kind == KindDouble {
		kind = "FRIEND"
	}
	ext, err := json.Marshal(map[string]string{"bizType": "listenTogether", "ltType": kind, "roomId": room.RoomID})
	if err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		Message string `json:"msg"`
		Type    int    `json:"msgType"`
	}{Message: text})
	if err != nil {
		return err
	}
	_, err = api.chatRequest(ctx, chatSendPath, map[string]string{
		"chatroomId": room.ChatRoomID, "msgType": "0", "clientExt": string(ext), "msgBody": string(body),
	})
	return err
}
