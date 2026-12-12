// Package rss fetches and parses podcast RSS and Atom feeds.
package rss

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
)

// Feed is the normalized metadata and episode list of a podcast feed.
type Feed struct {
	URL          string
	Title        string
	Description  string
	Link         string
	Image        string
	ETag         string
	LastModified string
	FetchedAt    time.Time
	Episodes     []Episode
}

// Episode is one playable podcast item.
type Episode struct {
	GUID            string
	Title           string
	Description     string
	Link            string
	PublishedAt     time.Time
	Duration        time.Duration
	EnclosureURL    string
	EnclosureType   string
	EnclosureLength int64
	Image           string
	Transcripts     []Transcript
	ChaptersURL     string
	ChaptersType    string
	SimpleChapters  []Chapter
}

// Transcript links to an episode transcript or captions file.
type Transcript struct {
	URL      string
	Type     string
	Language string
	Rel      string
}

// Chapter is one chapter marker for an episode.
type Chapter struct {
	StartTime float64
	Title     string
	URL       string
	Image     string
}

// Format returns the canonical audio format of the enclosure.
func (e Episode) Format() string {
	return audioformat.Detect(e.EnclosureURL, e.EnclosureType)
}

// Episode returns the episode matching guid.
func (f Feed) Episode(guid string) (Episode, bool) {
	for _, ep := range f.Episodes {
		if ep.GUID == guid {
			return ep, true
		}
	}
	return Episode{}, false
}

// EpisodeID derives a stable negative song id from a feed URL and episode GUID.
// Negative ids keep RSS entries separate from Netease ids; RSS songs are
// identified by RSSRef in the playlist snapshot.
func EpisodeID(feedURL, guid string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(feedURL))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(guid))
	return int64(h.Sum64() | (uint64(1) << 63))
}

type rssDocument struct {
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Image       rssImage  `xml:"image"`
	ITunesImage rssImage  `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd image"`
	Items       []rssItem `xml:"item"`
}

type rssImage struct {
	URL  string `xml:"url"`
	Href string `xml:"href,attr"`
}

type rssTranscript struct {
	URL      string `xml:"url,attr"`
	Type     string `xml:"type,attr"`
	Language string `xml:"language,attr"`
	Rel      string `xml:"rel,attr"`
}

type rssChapters struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

type rssSimpleChapters struct {
	Chapters []rssSimpleChapter `xml:"chapter"`
}

type rssSimpleChapter struct {
	Start string `xml:"start,attr"`
	Title string `xml:"title,attr"`
	URL   string `xml:"href,attr"`
	Image string `xml:"image,attr"`
}

type rssItem struct {
	Title       string            `xml:"title"`
	GUID        string            `xml:"guid"`
	Link        string            `xml:"link"`
	PubDate     string            `xml:"pubDate"`
	Description string            `xml:"description"`
	Encoded     string            `xml:"encoded"`
	Duration    string            `xml:"duration"`
	Enclosure   rssEnclosure      `xml:"enclosure"`
	Media       rssMedia          `xml:"content"`
	Image       rssImage          `xml:"image"`
	Transcripts []rssTranscript   `xml:"transcript"`
	Chapters    rssChapters       `xml:"https://podcastindex.org/namespace/1.0 chapters"`
	Simple      rssSimpleChapters `xml:"http://podlove.org/simple-chapters chapters"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Type   string `xml:"type,attr"`
	Length string `xml:"length,attr"`
}

type rssMedia struct {
	URL    string `xml:"url,attr"`
	Type   string `xml:"type,attr"`
	Medium string `xml:"medium,attr"`
}

type atomDocument struct {
	Title   string      `xml:"title"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title       string            `xml:"title"`
	ID          string            `xml:"id"`
	Published   string            `xml:"published"`
	Updated     string            `xml:"updated"`
	Summary     string            `xml:"summary"`
	Content     string            `xml:"content"`
	Links       []atomLink        `xml:"link"`
	Enclosure   *atomLink         `xml:"enclosure"`
	Transcripts []rssTranscript   `xml:"transcript"`
	Chapters    rssChapters       `xml:"https://podcastindex.org/namespace/1.0 chapters"`
	Simple      rssSimpleChapters `xml:"http://podlove.org/simple-chapters chapters"`
}

