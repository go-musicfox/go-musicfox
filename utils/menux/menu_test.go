package menux

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestPodcastSubtitleUsesPublicationDateWithoutChangingMusic(t *testing.T) {
	published := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.Local).UnixMilli()
	items := GetViewFromSongs([]structs.Song{
		{Id: 1, DjRadioEpisodeId: 2, PublishTime: published, Artists: []structs.Artist{{Name: "Host"}}},
		{Id: 3, PublishTime: published, Artists: []structs.Artist{{Name: "Artist"}}},
		{Id: 4, DjRadioEpisodeId: 5, Artists: []structs.Artist{{Name: "Host"}}},
	})
	for i, want := range []string{"2026-12-10", "Artist", "Host"} {
		if items[i].Subtitle != want {
			t.Errorf("subtitle %d = %q, want %q", i, items[i].Subtitle, want)
		}
	}
}
