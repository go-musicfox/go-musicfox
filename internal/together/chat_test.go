package together

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestChatHistoryVisibilityAndPaging(t *testing.T) {
	const text = `{"roomId":"room","sendUid":7,"msgId":9007199254740993,"sendTime":"13","msgType":0,"imChatRoomMsgBody":{"text":"one"}}`
	api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
		if path != chatHistoryPath || params["roomId"] != "room" || params["direction"] != "0" {
			t.Fatal("history queried for wrong room")
		}
		switch params["page"] {
		case `{"size":50}`:
			return 200, []byte(`{"code":200,"data":{"page":{"more":true,"cursor":"older"},"records":[` + text + `,
				{"roomId":"other","sendUid":7,"sendTime":12,"msgType":0},
				{"onlyCanSeeUserIds":[8,"9"],"sendUid":2,"sendTime":12,"msgType":0},
				{"onlyCanSeeUserIds":[null],"sendUid":2,"sendTime":12,"msgType":0},
				{"onlyCanSeeUserIds":["7"],"sendUid":"9007199254740993","sendTime":11,"msgType":1,"interactType":3,"imChatRoomMsgBody":"{\"mainStateText\":\"liked\"}"},
				{"sendUid":7,"sendTime":13,"msgType":0,"msgId":9007199254740992,"imChatRoomMsgBody":{"text":"one"}}
			]}}`)
		case `{"size":50,"cursor":"older"}`:
			return 200, []byte(`{"code":200,"data":{"records":[` + text + `,
				{"sendUid":7,"sendTime":10,"msgType":0,"imChatRoomMsgBody":{"msg":"a"}},
				{"sendUid":7,"sendTime":10,"msgType":0,"imChatRoomMsgBody":{"msg":"b"}},
				{"sendUid":7,"sendTime":10,"msgType":0,"imChatRoomMsgBody":{"msg":"b"}},
				{"sendUid":7,"sendTime":9,"msgType":2,"resourceInfo":{"resourceId":"123","title":"track"}},
				{"sendUid":0,"sendTime":8,"msgType":3,"imChatRoomMsgBody":{"msgRichText":{"contentTextList":[{"text":"joined"},{"text":" room"}]}}}
			]}}`)
		default:
			t.Fatal("unexpected cursor")
			return 0, nil
		}
	}}
	page, err := api.chatHistory(t.Context(), "room", 7, "", 50)
	if err != nil || !page.More || len(page.Messages) != 3 || page.Messages[0].Sender != 9007199254740993 || page.Messages[0].Text != "liked" || page.Messages[0].Interaction != 3 {
		t.Fatalf("visibility or interaction: %+v %v", page, err)
	}
	older, err := api.chatHistory(t.Context(), "room", 7, page.Cursor, 50)
	if err != nil || older.More {
		t.Fatalf("older page: %v", err)
	}
	all := mergeChat(page.Messages, older.Messages)
	if len(all) != 7 || all[0].Text != "joined room" || all[1].SongID != 123 || all[1].SongTitle != "track" || all[2].Text != "a" || all[3].Text != "b" || all[5].ID != "9007199254740993" || all[6].ID != "9007199254740992" {
		t.Fatalf("merged history: %+v", all)
	}
}

func TestChatUnsignedRoomEvents(t *testing.T) {
	for _, kind := range []int{0, 1, 2, 3} {
		data := fmt.Appendf(nil, `{"sendUid":null,"msgType":%d,"sendTime":123,"imChatRoomMsgBody":{"text":"event"}}`, kind)
		msg, ok := parseChatRecord(data, "room", 7)
		if ok != (kind == 1 || kind == 3) || (ok && (msg.Sender != 0 || msg.Text != "event")) {
			t.Fatalf("incorrect attribution for unsigned event %d", kind)
		}
	}
	if _, ok := parseChatRecord([]byte(`{"msgType":1,"sendTime":123,"onlyCanSeeUserIds":[8]}`), "room", 7); ok {
		t.Fatal("private unsigned interaction exposed")
	}
}

