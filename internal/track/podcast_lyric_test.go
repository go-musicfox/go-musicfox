package track

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestPodcastTranscriptUsesOfficialSentenceTiming(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), "Chrome/") || r.Referer() != "https://music.163.com/" {
			t.Errorf("missing CDN-required browser headers: %+v", r.Header)
		}
		io.WriteString(w, `{"duration":736391,"sents":[{"beg":8190,"end":11070,"name":"嗨，欢迎来到发条鸟的飞行日记。","sylls":[{"beg":8190,"name":"嗨"}]},{"beg":734002,"end":736391,"name":"下次\n再见"}]}`)
	}))
	defer server.Close()
	f := &fetcher{httpClient: server.Client()}
	got, err := f.fetchPodcastTranscript(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := "[00:08.190]嗨，欢迎来到发条鸟的飞行日记。\n[12:14.002]下次 再见\n"
	if got.Original != want {
		t.Fatalf("LRC = %q, want %q", got.Original, want)
	}
}

func TestPodcastTranscriptReportsCDNFailure(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	f := &fetcher{httpClient: server.Client()}
	if _, err := f.fetchPodcastTranscript(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("CDN error = %v", err)
	}
}

func TestPodcastTranscriptWithoutSentencesStaysEmpty(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"duration":0,"sents":[]}`)
	}))
	defer server.Close()
	f := &fetcher{httpClient: server.Client()}
	got, err := f.fetchPodcastTranscript(context.Background(), server.URL)
	if err != nil || got.Original != "" {
		t.Fatalf("absent transcript must not fabricate lyrics: %+v, %v", got, err)
	}
}

type concurrentPodcastFetcher struct {
	*lyricFetcherStub
	entered chan int64
	release chan struct{}
}

func (f *concurrentPodcastFetcher) FetchPodcastLyric(_ context.Context, id int64) (structs.LRCData, error) {
	f.entered <- id
	<-f.release
	return structs.LRCData{}, nil
}

func TestPodcastLyricRequestsDoNotShareDifferentProgramIDs(t *testing.T) {
	f := &concurrentPodcastFetcher{lyricFetcherStub: &lyricFetcherStub{}, entered: make(chan int64, 2), release: make(chan struct{})}
	m := &Manager{fetcher: f}
	done := make(chan struct{}, 2)
	for _, id := range []int64{1, 2} {
		go func() {
			_, _ = m.GetLyric(context.Background(), structs.Song{Id: 42, DjRadioEpisodeId: id})
			done <- struct{}{}
		}()
	}
	defer func() {
		close(f.release)
		for range 2 {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("podcast lyric waiter did not exit")
			}
		}
	}()
	seen := map[int64]bool{}
	for range 2 {
		select {
		case id := <-f.entered:
			seen[id] = true
		case <-time.After(time.Second):
			t.Fatal("different programs incorrectly shared a lyric request")
		}
	}
	if !seen[1] || !seen[2] {
		t.Fatalf("wrong programs requested: %+v", seen)
	}
}
