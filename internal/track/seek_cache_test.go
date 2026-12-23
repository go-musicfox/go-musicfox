package track

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestCacherPutDoesNotBlockReadsOrClear(t *testing.T) {
	cache := &Cacher{musicDir: t.TempDir(), maxSize: -1}
	if err := cache.Put(structs.Song{Id: 1}, service.Lossless, "flac", strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}

	reader, writer := io.Pipe()
	defer writer.Close()
	written := make(chan error, 1)
	go func() {
		defer reader.Close()
		written <- cache.Put(structs.Song{Id: 2}, service.Lossless, "flac", reader)
	}()
	// The first write completes once Put has started reading the stream.
	if _, err := io.WriteString(writer, "second"); err != nil {
		t.Fatal(err)
	}
	ready := make(chan error, 1)
	go func() {
		if _, _, err := cache.GetPath(1, service.Lossless); err != nil {
			ready <- err
			return
		}
		if _, _, err := cache.GetPath(2, service.Lossless); !errors.Is(err, os.ErrNotExist) {
			ready <- errors.New("partial entry visible during download")
			return
		}
		ready <- cache.Clear()
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cache lookup or clear blocked on a streaming write")
	}
	_ = writer.Close()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	assertDirectoryEmpty(t, cache.musicDir)
}

func TestPrepareSeekFilePersistsAndReusesCompleteFile(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, "fLaC-audio")
	}))
	defer server.Close()
	m := newSeekManager(t, -1)
	song := structs.Song{Id: 1}
	path, release, err := m.PrepareSeekFile(t.Context(), song, server.URL, "flac")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	assertSeekAudio(t, path)
	release()
	assertSeekReleased(t, path)

	path, release, err = m.PrepareSeekFile(t.Context(), song, server.URL, "flac")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if requests.Load() != 1 {
		t.Fatalf("fetched %d times, want one download", requests.Load())
	}
	if err := m.ClearCache(); err != nil {
		t.Fatal(err)
	}
	assertDirectoryEmpty(t, m.cacher.musicDir)
	assertSeekAudio(t, path)
}

func TestPrepareSeekFileSurvivesPruning(t *testing.T) {
	m := newSeekManager(t, -1)
	song := structs.Song{Id: 1}
	if err := m.cacher.Put(song, service.Lossless, "flac", strings.NewReader("fLaC-audio")); err != nil {
		t.Fatal(err)
	}
	path, release, err := m.PrepareSeekFile(t.Context(), song, "", "flac")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	m.cacher.maxSize = 5
	if err := m.cacher.prune(); err != nil {
		t.Fatal(err)
	}
	assertDirectoryEmpty(t, m.cacher.musicDir)
	assertSeekAudio(t, path)
}

func TestPrepareSeekFileTemporaryOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "fLaC-audio")
	}))
	defer server.Close()
	for _, tc := range []struct {
		name  string
		song  structs.Song
		limit int64
	}{
		{"disabled", structs.Song{Id: 1}, 0},
		{"too large", structs.Song{Id: 1}, 5},
		{"unidentified", structs.Song{}, -1},
		{"negative ID", structs.Song{Id: -1}, -1},
		{"direct", structs.Song{Id: 1, DirectURL: server.URL}, -1},
		{"RSS", structs.Song{Id: 1, RSS: &structs.RSSRef{}}, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newSeekManager(t, tc.limit)
			path, release, err := m.PrepareSeekFile(t.Context(), tc.song, server.URL, "FLAC")
			if err != nil {
				t.Fatal(err)
			}
			if release == nil {
				t.Fatal("missing playback cleanup")
			}
			t.Cleanup(release)
			assertSeekAudio(t, path)
			assertDirectoryEmpty(t, m.cacher.musicDir)
			release()
			assertSeekReleased(t, path)
		})
	}
}

func TestPrepareSeekFileClearDuringFetch(t *testing.T) {
	m := newSeekManager(t, -1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := m.ClearCache(); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, "fLaC-audio")
	}))
	defer server.Close()
	path, release, err := m.PrepareSeekFile(t.Context(), structs.Song{Id: 1}, server.URL, "flac")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	assertSeekAudio(t, path)
	assertDirectoryEmpty(t, m.cacher.musicDir)
}

func TestPrepareSeekFileCleansUpCanceledAndTruncatedDownloads(t *testing.T) {
	m := newSeekManager(t, -1)
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "fLaC-")
		if r.URL.Path == "/cancel" {
			w.(http.Flusher).Flush()
			cancel()
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		ctx  context.Context
		path string
		want error
	}{
		{t.Context(), "/truncated", io.ErrUnexpectedEOF},
		{ctx, "/cancel", context.Canceled},
	} {
		_, _, err := m.PrepareSeekFile(tc.ctx, structs.Song{Id: 1}, server.URL+tc.path, "flac")
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: got %v, want %v", tc.path, err, tc.want)
		}
		assertDirectoryEmpty(t, dir)
		assertDirectoryEmpty(t, m.cacher.musicDir)
	}
}

func newSeekManager(t *testing.T, limit int64) *Manager {
	t.Helper()
	return &Manager{
		cacher:  &Cacher{musicDir: t.TempDir(), maxSize: limit},
		fetcher: NewFetcher(),
		quality: service.Lossless,
	}
}

func assertDirectoryEmpty(t *testing.T, dir string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty directory %s, got %v, err=%v", dir, entries, err)
	}
}

func assertSeekAudio(t *testing.T, path string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != "fLaC-audio" || filepath.Ext(path) != ".flac" {
		t.Fatalf("unexpected seek file %q: %q, err=%v", path, data, err)
	}
}

func assertSeekReleased(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("seek file still present after release: %s, err=%v", path, err)
	}
}
