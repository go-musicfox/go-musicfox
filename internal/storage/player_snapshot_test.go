package storage

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestNewPlayerSnapshotFiltersDirectURLSongs(t *testing.T) {
	playlist := []structs.Song{
		{Id: 1, Name: "normal"},
		{Id: 2, Name: "live", DirectURL: "https://example.com/live.m3u8"},
		{Id: 3, Name: "difm", DirectURL: "https://example.com/track.mp3"},
		{Id: 4, Name: "normal2"},
		{Id: -99, Name: "rss", RSS: &structs.RSSRef{FeedURL: "https://example.com/feed.xml", GUID: "ep-1"}},
	}
	// Current item is the direct DIFM track at index 2.
	snapshot := NewPlayerSnapshot(2, playlist, time.Unix(1, 0))
	if len(snapshot.Playlist) != 3 {
		t.Fatalf("direct-URL songs must not be persisted: %+v", snapshot.Playlist)
	}
	if snapshot.Playlist[0].Id != 1 || snapshot.Playlist[1].Id != 4 || snapshot.Playlist[2].Id != -99 {
		t.Fatalf("unexpected persisted playlist: %+v", snapshot.Playlist)
	}
	if snapshot.Playlist[2].RSS == nil {
		t.Fatal("RSS metadata must survive snapshot creation")
	}
	if snapshot.CurSongIndex != 0 {
		t.Fatalf("filtered current item must clamp: %d", snapshot.CurSongIndex)
	}

	empty := NewPlayerSnapshot(0, playlist[1:3], time.Unix(1, 0))
	if len(empty.Playlist) != 0 || empty.CurSongIndex != 0 {
		t.Fatalf("all-direct playlist must persist empty: %+v", empty)
	}
}
