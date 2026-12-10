package netease

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestFetchSongChorusOfficialInterval(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	body := `{"code":200,"chorus":[{"id":186016,"startTime":84498,"endTime":142301}],"data":[]}`
	http.DefaultTransport = chapterTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/eapi/song/chorus") {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	chorus, code := FetchSongChorus(186016)
	if code != _struct.Success || chorus.Start != 84498*time.Millisecond || chorus.End != 142301*time.Millisecond {
		t.Fatalf("chorus=%+v code=%v", chorus, code)
	}
	body = `{"code":200,"chorus":[],"data":[]}`
	if chorus, code := FetchSongChorus(186016); code != _struct.Success || chorus.Valid() {
		t.Fatalf("empty=%+v code=%v", chorus, code)
	}
	body = `{"code":301}`
	if _, code := FetchSongChorus(186016); code != _struct.NeedLogin {
		t.Fatalf("error code=%v", code)
	}
}
