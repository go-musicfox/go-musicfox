package ui

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/together"
)

func historyDetailFixture(t *testing.T, app *model.App, n *Netease) *togetherHistoryMenu {
	t.Helper()
	historyTransport(t, func(string) string {
		return `{"code":200,"data":{"hasMore":false,"vip":true,"records":[{"roomId":"old","startTime":1700000000000,"duration":300000,"totalSong":1,"recordRoomType":"multi_room","userSubjectId":9007199254740993,"canInvite":true,"multiGroupTo":{"groupMemberNum":3,"groupMembers":[{"nickname":"小明","uid":7},{"nickname":"我","uid":2},{"nickname":"小红","uid":8}]}}]}}`
	})
	previous := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch {
		case strings.HasSuffix(r.URL.Path, "/multi/record"):
			payload := togetherOperationPayload(t, r)
			if payload["roomId"] != "old" || payload["userSubjectId"] != "9007199254740993" {
				t.Fatal("wrong visit")
			}
			body = `{"code":200,"data":{"user":{"userId":2},"totalRcmdSongCount":3}}`
		case strings.HasSuffix(r.URL.Path, "/room/songs/list"):
			body = `{"code":200,"data":{"songIds":["3","1","3","99"],"followers":[{"nickname":"非本次成员"}]}}`
		case strings.HasSuffix(r.URL.Path, "/multi/landing/info/get"):
			body = `{"code":200,"data":{"roomStatus":"AVAILABLE","inviter":{"uid":2}}}`
		case strings.HasSuffix(r.URL.Path, "/v3/song/detail"):
			body = `{"code":200,"songs":[{"id":1,"name":"月光"},{"id":3,"name":"深海","ar":[{"id":1,"name":"刘森"}]}]}`
		case strings.Contains(r.URL.Path, "/room/create"), strings.Contains(r.URL.Path, "/invite/message/send"), strings.HasSuffix(r.URL.Path, "/ack"):
			t.Errorf("unexpected write: %s", r.URL.Path)
			body = `{"code":500}`
		default:
			return previous.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	menu := &togetherHistoryMenu{baseMenu: newBaseMenu(n), parent: NewTogetherMenu(newBaseMenu(n))}
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "历史房间"})
	return menu
}

