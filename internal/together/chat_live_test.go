package together

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"testing"
	"time"
)

// TestLiveRoomChatHistory never creates, joins, writes to or leaves a room.
// Only report aggregates; do not print the response or any identifiers.
func TestLiveRoomChatHistory(t *testing.T) {
	if os.Getenv("MUSICFOX_LIVE_ROOM_CHAT") != "readonly" {
		t.Skip("set MUSICFOX_LIVE_ROOM_CHAT=readonly to inspect the current multi room")
	}
	api := liveRoomAPI(t)
	ctx := t.Context()
	viewer, err := chatViewer(ctx, api)
	if err != nil {
		t.Fatal(err)
	}
	status, id, err := api.matchStatus(ctx)
	if err != nil || status != "RECONNECT_SUCCESS" || id == "" {
		t.Fatalf("no active multi room confirmed: %v", err)
	}
	page, err := api.chatHistory(ctx, id, viewer, "", 50)
	if err != nil {
		t.Fatal("read-only history:", err)
	}
	if status, current, err := api.matchStatus(ctx); err != nil || current != id || status != "RECONNECT_SUCCESS" {
		t.Fatal("room changed during history request")
	}
	logChatKinds(t, page.Messages)
	var text, withID int
	for _, m := range page.Messages {
		if m.Kind == 0 && m.Text != "" {
			text++
		}
		if m.ID != "" {
			withID++
		}
	}
	t.Logf("visible=%d nonempty text=%d with record ID=%d more=%t", len(page.Messages), text, withID, page.More)
	checkLiveChatPagination(t, ctx, api, id, viewer, page.Messages)
}

// TestLiveRoomChat creates an unadvertised private room, sends one unique
// message only while alone, checks the server echo and verifies cleanup.
// MUSICFOX_LIVE_ROOM_CHAT=multi go test ./internal/together -run '^TestLiveRoomChat$' -count=1 -v
// Set the value to double to probe HTTP compatibility in an empty friend room.
func TestLiveRoomChat(t *testing.T) {
	var kind RoomKind
	switch os.Getenv("MUSICFOX_LIVE_ROOM_CHAT") {
	case "multi":
		kind = KindMulti
	case "double":
		kind = KindDouble
	case "status":
		api := liveRoomAPI(t)
		var double struct {
			InRoom   *bool
			RoomInfo roomJSON
		}
		if err := api.matchRequest(t.Context(), matchDoublePath, nil, &double); err != nil || double.InRoom == nil {
			t.Fatalf("friend room status unavailable: %v", err)
		}
		var multi struct {
			Status              string
			MultiLtRoomSnapshot multiSnapshotJSON
		}
		if err := api.matchRequest(t.Context(), matchPath+"/status/get", nil, &multi); err != nil {
			t.Fatal("multi room status unavailable:", err)
		}
		snapshot := multi.MultiLtRoomSnapshot
		t.Logf("friend active=%t, chat ID present=%t; multi active=%t, reconnect=%t, type=%d, online=%d, chat ID present=%t", *double.InRoom, double.RoomInfo.ChatRoomID != "", snapshot.RoomID != "", multi.Status == "RECONNECT_SUCCESS", snapshot.MultiRoomInfoDTO.RoomBizType.value, snapshot.MultiLtRoomUserAgg.OnlineNums.value, snapshot.MultiRoomInfoDTO.ChatRoomID != "")
		return
	default:
		t.Skip("set MUSICFOX_LIVE_ROOM_CHAT=multi or double to test a real private room")
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	api := liveRoomAPI(t)
	if err := api.matchPreflight(ctx); err != nil {
		t.Fatal("account not confirmed idle:", err)
	}
	viewer, err := chatViewer(ctx, api)
	if err != nil {
		t.Fatal(err)
	}
	roomID, err := createChatProbeRoom(ctx, api, kind)
	if err != nil || roomID == "" {
		t.Fatalf("could not identify created room, no messages sent: %v", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if kind == KindMulti {
			err = api.exitMatch(roomID)
		} else {
			err = api.matchRequest(cleanup, "/api/listen/together/end/v2", map[string]string{"roomId": roomID}, nil)
		}
		if check := api.matchPreflight(cleanup); check != nil {
			t.Errorf("room exit not confirmed: %v; preflight: %v", err, check)
		} else {
			t.Log("room closed; account confirmed idle")
		}
	}()
	room, err := privateProbeRoom(ctx, api, kind, roomID, viewer)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("new private room verified; chatroom ID present=%t", room.ChatRoomID != "")
	before, historyErr := api.chatHistory(ctx, roomID, viewer, "", 50)
	if historyErr != nil {
		if kind == KindMulti {
			t.Fatal("history:", historyErr)
		}
		t.Log("friend room history via multi endpoint:", historyErr)
	} else {
		logChatKinds(t, before.Messages)
	}
	if room.ChatRoomID == "" {
		t.Fatal("no chatroom ID for HTTP delivery")
	}
	var nonce [6]byte
	rand.Read(nonce[:])
	text := "musicfox 聊天验证 " + hex.EncodeToString(nonce[:])
	current, err := privateProbeRoom(ctx, api, kind, roomID, viewer)
	if err != nil || current.ChatRoomID != room.ChatRoomID {
		t.Fatalf("session changed before send: %v", err)
	}
	if err := api.sendChat(ctx, current, text); err != nil {
		t.Fatal("single send (not retried):", err)
	}
	t.Log("send request accepted; verifying server-side history")
	if historyErr != nil {
		t.Fatal("could not confirm HTTP echo:", historyErr)
	}
	for attempt := range 5 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Second):
			}
		}
		page, err := api.chatHistory(ctx, roomID, viewer, "", 50)
		if err != nil {
			t.Fatal("history after send:", err)
		}
		for _, message := range page.Messages {
			if message.Kind == 0 && message.Sender == viewer && message.Text == text {
				t.Log("confirmed exact text, room and sender in server history")
				logChatKinds(t, page.Messages)
				checkLiveChatPagination(t, ctx, api, roomID, viewer, page.Messages)
				return
			}
		}
		if attempt == 4 {
			logChatKinds(t, page.Messages)
		}
	}
	t.Fatal("no matching text echo; not resending")
}

