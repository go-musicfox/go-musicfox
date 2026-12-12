package rss

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
)

func TestParseRSSAndITunesExtensions(t *testing.T) {
	data := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
<channel>
<title>Example Show</title>
<link>/home</link>
<description>desc</description>
<itunes:image href="cover.jpg"/>
<item>
  <title>Episode One</title>
  <guid>ep-1</guid>
  <link>/episodes/1</link>
  <pubDate>Fri, 12 Dec 2026 10:00:00 GMT</pubDate>
  <itunes:duration>1:02:03</itunes:duration>
  <description>hello</description>
  <enclosure url="audio/ep1.mp3" type="audio/mpeg" length="123"/>
</item>
<item>
  <title>Episode Two</title>
  <enclosure url="https://cdn.example.com/ep2.m4a" type="audio/mp4"/>
</item>
</channel>
</rss>`
	feed, err := Parse([]byte(data), "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Example Show" || feed.Link != "https://example.com/home" || feed.Image != "https://example.com/cover.jpg" {
		t.Fatalf("unexpected feed metadata: %+v", feed)
	}
	if len(feed.Episodes) != 2 {
		t.Fatalf("episode count = %d", len(feed.Episodes))
	}
	ep := feed.Episodes[0]
	if ep.GUID != "ep-1" || ep.EnclosureURL != "https://example.com/audio/ep1.mp3" {
		t.Fatalf("unexpected episode: %+v", ep)
	}
	if ep.Link != "https://example.com/episodes/1" {
		t.Fatalf("episode link = %q", ep.Link)
	}
	if ep.Duration != time.Hour+2*time.Minute+3*time.Second {
		t.Fatalf("duration = %v", ep.Duration)
	}
	if ep.PublishedAt.IsZero() || ep.Image != "https://example.com/cover.jpg" {
		t.Fatalf("episode metadata = %+v", ep)
	}
	if ep.Format() != audioformat.MP3 {
		t.Fatalf("format = %q", ep.Format())
	}
	if feed.Episodes[1].GUID != "Episode Two" {
		t.Fatalf("missing guid fallback: %+v", feed.Episodes[1])
	}
	if feed.Episodes[1].Format() != audioformat.M4A {
		t.Fatalf("m4a format = %q", feed.Episodes[1].Format())
	}
}

func TestParseAtom(t *testing.T) {
	data := `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<title>Atom Show</title>
<link href="/" rel="alternate"/>
<entry>
  <title>Atom Episode</title>
  <id>atom-1</id>
  <published>2026-12-12T10:00:00Z</published>
  <link href="/episodes/atom-1" rel="alternate"/>
  <link href="audio/atom.mp3" rel="enclosure" type="audio/mpeg"/>
</entry>
</feed>`
	feed, err := Parse([]byte(data), "https://example.com/feed.atom")
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Atom Show" || feed.Link != "https://example.com/" {
		t.Fatalf("unexpected feed: %+v", feed)
	}
	if len(feed.Episodes) != 1 {
		t.Fatalf("episode count = %d", len(feed.Episodes))
	}
	ep := feed.Episodes[0]
	if ep.GUID != "atom-1" || ep.EnclosureURL != "https://example.com/audio/atom.mp3" || ep.Link != "https://example.com/episodes/atom-1" {
		t.Fatalf("unexpected atom episode: %+v", ep)
	}
	if ep.Format() != audioformat.MP3 {
		t.Fatalf("format = %q", ep.Format())
	}
}

func TestParseGBKFeed(t *testing.T) {
	source := `<?xml version="1.0" encoding="GBK"?>
<rss version="2.0"><channel><title>中文播客</title><item><title>第一集</title><enclosure url="ep.mp3" type="audio/mpeg"/></item></channel></rss>`
	data, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	feed, err := Parse(data, "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "中文播客" || len(feed.Episodes) != 1 || feed.Episodes[0].Title != "第一集" {
		t.Fatalf("GBK decode failed: %+v", feed)
	}
}

func TestParseMediaContentFallback(t *testing.T) {
	data := `<?xml version="1.0"?>
<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/"><channel><title>Media</title>
<item><title>Media Episode</title><media:content url="ep.flac" type="audio/flac" medium="audio"/></item>
</channel></rss>`
	feed, err := Parse([]byte(data), "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Episodes) != 1 || feed.Episodes[0].EnclosureURL != "https://example.com/ep.flac" {
		t.Fatalf("media fallback failed: %+v", feed)
	}
	if feed.Episodes[0].Format() != audioformat.FLAC {
		t.Fatalf("format = %q", feed.Episodes[0].Format())
	}
}

func TestEpisodeIDIsStableAndNegative(t *testing.T) {
	a := EpisodeID("https://example.com/feed.xml", "ep-1")
	b := EpisodeID("https://example.com/feed.xml", "ep-1")
	c := EpisodeID("https://example.com/feed.xml", "ep-2")
	if a != b || a >= 0 || c >= 0 || a == c {
		t.Fatalf("unexpected ids: %d %d %d", a, b, c)
	}
}

func TestClientCachesAndHandlesNotModified(t *testing.T) {
	var requests, conditional atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`<rss version="2.0"><channel><title>Cache</title><item><title>One</title><guid>1</guid><enclosure url="ep.mp3" type="audio/mpeg"/></item></channel></rss>`))
	}))
	defer server.Close()

	client := NewClient()
	client.CacheTTL = time.Hour
	feed, err := client.Fetch(context.Background(), server.URL, FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Cache" || len(feed.Episodes) != 1 {
		t.Fatalf("unexpected feed: %+v", feed)
	}
	if _, err := client.Fetch(context.Background(), server.URL, FetchOptions{}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatalf("cache miss count = %d", requests.Load())
	}
	if _, err := client.Fetch(context.Background(), server.URL, FetchOptions{Force: true, ETag: `"v1"`}); err != nil {
		t.Fatal(err)
	}
	if conditional.Load() != 1 {
		t.Fatalf("conditional requests = %d", conditional.Load())
	}

	// A new process only has the stored ETag. It must not send a conditional
	// request it cannot satisfy from a local cache.
	fresh := NewClient()
	fresh.CacheTTL = 0
	feed, err = fresh.Fetch(context.Background(), server.URL, FetchOptions{Force: true, ETag: `"v1"`})
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Cache" || conditional.Load() != 1 {
		t.Fatalf("fresh client should fetch fully: %+v conditional=%d", feed, conditional.Load())
	}
}

func TestParseDuration(t *testing.T) {
	tests := map[string]time.Duration{
		"":         0,
		"90":       90 * time.Second,
		"1:30":     90 * time.Second,
		"01:02:03": time.Hour + 2*time.Minute + 3*time.Second,
		"bad":      0,
	}
	for input, want := range tests {
		if got := ParseDuration(input); got != want {
			t.Errorf("ParseDuration(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestRootElementRejectsUnknownFeed(t *testing.T) {
	_, err := Parse([]byte(`<html><body></body></html>`), "https://example.com")
	if err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("expected unsupported feed error, got %v", err)
	}
}

func TestParseSkipsNonAudioItemsAndUsesAudioLink(t *testing.T) {
	data := []byte(`<rss version="2.0"><channel><title>Show</title>
<item><title>Page only</title><guid>page</guid><link>https://example.com/notes</link></item>
<item><title>Direct link</title><guid>direct</guid><link>https://cdn.example.com/audio.mp3</link></item>
</channel></rss>`)
	feed, err := Parse(data, "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Episodes) != 1 || feed.Episodes[0].GUID != "direct" {
		t.Fatalf("unexpected episodes: %+v", feed.Episodes)
	}
	if feed.Episodes[0].EnclosureURL != "https://cdn.example.com/audio.mp3" {
		t.Fatalf("audio link not used: %+v", feed.Episodes[0])
	}
}

func TestParseTranscriptsAndChapters(t *testing.T) {
	data := []byte(`<rss version="2.0" xmlns:podcast="https://podcastindex.org/namespace/1.0" xmlns:psc="http://podlove.org/simple-chapters">
<channel><title>Show</title><item><title>Episode</title><guid>ep</guid>
<enclosure url="https://cdn.example.com/ep.mp3" type="audio/mpeg"/>
<podcast:transcript url="transcript.vtt" type="text/vtt" language="en" rel="captions"/>
<podcast:chapters url="chapters.json" type="application/json+chapters"/>
<psc:chapters version="1.1"><psc:chapter start="00:00:05" title="Intro" href="https://example.com/intro"/></psc:chapters>
</item></channel></rss>`)
	feed, err := Parse(data, "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	ep := feed.Episodes[0]
	if len(ep.Transcripts) != 1 || ep.Transcripts[0].URL != "https://example.com/transcript.vtt" || ep.Transcripts[0].Rel != "captions" {
		t.Fatalf("unexpected transcripts: %+v", ep.Transcripts)
	}
	if ep.ChaptersURL != "https://example.com/chapters.json" || ep.ChaptersType != "application/json+chapters" {
		t.Fatalf("unexpected chapters: %+v", ep)
	}
	if len(ep.SimpleChapters) != 1 || ep.SimpleChapters[0].StartTime != 5 || ep.SimpleChapters[0].Title != "Intro" {
		t.Fatalf("unexpected simple chapters: %+v", ep.SimpleChapters)
	}
}

func TestFormatTranscriptAndChapters(t *testing.T) {
	vtt := []byte("WEBVTT\n\n00:00:00.000 --> 00:00:05.000\n<v John>Hello there.\n\n00:00:05.000 --> 00:00:10.000\nGeneral Kenobi.\n")
	if got := FormatTranscript(vtt, "text/vtt", "https://example.com/a.vtt"); got != "Hello there. General Kenobi." {
		t.Fatalf("unexpected VTT: %q", got)
	}
	html := []byte(`<cite>John:</cite><time>0:00</time><p>Hello <b>there</b>.</p>`)
	if got := FormatTranscript(html, "text/html", "https://example.com/a.html"); !strings.Contains(got, "Hello there.") {
		t.Fatalf("unexpected HTML: %q", got)
	}
	chapters, err := ParseChapters([]byte(`{"version":"1.2.0","chapters":[{"startTime":5,"title":"Intro"},{"startTime":65,"title":"Topic","toc":false},{"startTime":120,"title":"Outro"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].StartTime != 5 || chapters[1].Title != "Outro" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	if got := FormatChaptersMarkdown(chapters); !strings.Contains(got, "`00:05` Intro") {
		t.Fatalf("unexpected chapter markdown: %q", got)
	}
}
