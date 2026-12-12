package rss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

// FetchResource downloads a transcript or chapters file.
func (c *Client) FetchResource(ctx context.Context, rawURL string) ([]byte, string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", fmt.Errorf("invalid RSS resource URL %q", rawURL)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, "", fmt.Errorf("invalid RSS resource URL %q", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", types.AppName+"/"+types.AppVersion)
	req.Header.Set("Accept", "text/plain, text/vtt, application/x-subrip, text/html, application/json, */*;q=0.8")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("resource request failed: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxFeedSize {
		return nil, "", fmt.Errorf("resource exceeds %d bytes", maxFeedSize)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// FormatTranscript converts a Podcasting 2.0 transcript file to Markdown text.
func FormatTranscript(data []byte, contentType, rawURL string) string {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(rawURL), "."))
	switch {
	case strings.Contains(mediaType, "json") || ext == "json":
		if text := jsonTranscript(data); text != "" {
			return text
		}
	case strings.Contains(mediaType, "html") || ext == "html" || ext == "htm":
		return htmlTranscript(data)
	case strings.Contains(mediaType, "vtt") || ext == "vtt":
		return cueTranscript(data)
	case strings.Contains(mediaType, "subrip") || ext == "srt":
		return cueTranscript(data)
	}
	return strings.TrimSpace(string(data))
}

func jsonTranscript(data []byte) string {
	var doc struct {
		Segments []struct {
			Speaker   string  `json:"speaker"`
			StartTime float64 `json:"startTime"`
			Body      string  `json:"body"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || len(doc.Segments) == 0 {
		return ""
	}
	var b strings.Builder
	for _, segment := range doc.Segments {
		if segment.Speaker != "" {
			fmt.Fprintf(&b, "%s: ", segment.Speaker)
		}
		b.WriteString(strings.TrimSpace(segment.Body))
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

func htmlTranscript(data []byte) string {
	tokenizer := xhtml.NewTokenizer(bytes.NewReader(data))
	var b strings.Builder
	for {
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			return strings.TrimSpace(b.String())
		case xhtml.TextToken:
			text := xhtml.UnescapeString(string(tokenizer.Text()))
			if strings.TrimSpace(text) == "" {
				continue
			}
			b.WriteString(text)
		case xhtml.StartTagToken, xhtml.EndTagToken:
			name, _ := tokenizer.TagName()
			switch string(name) {
			case "p", "div", "br", "li", "cite", "time", "h1", "h2", "h3", "h4", "tr":
				if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
					b.WriteString("\n")
				}
			}
		}
	}
}

func cueTranscript(data []byte) string {
	var b strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "WEBVTT") || strings.HasPrefix(trimmed, "NOTE") ||
			strings.Contains(trimmed, "-->") || isCueIndex(trimmed) {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(stripCaptionTags(trimmed))
	}
	return strings.TrimSpace(b.String())
}

func isCueIndex(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func stripCaptionTags(text string) string {
	var b strings.Builder
	inTag := false
	for _, r := range text {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(html.UnescapeString(b.String()))
}

// ParseChapters parses a Podcasting 2.0 JSON chapters file.
func ParseChapters(data []byte) ([]Chapter, error) {
	var doc struct {
		Chapters []struct {
			StartTime float64 `json:"startTime"`
			EndTime   float64 `json:"endTime"`
			Title     string  `json:"title"`
			Img       string  `json:"img"`
			URL       string  `json:"url"`
			TOC       *bool   `json:"toc"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Chapters == nil {
		return nil, errors.New("missing chapters")
	}
	chapters := make([]Chapter, 0, len(doc.Chapters))
	for _, item := range doc.Chapters {
		if item.TOC != nil && !*item.TOC {
			continue
		}
		chapters = append(chapters, Chapter{
			StartTime: item.StartTime,
			Title:     strings.TrimSpace(item.Title),
			URL:       strings.TrimSpace(item.URL),
			Image:     strings.TrimSpace(item.Img),
		})
	}
	return chapters, nil
}

// FormatChapterTime formats seconds as MM:SS or HH:MM:SS.
func FormatChapterTime(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	total := int(seconds)
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total%3600/60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// FormatChaptersMarkdown renders chapters as a readable Markdown list.
func FormatChaptersMarkdown(chapters []Chapter) string {
	var b strings.Builder
	for _, chapter := range chapters {
		fmt.Fprintf(&b, "- `%s` %s\n", FormatChapterTime(chapter.StartTime), strings.TrimSpace(chapter.Title))
	}
	if b.Len() == 0 {
		return "暂无章节信息"
	}
	return strings.TrimSpace(b.String())
}
