//go:build darwin

package player

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestRetrySourceURL(t *testing.T) {
	const target = "m801.music.126.net/a%2Fb.flac?token=A%2BB&x=%26"
	if got := retrySourceURL("http://" + target); got != "https://"+target {
		t.Fatalf("signed request target changed: %s", got)
	}
	for _, raw := range []string{"https://" + target, "http://m801.music.126.net:8080/audio", "http://music.126.net.example/song", "file:///local.mp3", ""} {
		if got := retrySourceURL(raw); got != raw {
			t.Errorf("unexpected rewrite %q -> %q", raw, got)
		}
	}
}

func TestAVPlayerFLACForbiddenStartup(t *testing.T) {
	if !runFLACTest(t) {
		return
	}
	p, path := newFLACPlayer(t)
	defer p.Close()
	var downloads, refreshes atomic.Int32
	started, canceled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" || r.Method != http.MethodGet || r.URL.Path == "/expired.flac" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.UserAgent(), "Go-http-client/") {
			downloads.Add(1)
		}
		switch r.URL.Path {
		case "/denied.flac":
			http.Error(w, "forbidden", http.StatusForbidden)
		case "/blocked.flac":
			close(started)
			<-r.Context().Done()
			close(canceled)
		default:
			http.ServeFile(w, r, path)
		}
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	start := func(path string, done <-chan struct{}) {
		p.PlayWithRetry(URLMusic{URL: server.URL + "/expired.flac", Type: Flac}, done, func() (string, SongType) {
			refreshes.Add(1)
			return server.URL + path, Flac
		})
		waitFLACState(t, p, types.Buffering)
	}
	start("/full.flac", nil)
	waitFLACState(t, p, types.Playing)
	checkFLACAudio(t, p, 0)
	p.Seek(47 * time.Second)
	checkFLACAudio(t, p, 47*time.Second)
	if downloads.Load() != 1 || refreshes.Load() != 1 {
		t.Fatalf("downloads=%d refreshes=%d", downloads.Load(), refreshes.Load())
	}
	start("/denied.flac", nil)
	waitFLACState(t, p, types.Interrupted)
	if downloads.Load() != 2 || refreshes.Load() != 2 {
		t.Fatalf("unexpected retry count: downloads=%d refreshes=%d", downloads.Load(), refreshes.Load())
	}
	done := make(chan struct{})
	start("/blocked.flac", done)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("fallback did not start")
	}
	close(done)
	waitFLACState(t, p, types.Interrupted)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("leaving the room did not cancel the download")
	}
}
