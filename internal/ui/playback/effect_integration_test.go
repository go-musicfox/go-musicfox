package playback

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestPlaybackEffectCombinationsPreserveControlAndContent(t *testing.T) {
	for mask := range 8 {
		a, p, _, _ := newPlaybackCoverTest(t)
		cfg := &configs.AppConfig.Main.PlaybackPage
		cfg.CoverColors = mask&1 != 0
		cfg.LyricStage = mask&2 != 0
		cfg.EnergyBreathing = mask&4 != 0
		p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
		loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]正在演唱\n[00:30.00]下一句"})
		if cmd := p.syncPalette(); cmd != nil {
			if !p.applyPalette(cmd().(playbackPaletteMsg)) {
				t.Fatal("palette load was not accepted")
			}
		}
		for _, size := range [][2]int{{100, 30}, {76, 16}, {40, 12}, {3, 2}} {
			msg := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
			a.Update(msg)
			p.Update(msg, a)
			view := p.View(a)
			assertPlaybackPageDimensions(t, view, size[0], size[1])
			if size[0] >= 40 && p.buttonWidth == 0 {
				t.Fatalf("effects %d hid collapse control", mask)
			}
		}
		next, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
		if next != p {
			t.Fatal("focus exited page")
		}
		next, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
		if next != p.back {
			t.Fatal("effects blocked explicit collapse")
		}
	}
}

func TestPlaybackStageWithoutLyricsReclaimsSpace(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	p.deps.Spectrum = playbackPageSpectrumProvider{}
	view := p.View(a)
	if strings.Contains(ansi.Strip(view), "暂无歌词") {
		t.Fatal("stage held an empty lyric placeholder")
	}
	assertPlaybackPageDimensions(t, view, 80, 24)
}

func TestPlaybackSpectralTrailAdvancesOncePerTick(t *testing.T) {
	a, p, _, _ := newPlaybackCoverTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.EnergyBreathing = true
	cfg.EnergyEffect = configs.PlaybackEnergyEffectSpectrum
	p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
	p.View(a)
	initial := p.trail
	if got := initial.Filled(); got != 1 {
		t.Fatalf("initial trail has %d samples, want 1", got)
	}
	for x := range 4 {
		p.Update(tea.MouseMotionMsg{X: x, Y: 1}, a)
		p.View(a)
		if p.trail != initial {
			t.Fatalf("mouse motion at x=%d changed the trail", x)
		}
	}
	p.Update(playbackTickMsg{page: p, generation: p.generation}, a)
	p.View(a)
	advanced := p.trail
	if got := advanced.Filled(); got != 2 {
		t.Fatalf("trail after one tick has %d samples, want 2", got)
	}
	p.View(a)
	if p.trail != advanced {
		t.Fatal("second render after one tick changed the trail")
	}
}
