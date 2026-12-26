package ui

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func (p *Player) maybePreloadGapless(position time.Duration) {
	if !configs.AppConfig.Player.GaplessEnabled() {
		return
	}
	gapless, ok := p.Player.(player.GaplessPlayer)
	preloadSeconds := configs.AppConfig.Player.EffectiveGaplessPreloadSeconds()
	cur := p.CurMusic()
	if !ok || cur.Id == 0 || cur.Id != p.CurSong().Id || cur.Duration-position > time.Duration(preloadSeconds)*time.Second {
		return
	}

	// Bail out before inspecting the playlist: while a preload is in flight or
	// was already attempted for this song there is nothing to do. The time tick
	// fires every frame, so this check is on the hot path.
	p.gaplessMu.Lock()
	if p.gaplessLoading || p.gaplessTriedFor == cur.Id {
		p.gaplessMu.Unlock()
		return
	}
	p.gaplessMu.Unlock()

	next, ok := p.peekGaplessSong()
	if !ok {
		return
	}
	p.gaplessMu.Lock()
	if p.gaplessLoading || p.gaplessPending == next.Id || p.gaplessTriedFor == cur.Id {
		p.gaplessMu.Unlock()
		return
	}
	p.gaplessLoading = true
	p.gaplessTriedFor = cur.Id
	p.gaplessMu.Unlock()

	fromID := cur.Id
	errorx.Go(func() {
		url, musicType, err := p.getPlayInfo(next)
		p.gaplessMu.Lock()
		defer p.gaplessMu.Unlock()
		p.gaplessLoading = false
		if err != nil || url == "" || p.CurMusic().Id != fromID {
			return
		}
		gapless.Preload(player.URLMusic{URL: url, Song: next, Type: player.SongTypeForFormat(musicType)})
		p.gaplessPending = next.Id
	}, true)
}

func (p *Player) peekGaplessSong() (structs.Song, bool) {
	if p.netease != nil && p.netease.localPlaybackLocked() {
		return structs.Song{}, false
	}
	song, err := p.playlistManager.PeekNextSong()
	if err != nil {
		return structs.Song{}, false
	}
	return song, true
}

func (p *Player) commitGaplessTransition(transition player.GaplessTransition) {
	p.gaplessMu.Lock()
	if p.gaplessPending != transition.Music.Id || p.CurMusic().Id != transition.Music.Id {
		p.gaplessMu.Unlock()
		return
	}
	// The stream boundary can race with the normal Stopped notification. In
	// that case the playlist manager has already advanced to this song and the
	// transition event must only finalize gapless bookkeeping, not advance again.
	if current := p.CurSong(); current.Id == transition.Music.Id {
		p.gaplessPending = 0
		p.gaplessLoading = false
		p.gaplessTriedFor = 0
		p.gaplessMu.Unlock()
		p.adoptPreparedLoudness(transition.Music.Id)
		return
	}
	p.gaplessPending = 0
	p.gaplessLoading = false
	p.gaplessTriedFor = 0
	p.gaplessMu.Unlock()
	p.adoptPreparedLoudness(transition.Music.Id)

	song, err := p.playlistManager.NextSong(false)
	if err != nil || song.Id != transition.Music.Id {
		slog.Warn("gapless playlist transition mismatch", "error", err, "song", transition.Music.Id)
		return
	}
	p.reporter.ReportEnd(transition.PlayedTime)
	p.reporter.ReportStart(song)
	var lyricLoadID uint64
	if p.lyricService != nil {
		lyricLoadID = p.lyricService.BeginSong(song.Id)
	}
	p.LocatePlayingSong()
	if p.stateHandler != nil {
		p.updatePlayingInfo()
	}
	p.updateDesktopLyrics()
	p.recordPlaybackControl(keybindings.OpNext)
	if p.lyricService != nil {
		p.loadLyrics(song, lyricLoadID)
	}
	p.netease.Rerender(false)
	go notify.Notify(notify.NotifyContent{
		Title:     "正在播放: " + song.Name,
		Text:      fmt.Sprintf("%s - %s", song.ArtistName(), song.Album.Name),
		Icon:      app.AddResizeParamForPicUrl(song.PicUrl, 60),
		Url:       songWebURL(song),
		GroupId:   types.GroupID,
		SkipInApp: suppressNowPlayingToast(p.netease.WindowHeight()),
	})
}

func (p *Player) cancelGaplessPreload() {
	if gapless, ok := p.Player.(player.GaplessPlayer); ok {
		gapless.CancelPreload()
	}
	p.gaplessMu.Lock()
	p.gaplessPending = 0
	p.gaplessLoading = false
	p.gaplessTriedFor = 0
	p.gaplessMu.Unlock()
}