type atomLink struct {
	Href  string `xml:"href,attr"`
	Rel   string `xml:"rel,attr"`
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
}

// Parse parses RSS 2.0 (with iTunes extensions) or Atom XML.
func Parse(data []byte, baseURL string) (Feed, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	root, err := rootElement(data)
	if err != nil {
		return Feed{}, err
	}
	switch strings.ToLower(root.Local) {
	case "rss":
		return parseRSS(data, baseURL)
	case "feed":
		return parseAtom(data, baseURL)
	default:
		return Feed{}, fmt.Errorf("unsupported feed root %q", root.Local)
	}
}

func rootElement(data []byte) (xml.Name, error) {
	dec := newDecoder(data)
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.Name{}, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start.Name, nil
		}
	}
}

func newDecoder(data []byte) *xml.Decoder {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		return charset.NewReaderLabel(label, r)
	}
	return dec
}

func parseRSS(data []byte, baseURL string) (Feed, error) {
	var doc rssDocument
	if err := newDecoder(data).Decode(&doc); err != nil {
		return Feed{}, err
	}
	channel := doc.Channel
	feed := Feed{
		Title:       strings.TrimSpace(channel.Title),
		Description: strings.TrimSpace(channel.Description),
		Link:        resolve(baseURL, strings.TrimSpace(channel.Link)),
		Image:       resolve(baseURL, imageURL(channel.ITunesImage, channel.Image)),
	}
	for _, item := range channel.Items {
		title := strings.TrimSpace(item.Title)
		pubDate := strings.TrimSpace(item.PubDate)
		link := resolve(baseURL, strings.TrimSpace(item.Link))
		enclosureURL := strings.TrimSpace(item.Enclosure.URL)
		enclosureType := strings.TrimSpace(item.Enclosure.Type)
		if enclosureURL == "" && isAudioMedia(item.Media) {
			enclosureURL = strings.TrimSpace(item.Media.URL)
			enclosureType = strings.TrimSpace(item.Media.Type)
		}
		enclosureURL = resolve(baseURL, enclosureURL)
		if enclosureURL == "" {
			if format := audioformat.FromURL(link); audioformat.IsKnown(format) {
				enclosureURL = link
			}
		}
		if enclosureURL == "" {
			continue
		}
		guid := strings.TrimSpace(item.GUID)
		if guid == "" {
			switch {
			case title != "" && pubDate != "":
				guid = title + "|" + pubDate
			case title != "":
				guid = title
			case pubDate != "":
				guid = pubDate
			default:
				guid = enclosureURL
			}
		}
		length, _ := strconv.ParseInt(strings.TrimSpace(item.Enclosure.Length), 10, 64)
		description := strings.TrimSpace(item.Description)
		if description == "" {
			description = strings.TrimSpace(item.Encoded)
		}
		feed.Episodes = append(feed.Episodes, Episode{
			GUID:            guid,
			Title:           title,
			Description:     description,
			Link:            link,
			PublishedAt:     parseTime(pubDate),
			Duration:        ParseDuration(item.Duration),
			EnclosureURL:    enclosureURL,
			EnclosureType:   enclosureType,
			EnclosureLength: length,
			Image:           resolve(baseURL, imageURL(item.Image, rssImage{URL: feed.Image})),
			Transcripts:     parseTranscripts(item.Transcripts, baseURL),
			ChaptersURL:     resolve(baseURL, strings.TrimSpace(item.Chapters.URL)),
			ChaptersType:    strings.TrimSpace(item.Chapters.Type),
			SimpleChapters:  parseSimpleChapters(item.Simple.Chapters),
		})
	}
	return feed, nil
}

