package player

import (
	"bytes"
	"context"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type fakeGstPipeline struct {
	mu             sync.Mutex
	uris           []string
	appSources     []gstreamer.StreamSource
	states         []gstreamer.State
	volume         float64
	position       time.Duration
	seekedTo       time.Duration
	seekOK         bool
	spectrumAvail  bool
	appsrcAvail    bool
	httpURIAvail   bool
	flushCount     int
	wakeupCount    int
	pollAfterClose bool
	closed         bool

	aboutToFinish func()
	pcmHandler    gstreamer.PCMHandler

	busCh   chan gstreamer.BusEvent
	closeCh chan struct{}
}

func newFakeGstPipeline(spectrumAvail bool) *fakeGstPipeline {
	return &fakeGstPipeline{
		volume:        1.0,
		seekOK:        true,
		spectrumAvail: spectrumAvail,
		appsrcAvail:   true,
		httpURIAvail:  true,
		busCh:         make(chan gstreamer.BusEvent, 16),
		closeCh:       make(chan struct{}),
	}
}

func (f *fakeGstPipeline) SetURI(uri string) error {
	f.mu.Lock()
	f.uris = append(f.uris, uri)
	f.mu.Unlock()
	return nil
}

func (f *fakeGstPipeline) SetAppSrc(src gstreamer.StreamSource) error {
	f.mu.Lock()
	f.appSources = append(f.appSources, src)
	f.mu.Unlock()
	return nil
}

func (f *fakeGstPipeline) SetState(state gstreamer.State) error {
	f.mu.Lock()
	f.states = append(f.states, state)
	f.mu.Unlock()
	return nil
}

func (f *fakeGstPipeline) SetVolume(linear float64) error {
	f.mu.Lock()
	f.volume = linear
	f.mu.Unlock()
	return nil
}

func (f *fakeGstPipeline) QueryPosition() (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.position, true
}

func (f *fakeGstPipeline) Seek(pos time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.seekOK {
		return false
	}
	f.seekedTo = pos
	f.position = pos
	return true
}

func (f *fakeGstPipeline) PollBus(timeout time.Duration) (gstreamer.BusEvent, bool) {
	f.mu.Lock()
	if f.closed {
		f.pollAfterClose = true
	}
	f.mu.Unlock()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-f.closeCh:
		return gstreamer.BusEvent{}, false
	case ev := <-f.busCh:
		return ev, true
	case <-timer.C:
		return gstreamer.BusEvent{}, false
	}
}

func (f *fakeGstPipeline) Wakeup() {
	f.mu.Lock()
	f.wakeupCount++
	f.mu.Unlock()
	select {
	case f.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventNone}:
	default:
	}
}

func (f *fakeGstPipeline) SetAboutToFinish(fn func()) {
	f.mu.Lock()
	f.aboutToFinish = fn
	f.mu.Unlock()
}

func (f *fakeGstPipeline) SetPCMHandler(fn gstreamer.PCMHandler) {
	f.mu.Lock()
	f.pcmHandler = fn
	f.mu.Unlock()
}

func (f *fakeGstPipeline) SpectrumAvailable() bool {
	return f.spectrumAvail
}

func (f *fakeGstPipeline) AppSrcAvailable() bool {
	return f.appsrcAvail
}

func (f *fakeGstPipeline) HTTPURIAvailable() bool {
	return f.httpURIAvail
}

func (f *fakeGstPipeline) FlushBus() {
	f.mu.Lock()
	f.flushCount++
	f.mu.Unlock()
	for {
		select {
		case <-f.busCh:
		default:
			select {
			case f.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventNone}:
			default:
			}
			return
		}
	}
}

func (f *fakeGstPipeline) Close() {
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		close(f.closeCh)
	}
	f.mu.Unlock()
}

