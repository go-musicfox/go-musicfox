package ui

import (
	"fmt"
	"testing"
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
			if _, entered := n.filterPlaybackIdle(tick, start.Add(24*time.Hour)).(enterPlaybackPageMsg); entered {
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
