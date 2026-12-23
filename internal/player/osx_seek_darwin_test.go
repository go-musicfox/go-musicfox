//go:build darwin

package player

import (
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestAVPlayerFLACSeek(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t)
	defer p.Close()

	playFLAC(t, p, (&url.URL{Scheme: "file", Path: path}).String())
	checkFLACAudio(t, p, 0)
	p.Seek(47 * time.Second)
	checkFLACAudio(t, p, 47*time.Second)
	p.Seek(17 * time.Second)
	checkFLACAudio(t, p, 17*time.Second)

	stream := playGatedFLAC(t, p, path, 1)
	checkFLACAudio(t, p, 0)
	select {
	case <-stream.started:
		t.Fatal("uncached sequential playback started a second download")
	default:
	}
	p.Seek(12 * time.Second)
	waitFLACState(t, p, types.Buffering)
	stream.waitDownload(t)
	p.Seek(47 * time.Second)
	if source, _, playing := nativeFLACItem(p); source != stream.url || playing {
		t.Fatalf("waiting for cache: native URL = %q, playing = %t", source, playing)
	}
	p.Pause()
	waitFLACState(t, p, types.Paused)
	close(stream.release)

	// PassedTime can already reflect the pending seek before the item changes.
	waitForFLAC(t, "paused local item at the last seek target", func() bool {
		source, pos, _ := nativeFLACItem(p)
		return strings.HasPrefix(source, "file://") && (pos-47*time.Second).Abs() < 250*time.Millisecond
	})
	if _, _, playing := nativeFLACItem(p); playing || p.State() != types.Paused {
		t.Fatalf("replacement resumed paused playback: playing = %t, state = %v", playing, p.State())
	}
	p.Resume()
	checkFLACAudio(t, p, 47*time.Second)
	p.Seek(17 * time.Second)
	checkFLACAudio(t, p, 17*time.Second)
	if got := p.CurMusic().URL; got != stream.url {
		t.Fatalf("seek changed the track URL to %q, want %q", got, stream.url)
	}
}

func TestAVPlayerFLACSeekTrackChange(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t)
	defer p.Close()

	old := playGatedFLAC(t, p, path, 1)
	p.Seek(47 * time.Second)
	waitFLACState(t, p, types.Buffering)
	old.waitDownload(t)
	next := playGatedFLAC(t, p, path, 0)
	select {
	case <-old.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("track change did not cancel the pending FLAC download")
	}
	checkFLACAudio(t, p, 0)
	select {
	case <-next.started:
		t.Fatal("track change started an unrequested download")
	default:
	}
}

func TestAVPlayerFLACSeekCacheEnabled(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t, track.WithCacheLimit(64))
	defer p.Close()
	next := playGatedFLAC(t, p, path, 1)
	next.waitDownload(t)
	close(next.release)
	waitForFLAC(t, "new track cache completion", func() bool {
		p.l.Lock()
		defer p.l.Unlock()
		return p.stream != nil && p.stream.path != ""
	})
	checkFLACAudio(t, p, 0)
	if source, _, _ := nativeFLACItem(p); source != next.url || p.CurMusic().URL != next.url {
		t.Fatalf("track replaced before seek: native URL = %q, track URL = %q, want %q", source, p.CurMusic().URL, next.url)
	}
	p.Seek(47 * time.Second)
	checkFLACAudio(t, p, 47*time.Second)
	if source, _, _ := nativeFLACItem(p); !strings.HasPrefix(source, "file://") {
		t.Fatalf("first seek did not switch to cached FLAC: %q", source)
	}
}

func TestAVPlayerFLACSeekCacheFailure(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t)
	defer p.Close()
	var failed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.UserAgent(), "Go-http-client/") {
			failed.Store(true)
			http.Error(w, "cache unavailable", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	playFLAC(t, p, server.URL+"/sweep.flac")
	checkFLACAudio(t, p, 0)
	if failed.Load() {
		t.Fatal("FLAC cache request preceded the first seek")
	}
	p.Seek(47 * time.Second)
	waitForFLAC(t, "cache failure", failed.Load)
	checkFLACAudio(t, p, 47*time.Second)
}

func TestAVPlayerFLACSeekBeforeStartup(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t)
	defer p.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	p.Play(URLMusic{URL: server.URL + "/sweep.flac", Type: Flac})
	p.Seek(47 * time.Second)
	checkFLACAudio(t, p, 47*time.Second)
	source, _, _ := nativeFLACItem(p)
	local, err := url.Parse(source)
	if err != nil || local.Scheme != "file" {
		t.Fatalf("early seek did not use a local file: %q", source)
	}
	p.Stop()
	if _, err := os.Stat(local.Path); !os.IsNotExist(err) {
		t.Fatalf("temporary audio not removed on stop: %v", err)
	}
}

