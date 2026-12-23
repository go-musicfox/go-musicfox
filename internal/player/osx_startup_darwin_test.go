//go:build darwin

package player

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	appruntime "github.com/go-musicfox/go-musicfox/internal/runtime"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

// AVFoundation delivers item status changes on the main run loop. Keep it
// and the process-wide notification observer isolated from other tests.
func TestMain(m *testing.M) {
	if os.Getenv("MUSICFOX_AVPLAYER_TEST") == "1" {
		appruntime.Run(func() { os.Exit(m.Run()) })
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func runAVPlayerTest(t *testing.T) bool {
	t.Helper()
	if os.Getenv("MUSICFOX_AVPLAYER_TEST") == "1" {
		return true
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=15s", "-test.v")
	cmd.Env = append(os.Environ(), "MUSICFOX_AVPLAYER_TEST=1", "MUSICFOX_ROOT="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native playback: %v\n%s", err, out)
	}
	t.Logf("%s", out)
	return false
}

func TestAVPlayerStartupRecovery(t *testing.T) {
	if !runAVPlayerTest(t) {
		return
	}
	configs.AppConfig = &configs.Config{}
	p := NewOsxPlayer(track.NewManager())
	defer p.Close()
	p.SetVolume(0)
	fixture, err := filepath.Abs("../../testdata/a.mp3")
	if err != nil {
		t.Fatal(err)
	}
	good := (&url.URL{Scheme: "file", Path: fixture}).String()
	bad := URLMusic{Song: structs.Song{Id: 1}, URL: good + ".missing"}
	wait := func(want types.State) {
		t.Helper()
		select {
		case got := <-p.StateChan():
			if got != want {
				t.Fatalf("state = %d, want %d", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("waiting for %d, state = %d", want, p.State())
		}
	}
	var calls atomic.Int32
	p.PlayWithRetry(bad, nil, func() (string, SongType) {
		calls.Add(1)
		return good, Mp3
	})
	wait(types.Buffering)
	wait(types.Playing)
	if calls.Load() != 1 || p.PassedTime() <= 0 || p.CurMusic().URL != good {
		t.Fatalf("clock did not start after refresh: retries=%d position=%s", calls.Load(), p.PassedTime())
	}
	p.PlayWithRetry(bad, nil, func() (string, SongType) {
		calls.Add(1)
		return bad.URL, Mp3
	})
	wait(types.Buffering)
	wait(types.Interrupted)
	if calls.Load() != 2 {
		t.Fatalf("expected exactly one retry per track, got %d", calls.Load())
	}

	// A preparation that never supplies an item must not read the old clock.
	p.l.Lock()
	p.timer = nil
	p.startup = &osxStartup{deadline: time.Now().Add(-time.Second), checking: true, refresh: func() (string, SongType) {
		calls.Add(1)
		return good, Mp3
	}}
	p.setState(types.Buffering)
	go p.watchStartup(p.startup)
	p.l.Unlock()
	wait(types.Buffering)
	wait(types.Playing)
	if calls.Load() != 3 || p.PassedTime() <= 0 {
		t.Fatal("stalled startup did not recover")
	}

	for _, action := range []string{"pause", "leave", "switch"} {
		started, release := make(chan struct{}), make(chan struct{})
		done := make(chan struct{})
		p.PlayWithRetry(bad, done, func() (string, SongType) {
			close(started)
			<-release
			return good, Mp3
		})
		wait(types.Buffering)
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: missing refresh", action)
		}
		switch action {
		case "pause":
			p.Pause()
			close(release)
			wait(types.Paused)
			p.Resume()
			wait(types.Buffering)
			wait(types.Playing)
		case "leave":
			close(done)
			close(release)
			wait(types.Interrupted)
		case "switch":
			p.Play(URLMusic{Song: structs.Song{Id: 2}, URL: good})
			close(release)
			wait(types.Buffering)
			wait(types.Playing)
			if p.CurMusic().Id != 2 || p.PassedTime() <= 0 {
				t.Fatal("previous retry replaced the new song")
			}
		}
	}
}
