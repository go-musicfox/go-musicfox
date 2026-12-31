package player

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/effects"
	"github.com/gopxl/beep/speaker"

	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

type stubBeepStream struct {
	mu       sync.Mutex
	pos      int
	length   int
	err      error
	closed   atomic.Bool
	closeCnt atomic.Int32
}

func (s *stubBeepStream) Stream(samples [][2]float64) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return 0, false
	}
	if s.pos >= s.length {
		return 0, false
	}
	n := len(samples)
	if rem := s.length - s.pos; n > rem {
		n = rem
	}
	for i := 0; i < n; i++ {
		samples[i] = [2]float64{0.1, -0.1}
	}
	s.pos += n
	return n, true
}

func (s *stubBeepStream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *stubBeepStream) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.length
}

func (s *stubBeepStream) Position() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pos
}

func (s *stubBeepStream) Seek(p int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p < 0 || p > s.length {
		return errors.New("seek out of range")
	}
	s.pos = p
	return nil
}

func (s *stubBeepStream) Close() error {
	s.closed.Store(true)
	s.closeCnt.Add(1)
	return nil
}

func newIdleBeepPlayer() *beepPlayer {
	p := &beepPlayer{
		ctrl:      &beep.Ctrl{},
		stateChan: make(chan types.State, 10),
	}
	p.state.Store(uint32(types.Stopped))
	return p
}

func newActiveTestBeepPlayer(stream *stubBeepStream) *beepPlayer {
	p := &beepPlayer{
		curMusic: URLMusic{
			Type: Mp3,
		},
		curStreamer:     stream,
		curFormat:       beep.Format{SampleRate: sampleRate, NumChannels: 2, Precision: 2},
		cacheDownloaded: true,
		ctrl:            &beep.Ctrl{},
		volume: &effects.Volume{
			Base:   2,
			Volume: -1,
			Silent: false,
		},
		timeChan:  make(chan time.Duration, 1),
		stateChan: make(chan types.State, 32),
		musicChan: make(chan URLMusic, 1),
		doneChan:  make(chan struct{}, 1),
		close:     make(chan struct{}),
		timer: timex.NewTimer(timex.Options{
			Duration:       time.Hour,
			TickerInternal: 50 * time.Millisecond,
			OnRun:          func(bool) {},
			OnPause:        func() {},
			OnDone:         func(bool) {},
			OnTick:         func() {},
		}),
	}
	p.ctrl.Streamer = beep.StreamerFunc(p.streamer)
	p.volume.Streamer = p.ctrl
	p.state.Store(uint32(types.Playing))
	return p
}

func TestBeepPlayerResumeBeforeFirstSongStaysStopped(t *testing.T) {
	p := newIdleBeepPlayer()

	// Remote-control Resume/Toggle can arrive before any song is decoded, when
	// the timer is still nil. It must not report Playing in that state.
	p.Resume()
	if got := p.State(); got != types.Stopped {
		t.Fatalf("state after resume without a song = %v, want Stopped", got)
	}

	// And the subsequent Pause/Stop must not dereference the nil timer.
	p.Pause()
	p.Stop()
	if got := p.State(); got != types.Stopped {
		t.Fatalf("state after pause/stop without a song = %v, want Stopped", got)
	}
}

func TestBeepPlayerPauseAndStopWithNilTimerDoNotPanic(t *testing.T) {
	p := newIdleBeepPlayer()
	p.state.Store(uint32(types.Playing))

	p.Pause()
	if got := p.State(); got != types.Paused {
		t.Fatalf("state after pause = %v, want Paused", got)
	}

	p.Stop()
	if got := p.State(); got != types.Stopped {
		t.Fatalf("state after stop = %v, want Stopped", got)
	}
}

