package playback

import (
	"context"
	"fmt"
	"github.com/anhoder/foxful-cli/util"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/lucasb-eyer/go-colorful"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

func paletteFixture(t *testing.T, img image.Image) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	requests := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, img); err != nil {
			t.Errorf("encode fixture: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return server, requests
}

func solidPaletteImage(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	for y := range 12 {
		for x := range 12 {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func enablePlaybackPalette(t *testing.T, p *Page, bg color.Color) {
	t.Helper()
	configs.AppConfig.Main.PlaybackPage.CoverColors = true
	configs.AppConfig.Main.PlaybackPage.ShowCover = false
	previous := style.CurrentStyleSet()
	theme := style.DefaultDarkTheme()
	theme.AppBackground = style.Highlight{Bg: bg}
	style.SetStyleSet(style.NewStyleSet(theme))
	t.Cleanup(func() {
		p.Close()
		style.SetStyleSet(previous)
	})
}

func applyPlaybackPaletteCommand(t *testing.T, p *Page) playbackPaletteMsg {
	t.Helper()
	cmd := p.syncPalette()
	if cmd == nil {
		t.Fatal("expected asynchronous palette command")
	}
	msg, ok := cmd().(playbackPaletteMsg)
	if !ok {
		t.Fatal("palette command returned another message type")
	}
	if !p.applyPalette(msg) {
		t.Fatal("current page rejected its palette result")
	}
	return msg
}

func assertVisiblePaletteColor(t *testing.T, got, want color.Color) {
	t.Helper()
	rendered := lipgloss.NewStyle().Foreground(got).Render("歌")
	assertCellForeground(t, formStyledScreen(rendered).CellAt(0, 0), want)
}

func assertPlaybackThemeTitle(t *testing.T, view string) {
	t.Helper()
	want := configs.SafeGetForegroundColor(configs.GetCurrentAppColors().PlaybarSong, util.GetPrimaryColor())
	for _, line := range strings.Split(view, "\n") {
		screen := formStyledScreen(line)
		for x := range screen.Bounds().Dx() {
			cell := screen.CellAt(x, 0)
			if cell != nil && cell.Content == "此" {
				assertCellForeground(t, cell, want)
				return
			}
		}
	}
	t.Fatal("playback view omitted its colored song title")
}

func assertChromaticPlaybackColor(t *testing.T, c color.Color) {
	t.Helper()
	rgb := playback.RGBA(c)
	value, _ := colorful.MakeColor(rgb)
	_, saturation, lightness := value.Hsl()
	if saturation < 0.25 || int(max(rgb.R, rgb.G, rgb.B))-int(min(rgb.R, rgb.G, rgb.B)) < 31 || lightness < 0.10 || lightness > 0.90 {
		t.Fatalf("visible accent lost its color identity: %v", rgb)
	}
}

func playbackPaletteHueDistance(a, b float64) float64 {
	delta := math.Abs(a - b)
	return min(delta, 360-delta)
}

func assertHarmoniousPlaybackColors(t *testing.T, p *Page, source color.Color) {
	t.Helper()
	primary, secondary := p.accentColor(), p.secondaryColor()
	if !p.palette.accentSafe || !p.palette.endSafe {
		t.Fatal("usable cover colors unexpectedly fell back to the theme")
	}
	original, _ := colorful.MakeColor(source)
	originalHue, _, _ := original.Hsl()
	main, _ := colorful.MakeColor(primary)
	hue, saturation, _ := main.Hsl()
	if delta := playbackPaletteHueDistance(hue, originalHue); delta > 2 {
		t.Fatalf("visible accent changed the cover hue by %.1f degrees", delta)
	}
	if saturation < 0.34 || saturation > 0.66 {
		t.Fatalf("visible primary saturation %.3f is outside the restrained range", saturation)
	}
	supporting, _ := colorful.MakeColor(secondary)
	secondaryHue, secondarySaturation, _ := supporting.Hsl()
	if delta := playbackPaletteHueDistance(hue, secondaryHue); delta < 20 || delta > 30 {
		t.Fatalf("visible palette hue separation %.1f is not a small analogous shift", delta)
	}
	if secondarySaturation < 0.26 || secondarySaturation > 0.54 || secondarySaturation >= saturation-0.03 {
		t.Fatalf("supporting saturation %.3f does not soften primary saturation %.3f", secondarySaturation, saturation)
	}
	for _, c := range []color.Color{primary, secondary} {
		assertChromaticPlaybackColor(t, c)
		assertVisiblePaletteColor(t, c, c)
		if ratio := playback.Contrast(playback.RGBA(c), playbackPaletteBackground()); ratio < 4.5 {
			t.Fatalf("visible palette color %v has insufficient contrast %.3f", c, ratio)
		}
	}
}

func TestPlaybackPaletteDominantColorAndFrameReuse(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, color.RGBA{R: 8, G: 8, B: 8, A: 255})
	red := color.NRGBA{R: 224, G: 96, B: 64, A: 255}
	img := solidPaletteImage(red)
	for y := range 12 {
		for x := range 3 {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 160, B: 224, A: 255})
		}
	}
	server, requests := paletteFixture(t, img)
	state.song.PicUrl = server.URL + "/cover.png?token=fixture"
	msg := applyPlaybackPaletteCommand(t, p)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	assertHarmoniousPlaybackColors(t, p, red)
	for range 20 {
		if p.syncPalette() != nil {
			t.Fatal("unchanged song scheduled another extraction")
		}
		_ = p.View(app)
		_ = p.accentColor()
		_ = p.secondaryColor()
	}
	if requests.Load() != 1 {
		t.Fatalf("frame rendering fetched cover %d times, want once", requests.Load())
	}
	assertPlaybackThemeTitle(t, p.View(app))
}

func TestPlaybackPaletteIgnoresTransparentPixels(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, color.RGBA{A: 255})
	img := solidPaletteImage(color.NRGBA{R: 255, A: 0})
	green := color.NRGBA{R: 40, G: 200, B: 100, A: 255}
	for y := range 12 {
		img.SetNRGBA(0, y, green)
	}
	server, _ := paletteFixture(t, img)
	state.song.PicUrl = server.URL
	applyPlaybackPaletteCommand(t, p)
	assertHarmoniousPlaybackColors(t, p, green)
}

