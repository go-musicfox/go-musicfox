package playback

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackPageOrdinaryInputDoesNotCollapse(t *testing.T) {
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: ' '}, tea.KeyReleaseMsg{Code: 'j'},
		tea.PasteMsg{Content: "keep open"}, tea.PasteStartMsg{}, tea.PasteEndMsg{},
		tea.MouseMotionMsg{X: 1, Y: 1}, tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{Button: tea.MouseLeft}, tea.MouseWheelMsg{Button: tea.MouseWheelDown},
	} {
		t.Run(fmt.Sprintf("%T/%v", msg, msg), func(t *testing.T) {
			a, p, _ := newPlaybackPageTest(t)
			p.View(a)
			next, _ := p.Update(msg, a)
			if next != p {
				t.Fatalf("ordinary input collapsed page: %T", msg)
			}
		})
	}
}

func TestPlaybackPageButtonMouseAndKeyboard(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnter}} {
		a, p, _ := newPlaybackPageTest(t)
		before := p.View(a)
		if p.buttonWidth == 0 {
			t.Fatal("missing collapse button")
		}
		next, _ := p.Update(tea.MouseMotionMsg{X: p.buttonX, Y: p.buttonY}, a)
		if next != p || !p.buttonHovered {
			t.Fatal("hover did not remain on page")
		}
		p.Update(tea.MouseMotionMsg{X: 0, Y: 0}, a)
		if p.buttonHovered {
			t.Fatal("hover did not clear")
		}
		p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
		if !p.buttonFocused || before == p.View(a) {
			t.Fatal("keyboard focus was not visible")
		}
		next, _ = p.Update(key, a)
		if next != p.back {
			t.Fatalf("focused button ignored %q", key.String())
		}
	}
}

func TestPlaybackPageComponentSwitches(t *testing.T) {
	for _, c := range []struct {
		name    string
		disable func(*configs.PlaybackPageConfig)
		hidden  []string
	}{
		{"song", func(c *configs.PlaybackPageConfig) { c.ShowSongInfo = false }, []string{"此刻的歌", "真实歌手", "真实专辑"}},
		{"status", func(c *configs.PlaybackPageConfig) { c.ShowPlaybackStatus = false }, []string{"音量", "列表循环"}},
		{"lyrics", func(c *configs.PlaybackPageConfig) { c.ShowLyrics = false }, []string{"独立歌词"}},
		{"spectrum", func(c *configs.PlaybackPageConfig) { c.ShowSpectrum = false }, []string{"当前播放源不支持频谱"}},
		{"progress", func(c *configs.PlaybackPageConfig) { c.ShowProgress = false }, []string{"00:17 / 03:00"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, p, _ := newPlaybackPageTest(t)
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]独立歌词"})
			c.disable(&configs.AppConfig.Main.PlaybackPage)
			view := ansi.Strip(p.View(a))
			for _, s := range c.hidden {
				if strings.Contains(view, s) {
					t.Errorf("disabled component still shows %q", s)
				}
			}
			if p.buttonWidth == 0 {
				t.Fatal("component toggle hid collapse control")
			}
		})
	}
}

func TestPlaybackPageAllComponentsHiddenStillCollapses(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true}
	for _, size := range [][2]int{{80, 24}, {3, 2}, {1, 1}, {0, 0}, {40, 10}} {
		msg := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
		a.Update(msg)
		p.Update(msg, a)
		view := p.View(a)
		assertPlaybackPageDimensions(t, view, size[0], size[1])
		if size[0] > 0 && size[1] > 0 {
			if p.buttonWidth == 0 {
				t.Fatal("small terminal lost button")
			}
			next, _ := p.Update(tea.MouseClickMsg{X: p.buttonX, Y: p.buttonY, Button: tea.MouseLeft}, a)
			if next != p.back {
				t.Fatal("hidden components blocked collapse")
			}
		} else if p.buttonWidth != 0 {
			t.Fatal("zero-size window kept stale hitbox")
		}
	}
}

func TestPlaybackPageDisabledSpectrumDoesNotReadPCM(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	provider := &playbackCountingSpectrum{}
	p.deps.Spectrum = provider
	configs.AppConfig.Main.PlaybackPage.ShowSpectrum = false
	p.View(a)
	if provider.reads != 0 {
		t.Fatal("hidden spectrum consumed PCM")
	}
	configs.AppConfig.Main.PlaybackPage.ShowSpectrum = true
	p.View(a)
	if provider.reads == 0 {
		t.Fatal("visible spectrum did not consume PCM")
	}
}

type playbackCountingSpectrum struct {
	playbackPageSpectrumProvider
	reads int
}

func (p *playbackCountingSpectrum) Spectrum() player.SpectrumFrame {
	p.reads++
	return p.playbackPageSpectrumProvider.Spectrum()
}

