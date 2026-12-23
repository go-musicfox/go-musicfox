package ui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func newHeardActionApp(t *testing.T) (*model.App, *TogetherRoomPage, *multiroomControlAudio) {
	t.Helper()
	a, n, engine := newMultiroomControlTestApp(t)
	n.user.MyLikePlaylistID = 42
	p := n.newTogetherRoomPage(false)
	p.started, p.heardOpen = true, true
	entry := queueTestEntry("82", 2, "听\x1b[31m过\x1b[0m\n歌曲", "歌手甲", "推荐人乙")
	entry.PlayEnd, entry.Liked, entry.LikeCount = time.Date(2025, 12, 5, 14, 31, 30, 0, time.Local), true, 9
	p.applyQueue(together.RoomQueuePage{Entries: []together.RoomQueueEntry{
		queueTestEntry("83", 2, "同歌另一条记录", "歌手甲", "推荐人甲"), entry,
	}}, false)
	p.focusQueue(1)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, p })
	a.Update(a.MustMain().Msg())
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return a, p, engine
}

func dispatchHeardAction(t *testing.T, a *model.App, p *TogetherRoomPage, label string) {
	t.Helper()
	chooseRoomAction(t, a, label)
	_, cmd := a.Update(p.Msg())
	if cmd == nil {
		t.Fatalf("no action for %q", label)
	}
	a.Update(cmd())
}

func TestTogetherHeardActionsDetailsAndCancel(t *testing.T) {
	a, p, engine := newHeardActionApp(t)
	view := ansi.Strip(a.View().Content)
	for _, want := range []string{"歌名：听过 歌曲", "歌手：歌手甲", "推荐者：推荐人乙", "2025-12-05 14:31:30", "房间点赞：9", "已点赞", "歌曲 ID：2", "收藏到我喜欢的音乐", "添加到歌单", "再次推荐", "在浏览器打开"} {
		if !strings.Contains(view, want) {
			t.Errorf("missing %q in popup:\n%s", want, view)
		}
	}
	if strings.Contains(view, "顶歌") || strings.Contains(view, "删除我的推荐") || strings.Contains(view, "立即播放") {
		t.Fatal("waiting or playback action on a played occurrence")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.HasPopup() || p.queueCmd != nil || p.busy || a.CurPage() != p || p.focus != roomEntry+1 {
		t.Fatal("default action did not cancel in place")
	}
	assertMultiroomQueueUnchanged(t, p.n, engine)
}

func TestTogetherHeardActionsRecommendSelectedSong(t *testing.T) {
	a, p, engine := newHeardActionApp(t)
	writes, fail := withTogetherOperationFixture(t, p.n)
	var title string
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { title = c.Title })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	dispatchHeardAction(t, a, p, "再次推荐")
	if *writes != 1 || title != model.T(MsgTogetherRecommendOK) || p.busy || p.changingQueue || a.CurPage() != p {
		t.Fatalf("recommendation: writes=%d title=%q page=%T", *writes, title, a.CurPage())
	}
	*fail = true
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	dispatchHeardAction(t, a, p, "再次推荐")
	if *writes != 2 || title != "暂时不能操作" || p.focus != roomEntry+1 || !p.heardOpen {
		t.Fatalf("rejection did not preserve selection or server reason: writes=%d title=%q", *writes, title)
	}
	assertMultiroomQueueUnchanged(t, p.n, engine)
}

func TestTogetherHeardActionsRejectStalePopup(t *testing.T) {
	for _, tc := range []struct {
		label string
		stale func(*TogetherRoomPage)
	}{
		{"再次推荐", func(p *TogetherRoomPage) { p.multiSession++ }},
		{"添加到歌单", func(p *TogetherRoomPage) { p.n.user.UserId++ }},
		{"收藏到我喜欢的音乐", func(p *TogetherRoomPage) { p.queue.Entries = p.queue.Entries[:1] }},
		{"再次推荐", func(p *TogetherRoomPage) { p.heardOpen = false }},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a, p, _ := newHeardActionApp(t)
			tc.stale(p)
			chooseRoomAction(t, a, tc.label)
			if p.queueCmd != nil || p.busy || p.changingQueue || a.HasPopup() {
				t.Fatal("stale popup scheduled an action")
			}
		})
	}
}

// Keep the room's status and heartbeat requests on its own test transport.
func heardPlaylistNetwork(t *testing.T, respond func(string) string) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/listen/together/") {
			return previous.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(respond(r.URL.Path))), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestTogetherHeardActionsFavoriteUsesPersonalPlaylist(t *testing.T) {
	a, p, engine := newHeardActionApp(t)
	var toast notify.NotifyContent
	notify.SetToastHook(func(c notify.NotifyContent, _ notify.ToastLevel) { toast = c })
	t.Cleanup(func() { notify.SetToastHook(nil) })
	writes := 0
	heardPlaylistNetwork(t, func(path string) string {
		if !strings.HasSuffix(path, "/playlist/manipulate/tracks") {
			t.Fatalf("unexpected favorite request: %s", path)
		}
		writes++
		return `{"code":500,"message":"已在喜欢列表中"}`
	})
	dispatchHeardAction(t, a, p, "收藏到我喜欢的音乐")
	if writes != 1 || toast.Title != "已在喜欢列表中" || toast.Text != "听过 歌曲" || a.CurPage() != p {
		t.Fatalf("wrong favorite or failure notice: writes=%d toast=%+v", writes, toast)
	}
	assertMultiroomQueueUnchanged(t, p.n, engine)
}

func TestTogetherHeardActionsPlaylistReturn(t *testing.T) {
	for _, action := range []string{"add", "activate", "cancel", "stale"} {
		t.Run(action, func(t *testing.T) {
			a, p, engine := newHeardActionApp(t)
			main := a.MustMain()
			previous := main.CurMenu()
			writes := 0
			heardPlaylistNetwork(t, func(path string) string {
				switch {
				case strings.HasSuffix(path, "/user/playlist"):
					return `{"code":200,"playlist":[{"id":83,"name":"测试歌单"}]}`
				case strings.HasSuffix(path, "/playlist/manipulate/tracks"):
					writes++
					return `{"code":200}`
				default:
					t.Fatalf("unexpected playlist request: %s", path)
					return ""
				}
			})
			dispatchHeardAction(t, a, p, "添加到歌单")
			menu, ok := main.CurMenu().(*AddToUserPlaylistMenu)
			if !ok || a.CurPage() != main || menu.song.Id != 2 || menu.song.Name != "听过 歌曲" || !menu.action {
				t.Fatalf("wrong song in playlist picker: %T %+v", main.CurMenu(), menu)
			}
			if action == "cancel" {
				a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			} else if action == "activate" {
				a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
				a.Update(main.Msg())
				a.Update(main.Msg())
			} else {
				if action == "stale" {
					p.multiSession++
				}
				(&EventHandler{netease: p.n}).enterKeyHandle()
				a.Update(main.Msg())
			}
			wantWrites := 0
			if action == "add" || action == "activate" {
				wantWrites = 1
			}
			if main.CurMenu() != previous || writes != wantWrites {
				t.Fatalf("wrong playlist mutation or menu stack: writes=%d", writes)
			}
			if action == "stale" {
				if a.CurPage() != main {
					t.Fatal("stale song picker reopened a different session")
				}
			} else if room, ok := a.CurPage().(*TogetherRoomPage); !ok || !room.heardOpen || room.focus != roomEntry+1 {
				t.Fatal("did not return to the selected played song")
			}
			assertMultiroomQueueUnchanged(t, p.n, engine)
		})
	}
}
