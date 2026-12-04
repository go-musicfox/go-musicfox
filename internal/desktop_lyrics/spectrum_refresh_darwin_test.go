//go:build darwin

package desktop_lyrics

import (
	"math"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/macdriver"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

var spectrumTestMainJobs = make(chan func(), 1)
var spectrumTestRunner core.NSObject
var spectrumTestSelector = objc.RegisterName("runSpectrumTestJob")

func init() {
	runtime.LockOSThread()
}

func TestMain(m *testing.M) {
	if os.Getenv("MUSICFOX_SPECTRUM_WINDOW_TEST") != "1" {
		os.Exit(m.Run())
	}
	app := cocoa.NSApp()
	app.SetActivationPolicy(cocoa.NSApplicationActivationPolicyProhibited)
	class, err := objc.RegisterClass("SpectrumWindowTestRunner", objc.GetClass("NSObject"), nil, nil,
		[]objc.MethodDef{{Cmd: spectrumTestSelector, Fn: func(_ objc.ID, _ objc.SEL) {
			core.Autorelease(<-spectrumTestMainJobs)
		}}})
	if err != nil {
		panic(err)
	}
	spectrumTestRunner.ID = objc.ID(class).Send(macdriver.SEL_alloc).Send(macdriver.SEL_init)
	delegate := cocoa.DefaultAppDelegate()
	delegate.RegisterDidFinishLaunchingCallback(func(_ objc.ID) {
		go func() { os.Exit(m.Run()) }()
	})
	app.SetDelegate(delegate)
	app.Run()
}

func spectrumOnMain(fn func()) {
	spectrumTestMainJobs <- fn
	spectrumTestRunner.Send(sel_performSelectorOnMainThread, spectrumTestSelector, objc.ID(0), true)
}

type desktopSpectrumSource struct {
	frames atomic.Int64
	raw    atomic.Int64
}

func (s *desktopSpectrumSource) Spectrum() player.SpectrumFrame {
	n := s.frames.Add(1)
	var frame player.SpectrumFrame
	for i := range frame.Levels {
		frame.Levels[i] = 0.5 + 0.4*math.Sin(float64(n+int64(i))/3)
	}
	return frame
}

func (s *desktopSpectrumSource) RawSamples(dst player.RawSampleFrame) player.RawSampleFrame {
	s.raw.Add(1)
	if len(dst.SamplesL) != 256 {
		dst.SamplesL = make([]float64, 256)
	}
	for i := range dst.SamplesL {
		dst.SamplesL[i] = math.Sin(float64(i)/10 + float64(s.frames.Load()))
	}
	dst.Count = len(dst.SamplesL)
	return dst
}

func TestDesktopSpectrumAnimationState(t *testing.T) {
	for _, state := range []string{"playing", "paused", "hidden", "closed", "disabled", "unsupported"} {
		t.Run(state, func(t *testing.T) {
			c := &darwinController{
				cfg:     configs.DesktopLyricsConfig{SpectrumEnabled: true},
				visible: true, pendingPlaying: true, spectrumProvider: &desktopSpectrumSource{},
			}
			switch state {
			case "paused":
				c.pendingPlaying = false
			case "hidden":
				c.visible = false
			case "closed":
				c.closed = true
			case "disabled":
				c.cfg.SpectrumEnabled = false
			case "unsupported":
				c.spectrumProvider = nil
			}
			if got := c.spectrumShouldAnimate(); got != (state == "playing") {
				t.Fatalf("%s: should animate = %v", state, got)
			}
		})
	}
}

func assertSpectrumLayersVisible(t *testing.T, c *darwinController, visible bool) {
	t.Helper()
	layers := append([]cocoa.CALayer(nil), c.spectrumBars...)
	layers = append(layers, c.firePeakDots...)
	if c.spectrumLineLayer.ID != 0 {
		layers = append(layers, c.spectrumLineLayer.CALayer)
		if visible && c.spectrumLineLayer.Send(objc.RegisterName("path")) == 0 {
			t.Error("visible spectrum shape has no path")
		}
	}
	if len(layers) == 0 {
		t.Fatal("spectrum has no render layers")
	}
	wantOpacity := float32(0)
	if visible {
		wantOpacity = 1
	}
	barCount := len(c.spectrumBars)
	if c.cfg.SpectrumStyle == "dot" {
		barCount = min(barCount, 32)
	}
	for i, layer := range layers {
		if got := objc.Send[float32](layer.ID, objc.RegisterName("opacity")); got != wantOpacity {
			t.Errorf("layer %d native opacity = %v, want %v", i, got, wantOpacity)
		}
		// Dot rendering intentionally leaves bands above 32 unused.
		if visible && (i < barCount || i >= len(c.spectrumBars)) {
			frame := objc.Send[cocoa.NSRect](layer.ID, objc.RegisterName("frame"))
			if frame.Size.Width <= 0 || frame.Size.Height <= 0 {
				t.Errorf("layer %d has empty frame: %+v", i, frame)
			}
			if layer.Send(objc.RegisterName("superlayer")) != c.bgView.Layer().ID {
				t.Errorf("layer %d is detached from the lyrics background", i)
			}
		}
	}
}

func TestDesktopSpectrumRefresh(t *testing.T) {
	if os.Getenv("MUSICFOX_SPECTRUM_WINDOW_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDesktopSpectrumRefresh$", "-test.v", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "MUSICFOX_SPECTRUM_WINDOW_TEST=1", "MUSICFOX_ROOT="+t.TempDir())
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("native spectrum verification failed: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	apputils.SetupPureRoot(t.TempDir())
	storage.DBManager = &storage.LocalDBManager{}
	defer storage.DBManager.Close()

	for _, style := range []string{"bar", "line", "capsule", "dot", "mirror", "waveform", "fire", "led", "circular", "ring_arc", "ripple"} {
		t.Run(style, func(t *testing.T) {
			source := &desktopSpectrumSource{}
			c := newController(configs.DesktopLyricsConfig{
				Enable: true, FontSize: 24, WindowAlpha: 1, TextColor: "#FFFFFF",
				SpectrumEnabled: true, SpectrumFPS: 60, SpectrumStyle: style,
				SpectrumColorLow: "#00FF00", SpectrumColorMid: "#FFCC00", SpectrumColorHigh: "#FF0000",
			}).(*darwinController)
			defer c.Close()
			c.SetSpectrumProvider(source)
			c.Update(LyricLine{Text: "Independent spectrum"}, LyricLine{Text: "No playback ticks"}, 0, 0, true)
			c.Show()
			spectrumOnMain(func() {})
			before := source.frames.Load()
			time.Sleep(120 * time.Millisecond)
			spectrumOnMain(func() {
				assertSpectrumLayersVisible(t, c, true)
				if got := source.frames.Load() - before; got < 3 {
					t.Errorf("only %d frames without playback updates; want at least 3", got)
				}
				t.Logf("%s: %d independent frames in 120ms", style, source.frames.Load()-before)
				if got := c.labels[posFirst].StringValue(); got != "Independent spectrum" {
					t.Errorf("spectrum changed lyric text to %q", got)
				}
				if style == "waveform" && source.raw.Load() < 3 {
					t.Error("waveform did not read fresh PCM independently")
				}
				if style != "waveform" && source.raw.Load() != 0 {
					t.Error("FFT style unnecessarily read raw PCM")
				}
			})

			// Pause, hide and disconnect must all cancel the repeating callback.
			for _, state := range []string{"paused", "hidden", "disconnected"} {
				switch state {
				case "paused":
					c.Update(LyricLine{Text: "Independent spectrum"}, LyricLine{}, 0, 0, false)
				case "hidden":
					c.Hide()
				case "disconnected":
					c.SetSpectrumProvider(nil)
				}
				spectrumOnMain(func() {
					assertSpectrumLayersVisible(t, c, state != "disconnected")
				})
				stopped := source.frames.Load()
				time.Sleep(35 * time.Millisecond)
				if got := source.frames.Load(); got != stopped {
					t.Errorf("%s still refreshed: %d -> %d", state, stopped, got)
				}
				c.SetSpectrumProvider(source)
				c.Update(LyricLine{Text: "Independent spectrum"}, LyricLine{}, 0, 0, true)
				c.Show()
				spectrumOnMain(func() {
					assertSpectrumLayersVisible(t, c, true)
				})
				if source.frames.Load() <= stopped {
					t.Errorf("did not resume after %s", state)
				}
			}
			c.Close()
			stopped := source.frames.Load()
			time.Sleep(35 * time.Millisecond)
			if got := source.frames.Load(); got != stopped {
				t.Errorf("closed window still refreshed: %d -> %d", stopped, got)
			}
		})
	}
}