func TestPlaybackPaletteVividCoversRemainHarmonious(t *testing.T) {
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
				app, p, state := newPlaybackPageTest(t)
				enablePlaybackPalette(t, p, color.RGBA{R: background, G: background, B: background, A: 255})
				img := solidPaletteImage(fixture.primary)
				if fixture.competing.A != 0 {
					for y := range 12 {
						for x := range 4 {
							img.SetNRGBA(x, y, fixture.competing)
						}
					}
				}
				server, _ := paletteFixture(t, img)
				state.song.PicUrl = server.URL
				if msg := applyPlaybackPaletteCommand(t, p); msg.err != nil {
					t.Fatal(msg.err)
				}
				assertHarmoniousPlaybackColors(t, p, fixture.primary)
				assertPlaybackThemeTitle(t, p.View(app))
			})
		}
	}
}

func TestPlaybackPaletteContrastOnDarkAndLightBackgrounds(t *testing.T) {
	for _, bg := range []color.RGBA{{R: 8, G: 8, B: 8, A: 255}, {R: 248, G: 248, B: 248, A: 255}, {R: 117, G: 117, B: 117, A: 255}} {
		t.Run(fmt.Sprintf("background-%02x", bg.R), func(t *testing.T) {
			app, p, state := newPlaybackPageTest(t)
			enablePlaybackPalette(t, p, bg)
			server, requests := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 120, G: 85, B: 150, A: 255}))
			state.song.PicUrl = server.URL
			applyPlaybackPaletteCommand(t, p)
			if bg.R == 117 {
				// At this luminance, 4.5:1 requires virtually black or white:
				// no visibly colorful foreground can satisfy the contrast target.
				assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
				assertVisiblePaletteColor(t, p.secondaryColor(), themePrimaryStyle().GetForeground())
				assertPlaybackThemeTitle(t, p.View(app))
				return
			}
			assertHarmoniousPlaybackColors(t, p, color.NRGBA{R: 120, G: 85, B: 150, A: 255})
			assertPlaybackThemeTitle(t, p.View(app))
			otherBackground := color.RGBA{R: 255 - bg.R, G: 255 - bg.G, B: 255 - bg.B, A: 255}
			theme := style.DefaultDarkTheme()
			theme.AppBackground = style.Highlight{Bg: otherBackground}
			style.SetStyleSet(style.NewStyleSet(theme))
			if ratio := playback.Contrast(color.RGBAModel.Convert(p.accentColor()).(color.RGBA), otherBackground); ratio < 4.5 {
				t.Fatalf("theme change left unreadable cover accent: %.3f", ratio)
			}
			if p.syncPalette() != nil || requests.Load() != 1 {
				t.Fatal("background change refetched the same cover")
			}
		})
	}
}

