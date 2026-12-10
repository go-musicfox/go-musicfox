package structs

import (
	"net/url"
	"strings"
)

// NormalizePodcastCover repairs program metadata from older playlist snapshots.
// A nonempty default album image is not a usable episode cover.
func (s Song) NormalizePodcastCover() Song {
	if s.DjRadioEpisodeId != 0 {
		s.Album.PicUrl = podcastCoverURL(s.Album.PicUrl, s.DjRadio.PicUrl)
	}
	return s
}

func podcastCoverURL(candidates ...string) string {
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		u, err := url.Parse(candidate)
		if err == nil && (u.Hostname() == "music.126.net" || strings.HasSuffix(u.Hostname(), ".music.126.net")) &&
			strings.HasSuffix(u.Path, "/109951169484091680.jpg") {
			continue
		}
		return candidate
	}
	return ""
}
