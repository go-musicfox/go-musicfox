package player

import (
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopxl/beep"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

func newIdleBeepPlayer() *beepPlayer {
	p := &beepPlayer{
		ctrl:      &beep.Ctrl{},
		stateChan: make(chan types.State, 10),
	}
	p.state.Store(uint32(types.Stopped))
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

type eofStreamer struct{ sampleSeekStreamer }

func (*eofStreamer) Err() error { return io.EOF }

func TestBeepCompletedCacheEOFSkipsBuffering(t *testing.T) {
	p := newIdleBeepPlayer()
	p.state.Store(uint32(types.Playing))
	p.curStreamer = &eofStreamer{}
	p.cacheDownloaded = true
	// Let a regression exit the retry wait immediately, after emitting Paused.
	p.close = make(chan struct{})
	close(p.close)

	if n, ok := p.streamer(make([][2]float64, 1)); n != 0 || ok {
		t.Fatalf("streamer = (%d, %v), want (0, false)", n, ok)
	}
	if p.State() == types.Paused {
		t.Fatal("final EOF entered the buffering retry loop")
	}
}

func TestBeepCacheFailureWakesSpeaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newIdleBeepPlayer()
		p.state.Store(uint32(types.Playing))
		p.curStreamer = &eofStreamer{}
		done := make(chan struct{})
		p.cacheDone = done
		returned := make(chan struct{})
		go func() {
			p.streamer(make([][2]float64, 1))
			close(returned)
		}()
		if state := <-p.stateChan; state != types.Paused {
			t.Fatalf("waiting for copy: %v", state)
		}
		start := time.Now()
		close(done)
		<-returned
		if elapsed := time.Since(start); elapsed != 0 {
			t.Fatalf("speaker held mixer lock for %v after failure", elapsed)
		}
	})
}
