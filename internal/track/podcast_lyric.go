package track

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

const podcastLyricUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// FetchPodcastLyric retrieves Netease's official timed transcript by program ID.
func (f *fetcher) FetchPodcastLyric(ctx context.Context, programID int64) (structs.LRCData, error) {
	svc := service.VoiceLyricService{Id: strconv.FormatInt(programID, 10)}
	code, response := svc.VoiceLyric()
	if code != http.StatusOK {
		return structs.LRCData{}, fmt.Errorf("podcast transcript API returned status %v", code)
	}
	lyricURL, err := jsonparser.GetString(response, "data", "lyricUrl")
	if err != nil || lyricURL == "" {
		return structs.LRCData{}, nil
	}
	return f.fetchPodcastTranscript(ctx, lyricURL)
}

func (f *fetcher) fetchPodcastTranscript(ctx context.Context, rawURL string) (structs.LRCData, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return structs.LRCData{}, err
	}
	if u.Scheme == "http" {
		u.Scheme = "https"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return structs.LRCData{}, err
	}
	// The official CDN rejects the Go client's default User-Agent (ua_acl.access).
	req.Header.Set("User-Agent", podcastLyricUserAgent)
	req.Header.Set("Referer", "https://music.163.com/")
	resp, err := f.httpClient.Do(req)
	if err != nil {
		return structs.LRCData{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return structs.LRCData{}, fmt.Errorf("podcast transcript CDN returned status %d", resp.StatusCode)
	}
	var transcript struct {
		Sentences []struct {
			Begin int64  `json:"beg"`
			Text  string `json:"name"`
		} `json:"sents"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&transcript); err != nil {
		return structs.LRCData{}, err
	}
	var lrc strings.Builder
	for _, sentence := range transcript.Sentences {
		if sentence.Begin < 0 || sentence.Text == "" {
			continue
		}
		fmt.Fprintf(&lrc, "[%02d:%02d.%03d]%s\n", sentence.Begin/60000, sentence.Begin/1000%60, sentence.Begin%1000, strings.ReplaceAll(strings.ReplaceAll(sentence.Text, "\r", " "), "\n", " "))
	}
	return structs.LRCData{Original: lrc.String()}, nil
}