func TestBeepPlayerCloseNoDeadlockWithSpeakerCallback(t *testing.T) {
	stream := &stubBeepStream{length: int(sampleRate) * 10}
	p := newActiveTestBeepPlayer(stream)
	closedCh := p.close

	speakerLocked := make(chan struct{})
	audioDone := make(chan struct{})
	closeDone := make(chan struct{})

	// Simulate oto's sampleReader.stream(): hold speaker's global mutex, then
	// invoke beepPlayer.streamer() right after Close() closes p.close.
	// On unpatched code, Close() holds p.l while closing p.close and then calls
	// speaker.Clear(), producing a deterministic AB-BA deadlock.
	go func() {
		defer close(audioDone)
		speaker.Lock()
		defer speaker.Unlock()
		close(speakerLocked)
		<-closedCh
		buf := make([][2]float64, 128)
		p.streamer(buf)
	}()

	<-speakerLocked
	go func() {
		defer close(closeDone)
		p.Close()
	}()

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()

	select {
	case <-closeDone:
	case <-deadline.C:
		t.Fatal("deadlock detected: beepPlayer.Close blocked against speaker callback")
	}
	select {
	case <-audioDone:
	case <-deadline.C:
		t.Fatal("deadlock detected: speaker callback blocked against beepPlayer.Close")
	}

	if !stream.closed.Load() {
		t.Fatal("expected current streamer to be closed after Close()")
	}
}

func TestBeepPlayerCloseWakesStreamerRetryWait(t *testing.T) {
	stream := &stubBeepStream{
		length: int(sampleRate),
		err:    errors.New("temporary read error"),
	}
	p := newActiveTestBeepPlayer(stream)
	p.cacheDownloaded = false

	audioDone := make(chan struct{})
	go func() {
		defer close(audioDone)
		speaker.Lock()
		defer speaker.Unlock()
		buf := make([][2]float64, 128)
		p.streamer(buf)
	}()

	// Wait until streamer() pauses playback and enters its 5-second retry wait.
	waitPaused := time.NewTimer(2 * time.Second)
	defer waitPaused.Stop()
	select {
	case st := <-p.stateChan:
		if st != types.Paused {
			t.Fatalf("expected Paused state before retry wait, got %v", st)
		}
	case <-waitPaused.C:
		t.Fatal("timed out waiting for streamer() to enter retry wait")
	}

	closeDone := make(chan struct{})
	go func() {
		defer close(closeDone)
		p.Close()
	}()

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	select {
	case <-closeDone:
	case <-deadline.C:
		t.Fatal("Close() did not complete promptly while streamer() was in retry wait")
	}
	select {
	case <-audioDone:
	case <-deadline.C:
		t.Fatal("streamer() did not exit promptly after Close()")
	}
}

func TestBeepPlayerCloseBeforeInitAndDoubleClose(t *testing.T) {
	p := newIdleBeepPlayer()
	p.volume = &effects.Volume{Base: 2}
	p.musicChan = make(chan URLMusic, 1)
	p.close = make(chan struct{})

	// Double Close() and concurrent Close() before any song or speaker.Init()
	// must be idempotent and never panic.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Close()
		}()
	}
	wg.Wait()
	p.Close()

	// Post-close control calls must remain safe no-ops.
	p.Play(URLMusic{Type: Mp3})
	p.Resume()
	p.Pause()
	p.Stop()
	p.Seek(time.Second)
	if got := p.State(); got != types.Stopped {
		t.Fatalf("state after Close() and controls = %v, want Stopped", got)
	}
}

func TestBeepPlayerConcurrentControlsAndCloseNoRace(t *testing.T) {
	stream := &stubBeepStream{length: int(sampleRate) * 600}
	p := newActiveTestBeepPlayer(stream)

	stopWorkers := make(chan struct{})
	var wg sync.WaitGroup

	// Drain stateChan as the UI loop does so Pause/Resume transitions do not
	// stall once the channel buffer fills up.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stopWorkers:
				return
			case <-p.stateChan:
			}
		}
	}()

	// Simulated oto audio thread holding speaker.mu across Volume -> Ctrl -> streamer.
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([][2]float64, 64)
		for {
			select {
			case <-stopWorkers:
				return
			default:
			}
			speaker.Lock()
			p.volume.Stream(buf)
			speaker.Unlock()
		}
	}()

	// Concurrent UI / remote-control operations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stopWorkers:
				return
			default:
			}
			switch i % 9 {
			case 0:
				p.Pause()
			case 1:
				p.Resume()
			case 2:
				p.Seek(time.Second)
			case 3:
				p.UpVolume()
			case 4:
				p.DownVolume()
			case 5:
				p.SetVolume(50)
			case 6:
				_ = p.Volume()
			case 7:
				_ = p.PassedTime()
			case 8:
				_ = p.PlayedTime()
				_ = p.CurMusic()
				_ = p.State()
			}
		}
	}()

	time.Sleep(25 * time.Millisecond)

	closeDone := make(chan struct{})
	go func() {
		defer close(closeDone)
		p.Close()
	}()

	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	select {
	case <-closeDone:
	case <-deadline.C:
		close(stopWorkers)
		t.Fatal("deadlock detected during concurrent controls + Close()")
	}

	close(stopWorkers)
	workersDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(workersDone)
	}()
	select {
	case <-workersDone:
	case <-deadline.C:
		t.Fatal("worker goroutines did not exit after Close()")
	}
}

