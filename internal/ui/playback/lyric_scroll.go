package playback

import (
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
)

const playbackLyricResumeDelay = 3 * time.Second

type playbackLyricScroll struct {
	anchor int
	songID int64
	until  time.Time
}

type playbackLyricResumeMsg struct {
	page     *Page
	deadline time.Time
}

func playbackLyricIndex(state lyric.State, passedMs int64) (index, size int) {
	size = len(state.Fragments)
	yrc := state.YRCEnabled && len(state.YRCLines) > 0
	if yrc {
		size = len(state.YRCLines)
	}
	index = sort.Search(size, func(i int) bool {
		if yrc {
			return state.YRCLines[i].StartTime > passedMs+state.OffsetMs
		}
		return state.Fragments[i].StartTimeMs > passedMs+state.OffsetMs
	}) - 1
	return index, size
}

func (p *Page) scrollLyrics(delta int, now time.Time) tea.Cmd {
	if !configs.AppConfig.Main.PlaybackPage.ShowLyrics || p.state == nil || p.lyrics.lyricService == nil || p.lyrics.lyricLines <= 0 {
		return nil
	}
	state := p.lyrics.lyricService.State()
	index, size := playbackLyricIndex(state, p.state.PassedTime().Milliseconds())
	if !state.IsRunning || size == 0 {
		return nil
	}
	songID := p.state.CurSong().Id
	anchor := max(0, index)
	if p.lyricScroll.songID == songID && now.Before(p.lyricScroll.until) {
		anchor = p.lyricScroll.anchor
	}
	deadline := now.Add(playbackLyricResumeDelay)
	p.lyricScroll = playbackLyricScroll{anchor: max(0, min(size-1, anchor+delta)), songID: songID, until: deadline}
	return tea.Tick(playbackLyricResumeDelay, func(time.Time) tea.Msg {
		return playbackLyricResumeMsg{page: p, deadline: deadline}
	})
}
