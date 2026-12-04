package configs

import (
	"testing"
	"time"
)

func TestDesktopSpectrumInterval(t *testing.T) {
	for _, tt := range []struct {
		name string
		fps  int
		want time.Duration
	}{
		{"default", 0, time.Second / 30},
		{"negative", -1, time.Second / 30},
		{"minimum", 1, time.Second},
		{"thirty", 30, time.Second / 30},
		{"sixty", 60, time.Second / 60},
		{"capped", 1000, time.Second / 60},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := (DesktopLyricsConfig{SpectrumFPS: tt.fps}).SpectrumInterval(); got != tt.want {
				t.Fatalf("interval = %v, want %v", got, tt.want)
			}
		})
	}
}