func TestPlaybackPaletteNeutralAndExtremeCoversUseTheme(t *testing.T) {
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
		for _, background := range []uint8{0, 255} {
			t.Run(fmt.Sprintf("%s-background-%d", fixture.name, background), func(t *testing.T) {
				app, p, state := newPlaybackPageTest(t)
				bg := color.RGBA{R: background, G: background, B: background, A: 255}
				enablePlaybackPalette(t, p, bg)
				server, requests := paletteFixture(t, solidPaletteImage(fixture.pixel))
				state.song.PicUrl = server.URL
				if msg := applyPlaybackPaletteCommand(t, p); msg.err == nil {
					t.Fatal("cover without usable color did not report extraction failure")
				}
				if p.hasCoverPalette() {
					t.Fatal("neutral or extreme cover remained active")
				}
				want := themePrimaryStyle().GetForeground()
				assertVisiblePaletteColor(t, p.accentColor(), want)
				assertVisiblePaletteColor(t, p.secondaryColor(), want)
				assertPlaybackThemeTitle(t, p.View(app))
				for range 20 {
					if p.syncPalette() != nil {
						t.Fatal("rejected cover retried on a frame tick")
					}
				}
				if requests.Load() != 1 {
					t.Fatalf("rejected cover fetched %d times", requests.Load())
				}
			})
		}
	}
}

func TestPlaybackPaletteSmallColoredSubjectBeatsNeutralBackground(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, color.RGBA{A: 255})
	img := solidPaletteImage(color.NRGBA{R: 128, G: 128, B: 128, A: 255})
	red := color.NRGBA{R: 224, G: 96, B: 64, A: 255}
	img.SetNRGBA(0, 0, red)
	img.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	img.SetNRGBA(2, 0, color.NRGBA{R: 112, G: 126, B: 144, A: 255})
	server, _ := paletteFixture(t, img)
	state.song.PicUrl = server.URL
	if msg := applyPlaybackPaletteCommand(t, p); msg.err != nil {
		t.Fatal(msg.err)
	}
	assertHarmoniousPlaybackColors(t, p, red)
	assertPlaybackThemeTitle(t, p.View(app))
}

