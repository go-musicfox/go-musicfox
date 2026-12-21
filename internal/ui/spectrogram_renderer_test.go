package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestSpectrogramAdvanceScrollIsTimeBased(t *testing.T) {
	// speed=4 means 4 columns per 200ms → 20 columns per second regardless of
	// the frame rate. Simulate one wall-clock second at 5 FPS and at 60 FPS.
	const (
		speed = 4
		width = 200
	)

	totalAt5FPS := 0
	r5 := &SpectrogramRenderer{}
	for range 5 {
		totalAt5FPS += r5.advanceScroll(200*time.Millisecond, 200*time.Millisecond, speed, width)
	}

	totalAt60FPS := 0
	r60 := &SpectrogramRenderer{}
	for range 60 {
		totalAt60FPS += r60.advanceScroll(16667*time.Microsecond, 16*time.Millisecond, speed, width)
	}

	if totalAt5FPS != 20 {
		t.Fatalf("scrolled %d columns in 1s at 5 FPS, want 20", totalAt5FPS)
	}
	if totalAt60FPS != 20 {
		t.Fatalf("scrolled %d columns in 1s at 60 FPS, want 20", totalAt60FPS)
	}
}

func TestSpectrogramAdvanceScrollFreezesOnLongGap(t *testing.T) {
	r := &SpectrogramRenderer{}
	if got := r.advanceScroll(10*time.Second, 200*time.Millisecond, 4, 200); got != 0 {
		t.Fatalf("scrolled %d columns after a 10s pause, want 0 (history frozen)", got)
	}
}

func TestSpectrogramAdvanceScrollCapsAtWidth(t *testing.T) {
	r := &SpectrogramRenderer{}
	if got := r.advanceScroll(200*time.Millisecond, 200*time.Millisecond, 4, 3); got != 3 {
		t.Fatalf("scrolled %d columns, want capped at width 3", got)
	}
}

func TestSpectrogramScrollAndDrawMovesHistory(t *testing.T) {
	r := &SpectrogramRenderer{}
	height, width := 2, 8
	// View allocates the history buffer before scrolling; mirror that here.
	r.history = make([][]byte, height)
	for i := range r.history {
		r.history[i] = make([]byte, width)
	}

	// First frame: stamp data into the last column.
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1
	r.scrollAndDraw(frame, height, width, 1)
	if r.history[0][width-1] == 0 {
		t.Fatal("first frame was not stamped into the rightmost column")
	}

	// A full-width scroll clears everything and stamps the new frame at the right.
	r.scrollAndDraw(player.SpectrumFrame{}, height, width, width)
	for row := 0; row < height; row++ {
		for col := 0; col < width-1; col++ {
			if r.history[row][col] != 0 {
				t.Fatalf("history[%d][%d] = %d, want 0 after full-width scroll", row, col, r.history[row][col])
			}
		}
	}
}

func TestSpectrogramPresetsPreserveIntensityAndDimensions(t *testing.T) {
	previousPreset := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previousPreset) })
	const width, height = 9, 3
	renderer := &SpectrogramRenderer{history: make([][]byte, height)}
	for row := range renderer.history {
		renderer.history[row] = make([]byte, width)
	}
	// Switch presets on the same renderer to cover cached ramps and history.
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			symbol.SetPreset(preset)
			for row := range renderer.history {
				clear(renderer.history[row])
			}
			quiet := renderer.render(width, height)
			rows := assertVisualizerDimensions(t, strings.TrimPrefix(quiet, strings.Repeat("\n", SpectrumVerticalPadding)), width, height, preset)
			for _, row := range rows {
				if row != "         " {
					t.Fatalf("silent history is not blank: %q", row)
				}
			}
			for row := range renderer.history {
				copy(renderer.history[row], []byte{0, 32, 64, 96, 128, 160, 192, 224, 255})
			}
			active := renderer.render(width, height)
			rows = assertVisualizerDimensions(t, strings.TrimPrefix(active, strings.Repeat("\n", SpectrumVerticalPadding)), width, height, preset)
			for _, row := range rows {
				cells := []rune(row)
				if cells[0] != ' ' || cells[width-1] == ' ' {
					t.Fatalf("intensity endpoints lost: %q", row)
				}
				distinct := map[rune]bool{}
				for _, cell := range cells {
					distinct[cell] = true
				}
				if len(distinct) < 5 {
					t.Fatalf("intensity gradient collapsed: %q", row)
				}
			}
		})
	}
}

func TestSpectrogramResolvedRampsUpdateWithinPreset(t *testing.T) {
	previousSymbols := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previousSymbols) })
	renderer := &SpectrogramRenderer{history: [][]byte{{0, 64, 128, 192, 255}}}
	for _, test := range []struct {
		preset symbol.Preset
		ramp   string
		want   string
	}{
		{symbol.Unicode, " ░▒▓█", " ░▒▓█"},
		{symbol.Unicode, " .oO#", " .oO#"},
		{symbol.NerdFont, " ░▒▓█", " ░▒▓█"},
		{symbol.NerdFont, " .oO#", " .oO#"},
		{symbol.ASCII, " .oO#", " .oO#"},
		{symbol.ASCII, " -+*X", " -+*X"},
		{symbol.ASCII, "~", "~~~~~"},
	} {
		set, err := symbol.Resolve(test.preset, map[string]string{"spectrogramLevels": " abcZ"}, map[string]string{
			"spectrogramLevels": test.ramp,
		})
		if err != nil {
			t.Fatal(err)
		}
		symbol.Activate(set)
		view := strings.TrimPrefix(renderer.render(5, 1), strings.Repeat("\n", SpectrumVerticalPadding))
		rows := assertVisualizerDimensions(t, view, 5, 1, test.preset)
		if rows[0] != test.want {
			t.Fatalf("%s ramp %q rendered %q, want %q", test.preset, test.ramp, rows[0], test.want)
		}
	}
}

func TestSpectrogramRendererRespectsAvailabilityProvider(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	configs.AppConfig.Main.Visualizer.Style = "spectrogram"
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	provider := &toggleableSpectrumProvider{available: false}
	renderer := &SpectrogramRenderer{provider: provider, nowFn: time.Now}
	if renderer.IsEnabled() {
		t.Fatal("IsEnabled() = true when SpectrumAvailable() is false, want false")
	}
	if got := renderer.LineCount(40, 20); got != 0 {
		t.Fatalf("LineCount() = %d when unavailable, want 0", got)
	}

	provider.available = true
	if !renderer.IsEnabled() {
		t.Fatal("IsEnabled() = false when SpectrumAvailable() is true, want true")
	}
	if got := renderer.LineCount(40, 20); got == 0 {
		t.Fatal("LineCount() = 0 when available, want > 0")
	}
}