func createChatProbeRoom(ctx context.Context, api multiAPI, kind RoomKind) (string, error) {
	if kind == KindDouble {
		var data struct{ RoomInfo struct{ RoomID string } }
		err := api.matchRequest(ctx, "/api/listen/together/room/create", map[string]string{"refer": "songplay_more"}, &data)
		return data.RoomInfo.RoomID, err
	}
	token, err := api.matchToken(ctx)
	if err != nil {
		return "", err
	}
	var data struct{ MultiLtRoomSnapshot struct{ RoomID string } }
	err = api.matchRequest(ctx, "/api/listen/together/multi/room/create", map[string]string{
		"type": "1", "songId": "1868553", "groupIds": "[]", "inviteUids": "[]", "checkToken": token,
	}, &data)
	return data.MultiLtRoomSnapshot.RoomID, err
}

func privateProbeRoom(ctx context.Context, api multiAPI, kind RoomKind, expected string, viewer int64) (Room, error) {
	var room Room
	if kind == KindDouble {
		var data struct {
			InRoom   bool
			RoomInfo roomJSON
		}
		if err := api.matchRequest(ctx, matchDoublePath, nil, &data); err != nil {
			return Room{}, err
		}
		if !data.InRoom {
			return Room{}, errors.New("not in friend room")
		}
		room = data.RoomInfo.room()
	} else {
		var data struct{ MultiLtRoomSnapshot multiSnapshotJSON }
		if err := api.matchRequest(ctx, matchPath+"/status/get", nil, &data); err != nil {
			return Room{}, err
		}
		var snapshot RoomSnapshot
		var err error
		room, snapshot, err = data.MultiLtRoomSnapshot.room()
		if err != nil || snapshot.RoomBizType != 1 || snapshot.OnlineCount != 1 {
			return Room{}, fmt.Errorf("not an isolated private room: type=%d online=%d", snapshot.RoomBizType, snapshot.OnlineCount)
		}
	}
	if viewer <= 0 || expected == "" || room.RoomID != expected || room.CreatorID != viewer || len(room.Users) != 1 || room.Users[0].UserID != viewer {
		return Room{}, fmt.Errorf("room not confirmed safe: same=%t owner=%t members=%d", room.RoomID == expected, room.CreatorID == viewer, len(room.Users))
	}
	return room, nil
}

func logChatKinds(t *testing.T, messages []ChatMessage) {
	var counts [4]int
	for _, m := range messages {
		if m.Kind >= 0 && m.Kind < len(counts) {
			counts[m.Kind]++
		}
	}
	t.Logf("visible history: text=%d interaction=%d recommendation=%d notice=%d", counts[0], counts[1], counts[2], counts[3])
}

func checkLiveChatPagination(t *testing.T, ctx context.Context, api multiAPI, roomID string, viewer int64, latest []ChatMessage) {
	t.Helper()
	first, err := api.chatHistory(ctx, roomID, viewer, "", min(10, max(1, len(latest)/2)))
	if err != nil {
		t.Fatal("first page:", err)
	}
	if !first.More {
		t.Log("no older page returned; cross-page verification limited to offline fixtures")
		return
	}
	older, err := api.chatHistory(ctx, roomID, viewer, first.Cursor, 50)
	if err != nil {
		t.Fatal("older page:", err)
	}
	if current, err := api.matchStatusForChat(ctx, roomID); err != nil || !current {
		t.Fatal("room changed during pagination")
	}
	if len(first.Messages) > 0 && len(older.Messages) > 0 && older.Messages[0].SentAt > first.Messages[0].SentAt {
		t.Fatal("history cursor moved toward newer messages")
	}
	merged := mergeChat(older.Messages, first.Messages)
	count := len(merged)
	union := mergeChat(merged, latest)
	overlap := count + len(latest) - len(union)
	t.Logf("cursor advanced: first=%d older=%d unique=%d overlap with latest=%d", len(first.Messages), len(older.Messages), count, overlap)
	if count > 0 && len(latest) > 0 && overlap == 0 {
		t.Fatal("paged history did not overlap the initial read")
	}
}

func (api multiAPI) matchStatusForChat(ctx context.Context, roomID string) (bool, error) {
	status, current, err := api.matchStatus(ctx)
	if err != nil || current != "" {
		return status == "RECONNECT_SUCCESS" && current == roomID, err
	}
	var pair struct {
		InRoom   bool
		RoomInfo roomJSON
	}
	err = api.matchRequest(ctx, matchDoublePath, nil, &pair)
	return pair.InRoom && pair.RoomInfo.RoomID == roomID, err
}
