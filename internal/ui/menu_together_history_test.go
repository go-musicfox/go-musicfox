package ui

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func historyTransport(t *testing.T, respond func(string) string) {
	t.Helper()
	prev, transport := util.GetGlobalCookieJar(), http.DefaultTransport
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse("https://music.163.com")
	jar.SetCookies(u, []*http.Cookie{{Name: "MUSIC_U", Value: "offline"}})
	util.SetGlobalCookieJar(jar)
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/eapi/listen/together/full/records" {
			return transport.RoundTrip(r)
		}
		page := togetherOperationPayload(t, r)["page"].(string)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(respond(page))), Request: r}, nil
	})
	t.Cleanup(func() { util.SetGlobalCookieJar(prev); http.DefaultTransport = transport })
}

const firstHistoryResponse = `{"code":200,"data":{"vip":true,"hasMore":true,"nextCursor":9007199254740993,"records":[
	{"roomId":"same","startTime":1700000000000,"duration":4980000,"totalSong":21,"recordRoomType":"multi_room","multiGroupTo":{"groupMemberNum":3,"groupMembers":[{"nickname":"小明"},{"nickname":"\u001b[31m小红\u001b[0m\n"}]}},
	{"roomId":"other","startTime":1690000000000,"duration":65000,"totalSong":1,"recordRoomType":"listen_together","nick":"听友甲"}
]}}`

func TestTogetherHistoryPagingInRoom(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	calls := 0
	historyTransport(t, func(page string) string {
		calls++
		if calls == 1 {
			return firstHistoryResponse
		}
		if !strings.Contains(page, `"cursor":9007199254740993`) {
			t.Fatal("lost numeric cursor precision")
		}
		if calls == 2 {
			return `{"code":500}`
		}
		return `{"code":200,"data":{"vip":true,"hasMore":false,"records":[{"roomId":"same","recordRoomType":"multi_room","startTime":1680000000000,"multiGroupTo":{"groupMemberNum":2,"groupMembers":[{"nickname":"早期听友"}]}}]}}`
	})
	main := app.MustMain()
	menu := NewTogetherMenu(newBaseMenu(n))
	app.Update(tea.WindowSizeMsg{Width: 72, Height: 32})
	main.EnterMenu(menu, &model.MenuItem{Title: "一起听"})
	main.SetSelectedIndex(3)
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	app.Update(main.Msg())
	rows := main.MenuList()
	if len(rows) != 2 || !strings.Contains(rows[0].Title, "多人房 3人  小明、小红") || strings.ContainsAny(rows[0].Title, "\x1b\n") || !strings.Contains(rows[0].Subtitle, "1小时23分钟 · 21首歌") || !strings.Contains(rows[1].Title, "双人房  听友甲") {
		t.Fatalf("incorrect records: %+v", rows)
	}
	view := ansi.Strip(app.View().Content)
	if !strings.Contains(view, "历史房间") || !strings.Contains(view, "小明") {
		t.Fatalf("missing history view:\n%s", view)
	}
	main.SetSelectedIndex(1)
	main.MoveDown()
	if len(main.MenuList()) != 2 || main.SelectedIndex() != 1 || main.CurMenu().BottomOutHook() == nil {
		t.Fatal("failed page discarded records or prevented retry")
	}
	main.MoveDown()
	if len(main.MenuList()) != 3 || !strings.Contains(main.MenuList()[2].Title, "早期听友") || main.CurMenu().BottomOutHook() != nil {
		t.Fatal("repeat visit lost or pagination not terminated")
	}
	main.BackMenu()
	if main.CurMenu() != menu || !n.together.Active() || main.SelectedIndex() != 3 {
		t.Fatal("return from history changed the active room or menu position")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherHistoryLoginAndAccountChange(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	n.user, n.login, n.coverRenderer = nil, NewLoginPage(n), &CoverRenderer{}
	calls := 0
	historyTransport(t, func(page string) string {
		calls++
		if !strings.Contains(page, `"cursor":""`) {
			t.Fatal("account inherited another user's history cursor")
		}
		if calls == 1 {
			return firstHistoryResponse
		}
		return `{"code":200,"data":{"vip":true,"records":[],"hasMore":false}}`
	})
	main := app.MustMain()
	main.EnterMenu(NewTogetherMenu(newBaseMenu(n)), &model.MenuItem{Title: "一起听"})
	main.SetSelectedIndex(len(main.MenuList()) - 1)
	if main.EnterMenu(nil, nil) != n.login || calls != 0 || n.login.AfterLogin == nil {
		t.Fatal("anonymous history did not request login first")
	}
	n.user = &structs.User{UserId: 2}
	n.login.AfterLogin()
	if calls != 1 || len(main.MenuList()) != 2 || n.together.Active() {
		t.Fatal("login did not resume history outside a room")
	}
	n.user = &structs.User{UserId: 3}
	main.SetSelectedIndex(1)
	main.MoveDown()
	if rows := main.MenuList(); len(rows) != 1 || rows[0].Title != "暂无一起听记录" || main.CurMenu().BottomOutHook() != nil {
		t.Fatalf("previous account visible after account change: %+v", rows)
	}
}