func (f *fakeGstPipeline) triggerAboutToFinish() {
	f.mu.Lock()
	fn := f.aboutToFinish
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (f *fakeGstPipeline) pushPCM(sampleRate float64, l, r []float32) {
	f.mu.Lock()
	fn := f.pcmHandler
	f.mu.Unlock()
	if fn != nil {
		fn(sampleRate, l, r)
	}
}

func (f *fakeGstPipeline) lastState() gstreamer.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.states) == 0 {
		return gstreamer.StateVoidPending
	}
	return f.states[len(f.states)-1]
}

func (f *fakeGstPipeline) lastURI() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.uris) == 0 {
		return ""
	}
	return f.uris[len(f.uris)-1]
}

func waitState(t *testing.T, ch <-chan types.State, want types.State) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("state = %v, want %v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for state %v", want)
	}
}

func TestNormalizeGstURI(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://m7.music.126.net/test.flac?auth=1", "https://m7.music.126.net/test.flac?auth=1"},
		{"http://example.com/a.mp3", "http://example.com/a.mp3"},
		{"file:///tmp/a.mp3", "file:///tmp/a.mp3"},
		{"/tmp/my song #1.flac", "file:///tmp/my%20song%20%231.flac"},
		{"", ""},
	}
	for _, tc := range cases {
		got := normalizeGstURI(tc.in)
		if got != tc.want {
			t.Errorf("normalizeGstURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGstPlayerPlaybackLifecycleSeekVolumeAndEOS(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	// Interface assertions
	var _ Player = p
	var _ GaplessPlayer = p
	var _ SpectrumProvider = p
	var _ SpectrumAvailabilityProvider = p

	if _, ok := HasSpectrum(p); ok {
		t.Fatal("HasSpectrum(p) = true when spectrum disabled")
	}

	song := URLMusic{
		URL:  "https://example.com/track1.flac",
		Type: Flac,
		Song: structs.Song{Id: 101, Name: "Track 1", Duration: 3 * time.Minute},
	}
	p.Play(song)
	waitState(t, p.StateChan(), types.Playing)

	if fake.lastURI() != song.URL {
		t.Fatalf("lastURI = %q, want %q", fake.lastURI(), song.URL)
	}
	if p.CurMusic().Id != 101 {
		t.Fatalf("CurMusic().Id = %d, want 101", p.CurMusic().Id)
	}

	// Pause & Toggle
	p.Pause()
	waitState(t, p.StateChan(), types.Paused)
	if fake.lastState() != gstreamer.StatePaused {
		t.Fatalf("pipeline state = %v, want PAUSED", fake.lastState())
	}

	p.Toggle()
	waitState(t, p.StateChan(), types.Playing)
	if fake.lastState() != gstreamer.StatePlaying {
		t.Fatalf("pipeline state = %v, want PLAYING", fake.lastState())
	}

	// Seek & Position
	p.Seek(42 * time.Second)
	if got := p.PassedTime(); got != 42*time.Second {
		t.Fatalf("PassedTime() = %v, want 42s", got)
	}

	// Volume clamping
	p.SetVolume(150)
	if p.Volume() != 100 {
		t.Fatalf("Volume() = %d, want 100", p.Volume())
	}
	p.DownVolume()
	if p.Volume() != 95 {
		t.Fatalf("Volume() = %d, want 95", p.Volume())
	}
	p.SetVolume(-10)
	if p.Volume() != 0 {
		t.Fatalf("Volume() = %d, want 0", p.Volume())
	}
	p.UpVolume()
	if p.Volume() != 5 {
		t.Fatalf("Volume() = %d, want 5", p.Volume())
	}

	// EOS triggers Stopped so core.Player advances to next song.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventEOS}
	waitState(t, p.StateChan(), types.Stopped)
	if fake.lastState() != gstreamer.StateReady {
		t.Fatalf("pipeline state after EOS = %v, want READY", fake.lastState())
	}
}

func TestGstPlayerErrorAndBuffering(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	p.Play(URLMusic{
		URL:  "https://example.com/stream.mp3",
		Type: Mp3,
		Song: structs.Song{Id: 201, Name: "Stream", Duration: 2 * time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	// Buffering < 100 pauses the pipeline internally without changing player state.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventBuffering, BufferingPercent: 30}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fake.lastState() != gstreamer.StatePaused {
		time.Sleep(5 * time.Millisecond)
	}
	if fake.lastState() != gstreamer.StatePaused {
		t.Fatalf("expected pipeline paused during buffering, got %v", fake.lastState())
	}
	if p.State() != types.Playing {
		t.Fatalf("player state changed during buffering: %v", p.State())
	}

	// Buffering == 100 resumes pipeline.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventBuffering, BufferingPercent: 100}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fake.lastState() != gstreamer.StatePlaying {
		time.Sleep(5 * time.Millisecond)
	}
	if fake.lastState() != gstreamer.StatePlaying {
		t.Fatalf("expected pipeline resumed after buffering=100, got %v", fake.lastState())
	}

	// Error emits Interrupted and moves pipeline to NULL.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventError, ErrMessage: "network failure"}
	waitState(t, p.StateChan(), types.Interrupted)
	if fake.lastState() != gstreamer.StateNull {
		t.Fatalf("pipeline state after error = %v, want NULL", fake.lastState())
	}
}

func TestGstPlayerGaplessTransitionAndCancel(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	track1 := URLMusic{
		URL:  "https://example.com/track1.flac",
		Type: Flac,
		Song: structs.Song{Id: 301, Name: "One", Duration: time.Minute},
	}
	track2 := URLMusic{
		URL:  "/tmp/track 2.flac",
		Type: Flac,
		Song: structs.Song{Id: 302, Name: "Two", Duration: time.Minute},
	}

	p.Play(track1)
	waitState(t, p.StateChan(), types.Playing)

	// Preload then cancel should prevent URI switch on about-to-finish.
	p.Preload(track2)
	p.CancelPreload()
	fake.triggerAboutToFinish()
	if fake.lastURI() != track1.URL {
		t.Fatalf("CancelPreload did not stop URI switch: got %q", fake.lastURI())
	}

	// Preload and trigger gapless boundary.
	p.Preload(track2)
	fake.triggerAboutToFinish()
	if !strings.HasPrefix(fake.lastURI(), "file://") || !strings.Contains(fake.lastURI(), "track%202.flac") {
		t.Fatalf("unexpected gapless URI: %q", fake.lastURI())
	}

	// STREAM_START commits gapless transition and updates CurMusic.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventStreamStart}
	select {
	case tr := <-p.GaplessTransitionChan():
		if tr.Music.Id != 302 {
			t.Fatalf("transition song id = %d, want 302", tr.Music.Id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for GaplessTransition")
	}
	if p.CurMusic().Id != 302 {
		t.Fatalf("CurMusic().Id = %d, want 302", p.CurMusic().Id)
	}
}

func TestGstPlayerSpectrumPCMFeed(t *testing.T) {
	fake := newFakeGstPipeline(true)
	p := newGstPlayerWithPipeline(fake, true, 15*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	sp, ok := HasSpectrum(p)
	if !ok || sp == nil {
		t.Fatal("HasSpectrum(p) = false, want true")
	}

	p.Play(URLMusic{
		URL:  "https://example.com/sine.flac",
		Type: Flac,
		Song: structs.Song{Id: 401, Name: "Sine", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	const sampleRate = 48000.0
	const n = 1024
	l := make([]float32, n)
	r := make([]float32, n)
	for i := range n {
		v := float32(0.8 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
		l[i] = v
		r[i] = v
	}
	fake.pushPCM(sampleRate, l, r)

	deadline := time.Now().Add(time.Second)
	var maxLevel float64
	for time.Now().Before(deadline) {
		frame := sp.Spectrum()
		for _, v := range frame.Levels {
			if v > maxLevel {
				maxLevel = v
			}
		}
		if maxLevel > 0.05 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if maxLevel <= 0.05 {
		t.Fatalf("expected non-zero spectrum levels after PCM feed, got max=%v", maxLevel)
	}

	raw := sp.RawSamples(RawSampleFrame{})
	if raw.Count == 0 || raw.SampleRate != sampleRate {
		t.Fatalf("RawSamples() = {Count:%d, SampleRate:%v}, want non-zero at %v Hz", raw.Count, raw.SampleRate, sampleRate)
	}
}

type memStreamSource struct {
	*bytes.Reader
	size   int64
	closed bool
}

func newMemStreamSource(data []byte) *memStreamSource {
	return &memStreamSource{Reader: bytes.NewReader(data), size: int64(len(data))}
}

func (m *memStreamSource) Close() error   { m.closed = true; return nil }
func (m *memStreamSource) Size() int64    { return m.size }
func (m *memStreamSource) Seekable() bool { return true }

func TestGstPlayerAppSrcAutoFallbackAndExplicitMode(t *testing.T) {
	// Auto mode switches to appsrc when HTTP URI plugin (souphttpsrc) is missing.
	fake := newFakeGstPipeline(false)
	fake.httpURIAvail = false
	fake.appsrcAvail = true

	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	var openedURLs []string
	p.openSource = func(_ context.Context, rawURL string) (gstreamer.StreamSource, error) {
		openedURLs = append(openedURLs, rawURL)
		return newMemStreamSource([]byte("fake audio stream")), nil
	}

	p.Play(URLMusic{
		URL:  "https://example.com/song1.flac",
		Type: Flac,
		Song: structs.Song{Id: 501, Name: "AppSrc 1", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	fake.mu.Lock()
	appSrcCount := len(fake.appSources)
	uriCount := len(fake.uris)
	fake.mu.Unlock()
	if appSrcCount != 1 || uriCount != 0 || len(openedURLs) != 1 {
		t.Fatalf("auto fallback expected appsrc=1 uri=0 opened=1, got %d/%d/%d", appSrcCount, uriCount, len(openedURLs))
	}

	// Gapless preload in appsrc mode also feeds via SetAppSrc.
	next := URLMusic{
		URL:  "https://example.com/song2.flac",
		Type: Flac,
		Song: structs.Song{Id: 502, Name: "AppSrc 2", Duration: time.Minute},
	}
	p.Preload(next)
	fake.triggerAboutToFinish()
	fake.mu.Lock()
	appSrcCount = len(fake.appSources)
	fake.mu.Unlock()
	if appSrcCount != 2 {
		t.Fatalf("gapless appsrc count = %d, want 2", appSrcCount)
	}

	// Close must be idempotent.
	p.Close()
	p.Close()
}

func TestGstPlayerFlushesStaleBusMessagesOnTrackSwitch(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	p.Play(URLMusic{
		URL:  "https://example.com/a.mp3",
		Type: Mp3,
		Song: structs.Song{Id: 601, Name: "A", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	p.Play(URLMusic{
		URL:  "https://example.com/b.mp3",
		Type: Mp3,
		Song: structs.Song{Id: 602, Name: "B", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	fake.mu.Lock()
	flushes := fake.flushCount
	fake.mu.Unlock()
	if flushes < 2 {
		t.Fatalf("expected FlushBus called on each track start, got %d", flushes)
	}
	// Verify memStreamSource satisfies io.ReadSeekCloser.
	var _ io.ReadSeekCloser = newMemStreamSource(nil)
}

func TestGstPlayerCloseWakesBeforePipelineCloseAndResumeAfterStopReloads(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)

	// Resume before any track is loaded should stay Stopped.
	p.Resume()
	if p.State() != types.Stopped {
		t.Fatalf("State() = %v after Resume with no track, want Stopped", p.State())
	}

	song := URLMusic{
		URL:  "https://example.com/reload.flac",
		Type: Flac,
		Song: structs.Song{Id: 701, Name: "Reload", Duration: time.Minute},
	}
	p.Play(song)
	waitState(t, p.StateChan(), types.Playing)

	p.Stop()
	waitState(t, p.StateChan(), types.Stopped)

	// Toggle/Resume after Stop reloads the track cleanly.
	p.Toggle()
	waitState(t, p.StateChan(), types.Playing)
	fake.mu.Lock()
	uriCount := len(fake.uris)
	fake.mu.Unlock()
	if uriCount < 2 {
		t.Fatalf("expected URI reloaded on Resume after Stop, got %d loads", uriCount)
	}

	p.Close()
	fake.mu.Lock()
	wakes := fake.wakeupCount
	uaf := fake.pollAfterClose
	fake.mu.Unlock()
	if wakes == 0 {
		t.Fatal("expected Close() to call pipeline.Wakeup()")
	}
	if uaf {
		t.Fatal("PollBus was called after pipeline.Close()")
	}
}

func TestGstPlayerSpectrumVolumeCompensationAndCancelPreloadClosesSource(t *testing.T) {
	if got := SpectrumVolumeCompensationGain(0); got != 0 {
		t.Fatalf("gain(0) = %v, want 0", got)
	}
	if got := SpectrumVolumeCompensationGain(100); got != 1 {
		t.Fatalf("gain(100) = %v, want 1", got)
	}
	if got := SpectrumVolumeCompensationGain(20); got != 5 {
		t.Fatalf("gain(20) = %v, want 5", got)
	}
	if got := SpectrumVolumeCompensationGain(5); got != maxSpectrumCompensationGain {
		t.Fatalf("gain(5) = %v, want %v", got, maxSpectrumCompensationGain)
	}

	fake := newFakeGstPipeline(false)
	fake.httpURIAvail = false
	fake.appsrcAvail = true
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	preloaded := newMemStreamSource([]byte("preloaded"))
	p.openSource = func(_ context.Context, _ string) (gstreamer.StreamSource, error) {
		return preloaded, nil
	}
	p.Preload(URLMusic{
		URL:  "https://example.com/preloaded.flac",
		Type: Flac,
		Song: structs.Song{Id: 702, Name: "Preloaded", Duration: time.Minute},
	})
	p.CancelPreload()
	if !preloaded.closed {
		t.Fatal("CancelPreload() did not close pre-opened appsrc StreamSource")
	}
}

func TestGstPlayerExternalStateChangedSync(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	p.Play(URLMusic{
		URL:  "https://example.com/cork.flac",
		Type: Flac,
		Song: structs.Song{Id: 703, Name: "Cork", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	// External pipeline pause (e.g. desktop audio corking) updates state to Paused.
	fake.busCh <- gstreamer.BusEvent{
		Kind:         gstreamer.BusEventStateChanged,
		OldState:     gstreamer.StatePlaying,
		NewState:     gstreamer.StatePaused,
		PendingState: gstreamer.StateVoidPending,
		FromPipeline: true,
	}
	waitState(t, p.StateChan(), types.Paused)

	// External uncorking restores Playing because userPaused is false.
	fake.busCh <- gstreamer.BusEvent{
		Kind:         gstreamer.BusEventStateChanged,
		OldState:     gstreamer.StatePaused,
		NewState:     gstreamer.StatePlaying,
		PendingState: gstreamer.StateVoidPending,
		FromPipeline: true,
	}
	waitState(t, p.StateChan(), types.Playing)

	// External transition to READY syncs Stopped state.
	fake.busCh <- gstreamer.BusEvent{
		Kind:         gstreamer.BusEventStateChanged,
		OldState:     gstreamer.StatePlaying,
		NewState:     gstreamer.StateReady,
		PendingState: gstreamer.StateVoidPending,
		FromPipeline: true,
	}
	waitState(t, p.StateChan(), types.Stopped)
}

func TestGstPlayerBufferingDelayedStatePausedDoesNotFalsePause(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	p.Play(URLMusic{
		URL:  "https://example.com/buffer-race.flac",
		Type: Flac,
		Song: structs.Song{Id: 704, Name: "BufferRace", Duration: time.Minute},
	})
	waitState(t, p.StateChan(), types.Playing)

	// Buffering drops below 100% (pauses pipeline), then recovers to 100%
	// before the asynchronous StatePaused message arrives on the bus.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventBuffering, BufferingPercent: 25}
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventBuffering, BufferingPercent: 100}
	fake.busCh <- gstreamer.BusEvent{
		Kind:         gstreamer.BusEventStateChanged,
		OldState:     gstreamer.StatePlaying,
		NewState:     gstreamer.StatePaused,
		PendingState: gstreamer.StateVoidPending,
		FromPipeline: true,
	}

	// Give busLoop time to process all three events; player must remain Playing.
	select {
	case st := <-p.StateChan():
		t.Fatalf("unexpected state transition %v after delayed buffering StatePaused", st)
	case <-time.After(80 * time.Millisecond):
	}
	if p.State() != types.Playing {
		t.Fatalf("State() = %v, want Playing", p.State())
	}
}

func TestGstPlayerRepeatedTrackSwitches(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 15*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	for i := range 50 {
		p.Play(URLMusic{
			URL:  "https://example.com/soak.flac",
			Type: Flac,
			Song: structs.Song{Id: int64(1000 + i), Name: "Soak", Duration: time.Minute},
		})
		waitState(t, p.StateChan(), types.Playing)
	}
	if p.CurMusic().Id != 1049 {
		t.Fatalf("CurMusic().Id = %d, want 1049", p.CurMusic().Id)
	}
}

func TestGstPlayerSourceRetryRefreshesOnceAndHonorsDone(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()
	var _ SourceRetryPlayer = p

	bad := URLMusic{
		URL:  "https://example.com/expired.flac",
		Type: Flac,
		Song: structs.Song{Id: 951, Name: "Retry", Duration: time.Minute},
	}
	fresh := "https://example.com/fresh.mp3"
	var calls atomic.Int32
	p.PlayWithRetry(bad, nil, func() (string, SongType) {
		calls.Add(1)
		return fresh, Mp3
	})
	waitState(t, p.StateChan(), types.Playing)

	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventError, ErrMessage: "403 forbidden"}
	waitState(t, p.StateChan(), types.Buffering)
	waitState(t, p.StateChan(), types.Playing)

	if calls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", calls.Load())
	}
	if fake.lastURI() != fresh {
		t.Fatalf("lastURI = %q, want refreshed %q", fake.lastURI(), fresh)
	}
	if cur := p.CurMusic(); cur.URL != fresh || cur.Type != Mp3 || cur.Id != 951 {
		t.Fatalf("CurMusic() = %+v, want refreshed url with same song id", cur)
	}

	// One retry per logical track: a second error must end as Interrupted.
	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventError, ErrMessage: "403 forbidden"}
	waitState(t, p.StateChan(), types.Interrupted)
	if calls.Load() != 1 {
		t.Fatalf("refresh calls after second error = %d, want 1", calls.Load())
	}
}

func TestGstPlayerSourceRetryAbortsWhenRoomEnds(t *testing.T) {
	fake := newFakeGstPipeline(false)
	p := newGstPlayerWithPipeline(fake, false, 20*time.Millisecond, GstSourceModeAuto)
	defer p.Close()

	bad := URLMusic{
		URL:  "https://example.com/expired.flac",
		Type: Flac,
		Song: structs.Song{Id: 952, Name: "Room", Duration: time.Minute},
	}
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	p.PlayWithRetry(bad, done, func() (string, SongType) {
		close(started)
		<-release
		return "https://example.com/fresh.flac", Flac
	})
	waitState(t, p.StateChan(), types.Playing)

	fake.busCh <- gstreamer.BusEvent{Kind: gstreamer.BusEventError, ErrMessage: "network failure"}
	waitState(t, p.StateChan(), types.Buffering)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh callback was not started")
	}
	close(done)
	waitState(t, p.StateChan(), types.Interrupted)

	close(release)
	select {
	case st := <-p.StateChan():
		t.Fatalf("unexpected state after room ended: %v", st)
	case <-time.After(80 * time.Millisecond):
	}
	if p.CurMusic().URL != bad.URL {
		t.Fatalf("CurMusic().URL = %q, want original %q", p.CurMusic().URL, bad.URL)
	}
}
