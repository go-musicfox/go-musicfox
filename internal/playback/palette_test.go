package playback

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

func solidPaletteImage(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	for y := range 12 {
		for x := range 12 {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func hueDistance(a, b float64) float64 {
	delta := math.Abs(a - b)
	return min(delta, 360-delta)
}

func assertHarmoniousColors(t *testing.T, primary, secondary, source, bg color.RGBA) {
	t.Helper()
	original, _ := colorful.MakeColor(source)
	originalHue, _, _ := original.Hsl()
	main, _ := colorful.MakeColor(primary)
	hue, saturation, _ := main.Hsl()
	if delta := hueDistance(hue, originalHue); delta > 2 {
		t.Fatalf("accent changed the cover hue by %.1f degrees", delta)
	}
	if saturation < 0.34 || saturation > 0.66 {
		t.Fatalf("primary saturation %.3f is outside the restrained range", saturation)
	}
	supporting, _ := colorful.MakeColor(secondary)
	secondaryHue, secondarySaturation, _ := supporting.Hsl()
	if delta := hueDistance(hue, secondaryHue); delta < 20 || delta > 30 {
		t.Fatalf("palette hue separation %.1f is not a small analogous shift", delta)
	}
	if secondarySaturation < 0.26 || secondarySaturation > 0.54 || secondarySaturation >= saturation-0.03 {
		t.Fatalf("supporting saturation %.3f does not soften primary saturation %.3f", secondarySaturation, saturation)
	}
	for _, c := range []color.RGBA{primary, secondary} {
		if !UsableColor(c) {
			t.Fatalf("accent lost its color identity: %v", c)
		}
		if ratio := Contrast(c, bg); ratio < 4.5 {
			t.Fatalf("palette color %v has insufficient contrast %.3f", c, ratio)
		}
	}
}

func readablePalette(t *testing.T, img image.Image, bg color.RGBA) (color.RGBA, color.RGBA) {
	t.Helper()
	primary, secondary, err := SamplePalette(img)
	if err != nil {
		t.Fatal(err)
	}
	primary, primarySafe := ReadableColor(primary, bg)
	secondary, secondarySafe := ReadableColor(secondary, bg)
	if !primarySafe || !secondarySafe {
		t.Fatal("usable cover colors unexpectedly became unreadable")
	}
	return primary, secondary
}

func TestSamplePaletteIgnoresTransparentPixels(t *testing.T) {
	img := solidPaletteImage(color.NRGBA{R: 255, A: 0})
	green := color.NRGBA{R: 40, G: 200, B: 100, A: 255}
	for y := range 12 {
		img.SetNRGBA(0, y, green)
	}
	bg := color.RGBA{A: 255}
	primary, secondary := readablePalette(t, img, bg)
	assertHarmoniousColors(t, primary, secondary, RGBA(green), bg)
}

func TestSamplePaletteVividCoversRemainHarmonious(t *testing.T) {
	for _, fixture := range []struct {
		name      string
		primary   color.NRGBA
		competing color.NRGBA
	}{
		{"red-green", color.NRGBA{R: 255, A: 255}, color.NRGBA{G: 255, A: 255}},
		{"green-red", color.NRGBA{G: 255, A: 255}, color.NRGBA{R: 255, A: 255}},
		{"neon-cyan", color.NRGBA{G: 255, B: 255, A: 255}, color.NRGBA{}},
		{"neon-magenta", color.NRGBA{R: 255, B: 255, A: 255}, color.NRGBA{}},
		{"neon-pink-hue-wrap", color.NRGBA{R: 255, B: 64, A: 255}, color.NRGBA{}},
	} {
		for _, background := range []uint8{8, 248} {
			t.Run(fmt.Sprintf("%s-background-%d", fixture.name, background), func(t *testing.T) {
				bg := color.RGBA{R: background, G: background, B: background, A: 255}
				img := solidPaletteImage(fixture.primary)
				if fixture.competing.A != 0 {
					for y := range 12 {
						for x := range 4 {
							img.SetNRGBA(x, y, fixture.competing)
						}
					}
				}
				primary, secondary := readablePalette(t, img, bg)
				assertHarmoniousColors(t, primary, secondary, RGBA(fixture.primary), bg)
			})
		}
	}
}

func TestReadableColorContrastOnDarkAndLightBackgrounds(t *testing.T) {
	source := color.RGBA{R: 120, G: 85, B: 150, A: 255}
	primary, secondary, err := SamplePalette(solidPaletteImage(color.NRGBA(source)))
	if err != nil {
		t.Fatal(err)
	}
	for _, bg := range []color.RGBA{{R: 8, G: 8, B: 8, A: 255}, {R: 248, G: 248, B: 248, A: 255}, {R: 117, G: 117, B: 117, A: 255}} {
		t.Run(fmt.Sprintf("background-%02x", bg.R), func(t *testing.T) {
			accent, accentSafe := ReadableColor(primary, bg)
			end, endSafe := ReadableColor(secondary, bg)
			if bg.R == 117 {
				// At this luminance, 4.5:1 requires virtually black or white:
				// no visibly colorful foreground can satisfy the contrast target.
				if accentSafe || endSafe {
					t.Fatal("near-neutral corrected color was reported as safe")
				}
				return
			}
			if !accentSafe || !endSafe {
				t.Fatal("colorful readable palette was rejected")
			}
			assertHarmoniousColors(t, accent, end, source, bg)
		})
	}
}

func TestSamplePaletteRejectsNeutralAndExtremeCovers(t *testing.T) {
	for _, fixture := range []struct {
		name  string
		pixel color.NRGBA
	}{
		{"black", color.NRGBA{A: 255}},
		{"white", color.NRGBA{R: 255, G: 255, B: 255, A: 255}},
		{"gray", color.NRGBA{R: 128, G: 128, B: 128, A: 255}},
		{"gray-blue", color.NRGBA{R: 112, G: 126, B: 144, A: 255}},
		{"saturated-near-black", color.NRGBA{R: 12, G: 1, B: 3, A: 255}},
		{"saturated-near-white", color.NRGBA{R: 255, G: 245, B: 246, A: 255}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			if _, _, err := SamplePalette(solidPaletteImage(fixture.pixel)); err == nil {
				t.Fatal("cover without usable color did not report extraction failure")
			}
			if _, safe := ReadableColor(RGBA(fixture.pixel), color.RGBA{A: 255}); safe {
				t.Fatal("neutral or extreme color was reported as safe")
			}
		})
	}
}

func TestSamplePaletteSmallColoredSubjectBeatsNeutralBackground(t *testing.T) {
	img := solidPaletteImage(color.NRGBA{R: 128, G: 128, B: 128, A: 255})
	red := color.NRGBA{R: 224, G: 96, B: 64, A: 255}
	img.SetNRGBA(0, 0, red)
	img.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	img.SetNRGBA(2, 0, color.NRGBA{R: 112, G: 126, B: 144, A: 255})
	bg := color.RGBA{A: 255}
	primary, secondary := readablePalette(t, img, bg)
	assertHarmoniousColors(t, primary, secondary, RGBA(red), bg)
}

func TestDistinctColorSeparatesWeakText(t *testing.T) {
	accent := color.RGBA{R: 220, G: 90, B: 70, A: 255}
	muted := color.RGBA{R: 128, G: 128, B: 128, A: 255}
	inactive := color.RGBA{R: 90, G: 90, B: 90, A: 255}
	if !DistinctColor(accent, muted, inactive) {
		t.Fatal("colorful accent was indistinguishable from neutral weak text")
	}
	nearAccent := color.RGBA{R: 218, G: 92, B: 72, A: 255}
	if DistinctColor(accent, nearAccent, inactive) || DistinctColor(accent, muted, nearAccent) {
		t.Fatal("accent was not separated from a perceptually similar weak text color")
	}
}

func TestLoadPaletteFetchesSmallCover(t *testing.T) {
	img := solidPaletteImage(color.NRGBA{R: 224, G: 96, B: 64, A: 255})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if query := r.URL.Query(); query.Get("param") != "48y48" || query.Get("token") != "cover" {
			t.Errorf("unexpected cover query: %v", query)
		}
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, img); err != nil {
			t.Errorf("encode fixture: %v", err)
		}
	}))
	defer server.Close()
	primary, secondary, err := LoadPalette(context.Background(), server.URL+"?param=512y512&token=cover")
	if err != nil {
		t.Fatal(err)
	}
	wantPrimary, wantSecondary, err := SamplePalette(img)
	if err != nil {
		t.Fatal(err)
	}
	if primary != wantPrimary || secondary != wantSecondary {
		t.Fatalf("loaded palette %v/%v differs from cover colors %v/%v", primary, secondary, wantPrimary, wantSecondary)
	}
}

func TestLoadPaletteCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
		close(canceled)
	}))
	defer server.Close()
	if _, _, err := LoadPalette(ctx, server.URL); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cover returned error %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not cancel the HTTP request")
	}
}

func TestLoadPaletteHonorsDeadline(t *testing.T) {
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(canceled)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, _, err := LoadPalette(ctx, server.URL); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed-out cover returned error %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("fetch deadline did not cancel the HTTP request")
	}
}
