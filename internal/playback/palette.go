package playback

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"

	"github.com/lucasb-eyer/go-colorful"
)

// LoadPalette fetches a small cover image and extracts its representative colors.
func LoadPalette(ctx context.Context, rawURL string) (color.RGBA, color.RGBA, error) {
	// The display cache also rounds, resizes and encodes Kitty images. A small
	// independent request avoids that work and works when cover display is off.
	u, err := url.Parse(rawURL)
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	query := u.Query()
	query.Set("param", "48y48")
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return color.RGBA{}, color.RGBA{}, fmt.Errorf("cover palette HTTP status %d", resp.StatusCode)
	}
	const maxBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	if len(data) > maxBytes {
		return color.RGBA{}, color.RGBA{}, fmt.Errorf("cover palette image exceeds size limit")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 4<<20 {
		return color.RGBA{}, color.RGBA{}, fmt.Errorf("cover palette image exceeds pixel limit")
	}
	if err := ctx.Err(); err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	if err := ctx.Err(); err != nil {
		return color.RGBA{}, color.RGBA{}, err
	}
	return SamplePalette(img)
}

// SamplePalette extracts a representative colorful hue and an analogous color.
func SamplePalette(img image.Image) (color.RGBA, color.RGBA, error) {
	type bucket struct{ weight, r, g, b float64 }
	var buckets [512]bucket
	bounds := img.Bounds()
	cols, rows := min(48, bounds.Dx()), min(48, bounds.Dy())
	for y := range rows {
		for x := range cols {
			c := color.NRGBAModel.Convert(img.At(bounds.Min.X+x*bounds.Dx()/cols, bounds.Min.Y+y*bounds.Dy()/rows)).(color.NRGBA)
			if c.A < 32 || !UsableColor(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}) {
				continue
			}
			weight := float64(c.A) / 255
			b := &buckets[int(c.R>>5)<<6|int(c.G>>5)<<3|int(c.B>>5)]
			b.weight += weight
			b.r += float64(c.R) * weight
			b.g += float64(c.G) * weight
			b.b += float64(c.B) * weight
		}
	}
	bucketColor := func(b bucket) color.RGBA {
		return color.RGBA{R: uint8(math.Round(b.r / b.weight)), G: uint8(math.Round(b.g / b.weight)), B: uint8(math.Round(b.b / b.weight)), A: 255}
	}
	best, bestScore := -1, 0.0
	for i, b := range buckets {
		if b.weight == 0 {
			continue
		}
		candidate := bucketColor(b)
		if !UsableColor(candidate) {
			continue
		}
		c, _ := colorful.MakeColor(candidate)
		_, saturation, _ := c.Hsl()
		score := b.weight * (0.4 + 0.6*saturation)
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return color.RGBA{}, color.RGBA{}, fmt.Errorf("cover palette has no usable colorful pixels")
	}
	// Keep the cover's representative hue, but soften vivid artwork before it
	// reaches text. Derive the supporting color from that hue rather than a
	// competing subject in the image, which can create harsh red/green pairs.
	value, _ := colorful.MakeColor(bucketColor(buckets[best]))
	hue, saturation, lightness := value.Hsl()
	saturation = max(0.35, min(0.62, saturation))
	primary := color.RGBAModel.Convert(colorful.Hsl(hue, saturation, lightness)).(color.RGBA)
	secondary := color.RGBAModel.Convert(colorful.Hsl(math.Mod(hue+25, 360), saturation*0.8, lightness)).(color.RGBA)
	return primary, secondary, nil
}

// Luminance returns relative luminance using linearized sRGB channels.
func Luminance(c color.RGBA) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

// Contrast returns the relative luminance contrast ratio of two colors.
func Contrast(a, b color.RGBA) float64 {
	x, y := Luminance(a), Luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// UsableColor rejects neutrals before counting their area, so a gray background
// cannot drown out a small colored subject. Saturation alone accepts almost-black
// colors; RGB chroma and HSL lightness also exclude near-black and near-white samples.
func UsableColor(c color.RGBA) bool {
	chroma := float64(max(c.R, c.G, c.B)-min(c.R, c.G, c.B)) / 255
	value, _ := colorful.MakeColor(c)
	_, saturation, lightness := value.Hsl()
	return saturation >= 0.25 && chroma >= 0.12 && lightness >= 0.10 && lightness <= 0.90
}

// DistinctColor reports whether a color remains distinct from weak text colors.
func DistinctColor(c color.RGBA, muted, inactive color.RGBA) bool {
	value, _ := colorful.MakeColor(c)
	for _, weak := range [...]color.RGBA{muted, inactive} {
		other, _ := colorful.MakeColor(weak)
		// Delta E 12 is a deliberate role-separation margin, not merely the
		// just-noticeable difference. DistanceLab uses Lab normalized to 0..1.
		if value.DistanceLab(other) < 0.12 {
			return false
		}
	}
	return true
}

// ReadableColor keeps hue and saturation while finding the nearest readable
// lightness. The result is unsafe if it loses its color identity.
func ReadableColor(c, bg color.RGBA) (color.RGBA, bool) {
	if !UsableColor(c) {
		return c, false
	}
	if Contrast(c, bg) >= 4.5 {
		return c, true
	}
	value, _ := colorful.MakeColor(c)
	hue, saturation, lightness := value.Hsl()
	saturation = min(saturation, 0.62)
	pole := 0.0
	if Contrast(color.RGBA{R: 255, G: 255, B: 255, A: 255}, bg) > Contrast(color.RGBA{A: 255}, bg) {
		pole = 1
	}
	mix := func(t float64) color.RGBA {
		return color.RGBAModel.Convert(colorful.Hsl(hue, saturation, lightness+(pole-lightness)*t)).(color.RGBA)
	}
	low, high := 0.0, 1.0
	for range 12 {
		mid := (low + high) / 2
		if Contrast(mix(mid), bg) >= 4.5 {
			high = mid
		} else {
			low = mid
		}
	}
	result := mix(high)
	return result, UsableColor(result) && Contrast(result, bg) >= 4.5
}
