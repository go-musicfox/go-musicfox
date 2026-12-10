package structs

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PodcastChapter is an official program-description cue or a provider-defined
// timeline segment, not an inferred transcript section.
type PodcastChapter struct {
	Title string
	Start time.Duration
	// HidePreview suppresses the hover tooltip when the source provides a
	// marker but too little context to describe it.
	HidePreview bool
}

func ParsePodcastChapters(response []byte) ([]PodcastChapter, error) {
	var detail struct {
		Program struct {
			Description []struct {
				Content    string `json:"content"`
				TimeStamp  string `json:"timeStamp"`
				NestedData *struct {
					TextList []struct {
						Text string `json:"text"`
					} `json:"textList"`
				} `json:"nestedData"`
			} `json:"programDesc"`
		} `json:"program"`
	}
	if err := json.Unmarshal(response, &detail); err != nil {
		return nil, err
	}
	var chapters []PodcastChapter
	for _, block := range detail.Program.Description {
		start, ok := podcastChapterTime(block.TimeStamp)
		if !ok {
			continue
		}
		title := block.Content
		if title == "" && block.NestedData != nil {
			var text strings.Builder
			for _, part := range block.NestedData.TextList {
				text.WriteString(part.Text)
			}
			title = text.String()
		}
		title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(title), block.TimeStamp))
		if title == "" {
			continue
		}
		chapters = append(chapters, PodcastChapter{Title: title, Start: start})
	}
	sort.SliceStable(chapters, func(i, j int) bool { return chapters[i].Start < chapters[j].Start })
	return chapters, nil
}

func podcastChapterTime(value string) (time.Duration, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	var seconds int64
	for i, part := range parts {
		if part == "" {
			return 0, false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, false
			}
		}
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || (i > 0 && n >= 60) {
			return 0, false
		}
		// Bound the timestamp before multiplication to avoid duration overflow.
		maxSeconds := int64(1<<63-1) / int64(time.Second)
		if n > maxSeconds || seconds > (maxSeconds-n)/60 {
			return 0, false
		}
		seconds = seconds*60 + n
	}
	return time.Duration(seconds) * time.Second, true
}
