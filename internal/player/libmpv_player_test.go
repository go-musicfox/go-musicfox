package player

import (
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type fakeLibMpvInstance struct {
	mu       sync.Mutex
	commands [][]string
	paused   bool
	volume   float64
	timePos  float64
	closed   bool

	eventCh chan libmpv.Event
	closeCh chan struct{}
}

func newFakeLibMpvInstance() *fakeLibMpvInstance {
	return &fakeLibMpvInstance{
		volume:  100,
		eventCh: make(chan libmpv.Event, 16),
		closeCh: make(chan struct{}),
	}
}

func (f *fakeLibMpvInstance) Command(args ...string) error {
	f.mu.Lock()
	cp := append([]string(nil), args...)
	f.commands = append(f.commands, cp)
	if len(args) >= 2 && args[0] == "seek" {
		if secs, err := strconv.ParseFloat(args[1], 64); err == nil {
			f.timePos = secs
		}
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeLibMpvInstance) SetPropertyFlag(name string, value bool) error {
	f.mu.Lock()
	if name == "pause" {
		f.paused = value
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeLibMpvInstance) SetPropertyDouble(name string, value float64) error {
	f.mu.Lock()
	if name == "volume" {
		f.volume = value
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeLibMpvInstance) GetPropertyDouble(name string) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "time-pos" {
		return f.timePos, nil
	}
	return 0, errors.New("unknown property")
}

func (f *fakeLibMpvInstance) WaitEvent(timeout time.Duration) libmpv.Event {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-f.closeCh:
		return libmpv.Event{ID: libmpv.EventShutdown}
	case ev := <-f.eventCh:
		return ev
	case <-timer.C:
		return libmpv.Event{ID: libmpv.EventNone}
	}
}

func (f *fakeLibMpvInstance) Wakeup() {
	select {
	case f.eventCh <- libmpv.Event{ID: libmpv.EventNone}:
	default:
	}
}

func (f *fakeLibMpvInstance) Close() {
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		close(f.closeCh)
	}
	f.mu.Unlock()
}

func (f *fakeLibMpvInstance) lastCommand() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.commands) == 0 {
		return nil
	}
	return f.commands[len(f.commands)-1]
}

func TestLibMpvPlayerLifecycleSeekVolumeEOSAndError(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 20*time.Millisecond)
	defer p.Close()

	var _ Player = p
	var _ GaplessPlayer = p

	song := URLMusic{
		URL:  "https://example.com/lossless.flac",
		Type: Flac,
		Song: structs.Song{Id: 701, Name: "Lossless", Duration: 4 * time.Minute},
	}
	p.Play(song)
	waitState(t, p.StateChan(), types.Playing)

	cmd := fake.lastCommand()
	if len(cmd) != 3 || cmd[0] != "loadfile" || cmd[1] != song.URL || cmd[2] != "replace" {
		t.Fatalf("unexpected loadfile cmd: %v", cmd)
	}

	p.Pause()
	waitState(t, p.StateChan(), types.Paused)
	p.Toggle()
	waitState(t, p.StateChan(), types.Playing)

	p.Seek(35 * time.Second)
	if got := p.PassedTime(); got != 35*time.Second {
		t.Fatalf("PassedTime() = %v, want 35s", got)
	}

	p.SetVolume(120)
	if p.Volume() != 100 {
		t.Fatalf("Volume() = %d, want 100", p.Volume())
	}
	p.DownVolume()
	if p.Volume() != 95 {
		t.Fatalf("Volume() = %d, want 95", p.Volume())
	}
	p.SetVolume(-5)
	if p.Volume() != 0 {
		t.Fatalf("Volume() = %d, want 0", p.Volume())
	}
	p.UpVolume()
	if p.Volume() != 5 {
		t.Fatalf("Volume() = %d, want 5", p.Volume())
	}

	// EOF advances playback via Stopped.
	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonEOF}
	waitState(t, p.StateChan(), types.Stopped)

	// Playback error emits Interrupted.
	p.Play(song)
	waitState(t, p.StateChan(), types.Playing)
	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonError, EndError: -13, EndErrorString: "loading failed"}
	waitState(t, p.StateChan(), types.Interrupted)

	// Idempotent Close.
	p.Close()
	p.Close()
}