func TestTogetherHistoryDetailActions(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	menu := historyDetailFixture(t, app, n)
	main := app.MustMain()
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	if !app.HasPopup() || main.CurMenu() != menu {
		t.Fatal("room report should open over the history list")
	}
	view := ansi.Strip(app.View().Content)
	for _, want := range []string{"历史房间详情", "小明", "我的推荐", "凭邀请加入", "再次邀请将创建新房间", "房间歌曲", "1. 深海 · 刘森", "2. 月光", "3. 深海 · 刘森", "4. 歌曲 99 暂不可用"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %s:\n%s", want, view)
		}
	}
	if strings.Contains(view, "非本次成员") {
		t.Fatal("unrelated follower in room report")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !app.HasPopup() || !strings.Contains(ansi.Strip(app.View().Content), "创建新房间并邀请以下听友") {
		t.Fatal("missing confirmation")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	if app.HasPopup() || n.together.Active() || main.CurMenu() != menu {
		t.Fatal("default must cancel invitation and return to the history list")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	join, ok := app.CurPage().(*TogetherJoinPage)
	if !ok || app.HasPopup() {
		t.Fatalf("expected invitation form, got %T", app.CurPage())
	}
	join.input.SetValue("wrong 7 multi")
	if page, _ := join.submit(); page != join || !strings.Contains(join.tips, "有效邀请") {
		t.Fatal("accepted a different room")
	}
}

func TestTogetherHistoryDetailWhileActive(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	historyDetailFixture(t, app, n)
	main := app.MustMain()
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	view := ansi.Strip(app.View().Content)
	if !app.HasPopup() || strings.Contains(view, "凭邀请加入") || strings.Contains(view, "再次邀请") || !strings.Contains(view, "已在其他房间") {
		t.Fatal("existing room not protected")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherHistoryConfirmedActions(t *testing.T) {
	for _, action := range []string{"join", "join-multi", "expired", "mismatch", "reinvite", "reinvite-multi", "invite-failed"} {
		t.Run(action, func(t *testing.T) {
			_, n := newTogetherUITestApp(t)
			multi := strings.HasSuffix(action, "-multi")
			n.player.InitSongManager(0, []structs.Song{{Id: 1, Name: "song"}})
			if multi {
				n.player.Player.(*togetherUIAudio).music.Song = structs.Song{Id: 1}
			}
			historyTransport(t, func(string) string {
				if multi {
					return `{"code":200,"data":{"vip":true,"hasMore":false,"records":[{"roomId":"old","recordRoomType":"multi_room","startTime":1700000000000,"canInvite":true,"multiGroupTo":{"groupMembers":[{"uid":2,"nickname":"我"},{"uid":7,"nickname":"嘉宾"}]}}]}}`
				}
				return `{"code":200,"data":{"vip":true,"hasMore":false,"records":[{"roomId":"old","recordRoomType":"listen_together","startTime":1700000000000,"canInvite":true,"ltType":1,"userId":7,"nick":"嘉宾"}]}}`
			})
			page, err := together.FetchRoomHistory(t.Context(), 0)
			if err != nil {
				t.Fatal(err)
			}
			r := page.Records[0]
			previous := http.DefaultTransport
			writes := 0
			accepted := false
			http.DefaultTransport = togetherUITransport(func(req *http.Request) (*http.Response, error) {
				body := `{"code":200,"data":{"success":true}}`
				switch path := req.URL.Path; {
				case req.URL.Host == "ac.dun.163yun.com":
					body = `null([200,0,"check"])`
				case strings.HasSuffix(path, "/nuser/account/get"):
					body = `{"code":200,"profile":{"userId":2}}`
				case strings.HasSuffix(path, "/multi/match/status/get"):
					body = `{"code":200,"data":{}}`
				case strings.HasSuffix(path, "/status/get"):
					body = `{"code":200,"data":{"inRoom":false}}`
					if accepted {
						body = `{"code":200,"data":{"inRoom":true,"roomInfo":{"roomId":"old","creatorId":7}}}`
						if action == "mismatch" {
							body = strings.Replace(body, "old", "other", 1)
						}
					}
				case strings.HasSuffix(path, "/room/check"):
					body = `{"code":200,"data":{"status":"AVAILABLE","joinable":true}}`
					if action == "expired" {
						body = `{"code":200,"data":{"status":"EXPIRED","joinable":false}}`
					}
				case strings.HasSuffix(path, "/multi/landing/info/get"):
					body = `{"code":200,"data":{"roomStatus":"AVAILABLE","inviter":{"uid":7}}}`
				case strings.HasSuffix(path, "/invitation/accept"), strings.HasSuffix(path, "/match/ack"):
					writes++
					accepted = true
					data := togetherOperationPayload(t, req)
					if data["roomId"] != "old" || (multi && data["inviterUid"] != "7") || (!multi && data["inviterId"] != "7") {
						t.Fatal("wrong invitation")
					}
					if multi {
						body = `{"code":200,"data":{"success":true,"multiLtRoomSnapshot":{"roomId":"old","multiRoomInfoDTO":{"creatorId":7}}}}`
					}
				case strings.HasSuffix(path, "/multi/room/create"):
					writes++
					if togetherOperationPayload(t, req)["inviteUids"] != "[7]" {
						t.Fatal("wrong invitees")
					}
					body = `{"code":200,"data":{"success":true,"multiLtRoomSnapshot":{"roomId":"new","multiRoomInfoDTO":{"creatorId":2}}}}`
				case strings.HasSuffix(path, "/room/create"):
					writes++
					body = `{"code":200,"data":{"roomInfo":{"roomId":"new","creatorId":2}}}`
				case strings.HasSuffix(path, "/invite/message/send"):
					writes++
					data := togetherOperationPayload(t, req)
					if data["roomId"] != "new" || data["acceptorId"] != "7" {
						t.Fatal("wrong invite target")
					}
					if action == "invite-failed" {
						body = `{"code":403}`
					}
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			t.Cleanup(func() { n.together.Close(); http.DefaultTransport = previous })
			wantID := "old"
			wantWrites := 1
			if strings.HasPrefix(action, "reinvite") || action == "invite-failed" {
				wantID = "new"
				if !multi {
					wantWrites = 2
				}
				err = n.together.Reinvite(t.Context(), r, 2)
			} else {
				err = n.together.JoinHistory(t.Context(), r, together.Invite{Kind: r.Kind, RoomID: "old", InviterID: "7", InviterUID: "7"}, 2)
			}
			room, active := n.together.RoomInfo()
			if action == "expired" || action == "mismatch" {
				if active || err == nil || action == "expired" && writes != 0 {
					t.Fatal("unconfirmed join")
				}
				return
			}
			if action == "invite-failed" {
				if !errors.Is(err, together.ErrHistoryNotify) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !active || room.RoomID != wantID || writes != wantWrites {
				t.Fatalf("unexpected room=%s writes=%d", room.RoomID, writes)
			}
		})
	}
}

func TestTogetherHistoryExpiredAndPartial(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	menu := historyDetailFixture(t, app, n)
	menu.showHistoryDetail(app, together.RoomHistoryDetail{Record: together.RoomRecord{Members: []together.RoomUser{{Nickname: "听友"}}}, Check: together.RoomCheck{Status: "EXPIRED"}})
	view := ansi.Strip(app.View().Content)
	if !app.HasPopup() || strings.Contains(view, "凭邀请加入") || strings.Contains(view, "再次邀请") || !strings.Contains(view, "原房间已结束") || !strings.Contains(view, "房间歌曲暂不可用") {
		t.Fatal(view)
	}
}

func TestTogetherHistoryPopupScrollAndReturn(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	menu := historyDetailFixture(t, app, n)
	main := app.MustMain()
	menu.records = append(menu.records, menu.records[0])
	menu.menus = append(menu.menus, historyRoomItem(menu.records[1]))
	main.RefreshMenuList()
	main.SetSelectedIndex(1)
	app.Update(tea.WindowSizeMsg{Width: 58, Height: 15})
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.Update(main.Msg())
	view := ansi.Strip(app.View().Content)
	if !app.HasPopup() || strings.Contains(view, "歌曲 99 暂不可用") {
		t.Fatal(view)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if view := ansi.Strip(app.View().Content); !strings.Contains(view, "歌曲 99 暂不可用") {
		t.Fatal(view)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if app.HasPopup() || main.CurMenu() != menu || main.SelectedIndex() != 1 {
		t.Fatal("closing the report lost the selected history record")
	}
}
