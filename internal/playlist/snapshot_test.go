package playlist

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestRestorePlaylistDropsTransientSongs(t *testing.T) {
	playlist := []structs.Song{
		{Id: 1, Name: "normal"},
		{Id: -131, Name: "live"},
		{Id: 3, Name: "direct", DirectURL: "https://example.com/track.mp3"},
		{Id: 4, Name: "normal2"},
		{Id: -991, Name: "rss", RSS: &structs.RSSRef{FeedURL: "https://example.com/feed.xml", GUID: "ep-1"}},
	}
	restored, cur := restorePlaylist(playlist, 3)
	if len(restored) != 3 || restored[0].Id != 1 || restored[1].Id != 4 || restored[2].Id != -991 {
		t.Fatalf("unexpected restored playlist: %+v", restored)
	}
	if cur != 1 {
		t.Fatalf("current index must follow its song: %d", cur)
	}

	restored, cur = restorePlaylist(playlist[1:3], 0)
	if len(restored) != 0 || cur != 0 {
		t.Fatalf("transient-only playlist must restore empty: %+v %d", restored, cur)
	}
}
