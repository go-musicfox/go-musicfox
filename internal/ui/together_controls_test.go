package ui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	audio "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type multiroomControlAudio struct {
	togetherUIAudio
	calls  []string
	volume int
}

func (p *multiroomControlAudio) Pause()             { p.calls = append(p.calls, "pause") }
func (p *multiroomControlAudio) Resume()            { p.calls = append(p.calls, "resume") }
func (p *multiroomControlAudio) Toggle()            { p.calls = append(p.calls, "toggle") }
func (p *multiroomControlAudio) Stop()              { p.calls = append(p.calls, "stop") }
func (p *multiroomControlAudio) Seek(time.Duration) { p.calls = append(p.calls, "seek") }
func (p *multiroomControlAudio) Volume() int        { return p.volume }
func (p *multiroomControlAudio) SetVolume(v int)    { p.volume = v }
func (p *multiroomControlAudio) State() types.State { return types.Playing }

type multiroomSongsMenu struct {
	baseMenu
	songs []structs.Song
}

func (m *multiroomSongsMenu) GetMenuKey() string    { return CurPlaylistKey }
func (m *multiroomSongsMenu) IsPlayable() bool      { return true }
func (m *multiroomSongsMenu) Songs() []structs.Song { return m.songs }
func (m *multiroomSongsMenu) MenuViews() []model.MenuItem {
	return []model.MenuItem{{Title: "Room song"}, {Title: "Other song"}}
}