func TestChatPrivateRoomSafety(t *testing.T) {
	for _, tc := range []struct {
		kind, online, owner int
		room                string
		safe                bool
	}{{1, 1, 7, "mine", true}, {1, 2, 7, "mine", false}, {2, 1, 7, "mine", false}, {3, 1, 7, "mine", false}, {1, 1, 8, "mine", false}, {1, 1, 7, "other", false}} {
		api := multiAPI{request: func(string, map[string]string) (float64, []byte) {
			return 200, fmt.Appendf(nil, `{"code":200,"data":{"multiLtRoomSnapshot":{"roomId":%q,"multiRoomInfoDTO":{"creatorId":%d,"chatRoomId":9007199254740993,"roomBizType":%d},"multiLtRoomUserAgg":{"onlineNums":%d,"onlineUserInfos":[{"uid":7}]}}}}`, tc.room, tc.owner, tc.kind, tc.online)
		}}
		room, err := privateProbeRoom(t.Context(), api, KindMulti, "mine", 7)
		if (err == nil) != tc.safe || (tc.safe && room.ChatRoomID != "9007199254740993") {
			t.Fatalf("incorrect private room decision: %+v %v", tc, err)
		}
	}
	room, err := parseRoom([]byte(`{"data":{"roomInfo":{"roomId":"pair","chatRoomId":9007199254740993}}}`))
	if err != nil || room.ChatRoomID != "9007199254740993" {
		t.Fatal("lost friend room chat identifier")
	}
}

func TestChatSendChecksLengthAndDelivery(t *testing.T) {
	room := Room{Kind: KindMulti, RoomID: "room", ChatRoomID: "1234"}
	text := strings.Repeat("𠀀", 50)
	calls := 0
	api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
		calls++
		var ext struct{ BizType, LtType, RoomID string }
		var body struct {
			Msg     string
			MsgType *int
		}
		if path != chatSendPath || params["chatroomId"] != "1234" || params["msgType"] != "0" || json.Unmarshal([]byte(params["clientExt"]), &ext) != nil || json.Unmarshal([]byte(params["msgBody"]), &body) != nil || body.Msg != text || body.MsgType == nil || *body.MsgType != 0 || ext.RoomID != "room" || ext.BizType != "listenTogether" {
			t.Fatal("wrong recipient or body")
		}
		if room.Kind == KindMulti && ext.LtType != "MULTI_MATCH_SONG" || room.Kind == KindDouble && ext.LtType != "FRIEND" {
			t.Fatal("wrong chat type")
		}
		return 200, []byte(`{"code":200,"data":{"success":true}}`)
	}}
	for _, s := range []string{" ", text + "a", string([]byte{0xff})} {
		if api.sendChat(t.Context(), room, s) == nil {
			t.Fatal("invalid input sent")
		}
	}
	if err := api.sendChat(t.Context(), room, text); err != nil {
		t.Fatal(err)
	}
	room.Kind = KindDouble
	if err := api.sendChat(t.Context(), room, text); err != nil || calls != 2 {
		t.Fatal("100 UTF-16 units should be accepted for both formats")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := api.sendChat(ctx, room, text); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal("canceled request sent")
	}
	for _, resp := range []string{`{"code":405,"message":"private"}`, `{"code":407}`, `{"code":200,"data":false}`, `{"code":200,"data":{"success":false}}`, `{"code":200,"data":{"code":407}}`, `{"code":200,"data":null}`, `private`} {
		attempts := 0
		api.request = func(string, map[string]string) (float64, []byte) { attempts++; return 200, []byte(resp) }
		if err := api.sendChat(t.Context(), room, text); err == nil || strings.Contains(err.Error(), "private") || attempts != 1 {
			t.Fatalf("rejected message leaked, accepted or retried: %v", err)
		}
	}
}
