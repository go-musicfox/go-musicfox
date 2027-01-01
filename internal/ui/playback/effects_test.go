package playback

import (
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type playbackStaticSpectrumProvider struct {
	playbackPageSpectrumProvider
	frame player.SpectrumFrame
}

func (p playbackStaticSpectrumProvider) Spectrum() player.SpectrumFrame { return p.frame }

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
	cfg := &configs.AppConfig.Main.PlaybackPage
	for _, effect := range []string{configs.PlaybackEnergyEffectRipple, configs.PlaybackEnergyEffectSpectrum, configs.PlaybackEnergyEffectPulse} {
		cfg.EnergyEffect = effect
		for _, preset := range []symbol.Preset{symbol.ASCII, symbol.Unicode, symbol.NerdFont} {
			symbol.SetPreset(preset)
			for _, size := range [][2]int{{100, 30}, {76, 16}, {40, 10}, {1, 1}, {0, 0}} {
				a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
			}
		}
	}
}

func TestPlaybackSpectralTrailRendersRecentSpectrum(t *testing.T) {
	app, p, state, cover := newPlaybackCoverTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.EnergyBreathing = true
	cfg.EnergyEffect = configs.PlaybackEnergyEffectSpectrum
	var frame player.SpectrumFrame
	for band := range frame.Levels {
		frame.Levels[band] = float64(band+1) / float64(player.SpectrumBandCount)
	}
	p.deps.Spectrum = playbackStaticSpectrumProvider{frame: frame}
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	for range playback.SpectralTrailDepth + 2 {
		p.Update(playbackTickMsg{page: p, generation: p.generation}, app)
		p.View(app)
	}
	if got := p.trail.Filled(); got != playback.SpectralTrailDepth {
		t.Fatalf("trail filled = %d, want %d", got, playback.SpectralTrailDepth)
	}
	if p.trail.Stereo() {
		t.Fatal("frame without a right channel marked the trail as stereo")
	}
	if cover.cols == 0 || cover.rows == 0 {
		t.Fatal("test setup must display the cover")
	}
	outerCols, outerRows := cover.cols+8, cover.rows+4
	painted := false
	for row := range outerRows {
		line := p.breathingLine(row, outerCols, outerRows)
		plain := ansi.Strip(line)
		if width := ansi.StringWidth(plain); width != outerCols {
			t.Fatalf("row %d width = %d, want %d", row, width, outerCols)
		}
		if row >= 2 && row < outerRows-2 && strings.TrimSpace(ansi.Cut(plain, 4, outerCols-4)) != "" {
			t.Fatal("spectrum trail overlapped the cover image")
		}
		if strings.TrimSpace(plain) != "" {
			painted = true
			if !strings.Contains(line, "\x1b[38;2;") {
				t.Fatal("spectrum trail lost its accent color")
			}
		}
	}
	if !painted {
		t.Fatal("spectrum trail rendered no audio data")
	}
	state.status = types.Paused
	before := p.trail.Filled()
	p.View(app)
	if p.trail.Filled() != before {
		t.Fatal("paused playback advanced spectrum history")
	}
}

func TestPlaybackSpectralTrailResetsOnSongChange(t *testing.T) {
	app, p, state, _ := newPlaybackCoverTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.EnergyBreathing = true
	cfg.EnergyEffect = configs.PlaybackEnergyEffectSpectrum
	p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
	p.View(app)
	if p.trail.Filled() != 1 {
		t.Fatalf("trail filled = %d, want 1", p.trail.Filled())
	}
	state.song.Id = 2
	p.View(app)
	if p.trail.Filled() != 1 {
		t.Fatalf("trail filled after song change = %d, want 1", p.trail.Filled())
	}
	if got := p.trail.Level(1, 0); got != 0 {
		t.Fatalf("song change kept previous level %v", got)
	}
}

func TestPlaybackTemperatureColorRespectsSwitch(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	base := color.RGBA{R: 40, G: 200, B: 90, A: 255}
	cfg.EnergyCentroid = false
	if got := p.temperatureColor(base); got != base {
		t.Fatalf("disabled centroid changed color to %v", got)
	}
	cfg.EnergyCentroid = true
	p.energy.Centroid = 0.1
	warm := p.temperatureColor(base)
	p.energy.Centroid = 0.9
	cool := p.temperatureColor(base)
	if warm == cool {
		t.Fatal("centroid extremes produced the same effect color")
	}
}

