package ui

import (
	"testing"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
)

type silentSpectrumProvider struct{}

func (silentSpectrumProvider) Spectrum() player.SpectrumFrame    { return player.SpectrumFrame{} }
func (silentSpectrumProvider) RawSamples() player.RawSampleFrame { return player.RawSampleFrame{} }

func TestDynamicMenuBottomHeightCountsEnabledComponents(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Lyric.Show = true
	// Visualizer enabled in config, but no provider (engine unsupported).
	configs.AppConfig.Main.Visualizer.Enable = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	n := &Netease{
		lyricRenderer:       &LyricRenderer{isVisible: true},
		spectrumRenderer:    &SpectrumRenderer{},
		spectrogramRenderer: &SpectrogramRenderer{},
	}
	base := DynamicMenuOverhead + DynamicMenuBottomLines

	if got, want := n.DynamicMenuBottomHeight(40), base+DynamicMenuLyricLines; got != want {
		t.Fatalf("height at 40 rows = %d, want %d (lyrics only)", got, want)
	}
	// Compact mode: playbar+gutter(4) + compact lyrics(4) = 8.
	if got, want := n.DynamicMenuBottomHeight(20), 8; got != want {
		t.Fatalf("height at 20 rows = %d, want %d", got, want)
	}
	// 16-5-3 = 8 still fits the compact block.
	if got, want := n.DynamicMenuBottomHeight(16), 8; got != want {
		t.Fatalf("height at 16 rows = %d, want %d", got, want)
	}
	// No room for lyrics: playbar + gutter only.
	if got, want := n.DynamicMenuBottomHeight(10), SongInfoLines+ProgressBarLines+1; got != want {
		t.Fatalf("height at 10 rows = %d, want %d", got, want)
	}

	n.lyricRenderer.isVisible = false
	if got, want := n.DynamicMenuBottomHeight(40), base; got != want {
		t.Fatalf("height with hidden lyrics = %d, want %d", got, want)
	}
}

func TestDynamicMenuBottomHeightCountsSupportedSpectrum(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Lyric.Show = true
	configs.AppConfig.Main.Visualizer.Enable = true
	configs.AppConfig.Main.Visualizer.Style = "bar"
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	n := &Netease{
		lyricRenderer:    &LyricRenderer{isVisible: true},
		spectrumRenderer: &SpectrumRenderer{provider: silentSpectrumProvider{}},
	}
	if got, want := n.DynamicMenuBottomHeight(60), DynamicMenuOverhead+DynamicMenuLyricLines+DynamicMenuSpectrumLines+DynamicMenuBottomLines; got != want {
		t.Fatalf("height at 60 rows = %d, want %d (lyrics + spectrum + bottom)", got, want)
	}
	// Short terminals do not reserve spectrum rows; they go to the menu.
	if got, want := n.DynamicMenuBottomHeight(20), SongInfoLines+ProgressBarLines+1+CompactLyricLines+1; got != want {
		t.Fatalf("height at 20 rows with spectrum = %d, want %d (no spectrum reserve)", got, want)
	}
}

func TestSyncDynamicMenuBottomHeight(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.DynamicRowCount = true
	app := model.NewApp(opts)
	n := &Netease{
		App:                 app,
		lyricRenderer:       &LyricRenderer{isVisible: true},
		spectrumRenderer:    &SpectrumRenderer{},
		spectrogramRenderer: &SpectrogramRenderer{},
	}

	n.SyncDynamicMenuBottomHeight(16)
	if got, want := app.Options().BottomHeight, 8; got != want {
		t.Fatalf("BottomHeight after sync = %d, want %d", got, want)
	}
}
