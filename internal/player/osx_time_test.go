//go:build darwin

package player

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/macdriver/avcore"
)

func TestCMTimeToDurationKeepsMilliseconds(t *testing.T) {
	cases := []struct {
		name  string
		value int64
		scale int32
		want  time.Duration
	}{
		{name: "flac seek at 44100", value: 674730, scale: 44100, want: 15300 * time.Millisecond},
		{name: "sub second", value: 1882713651, scale: 1000000000, want: 1882 * time.Millisecond},
		{name: "zero scale", value: 123, scale: 0, want: 0},
		{name: "negative scale", value: 123, scale: -1, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cmTimeToDuration(avcore.CMTime{Value: tc.value, Timescale: tc.scale})
			if got != tc.want {
				t.Fatalf("cmTimeToDuration(%d/%d) = %v, want %v", tc.value, tc.scale, got, tc.want)
			}
		})
	}
}