func TestPlaybackRippleTrailAddsGhostSamples(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	p.energy.Level = 0.8
	p.energy.Clock = 0.37
	p.energy.Interval = 200 * time.Millisecond
	cfg.RippleTrail = false
	plain := p.rippleLine(0, 28, 12)
	cfg.RippleTrail = true
	trail := p.rippleLine(0, 28, 12)
	if trail == plain {
		t.Fatal("trail switch did not add sub-frame samples")
	}
	if width := ansi.StringWidth(ansi.Strip(trail)); width != 28 {
		t.Fatalf("trail row width = %d, want 28", width)
	}
}

func TestPlaybackRippleStereoBiasesSides(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	p.energy.Level = 0.8
	p.energy.Clock = 0.37
	cfg.EnergyStereo = false
	centered := p.rippleLine(0, 28, 12)
	cfg.EnergyStereo = true
	p.energy.Pan = 0.9
	biased := p.rippleLine(0, 28, 12)
	if centered == biased {
		t.Fatal("stereo pan did not bias the ripple sides")
	}
}

func TestPlaybackSpectralTrailSplitsStereoChannels(t *testing.T) {
	app, p, _, cover := newPlaybackCoverTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.EnergyBreathing = true
	cfg.EnergyEffect = configs.PlaybackEnergyEffectSpectrum
	cfg.EnergyStereo = true
	var frame player.SpectrumFrame
	frame.Stereo = true
	for band := range frame.Levels {
		frame.Levels[band] = 0.5
		frame.LevelsL[band] = 0.9
		frame.LevelsR[band] = 0.1
	}
	p.deps.Spectrum = playbackStaticSpectrumProvider{frame: frame}
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	p.View(app)
	if !p.trail.Stereo() {
		t.Fatal("stereo frame was not stored as separate channels")
	}
	if p.trail.LevelSide(0, 0, 0) <= p.trail.LevelSide(0, 0, 1) {
		t.Fatal("trail did not preserve the left/right channel difference")
	}
	outerCols, outerRows := cover.cols+8, cover.rows+4
	leftDots, rightDots := 0, 0
	for row := range outerRows {
		plain := ansi.Strip(p.spectralTrailLine(row, outerCols, outerRows))
		for col, r := range []rune(plain) {
			if r == ' ' {
				continue
			}
			if col < outerCols/2 {
				leftDots++
			} else {
				rightDots++
			}
		}
	}
	if leftDots <= rightDots {
		t.Fatalf("left channel dots = %d, right = %d; want left side denser", leftDots, rightDots)
	}
}

func TestPlaybackPulseRendersShockwaves(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.EnergyEffect = configs.PlaybackEnergyEffectPulse
	cfg.EnergyBreathing = true
	cfg.EnergyStereo = false
	p.energy.Level = 0
	p.energy.Punch = 0
	p.energy.Elapsed = 0.35
	p.energy.Interval = 0
	p.pulses.Reset()
	if strings.TrimSpace(ansi.Strip(p.pulseLine(6, 28, 12))) != "" {
		t.Fatal("pulse drew a shockwave without an onset")
	}
	p.pulses.Spawn(0, 1)
	painted := false
	for row := range 12 {
		line := p.pulseLine(row, 28, 12)
		plain := ansi.Strip(line)
		if width := ansi.StringWidth(plain); width != 28 {
			t.Fatalf("pulse row %d width = %d, want 28", row, width)
		}
		if row >= 2 && row < 10 && strings.TrimSpace(ansi.Cut(plain, 4, 24)) != "" {
			t.Fatal("pulse overlapped the cover image")
		}
		if strings.TrimSpace(plain) != "" {
			painted = true
		}
	}
	if !painted {
		t.Fatal("pulse rendered no shockwave")
	}
	p.pulses.Reset()
	p.energy.Punch = 1
	if strings.TrimSpace(ansi.Strip(p.pulseLine(6, 28, 12))) == "" {
		t.Fatal("punch did not render an impact flash")
	}
}
