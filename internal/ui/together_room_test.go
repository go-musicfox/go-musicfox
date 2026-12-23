package ui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	audio "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type togetherUITransport func(*http.Request) (*http.Response, error)

func (f togetherUITransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type togetherUIAudio struct {
	audio.Player
	music audio.URLMusic
}

func (p *togetherUIAudio) CurMusic() audio.URLMusic  { return p.music }
func (p *togetherUIAudio) State() types.State        { return types.Stopped }
func (p *togetherUIAudio) Volume() int               { return 50 }
func (p *togetherUIAudio) PassedTime() time.Duration { return 0 }

func newTogetherUITestApp(t *testing.T) (*model.App, *Netease) {
	t.Helper()
	app, n := newFormPageTestApp(t)
	previousLocale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(previousLocale) })
	previousTransport := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		body := `{"code":200}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/status/get"):
			body = `{"code":200,"data":{"inRoom":true,"roomInfo":{"roomId":"ui_room","creatorId":1,"roomUsers":[{"userId":1,"nickname":"host"},{"userId":2,"nickname":"guest"}]}}}`
		case strings.HasSuffix(r.URL.Path, "/room/check"):
			body = `{"code":200,"data":{"joinable":true}}`
		case strings.HasSuffix(r.URL.Path, "/sync/playlist/get"):
			body = `{"code":200,"data":{"playlist":{"displayList":{"result":[]}}}}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = previousTransport })
	n.player = &Player{Player: &togetherUIAudio{}, playlistManager: playlist.NewPlaylistManager()}
	n.spectrumRenderer = &SpectrumRenderer{}
	n.together = togetherpkg.New(n.player)
	n.user = &structs.User{UserId: 2}
	t.Cleanup(n.together.Close)
	return app, n
}

func TestTogetherJoinOpensRoomDetails(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	page := NewTogetherJoinPage(n)
	page.input.SetValue("ui_room 1")
	next, cmd := page.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, app)
	if _, ok := next.(*TogetherRoomPage); !ok || cmd == nil {
		t.Fatalf("join returned page=%T cmd=%v, want room details and initial refresh", next, cmd)
	}
	view := ansi.Strip(next.View(app))
	if strings.Contains(view, "ui_room") {
		t.Fatal("room ID shown in details")
	}
	for _, text := range []string{"host", "guest", "复制邀请链接", "刷新房间信息", "退出房间"} {
		if !strings.Contains(view, text) {
			t.Errorf("room details missing %q:\n%s", text, view)
		}
	}
}

func TestTogetherJoinTokenFailureKeepsInvite(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	page := NewTogetherJoinPage(n)
	page.input.SetValue("ui_room 1 multi")
	next, cmd := page.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, app)
	view := ansi.Strip(page.View(app))
	t.Log(view)
	if next != page || cmd != nil || page.input.Value() != "ui_room 1 multi" || !strings.Contains(view, "获取校验令牌失败，请稍后重试") {
		t.Fatalf("unexpected join failure page: %s", view)
	}
}

func TestTogetherJoinInvalidInviteKeepsInputPage(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	page := NewTogetherJoinPage(n)
	page.input.SetValue("invalid")
	next, cmd := page.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, app)
	if next != page || cmd != nil || !strings.Contains(ansi.Strip(page.tips), "格式错误") {
		t.Fatalf("invalid invite returned page=%T cmd=%v tips=%q", next, cmd, page.tips)
	}
}

func TestTogetherStatusBarCompactAndClickable(t *testing.T) {
	for _, room := range []struct {
		name  string
		multi bool
		key   string
		icons [3]string
	}{
		{"double", false, "togetherDouble", [3]string{"\U000f000e", "♬♬", "oo"}},
		{"multi", true, "togetherMulti", [3]string{"\uf0c0", "♬+", "ooo"}},
	} {
		t.Run(room.name, func(t *testing.T) {
			app, n := newTogetherUITestApp(t)
			component := &togetherStatusBarComponent{netease: n}
			if component.View(app, app.MustMain()) != "" || component.IsMouseOver(0, 0) {
				t.Fatal("room indicator is visible outside a room")
			}
			if room.multi {
				app, n, _ = newMultiroomControlTestApp(t)
				component.netease = n
			} else if _, ok := n.together.Resume(2); !ok {
				t.Fatal("could not attach to test room")
			}
			previousSymbols := symbol.Current()
			t.Cleanup(func() { symbol.Activate(previousSymbols) })
			for i, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
				symbol.Activate(symbol.Default(preset))
				view := ansi.Strip(component.View(app, app.MustMain()))
				if want := room.icons[i] + "  2人"; view != want {
					t.Fatalf("%s room indicator = %q, want %q", preset, view, want)
				}
				t.Logf("%s: %s", preset, view)
				if !component.IsMouseOver(lipgloss.Width(view)-1, 0) || component.IsMouseOver(lipgloss.Width(view), 0) {
					t.Fatalf("%s indicator hit area does not match rendered width", preset)
				}
			}
			for _, icon := range []string{"[room]", ""} {
				set, err := symbol.Resolve(symbol.Unicode, map[string]string{room.key: icon}, nil)
				if err != nil {
					t.Fatal(err)
				}
				symbol.Activate(set)
				want := "2人"
				if icon != "" {
					want = icon + "  " + want
				}
				view := ansi.Strip(component.View(app, app.MustMain()))
				if view != want {
					t.Fatalf("custom room indicator = %q, want %q", view, want)
				}
				if !component.IsMouseOver(lipgloss.Width(view)-1, 0) || component.IsMouseOver(lipgloss.Width(view), 0) {
					t.Fatal("custom indicator hit area does not match rendered width")
				}
			}
			handled, cmd := component.HandleMouse(tea.Mouse{Button: tea.MouseLeft}, 0, 0)
			if !handled || cmd == nil {
				t.Fatal("room indicator click was ignored")
			}
			app.Update(app.MustMain().Msg())
			if _, ok := app.CurPage().(*TogetherRoomPage); !ok {
				t.Fatalf("room indicator opened %T, want room details", app.CurPage())
			}
		})
	}
}

func TestPlayingSongIDDoesNotUseQueueSelection(t *testing.T) {
	engine := &togetherUIAudio{}
	p := &Player{Player: engine, playlistManager: playlist.NewPlaylistManager()}
	p.InitSongManager(0, []structs.Song{{Id: 42}})
	if got := p.PlayingSongID(); got != 0 {
		t.Fatalf("unloaded track ID = %d, want 0", got)
	}
	engine.music = audio.URLMusic{Song: structs.Song{Id: 7}}
	if got := p.PlayingSongID(); got != 7 {
		t.Fatalf("loaded track ID = %d, want 7", got)
	}
}

func TestTogetherRoomItemOpensDetails(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("could not attach to test room")
	}
	menu := NewTogetherMenu(newBaseMenu(n))
	menu.status.InRoom = true
	next, cmd := menu.Action(app, 0)
	if _, ok := next.(*TogetherRoomPage); !ok || cmd == nil {
		t.Fatalf("room item returned page=%T cmd=%v", next, cmd)
	}
	back, _ := next.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, app)
	if back != app.MustMain() || !n.together.Active() {
		t.Fatal("returning from room details left the session")
	}
}