func TestPlaybackPaletteReadableColorsRemainDistinctFromWeakText(t *testing.T) {
	for _, bg := range []color.RGBA{{R: 8, G: 8, B: 8, A: 255}, {R: 248, G: 248, B: 248, A: 255}} {
		t.Run(fmt.Sprintf("background-%d", bg.R), func(t *testing.T) {
			app, p, state := newPlaybackPageTest(t)
			enablePlaybackPalette(t, p, bg)
			server, requests := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 120, G: 85, B: 150, A: 255}))
			state.song.PicUrl = server.URL
			applyPlaybackPaletteCommand(t, p)
			accent, secondary := p.accentColor(), p.secondaryColor()
			assertHarmoniousPlaybackColors(t, p, color.NRGBA{R: 120, G: 85, B: 150, A: 255})
			assertPlaybackThemeTitle(t, p.View(app))
			for _, c := range []color.Color{accent, secondary} {
				assertChromaticPlaybackColor(t, c)
				value, _ := colorful.MakeColor(c)
				for _, weak := range []color.Color{style.CurrentStyleSet().Muted.GetForeground(), lyricInactiveColor()} {
					other, _ := colorful.MakeColor(weak)
					if value.DistanceLab(other) < 0.12 {
						t.Fatalf("cover accent %v is indistinguishable from weak text %v", c, weak)
					}
				}
			}
			ss := style.CurrentStyleSet()
			originalMuted := ss.Muted
			for _, weak := range []color.Color{accent, secondary} {
				ss.Muted = originalMuted.Foreground(weak)
				style.SetStyleSet(ss)
				got := p.accentColor()
				if playback.SameColor(weak, secondary) {
					got = p.secondaryColor()
				}
				assertVisiblePaletteColor(t, got, themePrimaryStyle().GetForeground())
				if playback.SameColor(weak, accent) {
					assertPlaybackThemeTitle(t, p.View(app))
				}
			}
			ss.Muted = originalMuted
			style.SetStyleSet(ss)
			assertVisiblePaletteColor(t, p.accentColor(), accent)
			if p.syncPalette() != nil || requests.Load() != 1 {
				t.Fatal("weak text theme change refetched the cover")
			}
		})
	}
}

func TestPlaybackPaletteFailuresFallBackWithoutRetryFlood(t *testing.T) {
	for _, fixture := range []string{"http", "decode", "transparent"} {
		t.Run(fixture, func(t *testing.T) {
			_, p, state := newPlaybackPageTest(t)
			enablePlaybackPalette(t, p, color.RGBA{A: 255})
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				switch fixture {
				case "http":
					w.WriteHeader(http.StatusServiceUnavailable)
				case "decode":
					_, _ = w.Write([]byte("not an image"))
				case "transparent":
					_ = png.Encode(w, solidPaletteImage(color.NRGBA{}))
				}
			}))
			defer server.Close()
			state.song.PicUrl = server.URL
			if msg := applyPlaybackPaletteCommand(t, p); msg.err == nil {
				t.Fatal("invalid cover unexpectedly produced a palette")
			}
			if p.hasCoverPalette() {
				t.Fatal("failed cover remained active")
			}
			assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
			assertVisiblePaletteColor(t, p.secondaryColor(), themePrimaryStyle().GetForeground())
			for range 20 {
				if p.syncPalette() != nil {
					t.Fatal("failed cover retried on a frame tick")
				}
			}
			if requests.Load() != 1 {
				t.Fatalf("failed cover fetched %d times", requests.Load())
			}
		})
	}
}

func TestPlaybackPaletteRejectsStaleSongPageAndReentryResults(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, color.RGBA{A: 255})
	server, requests := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 80, G: 200, B: 120, A: 255}))
	state.song.PicUrl = server.URL + "/a"
	first := applyPlaybackPaletteCommand(t, p)
	state.song.Id++ // Identical URLs on different songs must not accept old work.
	if p.hasCoverPalette() || p.applyPalette(first) {
		t.Fatal("song change reused a previous song's palette")
	}
	assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
	second := applyPlaybackPaletteCommand(t, p)
	if requests.Load() != 2 {
		t.Fatal("same URL on a different song was not extracted independently")
	}
	foreign := second
	foreign.page = &Page{}
	if p.applyPalette(foreign) {
		t.Fatal("accepted another page's result")
	}
	state.song.PicUrl = server.URL + "/b"
	if p.applyPalette(second) || p.hasCoverPalette() {
		t.Fatal("URL change retained stale cover colors")
	}
	third := applyPlaybackPaletteCommand(t, p)
	p.cancelPalette()
	if p.applyPalette(third) {
		t.Fatal("closed page accepted an in-flight result")
	}
	applyPlaybackPaletteCommand(t, p)
	if p.applyPalette(third) {
		t.Fatal("reentered page accepted an earlier visit's result")
	}
	state.song.PicUrl = ""
	if p.syncPalette() != nil || p.hasCoverPalette() {
		t.Fatal("missing URL started work or retained old colors")
	}
	assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
}

