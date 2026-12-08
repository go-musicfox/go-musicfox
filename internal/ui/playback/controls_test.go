package playback

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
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
			if !strings.Contains(ansi.Strip(view), "[") {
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