func newMultiroomControlTestApp(t *testing.T) (*model.App, *Netease, *multiroomControlAudio) {
	t.Helper()
	app, n := newTogetherUITestApp(t)
	doubleTransport := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		body := `{"code":200}`
		switch {
		case strings.Contains(r.URL.Path, "/multi/match/status/get"):
			body = `{"code":200,"data":{"multiLtRoomSnapshot":{"roomId":"multi_room","multiRoomInfoDTO":{"creatorId":1},"multiLtRoomUserAgg":{"onlineNums":2,"onlineUserInfos":[{"uid":1,"nickname":"host"},{"uid":2,"nickname":"guest"}]}}}}`
		case strings.HasSuffix(r.URL.Path, "/status/get"):
			body = `{"code":200,"data":{"inRoom":false}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { n.together.Close(); http.DefaultTransport = doubleTransport })
	engine := &multiroomControlAudio{}
	engine.music = audio.URLMusic{Song: structs.Song{Id: 1, Duration: time.Minute}}
	n.player.Player = engine
	n.player.netease = n
	n.player.ctrl = make(chan CtrlSignal, 10)
	n.player.InitSongManager(0, []structs.Song{{Id: 1, Name: "Room song"}, {Id: 2, Name: "Other song"}})
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("could not join multiroom fixture")
	}
	return app, n, engine
}

func assertMultiroomQueueUnchanged(t *testing.T, n *Netease, engine *multiroomControlAudio) {
	t.Helper()
	if len(engine.calls) != 0 {
		t.Fatalf("local controls reached audio backend: %v", engine.calls)
	}
	if n.player.CurSong().Id != 1 || len(n.player.Playlist()) != 2 {
		t.Fatalf("local operation changed room queue: %+v", n.player.Playlist())
	}
}

func TestMultiroomBlocksKeyboardPlayback(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	h := &EventHandler{netease: n}
	for _, op := range []keybindings.OperateType{
		keybindings.OpPlayOrToggle, keybindings.OpToggle, keybindings.OpPrevious, keybindings.OpNext,
		keybindings.OpSeekForward5s, keybindings.OpSeekForward10s, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward5s, keybindings.OpSeekBackward10s,
		keybindings.OpSwitchPlayMode, keybindings.OpIntelligence, keybindings.OpDeleteSongFromPlaylist,
		keybindings.OpAppendSongsToNext, keybindings.OpAppendSongsToEnd,
	} {
		h.keyToOperateMap = map[string]keybindings.OperateType{"x": op}
		handled, _, _ := h.KeyMsgHandle(tea.KeyPressMsg{Code: 'x', Text: "x"}, app)
		if !handled {
			t.Errorf("blocked operation %v propagated", op)
		}
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestMultiroomBlocksListBroadcastAndQueueEdits(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	menu := &multiroomSongsMenu{baseMenu: newBaseMenu(n), songs: n.player.Playlist()}
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Songs"})
	menu.Action(app, 1)
	playBroadcastLive(n, structs.Song{Id: -42, DirectURL: "https://example.invalid/live"})
	n.player.NextSong(true)
	n.player.PreviousSong(true)
	n.player.SwitchMode()
	n.player.Intelligence(false)
	appendSongsToCurPlaylist(n, true)
	app.MustMain().Update(app.MustMain().Msg(), app)
	delSongFromPlaylist(n)
	app.MustMain().Update(app.MustMain().Msg(), app)
	assertMultiroomQueueUnchanged(t, n, engine)
	if got := n.player.Mode(); got != types.PmOrdered {
		t.Fatalf("changed mode to %v", got)
	}
	for _, item := range menu.ContextMenuItems(app, 0) {
		if item.ID == "generic:toggle" || item.ID == "generic:prev" || item.ID == "generic:next" || strings.Contains(item.Label, "从播放列表移除") {
			t.Errorf("locked control still visible: %+v", item)
		}
	}
}

func TestMultiroomBlocksMousePlaybackAndHover(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	h := &EventHandler{netease: n}
	main := app.MustMain()
	regions := playbarRegions(n.player, main.MenuStartColumn(), app.WindowWidth(), main.CenterEverything(), true)
	for _, region := range regions {
		if region.element != PlaybarElementMode && region.element != PlaybarElementState {
			continue
		}
		if region.end <= region.start {
			t.Fatalf("missing playbar region: %+v", region)
		}
		mouse := tea.Mouse{X: region.start, Y: main.EffectiveWindowHeight(app) - PlayModeRowOffset, Button: tea.MouseLeft}
		h.MouseMsgHandle(tea.MouseClickMsg(mouse), app)
		n.playbarHoveredElement = region.element
		h.MouseMsgHandle(tea.MouseMotionMsg(mouse), app)
		if n.playbarHoveredElement != PlaybarElementNone {
			t.Errorf("disabled control remains hovered: %v", region.element)
		}
	}
	mouse := tea.Mouse{X: 10, Y: main.EffectiveWindowHeight(app) - 1, Button: tea.MouseLeft}
	h.MouseMsgHandle(tea.MouseClickMsg(mouse), app)
	n.playbarHoveredElement = PlaybarElementProgressBar
	h.MouseMsgHandle(tea.MouseMotionMsg(mouse), app)
	if n.playbarHoveredElement != PlaybarElementNone {
		t.Fatal("disabled seek remains hovered")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestMultiroomBlocksSystemControlsAndRestoresAfterLeave(t *testing.T) {
	_, n, engine := newMultiroomControlTestApp(t)
	for _, send := range []func(){n.player.CtrlPause, n.player.CtrlResume, n.player.CtrlStop, n.player.CtrlToggle, n.player.CtrlNext, n.player.CtrlPrevious, n.player.CtrlShuffle, n.player.CtrlRepeat, func() { n.player.CtrlSeek(5 * time.Second) }, func() { n.player.CtrlSetRepeat(1) }, func() { n.player.CtrlSetShuffle(1) }} {
		send()
		n.player.handleControlSignal(<-n.player.ctrl)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
	n.player.CtrlSetVolume(35)
	if engine.volume != 35 {
		t.Fatal("volume is blocked in multiroom")
	}
	// Room synchronization uses the player methods directly, not user control signals.
	n.player.Resume()
	if len(engine.calls) != 1 || engine.calls[0] != "resume" {
		t.Fatal("room synchronization is blocked")
	}
	engine.calls = nil
	if code := n.together.Leave(); code != _struct.Success {
		t.Fatalf("leave = %v", code)
	}
	n.player.CtrlToggle()
	n.player.handleControlSignal(<-n.player.ctrl)
	if len(engine.calls) != 1 || engine.calls[0] != "toggle" {
		t.Fatal("local controls were not restored after leaving")
	}
}

func TestDoubleRoomKeepsLocalPlaybackControls(t *testing.T) {
	_, n := newTogetherUITestApp(t)
	engine := &multiroomControlAudio{}
	n.player.Player = engine
	n.player.netease = n
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("could not join double room")
	}
	n.player.handleControlSignal(CtrlSignal{Type: CtrlPaused})
	if len(engine.calls) != 1 || engine.calls[0] != "pause" {
		t.Fatal("double room local pause was blocked")
	}
}

func TestMultiroomBrowsingDoesNotReplaceRoomQueue(t *testing.T) {
	app, n, engine := newMultiroomControlTestApp(t)
	roomTransport := http.DefaultTransport
	http.DefaultTransport = togetherUITransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		if strings.HasSuffix(r.URL.Path, "/radio/get") {
			body = `{"code":200,"data":[{"id":3,"name":"Recommendation","duration":10000}]}`
		} else if strings.HasSuffix(r.URL.Path, "/simiSong") {
			body = `{"code":200,"songs":[{"id":3,"name":"Recommendation","duration":10000}]}`
		}
		if body == "" {
			return roomTransport.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = roomTransport })
	fm := NewPersonalFmMenu(newBaseMenu(n))
	if ok, _ := fm.BottomOutHook()(app.MustMain()); !ok {
		t.Fatal("FM browsing failed")
	}
	similar := NewSimilarSongsMenu(newBaseMenu(n), n.player.CurSong())
	if ok, _ := similar.BeforeEnterMenuHook()(app.MustMain()); !ok {
		t.Fatal("similar-song browsing failed")
	}
	if len(fm.Songs()) != 1 || fm.Songs()[0].Id != 3 || len(similar.Songs()) != 2 || similar.Songs()[1].Id != 3 {
		t.Fatal("browsed recommendations are missing")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}
