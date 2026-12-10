package ui

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestPodcastSongFavoritesDoNotReachPlaylistAPI(t *testing.T) {
	_, page, _, _ := newChapterTestPage(t)
	n := page.netease
	n.user = &structs.User{UserId: 1, MyLikePlaylistID: 2}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	requests := 0
	http.DefaultTransport = rankMenuTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":500}`)), Request: r}, nil
	})
	// If the resource guard is lost, this path contacts the song-playlist API.
	n.player.setNowPlayingLiked(true)
	n.player.setNowPlayingLiked(false)
	if got := likeSong(n, true, false); got != nil {
		t.Fatal("podcast started a song favorite operation")
	}
	n.user = nil
	if requests != 0 {
		t.Fatalf("podcast sent %d song favorite API requests", requests)
	}
	if got := likeSong(n, true, false); got != nil {
		t.Fatal("podcast song favorite shortcut opened login")
	}
}
