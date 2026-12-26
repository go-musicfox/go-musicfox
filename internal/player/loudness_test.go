package player

import (
	"math"
	"testing"
	"time"

	"github.com/gopxl/beep"

	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestEffectiveLoudnessGainAndHelpers(t *testing.T) {
	for _, invalid := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := EffectiveLoudnessGain(invalid); got != 1.0 {
			t.Fatalf("EffectiveLoudnessGain(%v) = %v, want 1.0", invalid, got)
		}
	}
	if got := EffectiveLoudnessGain(0.5); got != 0.5 {
		t.Fatalf("EffectiveLoudnessGain(0.5) = %v, want 0.5", got)
	}

	// Linear volume helper clamps cleanly to [0, maxLinear].
	if got := linearEffectiveVolume(80, 0.5, 1.0); math.Abs(got-0.4) > 1e-9 {
		t.Fatalf("linearEffectiveVolume(80, 0.5, 1.0) = %v, want 0.4", got)
	}
	if got := linearEffectiveVolume(100, 2.0, 1.0); got != 1.0 {
		t.Fatalf("linearEffectiveVolume(100, 2.0, 1.0) = %v, want 1.0", got)
	}
	if got := linearEffectiveVolume(100, 2.0, gstMaxLinearVolume); math.Abs(got-2.0) > 1e-9 {
		t.Fatalf("linearEffectiveVolume(100, 2.0, 10.0) = %v, want 2.0", got)
	}

	// mpv cubic mapping: (effective/100)^3 == (user/100)^3 * gain.
	vol := mpvEffectiveVolume(80, 0.5)
	gotAmp := math.Pow(vol/100.0, 3)
	wantAmp := math.Pow(0.8, 3) * 0.5
	if math.Abs(gotAmp-wantAmp) > 1e-6 {
		t.Fatalf("mpvEffectiveVolume(80, 0.5) amplitude = %.6f, want %.6f", gotAmp, wantAmp)
	}
	if clamped := mpvEffectiveVolume(100, 4.0); clamped != mpvMaxVolume {
		t.Fatalf("mpvEffectiveVolume(100, 4.0) = %v, want %v", clamped, mpvMaxVolume)
	}
}

