package configs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaybackPageConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name    string
		toml    string
		enabled bool
		delay   time.Duration
	}{
		{"existing config", "[main]\nframeRate = 5\n", true, time.Minute},
		{"disabled", "[main.playbackPage]\nenable = false\nidleSeconds = 15\n", false, 15 * time.Second},
		{"zero delay", "[main.playbackPage]\nidleSeconds = 0\n", true, 0},
		{"negative delay", "[main.playbackPage]\nidleSeconds = -3\n", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "musicfox.toml")
			if err := os.WriteFile(path, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := NewConfigFromTomlFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Main.PlaybackPage; got.Enable != tc.enabled || got.IdleTimeout() != tc.delay {
				t.Fatalf("playback config = %+v, timeout %v; want enabled %v, timeout %v", got, got.IdleTimeout(), tc.enabled, tc.delay)
			}
			got := cfg.Main.PlaybackPage
			if !got.ShowSongInfo || !got.ShowPlaybackStatus || !got.ShowCover || !got.ShowLyrics || !got.ShowSpectrum || !got.ShowProgress {
				t.Fatalf("playback components must default to visible: %+v", got)
			}
			if !got.CoverColors || !got.LyricStage || !got.EnergyBreathing {
				t.Fatalf("playback effects must default to enabled: %+v", got)
			}
		})
	}
}

func TestPlaybackPageSwitchConfiguration(t *testing.T) {
	components := []struct {
		key     string
		visible func(PlaybackPageConfig) bool
	}{
		{"showSongInfo", func(c PlaybackPageConfig) bool { return c.ShowSongInfo }},
		{"showPlaybackStatus", func(c PlaybackPageConfig) bool { return c.ShowPlaybackStatus }},
		{"showCover", func(c PlaybackPageConfig) bool { return c.ShowCover }},
		{"showLyrics", func(c PlaybackPageConfig) bool { return c.ShowLyrics }},
		{"showSpectrum", func(c PlaybackPageConfig) bool { return c.ShowSpectrum }},
		{"showProgress", func(c PlaybackPageConfig) bool { return c.ShowProgress }},
		{"coverColors", func(c PlaybackPageConfig) bool { return c.CoverColors }},
		{"lyricStage", func(c PlaybackPageConfig) bool { return c.LyricStage }},
		{"energyBreathing", func(c PlaybackPageConfig) bool { return c.EnergyBreathing }},
	}
	for _, disabled := range components {
		t.Run(disabled.key, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "musicfox.toml")
			toml := "[main.playbackPage]\n" + disabled.key + " = false\n"
			if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := NewConfigFromTomlFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.Main.PlaybackPage
			if !got.Enable || got.IdleTimeout() != time.Minute {
				t.Fatalf("playback switch changed playback defaults: %+v", got)
			}
			for _, component := range components {
				want := component.key != disabled.key
				if component.visible(got) != want {
					t.Errorf("%s = %v; want %v", component.key, component.visible(got), want)
				}
			}
		})
	}
}

func TestPlaybackBreathingInterval(t *testing.T) {
	c := PlaybackPageConfig{Enable: true, ShowCover: true, EnergyBreathing: true}
	for _, tt := range []struct {
		fps  FrameRate
		want time.Duration
	}{{0, time.Second / 30}, {5, time.Second / 30}, {30, 33 * time.Millisecond}, {60, 16 * time.Millisecond}} {
		if got := c.BreathingInterval(tt.fps); got != tt.want {
			t.Fatalf("fps %d: got %v, want %v", tt.fps, got, tt.want)
		}
	}
	c.EnergyBreathing = false
	if got := c.BreathingInterval(5); got != 200*time.Millisecond {
		t.Fatalf("disabled breathing interval %v", got)
	}
}
