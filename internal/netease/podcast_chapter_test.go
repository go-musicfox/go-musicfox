package netease

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type chapterTransport func(*http.Request) (*http.Response, error)

func (f chapterTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetchPodcastChaptersOfficialDetail(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	body := `{"code":200,"program":{"programDesc":[{"content":"00:35 为什么要写注释","timeStamp":"00:35"}]}}`
	http.DefaultTransport = chapterTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/dj/program/detail") {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	chapters, code := FetchPodcastChapters(3734037247)
	if code != _struct.Success || len(chapters) != 1 || chapters[0].Start != 35*time.Second || chapters[0].Title != "为什么要写注释" {
		t.Fatalf("chapters=%+v code=%v", chapters, code)
	}
	body = `{"code":200,"program":{"programDesc":[]}}`
	if chapters, code := FetchPodcastChapters(3734037247); code != _struct.Success || len(chapters) != 0 {
		t.Fatalf("empty=%v code=%v", chapters, code)
	}
	body = `{"code":301}`
	if _, code := FetchPodcastChapters(3734037247); code != _struct.NeedLogin {
		t.Fatalf("error code=%v", code)
	}
}