func TestNormalizeWinMediaURIAndSupportsLoudness(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`https://example.com/a.mp3`, `https://example.com/a.mp3`},
		{`file://C:\Users\alice\song.mp3`, `file:///C:/Users/alice/song.mp3`},
		{`file://C:/Users/alice/song.mp3`, `file:///C:/Users/alice/song.mp3`},
		{`file:///C:/Users/alice/song.mp3`, `file:///C:/Users/alice/song.mp3`},
		{`file:///tmp/song.mp3`, `file:///tmp/song.mp3`},
	}
	for _, tc := range cases {
		if got := normalizeWinMediaURI(tc.in); got != tc.want {
			t.Errorf("normalizeWinMediaURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if SupportsLoudness(nil) || SupportsLoudness(&mpdPlayer{}) || SupportsLoudness(&dlnaPlayer{}) {
		t.Fatal("nil, mpdPlayer, and dlnaPlayer must not report loudness support")
	}
	if !SupportsLoudness(&beepPlayer{}) || !SupportsLoudness(&gstPlayer{}) || !SupportsLoudness(&libmpvPlayer{}) || !SupportsLoudness(&mpvPlayer{}) {
		t.Fatal("supported engines must report loudness support")
	}
}

func TestLinearGainStreamerAndGaplessBoundary(t *testing.T) {
	// Unity gain returns the original streamer directly without wrapping.
	raw := &sampleStreamer{samples: [][2]float64{{0.5, -0.5}}}
	if wrapped := applyLinearGain(raw, 1.0); wrapped != raw {
		t.Fatal("unity gain should not wrap streamer")
	}

	// Track A (gain 0.5) transitioning gaplessly into Track B (gain 1.5).
	trackA := applyLinearGain(&sampleStreamer{samples: [][2]float64{{0.4, -0.4}, {0.4, -0.4}}}, 0.5)
	trackB := applyLinearGain(&sampleStreamer{samples: [][2]float64{{0.2, -0.2}, {0.2, -0.2}}}, 1.5)
	buf := make([][2]float64, 4)

	n, ok, switched := streamAcrossBoundary(buf, trackA, func() beep.Streamer { return trackB })
	if n != 4 || ok || !switched {
		t.Fatalf("n=%d ok=%v switched=%v, want n=4 ok=false switched=true", n, ok, switched)
	}
	// First two samples are Track A scaled by 0.5 => {0.2, -0.2}.
	for i := 0; i < 2; i++ {
		if math.Abs(buf[i][0]-0.2) > 1e-9 || math.Abs(buf[i][1]+0.2) > 1e-9 {
			t.Fatalf("sample %d = %v, want {0.2 -0.2}", i, buf[i])
		}
	}
	// Final sample is Track B scaled by 1.5 => {0.3, -0.3} (sample 2 is de-clicked from 0.2 to 0.3).
	if math.Abs(buf[3][0]-0.3) > 1e-9 || math.Abs(buf[3][1]+0.3) > 1e-9 {
		t.Fatalf("sample 3 = %v, want {0.3 -0.3}", buf[3])
	}
}

func waitLoudnessCondition(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestGstPlayerAppliesPerTrackLoudnessGain(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 50*time.Millisecond, GstSourceModeURI)
	defer p.Close()

	p.SetVolume(80)
	p.Play(URLMusic{
		URL:          "http://example.com/a.mp3",
		Song:         structs.Song{Id: 1, Name: "Track A"},
		Type:         Mp3,
		LoudnessGain: 0.5,
	})

	waitLoudnessCondition(t, time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return math.Abs(fake.volume-0.4) < 1e-6
	}, "track A loudness-adjusted volume")

	// User-reported volume remains 80%.
	if got := p.Volume(); got != 80 {
		t.Fatalf("Volume() = %d, want 80", got)
	}

	// Gapless transition to Track B (gain 1.5) updates pipeline volume to 0.8 * 1.5 = 1.2.
	p.Preload(URLMusic{
		URL:          "http://example.com/b.mp3",
		Song:         structs.Song{Id: 2, Name: "Track B"},
		Type:         Mp3,
		LoudnessGain: 1.5,
	})
	fake.mu.Lock()
	atf := fake.aboutToFinish
	fake.mu.Unlock()
	if atf == nil {
		t.Fatal("aboutToFinish callback not registered")
	}
	atf()
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventStreamStart}

	waitLoudnessCondition(t, time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return math.Abs(fake.volume-1.2) < 1e-6
	}, "track B gapless loudness-adjusted volume")
}

func TestLibMpvPlayerAppliesPerTrackLoudnessGain(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 50*time.Millisecond)
	defer p.Close()

	p.SetVolume(80)
	p.Play(URLMusic{
		URL:          "http://example.com/a.mp3",
		Song:         structs.Song{Id: 1, Name: "Track A"},
		Type:         Mp3,
		LoudnessGain: 0.5,
	})

	wantA := mpvEffectiveVolume(80, 0.5)
	waitLoudnessCondition(t, time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return math.Abs(fake.volume-wantA) < 1e-5
	}, "libmpv track A loudness-adjusted volume")

	if got := p.Volume(); got != 80 {
		t.Fatalf("Volume() = %d, want 80", got)
	}

	// Gapless transition to Track B (gain 1.5).
	p.Preload(URLMusic{
		URL:          "http://example.com/b.mp3",
		Song:         structs.Song{Id: 2, Name: "Track B"},
		Type:         Mp3,
		LoudnessGain: 1.5,
	})
	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonEOF}
	fake.eventCh <- libmpv.Event{ID: libmpv.EventFileLoaded}

	wantB := mpvEffectiveVolume(80, 1.5)
	waitLoudnessCondition(t, time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return math.Abs(fake.volume-wantB) < 1e-5
	}, "libmpv track B gapless loudness-adjusted volume")
}
