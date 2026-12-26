package ui

import (
	"fmt"
	"io"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/types"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
)

func playbackEntryHandler(t *testing.T, n *Netease, bindings map[string][]string) *EventHandler {
	t.Helper()
	previous := configs.EffectiveKeybindings
	configs.EffectiveKeybindings = keybindings.BuildEffectiveBindings(keybindings.ProcessUserBindings(bindings), true)
	t.Cleanup(func() { configs.EffectiveKeybindings = previous })
	return NewEventHandler(n)
}

func TestPlaybackManualShortcutWorksWithoutAutomaticEntry(t *testing.T) {
	for _, delay := range []int{0, -3, 60} {
		for _, status := range []types.State{types.Playing, types.Paused} {
			for _, custom := range []bool{false, true} {
				t.Run(fmt.Sprintf("delay=%d/state=%v/custom=%t", delay, status, custom), func(t *testing.T) {
					a, n, engine := newPlaybackIdleTestApp(t)
					configs.AppConfig.Main.PlaybackPage.IdleSeconds = delay
					engine.state = status
					var bindings map[string][]string
					key := tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
					if custom {
						bindings = map[string][]string{"openPlaybackPage": {"ctrl+b"}}
						key.Code = 'b'
					}
					h := playbackEntryHandler(t, n, bindings)
					if custom {
						if _, _, cmd := h.KeyMsgHandle(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}, a); cmd != nil {
							t.Fatal("custom binding retained the default shortcut")
						}
					}
					stop, page, cmd := h.KeyMsgHandle(key, a)
					if !stop || page != nil || cmd == nil {
						t.Fatal("manual shortcut did not schedule entry")
					}
					a.Update(cmd())
					if a.CurPage().Type() != playbackpage.PageType {
						t.Fatalf("manual shortcut left page %T", a.CurPage())
					}
					a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
					if a.CurPage() != a.MustMain() {
						t.Fatal("manual entry did not return to the original menu")
					}
				})
			}
		}
	}
}

func TestPlaybackNonPositiveDelayNeverEntersAutomatically(t *testing.T) {
	for _, seconds := range []int{0, -1, -60} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			a, n, _ := newPlaybackIdleTestApp(t)
			configs.AppConfig.Main.PlaybackPage.IdleSeconds = seconds
			tick := a.MustMain().Msg()
			start := time.Unix(100, 0)
			n.filterPlaybackIdle(tick, start)
			if _, entered := n.filterPlaybackIdle(playbackIdleTimeoutMsg{}, start.Add(24*time.Hour)).(enterPlaybackPageMsg); entered {
				t.Fatal("non-positive idle delay entered automatically")
			}
			a.Update(enterPlaybackPageMsg{tick: tick})
			if a.CurPage() != a.MustMain() {
				t.Fatal("queued automatic entry ignored disabled idle delay")
			}
		})
	}
}

func TestPlaybackManualEntryRespectsPageAndPlaybackGuards(t *testing.T) {
	for _, guard := range []string{"disabled", "stopped", "interrupted", "popup", "search", "custom page"} {
		t.Run(guard, func(t *testing.T) {
			a, n, engine := newPlaybackIdleTestApp(t)
			h := playbackEntryHandler(t, n, nil)
			switch guard {
			case "disabled":
				configs.AppConfig.Main.PlaybackPage.Enable = false
			case "stopped":
				engine.state = types.Stopped
			case "interrupted":
				engine.state = types.Interrupted
			case "popup":
				popup, err := model.NewPopup(model.PopupSpec{Content: "keep reading"})
				if err != nil {
					t.Fatal(err)
				}
				a.ShowPopup(popup)
			case "search":
				a.Update(tea.KeyPressMsg{Code: '/'})
			case "custom page":
				a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, NewSearchPage(n) })
				a.Update(a.MustMain().Msg())
			}
			before := a.CurPage()
			_, _, cmd := h.KeyMsgHandle(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}, a)
			if cmd != nil {
				t.Fatal("manual shortcut bypassed entry guard")
			}
			a.Update(enterPlaybackPageMsg{tick: a.MustMain().Msg(), manual: true})
			if a.CurPage() != before {
				t.Fatal("queued entry bypassed entry guard")
			}
		})
	}
}

