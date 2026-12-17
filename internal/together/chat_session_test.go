package together

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	chatTestAccount = `{"code":200,"profile":{"userId":7}}`
	chatTestStatus  = `{"code":200,"data":{"status":"RECONNECT_SUCCESS","multiLtRoomSnapshot":{"roomId":"room","multiRoomInfoDTO":{"chatRoomId":123}}}}`
	chatTestEmpty   = `{"code":200,"data":{"records":[]}}`
	chatTestAck     = `{"code":200,"data":{"success":true}}`
)

func attachTestChat(m *Manager, api multiAPI, user int64) *ChatSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attachMultiLocked(Room{Kind: KindMulti, RoomID: "room", ChatRoomID: "123"}, RoomSnapshot{}, user, api)
	return m.chat
}

func TestChatSessionRequiresMultiRoomAndChatID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		api := multiAPI{request: func(string, map[string]string) (float64, []byte) {
			t.Error("unsupported room made a chat request")
			return 500, nil
		}}
		for _, room := range []Room{
			{Kind: KindDouble, RoomID: "room", ChatRoomID: "123"},
			{Kind: KindMulti, RoomID: "room"},
			{Kind: KindMulti, RoomID: "room", ChatRoomID: "0"},
			{Kind: KindMulti, RoomID: "room", ChatRoomID: "invalid"},
		} {
			m.mu.Lock()
			m.attachMultiLocked(room, RoomSnapshot{}, 7, api)
			m.mu.Unlock()
			if s, _ := m.RoomSummary(); m.Chat() != nil || s.ChatAvailable {
				t.Fatal("offered chat in an unsupported room")
			}
		}
	})
}

func TestChatSessionPollingUnreadAndHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		const first = `{"sendUid":8,"msgId":42,"msgType":0,"sendTime":10,"imChatRoomMsgBody":{"text":"first"}}`
		const next = `{"sendUid":8,"msgId":0,"msgType":0,"sendTime":11,"imChatRoomMsgBody":{"text":"next"}}`
		const latest = `{"sendUid":8,"msgType":0,"sendTime":11,"imChatRoomMsgBody":{"text":"latest"}}`
		const mine = `{"sendUid":7,"msgType":0,"sendTime":11,"imChatRoomMsgBody":{"text":"mine"}}`
		const notice = `{"sendUid":0,"msgType":3,"sendTime":11},{"sendUid":8,"msgType":1,"sendTime":11,"imChatRoomMsgBody":{"text":"赞了歌曲"}},{"sendUid":0,"msgType":2,"sendTime":11}`
		page := func(records, cursor string) []byte {
			return fmt.Appendf(nil, `{"code":200,"data":{"records":[%s],"page":{"more":true,"cursor":%q}}}`, records, cursor)
		}
		var polls, pages, notifications atomic.Int32
		m.SetChatNotifier(func() {
			if s, ok := m.RoomSummary(); ok && s.ChatAvailable {
				notifications.Add(1)
			}
		})
		api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
			switch path {
			case "/api/nuser/account/get":
				return 200, []byte(chatTestAccount)
			case chatHistoryPath:
				switch params["page"] {
				case `{"size":50}`:
					switch polls.Add(1) {
					case 1:
						return 200, page(first, "a")
					case 2:
						return 200, page(first+","+next+","+mine+","+notice, "changed")
					default:
						return 200, page(next+","+latest+","+latest+","+mine, "changed")
					}
				case `{"size":50,"cursor":"a"}`:
					pages.Add(1)
					return 200, page(first+`,{"sendUid":9,"msgType":0,"sendTime":1}`, "b")
				case `{"size":50,"cursor":"b"}`:
					pages.Add(1)
					return 200, page(first, "a")
				}
			}
			t.Errorf("unexpected chat request: %s", path)
			return 500, nil
		}}
		c := attachTestChat(m, api, 7)
		synctest.Wait()
		initial := c.Snapshot()
		if initial.Loading || initial.Unread != 0 || len(initial.Messages) != 1 || !initial.More || notifications.Load() == 0 {
			t.Fatal("initial history was not visible without unread messages")
		}
		time.Sleep(chatInterval)
		synctest.Wait()
		second := c.Snapshot()
		if second.Unread != 1 || len(second.Messages) != 3 || polls.Load() != 2 {
			t.Fatal("poll counted own messages, notices or overlapping history")
		}
		c.Refresh()
		synctest.Wait()
		c.MarkRead(second.Revision)
		summary, _ := m.RoomSummary()
		snapshot, _ := m.Snapshot()
		if !summary.ChatAvailable || summary.ChatUnread != 2 || snapshot.ChatUnread != 2 {
			t.Fatal("a stale view cleared a later arrival or the room lost the unread count")
		}
		c.LoadOlder()
		synctest.Wait()
		older := c.Snapshot()
		if !older.More || len(older.Messages) != 5 || older.Unread != 2 || older.Messages[0].SentAt != 1 || older.Messages[4].Text != "latest" {
			t.Fatal("history misordered, lost a same-timestamp message, or incremented unread")
		}
		if initial.Messages[0].Text != "first" || second.Messages[1].Text != "next" {
			t.Fatal("loading older history mutated a previously published snapshot")
		}
		c.MarkRead(older.Revision)
		before := notifications.Load()
		time.Sleep(chatInterval)
		synctest.Wait()
		if after := c.Snapshot(); after.Unread != 0 || after.Revision != older.Revision || &after.Messages[0] != &older.Messages[0] || notifications.Load() != before {
			t.Fatal("a duplicate poll changed the displayed history")
		}
		c.LoadOlder()
		synctest.Wait()
		c.LoadOlder()
		synctest.Wait()
		if end := c.Snapshot(); end.More || end.Error == "" || pages.Load() != 2 {
			t.Fatal("a cyclic cursor was requested again")
		}
	})
}