func TestLibMpvPlayerGaplessPreloadAndCancel(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 20*time.Millisecond)
	defer p.Close()

	track1 := URLMusic{
		URL:  "https://example.com/1.flac",
		Type: Flac,
		Song: structs.Song{Id: 801, Name: "Track 1", Duration: time.Minute},
	}
	track2 := URLMusic{
		URL:  "https://example.com/2.flac",
		Type: Flac,
		Song: structs.Song{Id: 802, Name: "Track 2", Duration: time.Minute},
	}

	p.Play(track1)
	waitState(t, p.StateChan(), types.Playing)

	p.Preload(track2)
	if cmd := fake.lastCommand(); len(cmd) != 3 || cmd[0] != "loadfile" || cmd[2] != "append" {
		t.Fatalf("Preload command = %v, want loadfile append", cmd)
	}
	p.CancelPreload()
	if cmd := fake.lastCommand(); len(cmd) != 1 || cmd[0] != "playlist-clear" {
		t.Fatalf("CancelPreload command = %v, want playlist-clear", cmd)
	}

	// A late EventFileLoaded for track1 before EOF must NOT prematurely commit track2.
	p.Preload(track2)
	fake.eventCh <- libmpv.Event{ID: libmpv.EventFileLoaded}
	select {
	case tr := <-p.GaplessTransitionChan():
		t.Fatalf("premature GaplessTransition before EOF: %+v", tr)
	case <-time.After(80 * time.Millisecond):
	}
	if p.CurMusic().Id != 801 {
		t.Fatalf("CurMusic().Id = %d before EOF, want 801", p.CurMusic().Id)
	}

	// Commit gapless transition across EOF -> FileLoaded.
	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonEOF}
	fake.eventCh <- libmpv.Event{ID: libmpv.EventFileLoaded}

	select {
	case tr := <-p.GaplessTransitionChan():
		if tr.Music.Id != 802 {
			t.Fatalf("transition id = %d, want 802", tr.Music.Id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for libmpv GaplessTransition")
	}
	if p.CurMusic().Id != 802 {
		t.Fatalf("CurMusic().Id = %d, want 802", p.CurMusic().Id)
	}

	// Stop() + Toggle() reloads track2 instead of unpausing an idle instance.
	p.Stop()
	waitState(t, p.StateChan(), types.Stopped)
	p.Toggle()
	waitState(t, p.StateChan(), types.Playing)
	if cmd := fake.lastCommand(); len(cmd) != 3 || cmd[0] != "loadfile" || cmd[1] != track2.URL || cmd[2] != "replace" {
		t.Fatalf("Resume after Stop cmd = %v, want loadfile replace %s", cmd, track2.URL)
	}
}

func TestLibMpvPlayerRepeatedPreloadClearsPreviousEntry(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 20*time.Millisecond)
	defer p.Close()

	track1 := URLMusic{URL: "https://example.com/1.flac", Type: Flac, Song: structs.Song{Id: 901, Name: "T1", Duration: time.Minute}}
	track2 := URLMusic{URL: "https://example.com/2.flac", Type: Flac, Song: structs.Song{Id: 902, Name: "T2", Duration: time.Minute}}
	track3 := URLMusic{URL: "https://example.com/3.flac", Type: Flac, Song: structs.Song{Id: 903, Name: "T3", Duration: time.Minute}}

	p.Play(track1)
	waitState(t, p.StateChan(), types.Playing)

	p.Preload(track2)
	p.Preload(track3)

	fake.mu.Lock()
	cmds := append([][]string(nil), fake.commands...)
	fake.mu.Unlock()

	if len(cmds) < 3 {
		t.Fatalf("expected playlist-clear before second append, got commands: %v", cmds)
	}
	prevCmd := cmds[len(cmds)-2]
	lastCmd := cmds[len(cmds)-1]
	if len(prevCmd) != 1 || prevCmd[0] != "playlist-clear" {
		t.Fatalf("command before second append = %v, want [playlist-clear]", prevCmd)
	}
	if len(lastCmd) != 3 || lastCmd[0] != "loadfile" || lastCmd[1] != track3.URL || lastCmd[2] != "append" {
		t.Fatalf("last command = %v, want [loadfile %s append]", lastCmd, track3.URL)
	}
}

func TestLibMpvPlayerSourceRetryRefreshesOnceAndHonorsDone(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 20*time.Millisecond)
	defer p.Close()
	var _ SourceRetryPlayer = p

	bad := URLMusic{
		URL:  "https://example.com/expired.flac",
		Type: Flac,
		Song: structs.Song{Id: 961, Name: "Retry", Duration: time.Minute},
	}
	fresh := "https://example.com/fresh.mp3"
	var calls atomic.Int32
	p.PlayWithRetry(bad, nil, func() (string, SongType) {
		calls.Add(1)
		return fresh, Mp3
	})
	waitState(t, p.StateChan(), types.Playing)

	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonError, EndError: -13, EndErrorString: "loading failed"}
	waitState(t, p.StateChan(), types.Buffering)
	waitState(t, p.StateChan(), types.Playing)

	if calls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", calls.Load())
	}
	if cmd := fake.lastCommand(); len(cmd) != 3 || cmd[0] != "loadfile" || cmd[1] != fresh || cmd[2] != "replace" {
		t.Fatalf("last command = %v, want loadfile %s replace", cmd, fresh)
	}
	if cur := p.CurMusic(); cur.URL != fresh || cur.Type != Mp3 || cur.Id != 961 {
		t.Fatalf("CurMusic() = %+v, want refreshed url with same song id", cur)
	}

	// One retry per logical track: a second error must end as Interrupted.
	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonError, EndError: -13}
	waitState(t, p.StateChan(), types.Interrupted)
	if calls.Load() != 1 {
		t.Fatalf("refresh calls after second error = %d, want 1", calls.Load())
	}
}

func TestLibMpvPlayerSourceRetryAbortsWhenRoomEnds(t *testing.T) {
	fake := newFakeLibMpvInstance()
	p := newLibMpvPlayerWithInstance(fake, 20*time.Millisecond)
	defer p.Close()

	bad := URLMusic{
		URL:  "https://example.com/expired.flac",
		Type: Flac,
		Song: structs.Song{Id: 962, Name: "Room", Duration: time.Minute},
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

	fake.eventCh <- libmpv.Event{ID: libmpv.EventEndFile, EndReason: libmpv.EndFileReasonError, EndError: -13}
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