func TestPlaybackPaletteDisabledPerformsNoNetwork(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, color.RGBA{A: 255})
	server, requests := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 80, G: 200, B: 120, A: 255}))
	state.song.PicUrl = server.URL
	configs.AppConfig.Main.PlaybackPage.CoverColors = false
	for range 5 {
		if p.syncPalette() != nil {
			t.Fatal("disabled coverColors scheduled image work")
		}
		_ = p.View(app)
	}
	if requests.Load() != 0 {
		t.Fatalf("disabled coverColors made %d network requests", requests.Load())
	}
	configs.AppConfig.Main.PlaybackPage.CoverColors = true
	applyPlaybackPaletteCommand(t, p)
	configs.AppConfig.Main.PlaybackPage.CoverColors = false
	if p.hasCoverPalette() {
		t.Fatal("disabled coverColors still exposes extracted color")
	}
	assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
	if p.syncPalette() != nil {
		t.Fatal("disabling an existing palette scheduled image work")
	}
}

func TestPlaybackPaletteCancelsOnSongChangeExitAndDisable(t *testing.T) {
	for _, action := range []string{"song", "exit", "disable"} {
		t.Run(action, func(t *testing.T) {
			_, p, state := newPlaybackPageTest(t)
			enablePlaybackPalette(t, p, color.RGBA{A: 255})
			started, canceled := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
				close(canceled)
			}))
			defer server.Close()
			state.song.PicUrl = server.URL
			cmd := p.syncPalette()
			if cmd == nil {
				t.Fatal("expected palette command")
			}
			done := make(chan playbackPaletteMsg, 1)
			go func() { done <- cmd().(playbackPaletteMsg) }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("cover request did not start")
			}
			switch action {
			case "song":
				state.song.Id++
				state.song.PicUrl = ""
				p.syncPalette()
			case "exit":
				p.Close()
			case "disable":
				configs.AppConfig.Main.PlaybackPage.CoverColors = false
				p.syncPalette()
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("obsolete cover request was not canceled")
			}
			select {
			case msg := <-done:
				if msg.err == nil || p.applyPalette(msg) {
					t.Fatal("canceled cover result was accepted")
				}
			case <-time.After(time.Second):
				t.Fatal("canceled palette command did not return")
			}
			assertVisiblePaletteColor(t, p.accentColor(), themePrimaryStyle().GetForeground())
		})
	}
}

func TestPlaybackPaletteFetchHonorsDeadline(t *testing.T) {
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(canceled)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, _, err := playback.LoadPalette(ctx, server.URL); err == nil {
		t.Fatal("timed-out cover unexpectedly produced colors")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("fetch deadline did not cancel the HTTP request")
	}
}

func TestPlaybackPaletteTransparentBackgroundUsesTerminalAppearance(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	enablePlaybackPalette(t, p, lipgloss.NoColor{})
	wasDark := style.HasDarkBackground()
	t.Cleanup(func() { style.SetDarkBackground(wasDark) })
	server, requests := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 120, G: 85, B: 150, A: 255}))
	state.song.PicUrl = server.URL
	applyPlaybackPaletteCommand(t, p)
	for _, dark := range []bool{true, false} {
		style.SetDarkBackground(dark)
		bg := color.RGBA{A: 255}
		if !dark {
			bg = color.RGBA{R: 255, G: 255, B: 255, A: 255}
		}
		for _, c := range []color.Color{p.accentColor(), p.secondaryColor()} {
			rgb := color.RGBAModel.Convert(c).(color.RGBA)
			if ratio := playback.Contrast(rgb, bg); ratio < 4.5 {
				t.Fatalf("transparent background dark=%v gives unreadable color %v (%.3f)", dark, rgb, ratio)
			}
			assertVisiblePaletteColor(t, c, rgb)
		}
	}
	if requests.Load() != 1 || p.syncPalette() != nil {
		t.Fatal("terminal appearance change refetched the cover")
	}
}