func runFLACTest(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required to generate variable-bitrate FLAC")
	}
	return runAVPlayerTest(t)
}

func newFLACPlayer(t *testing.T, opts ...track.ManagerOption) (*osxPlayer, string) {
	t.Helper()
	// Left channel encodes playback time as a 300 + 40*t Hz sweep. The
	// right channel changes compressibility so byte-rate estimates fail.
	path := filepath.Join(t.TempDir(), "sweep.flac")
	const source = `aevalsrc=0.5*sin(2*PI*(300*t+20*t*t))|0.5*sin(n*n)*gt(t\,12):s=44100:d=60`
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", source, "-sample_fmt", "s16", path).CombinedOutput(); err != nil {
		t.Fatalf("generate FLAC: %v\n%s", err, out)
	}
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	p := NewOsxPlayer(track.NewManager(opts...))
	p.SetVolume(0)
	return p, path
}

type gatedFLAC struct {
	url      string
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
}

func (s gatedFLAC) waitDownload(t *testing.T) {
	t.Helper()
	select {
	case <-s.started:
	case <-time.After(2 * time.Second):
		t.Fatal("expected FLAC cache download did not start")
	}
}

func playGatedFLAC(t *testing.T, p *osxPlayer, path string, wantDownloads int32) *gatedFLAC {
	t.Helper()
	stream := &gatedFLAC{started: make(chan struct{}), release: make(chan struct{}), canceled: make(chan struct{})}
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Let AVFoundation stream freely, including native requests without a Range.
		if r.Method == http.MethodGet && r.Header.Get("Range") == "" && strings.HasPrefix(r.UserAgent(), "Go-http-client/") {
			if downloads.Add(1) == 1 {
				close(stream.started)
				select {
				case <-stream.release:
				case <-r.Context().Done():
					close(stream.canceled)
					return
				}
			}
		}
		http.ServeFile(w, r, path)
	}))
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
		n := downloads.Load()
		t.Logf("Go full-file GETs: %d", n)
		if n != wantDownloads {
			t.Errorf("%s: full-file requests = %d, want %d", stream.url, n, wantDownloads)
		}
	})
	stream.url = server.URL + "/sweep.flac"
	playFLAC(t, p, stream.url)
	return stream
}

func playFLAC(t *testing.T, p *osxPlayer, source string) {
	t.Helper()
	p.Play(URLMusic{URL: source, Type: Flac})
	waitFLACState(t, p, types.Buffering)
	waitFLACState(t, p, types.Playing)
}

func waitFLACState(t *testing.T, p *osxPlayer, want types.State) {
	t.Helper()
	select {
	case got := <-p.StateChan():
		if got != want {
			t.Fatalf("state = %v, want %v", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("waiting for %v, state = %v", want, p.State())
	}
}

func nativeFLACItem(p *osxPlayer) (source string, pos time.Duration, playing bool) {
	p.l.Lock()
	defer p.l.Unlock()
	core.Autorelease(func() {
		source = p.player.CurrentItem().Asset().URL().AbsoluteString().String()
		pos = cmTimeToDuration(p.player.CurrentTime())
		playing = p.player.IsPlaying()
	})
	return
}

func waitForFLAC(t *testing.T, what string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func checkFLACAudio(t *testing.T, p *osxPlayer, target time.Duration) {
	t.Helper()
	// Allow the audio tap to replace pre-seek samples before measuring.
	waitForFLAC(t, "playback after "+target.String(), func() bool {
		pos := p.PassedTime()
		return p.State() == types.Playing && pos >= target+300*time.Millisecond && pos < target+2*time.Second
	})
	pos := p.PassedTime()
	frame := p.RawSamples(RawSampleFrame{})
	if frame.Count < 2048 {
		t.Fatalf("seek %s, position %s, samples %d", target, pos, frame.Count)
	}
	crossings := 0
	for i := 1; i < frame.Count; i++ {
		if (frame.SamplesL[i-1] < 0) != (frame.SamplesL[i] < 0) {
			crossings++
		}
	}
	hz := float64(crossings) * frame.SampleRate / (2 * float64(frame.Count-1))
	audio := (hz - 300) / 40
	t.Logf("%s: target %s, player %s, decoded audio %.2fs", p.CurMusic().URL, target, pos, audio)
	if math.Abs(audio-pos.Seconds()) > 1 {
		t.Fatalf("decoded FLAC audio differs from player time by %.2fs", audio-pos.Seconds())
	}
}
