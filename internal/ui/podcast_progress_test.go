package ui

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestPodcastProgressCacheSingleFlightAndSongSwitch(t *testing.T) {
	requests := make(chan int64, 3)
	results := make(chan []structs.PodcastChapter)
	n := &Netease{}
	n.podcastProgress.fetch = func(id int64) ([]structs.PodcastChapter, _struct.ResCode) {
		requests <- id
		return <-results, _struct.Success
	}
	first := structs.Song{Id: 1, DjRadioEpisodeId: 99}
	second := structs.Song{Id: 2, DjRadioEpisodeId: 100}
	n.podcastProgressChapters(first)
	select {
	case id := <-requests:
		if id != 99 {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("initial request not started")
	}
	for range 10 {
		n.podcastProgressChapters(first)
	}
	select {
	case id := <-requests:
		t.Fatalf("duplicate request %d", id)
	default:
	}
	n.podcastProgressChapters(second)
	select {
	case id := <-requests:
		if id != 100 {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("new episode not fetched")
	}
	// Leaving the episode clears cues immediately, even with requests pending.
	n.podcastProgressChapters(structs.Song{})
	if got := n.podcastProgressChapters(structs.Song{}); got != nil {
		t.Fatalf("music retained podcast cues=%v", got)
	}
	close(results)
}

func TestPodcastProgressCacheRejectsStaleResults(t *testing.T) {
	n := &Netease{}
	n.podcastProgress.episode = 100
	n.podcastProgress.generation = 2
	cues := []structs.PodcastChapter{{Title: "current", Start: time.Minute}}
	if !n.podcastProgress.store(2, cues, _struct.Success) {
		t.Fatal("current result rejected")
	}
	if n.podcastProgress.store(1, []structs.PodcastChapter{{Title: "stale"}}, _struct.Success) {
		t.Fatal("stale result accepted")
	}
	if got := n.podcastProgressChapters(structs.Song{DjRadioEpisodeId: 100}); len(got) != 1 || got[0].Title != "current" {
		t.Fatalf("current cues overwritten: %v", got)
	}
	n.podcastProgress.generation = 3
	n.podcastProgress.chapters = nil
	n.podcastProgress.store(3, nil, _struct.NetworkError)
	if got := n.podcastProgressChapters(structs.Song{DjRadioEpisodeId: 100}); got != nil {
		t.Fatalf("failed fetch retained cues: %v", got)
	}
}

func TestPodcastProgressSeekValidatesLoadedEpisode(t *testing.T) {
	for _, scenario := range []string{"playing", "paused", "wrong episode", "unknown duration", "negative", "past end", "stopped"} {
		t.Run(scenario, func(t *testing.T) {
			_, p, audio, remote := newChapterTestPage(t)
			start := 118 * time.Second
			switch scenario {
			case "paused":
				audio.state = types.Paused
			case "wrong episode":
				audio.music.DjRadioEpisodeId++
			case "unknown duration":
				audio.music.Duration = 0
			case "negative":
				start = -time.Second
			case "past end":
				start = audio.music.Duration
			case "stopped":
				audio.state = types.Stopped
			}
			want := scenario == "playing" || scenario == "paused"
			if got := p.netease.seekPodcastChapter(start); got != want {
				t.Fatalf("seek=%t want=%t", got, want)
			}
			if want {
				if audio.passed != start || audio.seeks != 1 || remote.seek != start {
					t.Fatalf("seek not exact: audio=%+v remote=%+v", audio, remote)
				}
				if audio.state != types.Playing {
					t.Fatal("paused chapter did not resume")
				}
			} else if audio.seeks != 0 {
				t.Fatal("invalid chapter moved playback")
			}
		})
	}
}
