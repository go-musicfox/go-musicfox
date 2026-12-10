package ui

import (
	"sync"
	"time"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const songChorusTitle = "副歌"

// chapterProgressCache owns only the active track. Results from an older
// request never replace a newer track, even after switching away and back.
// Episode and song IDs are tracked separately because their numeric spaces
// may overlap.
type chapterProgressCache struct {
	mu         sync.Mutex
	episode    int64
	songID     int64
	generation uint64
	chapters   []structs.PodcastChapter
	fetch      func(structs.Song) ([]structs.PodcastChapter, _struct.ResCode)
}

// progressChapters returns podcast chapters or the song's chorus cue.
func (n *Netease) progressChapters(song structs.Song) []structs.PodcastChapter {
	c := &n.chapterProgress
	c.mu.Lock()
	if c.episode == song.DjRadioEpisodeId && c.songID == song.Id {
		chapters := c.chapters
		c.mu.Unlock()
		return chapters
	}
	c.episode, c.songID = song.DjRadioEpisodeId, song.Id
	c.generation++
	generation := c.generation
	c.chapters = nil
	fetch := c.fetch
	c.mu.Unlock()
	if song.DjRadioEpisodeId <= 0 && song.Id <= 0 {
		return nil
	}
	if fetch == nil {
		fetch = fetchProgressChapters
	}
	go func() {
		chapters, code := fetch(song)
		if c.store(generation, chapters, code) && n.App != nil {
			n.Rerender(false)
		}
	}()
	return nil
}

func fetchProgressChapters(song structs.Song) ([]structs.PodcastChapter, _struct.ResCode) {
	if song.DjRadioEpisodeId > 0 {
		return ne.FetchPodcastChapters(song.DjRadioEpisodeId)
	}
	chorus, code := ne.FetchSongChorus(song.Id)
	if code != _struct.Success {
		return nil, code
	}
	return songChorusCues(chorus), _struct.Success
}

// songChorusCues marks the cue as marker-only: one interval has no
// surrounding chapter context, so the hover tooltip must stay empty.
func songChorusCues(chorus structs.SongChorus) []structs.PodcastChapter {
	if !chorus.Valid() {
		return nil
	}
	return []structs.PodcastChapter{{Title: songChorusTitle, Start: chorus.Start, HidePreview: true}}
}

func (c *chapterProgressCache) store(generation uint64, chapters []structs.PodcastChapter, code _struct.ResCode) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return false
	}
	if code == _struct.Success {
		c.chapters = chapters
	}
	return true
}

// seekChapter requires the cue's track to still be loaded, not just selected
// in the queue, and retains the cue's exact timestamp.
func (n *Netease) seekChapter(start time.Duration) bool {
	if n.player == nil || n.player.Player == nil || n.localPlaybackLocked() {
		return false
	}
	p := n.player
	music := p.CurMusic()
	song := p.CurSong()
	if song.Id <= 0 || music.Id != song.Id || music.DjRadioEpisodeId != song.DjRadioEpisodeId || music.Duration < time.Second || start < 0 || start >= music.Duration || (p.State() != types.Playing && p.State() != types.Paused) {
		return false
	}
	p.Seek(start)
	if p.State() == types.Paused {
		p.Resume()
		p.SyncPlayingInfo()
	}
	return true
}
