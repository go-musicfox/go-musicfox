package ui

import (
	"sync"
	"time"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// podcastProgressCache owns only the active episode. Results from an older
// request never replace a newer episode, even after switching away and back.
type podcastProgressCache struct {
	mu         sync.Mutex
	episode    int64
	generation uint64
	chapters   []structs.PodcastChapter
	fetch      func(int64) ([]structs.PodcastChapter, _struct.ResCode)
}

func (n *Netease) podcastProgressChapters(song structs.Song) []structs.PodcastChapter {
	c := &n.podcastProgress
	c.mu.Lock()
	if c.episode == song.DjRadioEpisodeId {
		chapters := c.chapters
		c.mu.Unlock()
		return chapters
	}
	c.episode = song.DjRadioEpisodeId
	c.generation++
	generation := c.generation
	c.chapters = nil
	fetch := c.fetch
	c.mu.Unlock()
	if song.DjRadioEpisodeId <= 0 {
		return nil
	}
	if fetch == nil {
		fetch = ne.FetchPodcastChapters
	}
	go func() {
		chapters, code := fetch(song.DjRadioEpisodeId)
		if c.store(generation, chapters, code) && n.App != nil {
			n.Rerender(false)
		}
	}()
	return nil
}

func (c *podcastProgressCache) store(generation uint64, chapters []structs.PodcastChapter, code _struct.ResCode) bool {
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

// seekPodcastChapter requires the chapter's episode to still be loaded, not
// just selected in the queue, and retains the chapter's exact timestamp.
func (n *Netease) seekPodcastChapter(start time.Duration) bool {
	if n.player == nil || n.player.Player == nil || n.localPlaybackLocked() {
		return false
	}
	p := n.player
	music := p.CurMusic()
	song := p.CurSong()
	if song.Id <= 0 || song.DjRadioEpisodeId <= 0 || music.Id != song.Id || music.DjRadioEpisodeId != song.DjRadioEpisodeId || music.Duration < time.Second || start < 0 || start >= music.Duration || (p.State() != types.Playing && p.State() != types.Paused) {
		return false
	}
	p.Seek(start)
	if p.State() == types.Paused {
		p.Resume()
		p.SyncPlayingInfo()
	}
	return true
}