func TestBeepPlayerClearSpeakerAndResetNoDeadlockWithCallback(t *testing.T) {
	stream := &stubBeepStream{length: int(sampleRate) * 600}
	p := newActiveTestBeepPlayer(stream)

	stopAudio := make(chan struct{})
	audioDone := make(chan struct{})
	go func() {
		defer close(audioDone)
		buf := make([][2]float64, 64)
		for {
			select {
			case <-stopAudio:
				return
			default:
			}
			speaker.Lock()
			p.volume.Stream(buf)
			speaker.Unlock()
		}
	}()

	resetDone := make(chan struct{})
	go func() {
		defer close(resetDone)
		for i := 0; i < 20; i++ {
			p.clearSpeaker()
			p.l.Lock()
			p.resetNoLock()
			p.curStreamer = &stubBeepStream{length: int(sampleRate) * 60}
			p.l.Unlock()
		}
	}()

	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	select {
	case <-resetDone:
	case <-deadline.C:
		close(stopAudio)
		t.Fatal("deadlock detected during clearSpeaker + resetNoLock against speaker callback")
	}

	close(stopAudio)
	select {
	case <-audioDone:
	case <-deadline.C:
		t.Fatal("audio goroutine did not exit")
	}
	p.Close()
}

func TestBeepPlayerClosedDoesNotInitOrArmSpeaker(t *testing.T) {
	stream := &stubBeepStream{length: int(sampleRate) * 10}
	p := newActiveTestBeepPlayer(stream)
	p.state.Store(uint32(types.Paused))

	p.Close()

	if p.initSpeaker() {
		t.Fatal("initSpeaker() returned true after Close()")
	}
	if p.playSpeaker() {
		t.Fatal("playSpeaker() returned true after Close()")
	}
	if got := p.State(); got != types.Stopped {
		t.Fatalf("state after post-close playSpeaker() = %v, want Stopped", got)
	}
}

func TestBeepPlayerDoneCallbackNoDeadlockWithClearSpeaker(t *testing.T) {
	stream := &stubBeepStream{length: 32}
	p := newActiveTestBeepPlayer(stream)
	p.ctrl.Streamer = beep.Seq(beep.StreamerFunc(p.streamer), beep.Callback(p.trackDoneCallback()))

	speakerLocked := make(chan struct{})
	clearStarted := make(chan struct{})
	audioDone := make(chan struct{})
	clearDone := make(chan struct{})

	// Simulate oto's sampleReader.stream(): hold speaker.mu while the track
	// reaches EOF and invokes beep.Callback(doneHandle) concurrently with a
	// track switch calling clearSpeakerForTrackSwitch().
	go func() {
		defer close(audioDone)
		speaker.Lock()
		defer speaker.Unlock()
		close(speakerLocked)
		<-clearStarted
		buf := make([][2]float64, 64)
		p.volume.Stream(buf)
	}()

	<-speakerLocked
	go func() {
		defer close(clearDone)
		close(clearStarted)
		p.clearSpeakerForTrackSwitch()
	}()

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	select {
	case <-clearDone:
	case <-deadline.C:
		t.Fatal("deadlock detected: clearSpeakerForTrackSwitch blocked against beep.Callback(doneHandle)")
	}
	select {
	case <-audioDone:
	case <-deadline.C:
		t.Fatal("deadlock detected: beep.Callback(doneHandle) blocked while holding speaker.mu")
	}

	// Any late EOF signal from the detached previous track must have been
	// drained so listen() does not spuriously Stop() the incoming track.
	select {
	case <-p.doneChan:
		t.Fatal("stale done signal was not drained after clearSpeakerForTrackSwitch")
	default:
	}

	// Repeated non-blocking EOF callbacks must also never block when doneChan
	// is already full, and a subsequent clearSpeakerForTrackSwitch drains it.
	cb := p.trackDoneCallback()
	cb()
	cb()
	p.clearSpeakerForTrackSwitch()
	select {
	case <-p.doneChan:
		t.Fatal("stale done signal remained in doneChan after clearSpeakerForTrackSwitch")
	default:
	}
	p.Close()
}
