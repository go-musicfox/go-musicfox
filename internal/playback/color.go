// Package playback provides terminal-independent color, palette and audio-energy
// helpers used by the playback page.
package playback

import (
	"image/color"
	"math"

	"github.com/lucasb-eyer/go-colorful"
)

// SameColor compares color values, including nil colors.
func SameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// Blend mixes two colors with ratio t (0.0 - 1.0).
func Blend(a, b color.Color, t float64) color.Color {
	return BlendRGBA(a, b, t)
}

// BlendRGBA is Blend without boxing the result back into color.Color, so hot
// per-cell color mixing does not allocate.
func BlendRGBA(a, b color.Color, t float64) color.RGBA {
	rgb1 := RGBA(a)
	rgb2 := RGBA(b)
	t1 := 1 - t
	return color.RGBA{
		R: uint8(float64(rgb1.R)*t1 + float64(rgb2.R)*t),
		G: uint8(float64(rgb1.G)*t1 + float64(rgb2.G)*t),
		B: uint8(float64(rgb1.B)*t1 + float64(rgb2.B)*t),
		A: 255,
	}
}

// RGBA converts a color to its eight-bit RGB representation.
func RGBA(c color.Color) color.RGBA {
	if rgba, ok := c.(color.RGBA); ok {
		return rgba
	}
	r, g, b, _ := c.RGBA()
	return color.RGBA{
		R: uint8(r >> 8),
		G: uint8(g >> 8),
		B: uint8(b >> 8),
		A: 255,
	}
}

// TemperatureColor shifts a hue toward warm for low centroids and cool for
// high centroids. Saturation and lightness are kept so contrast stays stable.
func TemperatureColor(c color.Color, centroid float64) color.RGBA {
	base, ok := colorful.MakeColor(c)
	if !ok {
		return RGBA(c)
	}
	hue, saturation, lightness := base.Hsl()
	hue = math.Mod(hue+(0.5-Clamp(centroid, 0, 1))*36+360, 360)
	return color.RGBAModel.Convert(colorful.Hsl(hue, saturation, lightness)).(color.RGBA)
}

// Clamp restricts a value to a range.
func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Ramp samples a color gradient including both endpoints.
func Ramp(start, end color.Color, count int) []color.Color {
	ramp := make([]color.Color, count)
	for i := range ramp {
		ramp[i] = Blend(start, end, float64(i)/float64(max(1, count-1)))
	}
	return ramp
}