func parseAtom(data []byte, baseURL string) (Feed, error) {
	var doc atomDocument
	if err := newDecoder(data).Decode(&doc); err != nil {
		return Feed{}, err
	}
	feed := Feed{
		Title: strings.TrimSpace(doc.Title),
		Link:  atomAlternateLink(doc.Links, baseURL),
	}
	for _, entry := range doc.Entries {
		enclosure := atomEnclosure(entry)
		link := atomAlternateLink(entry.Links, baseURL)
		enclosureURL := resolve(baseURL, enclosure.Href)
		if enclosureURL == "" {
			if format := audioformat.FromURL(link); audioformat.IsKnown(format) {
				enclosureURL = link
			}
		}
		if enclosureURL == "" {
			continue
		}
		guid := strings.TrimSpace(entry.ID)
		title := strings.TrimSpace(entry.Title)
		published := firstNonEmpty(entry.Published, entry.Updated)
		if guid == "" {
			switch {
			case title != "" && published != "":
				guid = title + "|" + published
			case title != "":
				guid = title
			case published != "":
				guid = published
			default:
				guid = enclosure.Href
			}
		}
		feed.Episodes = append(feed.Episodes, Episode{
			GUID:           guid,
			Title:          title,
			Description:    firstNonEmpty(entry.Summary, entry.Content),
			Link:           link,
			PublishedAt:    parseTime(published),
			EnclosureURL:   enclosureURL,
			EnclosureType:  strings.TrimSpace(enclosure.Type),
			Image:          feed.Image,
			Transcripts:    parseTranscripts(entry.Transcripts, baseURL),
			ChaptersURL:    resolve(baseURL, strings.TrimSpace(entry.Chapters.URL)),
			ChaptersType:   strings.TrimSpace(entry.Chapters.Type),
			SimpleChapters: parseSimpleChapters(entry.Simple.Chapters),
		})
	}
	return feed, nil
}

func atomEnclosure(entry atomEntry) atomLink {
	if entry.Enclosure != nil && entry.Enclosure.Href != "" {
		return *entry.Enclosure
	}
	for _, link := range entry.Links {
		if strings.EqualFold(link.Rel, "enclosure") {
			return link
		}
	}
	return atomLink{}
}

func atomAlternateLink(links []atomLink, baseURL string) string {
	for _, link := range links {
		if link.Rel == "" || strings.EqualFold(link.Rel, "alternate") {
			return resolve(baseURL, link.Href)
		}
	}
	return ""
}

func imageURL(images ...rssImage) string {
	for _, image := range images {
		if image.Href != "" {
			return strings.TrimSpace(image.Href)
		}
		if image.URL != "" {
			return strings.TrimSpace(image.URL)
		}
	}
	return ""
}

func parseTranscripts(items []rssTranscript, baseURL string) []Transcript {
	transcripts := make([]Transcript, 0, len(items))
	for _, item := range items {
		url := resolve(baseURL, strings.TrimSpace(item.URL))
		if url == "" {
			continue
		}
		transcripts = append(transcripts, Transcript{
			URL:      url,
			Type:     strings.TrimSpace(item.Type),
			Language: strings.TrimSpace(item.Language),
			Rel:      strings.TrimSpace(item.Rel),
		})
	}
	return transcripts
}

func parseSimpleChapters(items []rssSimpleChapter) []Chapter {
	chapters := make([]Chapter, 0, len(items))
	for _, item := range items {
		start := parseChapterStart(item.Start)
		if start < 0 {
			continue
		}
		chapters = append(chapters, Chapter{
			StartTime: start,
			Title:     strings.TrimSpace(item.Title),
			URL:       strings.TrimSpace(item.URL),
			Image:     strings.TrimSpace(item.Image),
		})
	}
	return chapters
}

func parseChapterStart(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return -1
	}
	if strings.Contains(raw, ":") {
		return ParseDuration(raw).Seconds()
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return -1
	}
	return value
}

func isAudioMedia(media rssMedia) bool {
	if media.URL == "" {
		return false
	}
	if strings.EqualFold(media.Medium, "audio") {
		return true
	}
	mime := strings.ToLower(media.Type)
	if mime != "" {
		return strings.HasPrefix(mime, "audio/") || strings.Contains(mime, "mpegurl")
	}
	return audioformat.IsKnown(audioformat.FromURL(media.URL))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func resolve(baseURL, ref string) string {
	if ref == "" {
		return ""
	}
	base, err := url.Parse(baseURL)
	if err != nil || !base.IsAbs() {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(r).String()
}

// ParseDuration accepts seconds, MM:SS, and HH:MM:SS.
func ParseDuration(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		return time.Duration(seconds * float64(time.Second))
	}
	parts := strings.Split(value, ":")
	var total float64
	for _, part := range parts {
		number, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return 0
		}
		total = total*60 + number
	}
	return time.Duration(total * float64(time.Second))
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2006-01-02T15:04:05Z0700",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func parseTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range timeLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}
