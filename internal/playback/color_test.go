package playback

import (
	"image/color"
	"testing"
)

func TestTemperatureColorShiftsWarmAndCool(t *testing.T) {
	base := color.RGBA{R: 40, G: 200, B: 90, A: 255}
	warm := TemperatureColor(base, 0)
	cool := TemperatureColor(base, 1)
	neutral := TemperatureColor(base, 0.5)
	if warm == cool {
		t.Fatal("warm and cool extremes produced the same color")
	}
	for channel, pair := range [][2]uint8{
		{base.R, neutral.R},
		{base.G, neutral.G},
		{base.B, neutral.B},
	} {
		delta := int(pair[0]) - int(pair[1])
		if delta < -3 || delta > 3 {
			t.Fatalf("neutral channel %d = %d, want near %d", channel, pair[1], pair[0])
		}
	}
	if TemperatureColor(base, -1) != warm {
		t.Fatal("negative centroid was not clamped")
	}
	if TemperatureColor(base, 2) != cool {
		t.Fatal("centroid above one was not clamped")
	}
}