func TestPlaybackIdleWithoutMenuTicks(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	configs.AppConfig.Main.PlaybackPage.IdleSeconds = 10
	// Run the real filter and page dispatcher without a player render ticker.
	synctest.Test(t, func(t *testing.T) {
		a.Options().TeaOptions = []tea.ProgramOption{
			tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(),
			tea.WithoutSignalHandler(), n.ProgramOption(), n.PlaybackPageProgramOption(),
		}
		done := make(chan error, 1)
		go func() { done <- n.Run() }()
		synctest.Wait()
		defer func() {
			n.program.Quit()
			if err := <-done; err != nil {
				t.Error(err)
			}
			// Let any pending Bubble Tea frame command finish after shutdown.
			time.Sleep(time.Second)
		}()

		time.Sleep(8 * time.Second)
		n.program.Send(tea.KeyPressMsg{Code: 'j'})
		time.Sleep(8 * time.Second)
		n.program.Send(tea.MouseMotionMsg{X: 2, Y: 3})
		time.Sleep(2 * time.Second)
		n.program.Send(tea.BlurMsg{})
		time.Sleep(4 * time.Second)
		n.program.Send(tea.FocusMsg{})
		time.Sleep(3 * time.Second)
		n.program.Send(tea.BlurMsg{})
		synctest.Wait()
		if a.CurPage() != a.MustMain() {
			t.Fatal("entered before the idle deadline")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if a.CurPage().Type() != playbackpage.PageType {
			t.Fatal("still on the menu at the idle deadline while blurred")
		}
		n.program.Send(tea.FocusMsg{})
		n.program.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		time.Sleep(10*time.Second - time.Nanosecond)
		synctest.Wait()
		if a.CurPage() != a.MustMain() {
			t.Fatal("collapse did not grant a full idle interval")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if a.CurPage().Type() != playbackpage.PageType {
			t.Fatal("did not reenter playback after collapse without menu ticks")
		}

		n.program.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		synctest.Wait()
		configs.AppConfig.Main.PlaybackPage.IdleSeconds = 0
		n.program.Send(tea.BlurMsg{})
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if a.CurPage() != a.MustMain() || n.playbackIdle.timer != nil {
			t.Fatal("disabled automatic entry kept an idle timer or reopened playback")
		}
	})
}

func TestPlaybackIdleFromRoomAndBack(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, IdleSeconds: 10}
	room := n.newTogetherRoomPage(false)
	start := time.Unix(100, 0)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, room })
	a.Update(a.MustMain().Msg())
	dispatch := func(msg tea.Msg, seconds int) {
		a.Update(n.filterPlaybackIdle(msg, start.Add(time.Duration(seconds)*time.Second)))
	}
	// The room gets its own full interval even if the menu was idle before entry.
	n.playbackIdle = playbackIdleState{lastActivity: start.Add(-time.Hour), wasPlaying: true}
	dispatch(room.Msg(), 0)
	dispatch(roomDataMsg{page: room, version: room.queueVersion}, 0)
	tick := roomTickMsg{page: room}
	for i, input := range []tea.Msg{tea.KeyPressMsg{Code: tea.KeyTab}, tea.MouseMotionMsg{X: 2, Y: 3}, tea.MouseWheelMsg{Button: tea.MouseWheelDown}, tea.PasteMsg{Content: "x"}} {
		dispatch(input, (i+1)*9)
		dispatch(tick, (i+1)*9+1)
		if a.CurPage() != room {
			t.Fatalf("%T did not restart room idle interval", input)
		}
	}
	dispatch(tick, 45)
	dispatch(roomTickMsg{page: n.newTogetherRoomPage(false)}, 46)
	if a.CurPage() != room {
		t.Fatal("early or stale room tick opened playback")
	}
	dispatch(tick, 46)
	if _, ok := a.CurPage().(*playbackpage.Page); !ok || !n.localPlaybackLocked() {
		t.Fatal("room idle did not open synchronized playback")
	}
	dispatch(tea.KeyPressMsg{Code: tea.KeyEscape}, 60)
	if a.CurPage() != room {
		t.Fatal("collapse did not restore room details")
	}
	dispatch(room.Msg(), 60)
	dispatch(roomDataMsg{page: room, version: room.queueVersion}, 60)
	dispatch(tick, 69)
	if a.CurPage() != room {
		t.Fatal("room immediately reopened playback")
	}
	dispatch(tick, 70)
	if a.CurPage().Type() != playbackpage.PageType {
		t.Fatal("room refresh did not restart after collapse")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestPlaybackIdleRoomGuards(t *testing.T) {
	a, n := newTogetherUITestApp(t)
	if _, ok := n.together.Resume(n.userID()); !ok {
		t.Fatal("missing double room")
	}
	engine := &idleRoomAudio{state: types.Playing}
	n.player.Player = engine
	cfg := &configs.AppConfig.Main.PlaybackPage
	*cfg = configs.PlaybackPageConfig{Enable: true, IdleSeconds: 5}
	room := n.newTogetherRoomPage(true)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, room })
	a.Update(a.MustMain().Msg())
	start := time.Unix(100, 0)
	a.Update(n.filterPlaybackIdle(room.Msg(), start))
	tick := func(seconds int) {
		a.Update(n.filterPlaybackIdle(roomTickMsg{page: room}, start.Add(time.Duration(seconds)*time.Second)))
	}
	engine.state = types.Paused
	tick(10)
	engine.state = types.Playing
	tick(20)
	tick(24)
	if a.CurPage() != room {
		t.Fatal("paused time counted toward idle entry")
	}
	popup, err := model.NewPopup(model.PopupSpec{Content: "stay here"})
	if err != nil {
		t.Fatal(err)
	}
	a.ShowPopup(popup)
	tick(30)
	a.DismissPopup()
	tick(34)
	if a.CurPage() != room {
		t.Fatal("popup was interrupted or counted as idle")
	}
	cfg.Enable = false
	tick(40)
	cfg.Enable = true
	for _, delay := range []int{0, -1} {
		cfg.IdleSeconds = delay
		tick(50)
	}
	if a.CurPage() != room {
		t.Fatal("disabled automatic entry was ignored")
	}
	cfg.IdleSeconds = 5
	tick(60)
	if a.CurPage().Type() != playbackpage.PageType {
		t.Fatal("active double room did not return to playback")
	}
}

type idleRoomAudio struct {
	togetherUIAudio
	state types.State
}

func (a *idleRoomAudio) State() types.State { return a.state }

func TestPlaybackManualEntryPreservesDeferredNavigation(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	h := playbackEntryHandler(t, n, nil)
	search := NewSearchPage(n)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, search })
	_, _, cmd := h.KeyMsgHandle(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}, a)
	if cmd == nil {
		t.Fatal("missing manual entry command")
	}
	a.Update(cmd())
	if a.CurPage() != search {
		t.Fatal("manual entry replaced pending navigation")
	}
}
