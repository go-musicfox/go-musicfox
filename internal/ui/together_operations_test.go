package ui

import (
	"crypto/aes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func togetherOperationPayload(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(r.Form.Get("params"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher([]byte("e82ckenh8dichen8"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || len(data)%block.BlockSize() != 0 {
		t.Fatal("invalid encrypted room payload")
	}
	for i := 0; i < len(data); i += block.BlockSize() {
		block.Decrypt(data[i:i+block.BlockSize()], data[i:i+block.BlockSize()])
	}
	padding := int(data[len(data)-1])
	if padding < 1 || padding > block.BlockSize() {
		t.Fatal("invalid padding")
	}
	parts := strings.Split(string(data[:len(data)-padding]), "-36cd479b6b5-")
	if len(parts) != 3 {
		t.Fatal("invalid room envelope")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(parts[1]), &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func withTogetherOperationFixture(t *testing.T, n *Netease) (*int, *bool) {
	t.Helper()
	writes := new(int)
	fail := new(bool)
	previous := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case r.URL.Host == "ac.dun.163yun.com":
			body = `null([200,0,"test-token"])`
		case strings.HasSuffix(r.URL.Path, "/multi/match/status/get"):
			body = `{"code":200,"data":{"multiLtRoomSnapshot":{"roomId":"multi_room","multiRoomInfoDTO":{"creatorId":1},"multiLtRoomUserAgg":{"onlineNums":2},"roomPlaySongInfo":{"playSong":{"songId":1,"songBizId":"101"},"nextSongs":[]}}}}`
		case strings.HasSuffix(r.URL.Path, "/multi/match/song/operate"):
			*writes++
			body = `{"code":200,"data":{"failedCode":0,"result":true}}`
			payload := togetherOperationPayload(t, r)
			if payload["roomId"] != "multi_room" || payload["checkToken"] != "test-token" {
				t.Fatalf("incorrect room write: %+v", payload)
			}
			if payload["operate"] == "4" {
				if payload["songId"] != "1" || payload["bizId"] != "101" {
					t.Fatalf("skip targeted wrong occurrence: %+v", payload)
				}
			} else if payload["operate"] == "1" {
				if payload["songId"] != "2" || payload["bizId"] != "0" {
					t.Fatalf("recommend targeted wrong song: %+v", payload)
				}
			} else {
				t.Fatalf("unexpected room operation: %+v", payload)
			}
			if *fail {
				body = `{"code":200,"data":{"failedCode":5,"result":false,"message":"\u001b[31m暂时不能操作\u001b[0m"}}`
			}
		case strings.HasSuffix(r.URL.Path, "/multi/match/wait/song/list"):
			body = `{"code":200,"data":{"songLists":[{"songInfo":{"resourceId":2,"bizId":"102","title":"Waiting song","artistName":["Queue artist"]},"rcmdUid":3,"nickname":"Recommender"}],"page":{"more":false,"cursor":""}}}`
		}
		if body == "" {
			return previous.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { n.together.Close(); http.DefaultTransport = previous })
	n.together.RefreshSnapshot()
	return writes, fail
}

func TestTogetherRoomRequestAndWaitingQueueEntrypoints(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	writes, fail := withTogetherOperationFixture(t, n)
	room := NewTogetherRoomMenu(newBaseMenu(n))
	room.buildMenus()
	for _, title := range []string{"想切歌", "房间待播歌曲", "推歌到房间"} {
		found := false
		for _, item := range room.MenuViews() {
			if item.Title == title {
				found = true
			}
		}
		if !found {
			t.Fatalf("room entry missing %q", title)
		}
	}
	var messages []string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { messages = append(messages, c.Title) })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	room.Action(app, 6)
	if *writes != 1 || len(messages) != 1 || messages[0] != "已提交想切歌请求" {
		t.Fatalf("skip writes=%d messages=%v", *writes, messages)
	}
	room.Action(app, 6)
	if *writes != 1 {
		t.Fatalf("duplicate skip was submitted again: %d", *writes)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
	page, _ := room.Action(app, 8)
	search, ok := page.(*SearchPage)
	if !ok || search.searchType != StSingleSong {
		t.Fatalf("recommend entry = %T", page)
	}
	*fail = true
	n.recommendTogetherSong(2)
	if got := messages[len(messages)-1]; got != "暂时不能操作" {
		t.Fatalf("failure lost server reason or leaked ANSI: %q", got)
	}
	page, _ = room.Action(app, 7)
	if page != app.MustMain() {
		t.Fatalf("queue transition returned %T", page)
	}
	if _, ok := app.MustMain().CurMenu().(*TogetherQueueMenu); !ok {
		t.Fatalf("queue opened %T", app.MustMain().CurMenu())
	}
	text := fmt.Sprint(app.MustMain().MenuList())
	for _, want := range []string{"Waiting song", "Queue artist", "Recommender"} {
		if !strings.Contains(text, want) {
			t.Errorf("queue missing %q: %s", want, text)
		}
	}
	queue := app.MustMain().CurMenu().(*TogetherQueueMenu)
	transport := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/multi/match/wait/song/list") {
			body := `{"code":200,"data":{"songLists":[],"page":{"more":false,"cursor":""}}}`
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		return transport.RoundTrip(r)
	})
	queue.Action(app, 0)
	if got := fmt.Sprint(app.MustMain().MenuList()); !strings.Contains(got, "暂无待播歌曲") || strings.Contains(got, "Waiting song") {
		t.Fatalf("refresh kept stale rendered queue: %s", got)
	}
	http.DefaultTransport = transport
	h := &EventHandler{netease: n}
	h.handle(keybindings.OpCurPlaylist)
	if _, ok := app.MustMain().CurMenu().(*TogetherQueueMenu); !ok {
		t.Fatal("playlist key did not open room queue")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherRecommendActionUsesSelectedSong(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	writes, fail := withTogetherOperationFixture(t, n)
	menu := &multiroomSongsMenu{baseMenu: newBaseMenu(n), songs: n.player.Playlist()}
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Songs"})
	app.MustMain().SetSelectedIndex(1)
	actions := buildSongActions(n, true)
	var recommend *ActionItem
	for i := range actions {
		if strings.Contains(actions[i].title.Title, "推歌到房间") {
			recommend = &actions[i]
			break
		}
	}
	if recommend == nil {
		t.Fatal("selected song has no recommend action")
	}
	var messages []string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { messages = append(messages, c.Title) })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	recommend.action()
	if *writes != 1 || messages[len(messages)-1] != "已推歌到房间" {
		t.Fatalf("recommend writes=%d messages=%v", *writes, messages)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
	*fail = true
	recommend.action()
	if messages[len(messages)-1] != "暂时不能操作" {
		t.Fatalf("recommend rejection not displayed: %v", messages)
	}
	menu.songs = []structs.Song{{Id: -5, DirectURL: "https://example.invalid/live"}}
	app.MustMain().SetSelectedIndex(0)
	for _, action := range buildSongActions(n, true) {
		if strings.Contains(action.title.Title, "推歌到房间") {
			t.Fatal("live stream can be recommended")
		}
	}
}

func TestDoubleRoomDoesNotShowMultiroomActions(t *testing.T) {
	_, n := newTogetherUITestApp(t)
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("double room fixture failed")
	}
	room := NewTogetherRoomMenu(newBaseMenu(n))
	room.buildMenus()
	for _, item := range room.MenuViews() {
		if item.Title == "想切歌" || item.Title == "房间待播歌曲" || item.Title == "推歌到房间" {
			t.Fatalf("multiroom action shown in double room: %s", item.Title)
		}
	}
}