func TestChatSessionSilentPollAllowsQueuedHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		var requests atomic.Int32
		poll, older := make(chan struct{}), make(chan struct{})
		api := multiAPI{request: func(path string, params map[string]string) (float64, []byte) {
			if path == "/api/nuser/account/get" {
				return 200, []byte(chatTestAccount)
			}
			switch requests.Add(1) {
			case 2:
				<-poll
			case 3:
				if !strings.Contains(params["page"], `"cursor":"older"`) {
					t.Error("missing historical page cursor")
				}
				<-older
				return 200, []byte(chatTestEmpty)
			}
			return 200, []byte(`{"code":200,"data":{"records":[],"page":{"more":true,"cursor":"older"}}}`)
		}}
		c := attachTestChat(m, api, 7)
		synctest.Wait()
		time.Sleep(chatInterval)
		synctest.Wait()
		if s := c.Snapshot(); requests.Load() != 2 || s.Loading || s.LoadingOlder {
			t.Fatal("background poll changed the empty chat loading state")
		}
		c.LoadOlder()
		c.LoadOlder()
		close(poll)
		synctest.Wait()
		if s := c.Snapshot(); requests.Load() != 3 || !s.LoadingOlder || !s.Loading {
			t.Fatal("poll swallowed the queued history load or cleared its indicator")
		}
		close(older)
		synctest.Wait()
		if s := c.Snapshot(); requests.Load() != 3 || s.Loading || s.LoadingOlder || s.More {
			t.Fatal("history load repeated or left the indicator visible")
		}
	})
}

func TestChatSessionBackoffAndConcurrentRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		resume := make(chan struct{})
		var attempts atomic.Int32
		api := multiAPI{request: func(path string, _ map[string]string) (float64, []byte) {
			if path == "/api/nuser/account/get" {
				return 200, []byte(chatTestAccount)
			}
			if attempts.Add(1) == 1 {
				<-resume
				return 200, []byte(`{"code":500,"message":"private message and cookies"}`)
			}
			return 200, []byte(`{"code":200,"data":{"records":[{"sendUid":8,"sendTime":8,"msgType":0}]}}`)
		}}
		c := attachTestChat(m, api, 7)
		synctest.Wait()
		c.Refresh()
		c.Refresh()
		c.LoadOlder()
		if !c.Snapshot().Loading {
			t.Fatal("loading was not exposed to the view")
		}
		close(resume)
		synctest.Wait()
		time.Sleep(chatInterval)
		synctest.Wait()
		if s := c.Snapshot(); s.Error == "" || strings.Contains(s.Error, "private") || s.Loading || attempts.Load() != 1 {
			t.Fatal("failed poll leaked details or retried too early")
		}
		time.Sleep(chatInterval)
		synctest.Wait()
		if s := c.Snapshot(); s.Error != "" || s.Unread != 0 || len(s.Messages) != 1 || attempts.Load() != 2 {
			t.Fatal("first successful poll did not establish a clean baseline")
		}
		time.Sleep(chatInterval)
		synctest.Wait()
		if attempts.Load() != 3 {
			t.Fatal("normal polling did not resume after recovery")
		}
	})
}

func TestChatSessionSendRequiresNewEcho(t *testing.T) {
	for _, withID := range []bool{true, false} {
		t.Run(fmt.Sprintf("withID=%t", withID), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, _, _ := matchManager(t)
				var sends, reads atomic.Int32
				block := make(chan struct{})
				api := multiAPI{request: func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/nuser/account/get":
						return 200, []byte(chatTestAccount)
					case matchPath + "/status/get":
						return 200, []byte(chatTestStatus)
					case chatSendPath:
						sends.Add(1)
						<-block
						return 200, []byte(chatTestAck)
					case chatHistoryPath:
						read := reads.Add(1)
						const old = `{"sendUid":7,"sendTime":1,"msgType":0,"imChatRoomMsgBody":{"text":"hello"}}`
						records := old
						if read >= 2 {
							records += `,{"sendUid":8,"sendTime":2,"msgType":0,"imChatRoomMsgBody":{"text":"hello"}}`
						}
						if read >= 3 {
							id := ""
							if withID {
								id = `"msgId":9007199254740993,`
							}
							records += `,{` + id + `"sendUid":7,"sendTime":3,"msgType":0,"imChatRoomMsgBody":{"msg":"hello"}}`
						}
						return 200, []byte(`{"code":200,"data":{"records":[` + records + `]}}`)
					}
					return 500, nil
				}}
				c := attachTestChat(m, api, 7)
				synctest.Wait()
				c.SetDraft("hello")
				done := make(chan error, 1)
				go func() { done <- c.Send("hello") }()
				synctest.Wait()
				if !c.Snapshot().Sending || c.Send("hello") == nil {
					t.Fatal("accepted a concurrent send")
				}
				close(block)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if s := c.Snapshot(); s.Sending || s.Unread != 1 || len(s.Messages) != 3 || c.Draft() != "" || reads.Load() != 3 {
					t.Fatal("a stale echo or another sender incorrectly confirmed the message")
				}
				if !errors.Is(c.Send("hello"), errChatRate) || sends.Load() != 1 {
					t.Fatal("duplicate send was not suppressed")
				}
			})
		})
	}
}

