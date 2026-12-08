package playback

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackRipplesMoveWithoutChangingEnergy(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	p.energy.Level = 0.7
	frames := map[string]bool{}
	for frame := range 12 {
		p.energy.Clock = float64(frame) / 12
		var view strings.Builder
		for row := range 12 {
			line := p.breathingLine(row, 28, 12)
			plain := ansi.Strip(line)
			if ansi.StringWidth(line) != 28 {
				t.Fatal("ripple row changed layout width")
			}
			if row >= 2 && row < 10 && strings.TrimSpace(ansi.Cut(plain, 4, 24)) != "" {
				t.Fatal("ripples overlapped cover image")
			}
			view.WriteString(plain)
		}
		frames[view.String()] = true
	}
	if len(frames) < 10 {
		t.Fatalf("ripple geometry produced only %d distinct frames", len(frames))
	}
}

func TestPlaybackRipplesRespondToEnergyAndSilence(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	activatePageTestSymbols(t, map[string]string{"spectrogramLevels": " .+*#"})
	render := func(level float64) string {
		p.energy.Level, p.energy.Clock = level, 0.25
		var view strings.Builder
		for row := range 12 {
			view.WriteString(p.breathingLine(row, 28, 12))
		}
		return view.String()
	}
	quiet, loud := render(0.1), render(0.9)
	if quiet == loud {
		t.Fatal("strong audio did not change ripple intensity")
	}
	if strings.TrimSpace(ansi.Strip(render(0))) != "" {
		t.Fatal("silence generated artificial ripples")
	}
}

func TestPlaybackRefreshFollowsFrameRate(t *testing.T) {
	_, p, _, _ := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
	if !p.breathingVisible() {
		t.Fatal("test setup must keep breathing visible")
	}
	for _, fps := range []configs.FrameRate{5, 30, 60} {
		configs.AppConfig.Main.FrameRate = fps
		if got := p.refreshInterval(); got != fps.Interval() {
			t.Fatalf("fps %v: refresh %v", fps, got)
		}
	}
}

func TestPlaybackBreathingLowRateInputStillMovesBetweenSamples(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.FrameRate = 5
	configs.AppConfig.Main.PlaybackPage.Enable = true
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	configs.AppConfig.Main.PlaybackPage.ShowCover = true
	now := time.Unix(100, 0)
	var f player.SpectrumFrame
	for i := range f.Levels {
		f.Levels[i] = 0.8
	}
	interval := configs.AppConfig.Main.FrameRate.Interval()
	var e playback.Energy
	var previous float64
	seen := map[string]bool{}
	for i := range 8 {
		e.Advance(f.Levels[:], now.Add(time.Duration(i)*interval), 1, interval)
		// One sampled step may cover the full attack ramp at low rates.
		if e.Level < previous || e.Level-previous > 0.6 {
			t.Fatalf("discontinuous envelope %v -> %v", previous, e.Level)
		}
		p.energy = e
		seen[p.breathingLine(0, 24, 10)] = true
		previous = e.Level
	}
	if len(seen) < 6 {
		t.Fatalf("interpolation produced only %d brightness frames", len(seen))
	}
}

func TestPlaybackStopsTickingWhilePaused(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	state.status = types.Paused
	if cmd := p.nextTick(); cmd != nil {
		t.Fatal("paused playback page scheduled animation ticks")
	}
	state.status = types.Playing
	if cmd := p.nextTick(); cmd == nil {
		t.Fatal("playing playback page stopped animation ticks")
	}
}
