package player

import (
	"sync"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

func TestSpectrumAnalysisInterval(t *testing.T) {
	for _, tt := range []struct {
		name       string
		uiFPS      configs.FrameRate
		desktopFPS int
		enabled    bool
		spectrum   bool
		want       time.Duration
	}{
		{"desktop faster", 5, 30, true, true, time.Second / 30},
		{"terminal faster", 60, 30, true, true, 16 * time.Millisecond},
		{"desktop disabled", 5, 30, false, true, 200 * time.Millisecond},
		{"spectrum disabled", 5, 30, true, false, 200 * time.Millisecond},
		{"desktop defaults", 5, 0, true, true, time.Second / 30},
		{"desktop capped", 5, 1000, true, true, time.Second / 60},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := configs.MainConfig{FrameRate: tt.uiFPS}
			cfg.Lyric.DesktopLyrics = configs.DesktopLyricsConfig{
				Enable: tt.enabled, SpectrumEnabled: tt.spectrum, SpectrumFPS: tt.desktopFPS,
			}
			want := tt.want
			if !desktopLyricsAvailable {
				want = tt.uiFPS.Interval()
			}
			if got := spectrumAnalysisInterval(cfg); got != want {
				t.Fatalf("interval = %v, want %v", got, want)
			}
		})
	}
}

func TestSpectrumAnalysisIntervalForPlaybackBreathing(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := configs.MainConfig{FrameRate: 5}
		cfg.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowCover: true, EnergyBreathing: enabled}
		want := 200 * time.Millisecond
		if enabled {
			want = time.Second / 30
		}
		if got := spectrumAnalysisInterval(cfg); got != want {
			t.Fatalf("breathing %v: analysis interval %v, want %v", enabled, got, want)
		}
		cfg.PlaybackPage.ShowCover = false
		if got := spectrumAnalysisInterval(cfg); got != 200*time.Millisecond {
			t.Fatalf("hidden cover kept high-rate analysis: %v", got)
		}
	}
}

func TestRawSamplesIndependentConsumers(t *testing.T) {
	analyzer := NewPCMAnalyzer(time.Hour)
	defer analyzer.Close()
	consume := analyzer.NewConsumer()
	consume(44100, []float32{0.25, 0.5}, []float32{-0.25, -0.5})
	first := analyzer.RawSamples(RawSampleFrame{})
	second := analyzer.RawSamples(RawSampleFrame{})
	left, right := &second.SamplesL[0], &second.SamplesR[0]
	consume(48000, []float32{0.75}, []float32{-0.75})
	second = analyzer.RawSamples(second)
	if first.Count != 2 || first.SampleRate != 44100 || first.SamplesL[1] != 0.5 || first.SamplesR[1] != -0.5 {
		t.Fatalf("another consumer overwrote the first snapshot: %+v", first)
	}
	if second.Count != 3 || second.SampleRate != 48000 || second.SamplesL[2] != 0.75 || second.SamplesR[2] != -0.75 {
		t.Fatalf("latest snapshot = %+v", second)
	}
	if &second.SamplesL[0] != left || &second.SamplesR[0] != right {
		t.Fatal("snapshot buffers were not reused")
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			var snap RawSampleFrame
			for range 200 {
				snap = analyzer.RawSamples(snap)
				for i := range snap.Count {
					if snap.SamplesL[i] != -snap.SamplesR[i] {
						t.Error("snapshot channels changed during rendering")
						return
					}
				}
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			consume(48000, []float32{0.125}, []float32{-0.125})
		}
	})
	wg.Wait()
}