func TestChatSessionSendFailurePrivacy(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		want           error
	}{
		{"limited", `{"code":405,"message":"private"}`, errChatRate},
		{"content", `{"code":200,"data":{"code":407,"message":"private"}}`, errChatContent},
		{"rejected", `{"code":200,"data":{"success":false,"message":"private"}}`, errChatRejected},
		{"invalid", `private`, errChatUnknown},
		{"no echo", chatTestAck, errChatUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, _, _ := matchManager(t)
				var attempts atomic.Int32
				api := multiAPI{request: func(path string, _ map[string]string) (float64, []byte) {
					switch path {
					case "/api/nuser/account/get":
						return 200, []byte(chatTestAccount)
					case matchPath + "/status/get":
						return 200, []byte(chatTestStatus)
					case chatSendPath:
						attempts.Add(1)
						return 200, []byte(tc.response)
					case chatHistoryPath:
						return 200, []byte(chatTestEmpty)
					}
					return 500, nil
				}}
				c := attachTestChat(m, api, 7)
				synctest.Wait()
				c.SetDraft("private")
				if err := c.Send("private"); !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") || c.Draft() != "private" {
					t.Fatal("incorrect send result, leaked details, or lost the draft")
				}
				if tc.want == errChatRate && !errors.Is(c.Send("different"), errChatRate) {
					t.Fatal("server rate limit was ignored")
				}
				time.Sleep(2 * chatInterval)
				synctest.Wait()
				if attempts.Load() != 1 || len(c.Snapshot().Messages) != 0 {
					t.Fatal("failed message was retried or displayed as confirmed")
				}
			})
		})
	}
}

func TestChatSessionRecipientAndAccountChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		account, status := chatTestAccount, chatTestStatus
		api := multiAPI{request: func(path string, _ map[string]string) (float64, []byte) {
			switch path {
			case "/api/nuser/account/get":
				return 200, []byte(account)
			case matchPath + "/status/get":
				return 200, []byte(status)
			case chatHistoryPath:
				return 200, []byte(chatTestEmpty)
			}
			t.Error("sent to an unverified room or account")
			return 500, nil
		}}
		c := attachTestChat(m, api, 7)
		synctest.Wait()
		for _, wrong := range []string{
			strings.Replace(chatTestStatus, `"room"`, `"other"`, 1),
			strings.Replace(chatTestStatus, "123", "999", 1),
			`{"code":403,"message":"private"}`,
		} {
			status = wrong
			if err := c.Send("private"); !errors.Is(err, errChatRoom) {
				t.Fatal("did not reject changed or unavailable server room")
			}
		}
		c.SetDraft("private")
		status = chatTestStatus
		account = `{"code":200,"profile":{"userId":8}}`
		if c.Send("private") == nil || m.Chat() != nil || c.Draft() != "" {
			t.Fatal("chat survived an account switch")
		}
	})
}

func TestChatSessionLeaveCancelsAndIsolatesReentry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := matchManager(t)
		jar, _ := cookiejar.New(nil)
		jar.SetCookies(matchURL, []*http.Cookie{{Name: "MUSIC_U", Value: "fixture"}})
		api := multiAPI{matchHTTP: newMatchHTTP(jar)}
		started, canceled := make(chan struct{}), make(chan struct{})
		api.matchHTTP.client.Transport = matchTransport(func(req *http.Request) (*http.Response, error) {
			body := chatTestAccount
			if strings.HasSuffix(req.URL.Path, "/msg/history") {
				close(started)
				<-req.Context().Done()
				close(canceled)
				return nil, req.Context().Err()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		old := attachTestChat(m, api, 7)
		old.SetDraft("private")
		<-started
		m.Leave()
		<-canceled
		if m.Chat() != nil || old.Draft() != "" || old.Snapshot().Loading {
			t.Fatal("leave retained chat state")
		}
		block := make(chan struct{})
		m.SetChatNotifier(func() { <-block })
		defer close(block)
		current := attachTestChat(m, multiAPI{request: func(path string, _ map[string]string) (float64, []byte) {
			if path == "/api/nuser/account/get" {
				return 200, []byte(chatTestAccount)
			}
			return 200, []byte(chatTestEmpty)
		}}, 7)
		synctest.Wait()
		old.SetDraft("private")
		if current == old || !errors.Is(old.Send("private"), errChatClosed) || current.Draft() != "" || old.Draft() != "" {
			t.Fatal("a stale reference could operate on a re-entered room")
		}
		m.Leave()
	})
}
