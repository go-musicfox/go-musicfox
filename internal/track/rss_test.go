package track

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestResolvePlayableSourceForRSSEpisode(t *testing.T) {
	var feedURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			_, _ = w.Write([]byte(`<rss version="2.0"><channel><title>Show</title>
<item><title>Episode</title><guid>ep-1</guid><enclosure url="/audio/ep.m4a" type="audio/mp4"/></item>
</channel></rss>`))
		case "/audio/ep.m4a":
			w.Header().Set("Content-Type", "audio/mp4")
			_, _ = w.Write([]byte("not really audio"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	feedURL = server.URL + "/feed.xml"

	dir := t.TempDir()
	manager := NewManager(
		WithCacher(&Cacher{}),
		WithDownloadDir(dir),
		WithDownloadLyricDir(dir),
		WithRSSClient(rss.NewClient()),
	)
	song := structs.Song{
		Id:   -42,
		Name: "Episode",
		RSS:  &structs.RSSRef{FeedURL: feedURL, GUID: "ep-1"},
	}
	source, err := manager.ResolvePlayableSource(context.Background(), song)
	if err != nil {
		t.Fatal(err)
	}
	if source.Type != SourceDirect {
		t.Fatalf("source type = %v", source.Type)
	}
	if source.Info == nil || source.Info.URL != server.URL+"/audio/ep.m4a" || source.Info.MusicType != "m4a" {
		t.Fatalf("unexpected source info: %+v", source.Info)
	}
}
