package ui

import (
	"testing"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
)

type silentSpectrumProvider struct{}

func (silentSpectrumProvider) Spectrum() player.SpectrumFrame { return player.SpectrumFrame{} }
func (silentSpectrumProvider) RawSamples(player.RawSampleFrame) player.RawSampleFrame {
	return player.RawSampleFrame{}
}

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
	playbar := SongInfoLines + ProgressBarLines + 1

	if got, want := n.DynamicMenuBottomHeight(40, 40), playbar+DynamicMenuLyricLines; got != want {
		t.Fatalf("height at 40 rows = %d, want %d (lyrics only)", got, want)
	}
	// Not enough room for a full menu page plus lyrics: lyrics are dropped.
	if got, want := n.DynamicMenuBottomHeight(40, 20), playbar; got != want {
		t.Fatalf("height at 20 rows = %d, want %d (menu first)", got, want)
	}
	if got, want := n.DynamicMenuBottomHeight(40, 16), playbar; got != want {
		t.Fatalf("height at 16 rows = %d, want %d (menu first)", got, want)
	}
	if got, want := n.DynamicMenuBottomHeight(40, 10), playbar; got != want {
		t.Fatalf("height at 10 rows = %d, want %d", got, want)
	}

	n.lyricRenderer.isVisible = false
	if got, want := n.DynamicMenuBottomHeight(40, 40), playbar; got != want {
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
	if got, want := n.DynamicMenuBottomHeight(80, 60), SongInfoLines+ProgressBarLines+1+DynamicMenuLyricLines+DynamicMenuSpectrumLines; got != want {
		t.Fatalf("height at 60 rows = %d, want %d (playbar + lyrics + spectrum)", got, want)
	}
	// Short terminals do not reserve spectrum rows; they go to the menu.
	if got, want := n.DynamicMenuBottomHeight(80, 20), SongInfoLines+ProgressBarLines+1; got != want {
		t.Fatalf("height at 20 rows with spectrum = %d, want %d (menu first)", got, want)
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

	n.SyncDynamicMenuBottomHeight(80, 16)
	if got, want := app.Options().BottomHeight, SongInfoLines+ProgressBarLines+1; got != want {
		t.Fatalf("BottomHeight after sync = %d, want %d", got, want)
	}
}