func TestPlaybackLikeControlTogglesAndReflectsState(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	liked := false
	toggles := 0
	p.deps.Liked = func(int64) bool { return liked }
	p.deps.ToggleLike = func(int64) tea.Cmd {
		return func() tea.Msg {
			toggles++
			liked = !liked
			return nil
		}
	}
	state.status = types.Paused
	plain := ansi.Strip(p.View(a))
	if !strings.Contains(plain, symbol.Get(symbol.Favorite)) {
		t.Fatalf("missing heart control: %q", plain)
	}
	heart := p.controlButtons[controlLike]
	if heart.width == 0 || p.controlAt(heart.x+heart.width-1, p.buttonY) != controlLike {
		t.Fatal("heart hitbox does not match its rendered width")
	}
	p.Update(tea.MouseMotionMsg{X: heart.x, Y: p.buttonY}, a)
	if view := p.View(a); !strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), false, false, true)) {
		t.Fatal("hovered heart did not use the active transport style")
	}
	p.Update(tea.MouseMotionMsg{X: 0, Y: 0}, a)
	p.View(a)
	if view := p.View(a); strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), false, false, true)) {
		t.Fatal("heart kept the hover color after the pointer left")
	}

	next, cmd := p.Update(tea.MouseClickMsg{X: heart.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	if next != p || cmd == nil {
		t.Fatal("heart click did not stay on the page with a request")
	}
	refresh, ok := cmd().(playbackRefreshMsg)
	if !ok || refresh.page != p {
		t.Fatalf("heart click returned %T, want a page refresh", cmd())
	}
	if toggles != 1 || !liked {
		t.Fatalf("heart click did not like the song: toggles=%d liked=%t", toggles, liked)
	}
	p.Update(refresh, a)
	if view := p.View(a); !strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), true, false, false)) {
		t.Fatal("liked heart did not switch to the liked color")
	}

	_, cmd = p.Update(tea.MouseClickMsg{X: heart.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	if cmd == nil {
		t.Fatal("second heart click did not issue a request")
	}
	cmd()
	p.Update(playbackRefreshMsg{page: p}, a)
	if toggles != 2 || liked {
		t.Fatalf("second click did not unlike the song: toggles=%d liked=%t", toggles, liked)
	}
	if view := p.View(a); !strings.Contains(view, likeButton(symbol.Get(symbol.Favorite), false, false, false)) {
		t.Fatal("unliked heart did not return to the ordinary transport style")
	}
}

func TestPlaybackPodcastHidesSongLikeControl(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	reads, toggles := 0, 0
	p.deps.Liked = func(int64) bool { reads++; return true }
	p.deps.ToggleLike = func(int64) tea.Cmd { toggles++; return nil }
	p.View(a)
	if p.controlButtons[controlLike].width == 0 {
		t.Fatal("ordinary song lost its like button")
	}
	state.song.DjRadioEpisodeId = 99
	p.controlFocus, p.buttonFocused = controlLike, true
	reads = 0
	view := ansi.Strip(p.View(a))
	if p.controlButtons[controlLike].width != 0 || strings.Contains(view, symbol.Get(symbol.Favorite)) || reads != 0 {
		t.Fatalf("podcast retained song favorite UI or query: reads=%d view=%q", reads, view)
	}
	if cmd := p.toggleLike(); cmd != nil || toggles != 0 {
		t.Fatal("podcast issued a song favorite request")
	}
	p.controlKey(tea.KeyPressMsg{Code: ',', Text: ","})
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if toggles != 0 {
		t.Fatal("keyboard activated hidden podcast like control")
	}
	state.song.DjRadioEpisodeId = 0
	p.View(a)
	if p.controlButtons[controlLike].width == 0 {
		t.Fatal("returning to a song did not restore the like button")
	}
}

func TestPlaybackSeekControlsRequireSeekableTimeline(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	for _, duration := range []time.Duration{0, 500 * time.Millisecond} {
		state.song.Duration = duration
		p.View(a)
		for _, index := range []int{controlSeekBackward, controlSeekForward} {
			if p.controlButtons[index].width != 0 {
				t.Fatalf("duration %v kept seek control %d", duration, index)
			}
		}
	}

	var called []keybindings.OperateType
	p.deps.Control = func(op keybindings.OperateType) { called = append(called, op) }
	p.controlFocus, p.buttonFocused = controlSeekForward, true
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if len(called) != 0 {
		t.Fatalf("hidden seek control activated %v", called)
	}

	state.song.Duration = 3 * time.Minute
	p.View(a)
	for _, index := range []int{controlSeekBackward, controlSeekForward} {
		if p.controlButtons[index].width == 0 {
			t.Fatalf("seekable song hid control %d", index)
		}
	}
	p.deps.PlaybackLocked = func() bool { return true }
	p.View(a)
	for _, index := range []int{controlSeekBackward, controlSeekForward} {
		if p.controlButtons[index].width == 0 {
			t.Fatalf("locked room hid control %d, want muted control", index)
		}
	}
}
