package ui

import (
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestChapterProgressCacheSingleFlightAndSongSwitch(t *testing.T) {
	requests := make(chan int64, 3)
	results := make(chan []structs.PodcastChapter)
	n := &Netease{}
	n.chapterProgress.fetch = func(song structs.Song) ([]structs.PodcastChapter, _struct.ResCode) {
		id := song.DjRadioEpisodeId
		if id == 0 {
			id = song.Id
		}
		requests <- id
		return <-results, _struct.Success
	}
	first := structs.Song{Id: 1, DjRadioEpisodeId: 99}
	second := structs.Song{Id: 2, DjRadioEpisodeId: 100}
	n.progressChapters(first)
	select {
	case id := <-requests:
		if id != 99 {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("initial request not started")
	}
	for range 10 {
		n.progressChapters(first)
	}
	select {
	case id := <-requests:
		t.Fatalf("duplicate request %d", id)
	default:
	}
	n.progressChapters(second)
	select {
	case id := <-requests:
		if id != 100 {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("new episode not fetched")
	}
	// Leaving the episode clears cues immediately, even with requests pending.
	n.progressChapters(structs.Song{})
	if got := n.progressChapters(structs.Song{}); got != nil {
		t.Fatalf("music retained podcast cues=%v", got)
	}
	close(results)
}

func TestSongChorusCuesHidePreview(t *testing.T) {
	cues := songChorusCues(structs.SongChorus{Start: time.Minute, End: 2 * time.Minute})
	if len(cues) != 1 || cues[0].Title != songChorusTitle || cues[0].Start != time.Minute || !cues[0].HidePreview {
		t.Fatalf("cues = %+v", cues)
	}
	if cues := songChorusCues(structs.SongChorus{}); cues != nil {
		t.Fatalf("empty interval produced cues: %+v", cues)
	}
}

func TestChapterProgressSeparatesSongAndEpisodeKeys(t *testing.T) {
	requests := make(chan structs.Song, 2)
	n := &Netease{}
	n.chapterProgress.fetch = func(song structs.Song) ([]structs.PodcastChapter, _struct.ResCode) {
		requests <- song
		return nil, _struct.Success
	}
	podcast := structs.Song{Id: 7, DjRadioEpisodeId: 42}
	song := structs.Song{Id: 42}
	n.progressChapters(podcast)
	select {
	case got := <-requests:
		if got.Id != 7 || got.DjRadioEpisodeId != 42 {
			t.Fatalf("podcast request = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("podcast request not started")
	}
	n.progressChapters(song)
	select {
	case got := <-requests:
		if got.Id != 42 || got.DjRadioEpisodeId != 0 {
			t.Fatalf("song request = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("song request not started")
	}
}

func TestChapterProgressCacheRejectsStaleResults(t *testing.T) {
	n := &Netease{}
	n.chapterProgress.episode = 100
	n.chapterProgress.generation = 2
	cues := []structs.PodcastChapter{{Title: "current", Start: time.Minute}}
	if !n.chapterProgress.store(2, cues, _struct.Success) {
		t.Fatal("current result rejected")
	}
	if n.chapterProgress.store(1, []structs.PodcastChapter{{Title: "stale"}}, _struct.Success) {
		t.Fatal("stale result accepted")
	}
	if got := n.progressChapters(structs.Song{DjRadioEpisodeId: 100}); len(got) != 1 || got[0].Title != "current" {
		t.Fatalf("current cues overwritten: %v", got)
	}
	n.chapterProgress.generation = 3
	n.chapterProgress.chapters = nil
	n.chapterProgress.store(3, nil, _struct.NetworkError)
	if got := n.progressChapters(structs.Song{DjRadioEpisodeId: 100}); got != nil {
		t.Fatalf("failed fetch retained cues: %v", got)
	}
}

func TestChapterProgressSeekAllowsRegularSong(t *testing.T) {
	_, p, audio, remote := newChapterTestPage(t)
	song := structs.Song{Id: 42, Name: "歌曲", Duration: 4 * time.Minute}
	audio.music.Song = song
	p.netease.player.playlistManager = chapterTestQueue{song: song}
	start := 90 * time.Second
	if !p.netease.seekChapter(start) {
		t.Fatal("regular song cue rejected")
	}
	if audio.passed != start || audio.seeks != 1 || remote.seek != start {
		t.Fatalf("regular song seek engine=%+v remote=%+v", audio, remote)
	}
	audio.state = types.Paused
	if !p.netease.seekChapter(2 * time.Minute) {
		t.Fatal("paused regular song cue rejected")
	}
	if audio.state != types.Playing || audio.resumes != 1 {
		t.Fatalf("paused regular song did not resume: %+v", audio)
	}
}

func TestChapterProgressSeekValidatesLoadedEpisode(t *testing.T) {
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
			if got := p.netease.seekChapter(start); got != want {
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
