package playback

import (
	"math"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
)

type playbackEnergyProvider struct {
	playbackPageSpectrumProvider
	level float64
	reads int
}

func (p *playbackEnergyProvider) Spectrum() player.SpectrumFrame {
	p.reads++
	var f player.SpectrumFrame
	for i := range f.Levels {
		f.Levels[i] = p.level
		f.LevelsL[i] = p.level
		f.LevelsR[i] = p.level
	}
	return f
}

func TestPlaybackEnergyFollowsAudioAndDecays(t *testing.T) {
	newPlaybackPageTest(t)
	configs.AppConfig.Main.FrameRate = 30
	now := time.Unix(100, 0)
	var e playback.Energy
	var f player.SpectrumFrame
	e.Advance(f.Levels[:], now, 1, time.Second/30)
	if e.Level != 0 {
		t.Fatal("silence produced artificial breathing")
	}
	for i := range f.Levels {
		f.Levels[i] = 0.8
	}
	e.Advance(f.Levels[:], now.Add(time.Second/30), 1, time.Second/30)
	attack := e.Level
	if attack <= 0 || attack >= 0.8 {
		t.Fatalf("energy attack not smoothed: %v", attack)
	}
	// The second filter keeps brightness moving continuously while the envelope releases.
	for i := 2; i < 180; i++ {
		e.Advance(make([]float64, player.SpectrumBandCount), now.Add(time.Duration(i)*time.Second/30), 1, time.Second/30)
	}
	if e.Level != 0 {
		t.Fatalf("silence never settled: %v", e.Level)
	}
	f.Levels[0] = math.NaN()
	f.Levels[1] = math.Inf(1)
	e.Advance(f.Levels[:], now.Add(3*time.Second), 2, time.Second/30)
	if math.IsNaN(e.Level) || math.IsInf(e.Level, 0) {
		t.Fatal("invalid PCM contaminated visible level")
	}
	e.Advance(make([]float64, player.SpectrumBandCount), now.Add(4*time.Second), 3, time.Second/30)
	if e.Level != 0 {
		t.Fatal("track change retained previous energy")
	}
}

func TestPlaybackBreathingSwitchAndSourceFallback(t *testing.T) {
	for _, scenario := range []string{"disabled", "no cover", "small window", "no PCM"} {
		t.Run(scenario, func(t *testing.T) {
			a, p, _, _ := newPlaybackCoverTest(t)
			cfg := &configs.AppConfig.Main.PlaybackPage
			cfg.EnergyBreathing = true
			cfg.ShowSpectrum = false
			source := &playbackEnergyProvider{level: 0.9}
			p.deps.Spectrum = source
			switch scenario {
			case "disabled":
				cfg.EnergyBreathing = false
			case "no cover":
				cfg.ShowCover = false
			case "small window":
				a.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
			case "no PCM":
				p.deps.Spectrum = nil
			}
			view := p.View(a)
			assertPlaybackPageDimensions(t, view, a.WindowWidth(), a.WindowHeight())
			if source.reads != 0 {
				t.Fatal("invisible breathing consumed audio")
			}
			if p.energy.Level != 0 {
				t.Fatal("unsupported/disabled effect animated")
			}
		})
	}
}

func TestPlaybackEffectsShareOneSpectrumSnapshot(t *testing.T) {
	a, p, _, _ := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	source := &playbackEnergyProvider{level: 0.8}
	p.deps.Spectrum = source
	p.View(a)
	if source.reads != 1 {
		t.Fatalf("one frame read PCM %d times", source.reads)
	}
	p.View(a)
	if source.reads != 2 {
		t.Fatalf("new frame reused stale PCM: %d", source.reads)
	}
}

func TestPlaybackBreathingSymbolsAndSmallLayouts(t *testing.T) {
	a, p, _, _ := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	p.deps.Spectrum = &playbackEnergyProvider{level: 0.9}
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	for _, preset := range []symbol.Preset{symbol.ASCII, symbol.Unicode, symbol.NerdFont} {
		symbol.SetPreset(preset)
		for _, size := range [][2]int{{100, 30}, {76, 16}, {40, 10}, {1, 1}, {0, 0}} {
			a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
		}
	}
}
