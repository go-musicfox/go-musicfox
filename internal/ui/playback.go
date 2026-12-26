package ui

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	coreplayback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

// playbackPage connects the standalone page to the application's private renderers and controls.
func (n *Netease) playbackPage(back model.Page) *playbackpage.Page {
	var cover playbackpage.Cover
	if n.coverRenderer != nil {
		cover = playbackCover{n.coverRenderer}
	}
	var activity *playbackpage.ControlActivity
	if n.player != nil {
		activity = &n.player.controlActivity
	}
	spectrum := &SpectrumRenderer{}
	spectrogram := &SpectrogramRenderer{nowFn: time.Now}
	var provider player.SpectrumProvider
	if n.player != nil {
		provider, _ = player.HasSpectrum(n.player.Player)
		spectrum.provider, spectrogram.provider = provider, provider
	}
	lyrics := NewLyricRenderer(n, n.lyricService, true)
	return playbackpage.New(playbackpage.Dependencies{
		State: n.player, Lyrics: n.lyricService, Spectrum: provider, Cover: cover,
		Visualizer: &playbackVisualizer{spectrum: spectrum, spectrogram: spectrogram},
		RenderLyrics: func(count int, passedMs int64) ([]string, []time.Duration) {
			return n.renderPlaybackLyricRows(lyrics, count, passedMs)
		},
		Control:     n.controlPlaybackPage,
		Seek:        n.seekPlaybackProgress,
		SeekLyric:   n.seekLyricLine,
		Chapters:    n.progressChapters,
		SeekChapter: n.seekChapter,
		Liked:       likelist.IsLikeSong,
		Activity:    activity,
		ToggleLike: func(songID int64) tea.Cmd {
			return func() tea.Msg {
				if n.user == nil || n.user.UserId == 0 {
					notify.Notify(notify.NotifyContent{
						Title: model.T(MsgPlaybackLikeNeedLogin),
						Level: notify.ToastWarning,
					})
					return nil
				}
				if n.player != nil {
					n.player.toggleLikeNowPlaying(songID)
				}
				return nil
			}
		},
		Room: func() (together.RoomSnapshot, bool) {
			if n.together == nil {
				return together.RoomSnapshot{}, false
			}
			return n.together.RoomSummary()
		},
		OpenRoom: func() model.Page {
			return n.newTogetherRoomPage(true)
		},
		OpenChat: func() model.Page {
			page := n.newTogetherRoomPage(true)
			if page.chat == nil {
				return nil
			}
			page.chatOpen = true
			return page
		},
		RequestSkip:    n.togetherSkipCmd,
		PlaybackLocked: n.localPlaybackLocked,
		OnCollapse:     func() { n.restartPlaybackIdle(back) },
		CellSize:       func() (int, int) { return n.terminalCellWidth, n.terminalCellHeight },
		SetCellSize:    func(width, height int) { n.terminalCellWidth, n.terminalCellHeight = width, height },
		WindowSize:     func() (int, int) { return n.WindowWidth(), n.WindowHeight() },
	}, back)
}

// renderPlaybackLyricRows renders the playback lyric viewport together with
// one seek target per row so the page can place its hover play button.
func (n *Netease) renderPlaybackLyricRows(lyrics *LyricRenderer, count int, passedMs int64) ([]string, []time.Duration) {
	if cap(lyrics.lyrics) < count {
		lyrics.lyrics = make([]string, count)
	} else {
		lyrics.lyrics = lyrics.lyrics[:count]
		clear(lyrics.lyrics)
	}
	if cap(lyrics.lineTargets) < count {
		lyrics.lineTargets = make([]time.Duration, count)
	} else {
		lyrics.lineTargets = lyrics.lineTargets[:count]
	}
	for i := range lyrics.lineTargets {
		lyrics.lineTargets[i] = -1
	}
	lyrics.lyricLines = count
	lyrics.SetCurrentTime(passedMs)
	if n.lyricService == nil {
		return lyrics.lyrics, lyrics.lineTargets
	}
	state := n.lyricService.State()
	center := (count - 1) / 2
	switch {
	case state.IsRunning && state.YRCEnabled && len(state.YRCLines) > 0:
		state.YRCLineIndex = max(0, min(state.YRCLineIndex, len(state.YRCLines)-1))
		lyrics.prepareYRCLines(state, center)
	case state.IsRunning && len(state.Fragments) > 0:
		state.CurrentIndex = max(0, min(state.CurrentIndex, len(state.Fragments)-1))
		lyrics.renderLRCWithMode(state, center, passedMs)
	default:
		lyrics.lyrics[center] = n.StyleSet().Muted.Render("暂无歌词")
	}
	return lyrics.lyrics, lyrics.lineTargets
}

type playbackCover struct{ renderer *CoverRenderer }

func (c playbackCover) Available() bool { return c.renderer.isAvailable() }
func (c playbackCover) ClearDisplayed() { c.renderer.ClearDisplayed() }
func (c playbackCover) HideIfVisible()  { c.renderer.hideIfVisible() }
func (c playbackCover) ViewAt(a *model.App, col, row, cols, rows int) {
	c.renderer.viewAt(a, col, row, cols, rows)
}

type playbackVisualizer struct {
	spectrum    *SpectrumRenderer
	spectrogram *SpectrogramRenderer
}

func (v *playbackVisualizer) SetPalette(start, end color.Color) {
	v.spectrum.setPalette(start, end)
	r := v.spectrogram
	if !coreplayback.SameColor(r.paletteStart, start) || !coreplayback.SameColor(r.paletteEnd, end) {
		r.paletteStart, r.paletteEnd = start, end
		r.rampLastW = -1
	}
}
func (v *playbackVisualizer) RenderSpectrum(frame player.SpectrumFrame, width, height int) string {
	return v.spectrum.render(frame, width, height)
}
func (v *playbackVisualizer) Ramp(width int) []color.Color { return v.spectrum.ramp(width) }
func (v *playbackVisualizer) RenderSpectrogram(frame player.SpectrumFrame, width, height int, now time.Time, interval time.Duration, paused bool) string {
	r := v.spectrogram
	if len(r.history) != height || len(r.history[0]) != width {
		r.history = make([][]byte, height)
		for row := range r.history {
			r.history[row] = make([]byte, width)
		}
		r.lastViewTime = time.Time{}
		r.scrollFrac = 0
	}
	elapsed := interval
	if !r.lastViewTime.IsZero() {
		elapsed = now.Sub(r.lastViewTime)
	}
	if paused {
		elapsed = 0
	}
	r.lastViewTime = now
	speed := min(width, max(1, configs.AppConfig.Main.Visualizer.EffectiveSpectrogramSpeed()))
	cols := r.advanceScroll(elapsed, interval, speed, width)
	r.scrollAndDraw(frame, height, width, cols)
	return strings.TrimPrefix(r.render(width, height), strings.Repeat("\n", SpectrumVerticalPadding))
}

func (n *Netease) controlPlaybackPage(op keybindings.OperateType) {
	if n.player == nil {
		return
	}
	switch op {
	case keybindings.OpPlayOrToggle, keybindings.OpToggle, keybindings.OpPrevious, keybindings.OpNext, keybindings.OpSeekBackward5s, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward10s, keybindings.OpSeekForward5s, keybindings.OpSeekForward10s, keybindings.OpSwitchPlayMode:
		if n.blockLocalPlayback() {
			return
		}
	case keybindings.OpVolumeDown, keybindings.OpVolumeUp:
	default:
		return
	}
	p := n.player
	switch op {
	case keybindings.OpPlayOrToggle, keybindings.OpToggle:
		p.toggleOrStart()
	case keybindings.OpPrevious:
		p.PreviousSong(true)
	case keybindings.OpNext:
		p.NextSong(true)
	case keybindings.OpSeekBackward5s:
		p.seekBy(op, -5*time.Second)
	case keybindings.OpSeekBackward1s:
		p.seekBy(op, -time.Second)
	case keybindings.OpSeekBackward10s:
		p.seekBy(op, -10*time.Second)
	case keybindings.OpSeekForward5s:
		p.seekBy(op, 5*time.Second)
	case keybindings.OpSeekForward10s:
		p.seekBy(op, 10*time.Second)
	case keybindings.OpVolumeDown:
		p.DownVolume()
	case keybindings.OpVolumeUp:
		p.UpVolume()
	case keybindings.OpSwitchPlayMode:
		p.SwitchMode()
	}
}

// seekPlaybackProgress keeps both progress bars on the same whole-second seek
// contract and resumes paused playback after a successful pointer seek.
func (n *Netease) seekPlaybackProgress(offset, width int) bool {
	if width <= 0 || offset < 0 || offset >= width || n.player == nil || n.player.Player == nil {
		return false
	}
	if n.blockLocalPlayback() {
		return false
	}
	p := n.player
	music := p.CurMusic()
	if music.Id == 0 || music.Duration < time.Second {
		return false
	}
	seconds := time.Duration(float64(offset) * music.Duration.Seconds() / float64(width))
	p.Seek(seconds * time.Second)
	if p.State() != types.Playing {
		p.Resume()
	}
	return true
}

// seekLyricLine jumps to a lyric line's timestamp and resumes paused playback.
func (n *Netease) seekLyricLine(target time.Duration) bool {
	if n.player == nil || n.player.Player == nil {
		return false
	}
	if n.blockLocalPlayback() {
		return false
	}
	p := n.player
	song := p.CurSong()
	music := p.CurMusic()
	if song.Id == 0 || music.Id != song.Id || music.Duration < time.Second {
		return false
	}
	if target < 0 {
		target = 0
	}
	if target >= music.Duration {
		target = music.Duration - time.Millisecond
	}
	p.Seek(target)
	if p.State() != types.Playing {
		p.Resume()
		p.SyncPlayingInfo()
	}
	return true
}

type playbackIdleState struct {
	lastActivity time.Time
	wasPlaying   bool
	timer        *time.Timer
	deadline     time.Time
}

type playbackIdleTimeoutMsg struct{}

func (s *playbackIdleState) stopTimer() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// Only the event loop touches idle state. A callback already in flight after
// Reset or Stop is harmless because the filter checks the current deadline.
func (s *playbackIdleState) schedule(program *tea.Program, now time.Time, delay time.Duration) {
	deadline := s.lastActivity.Add(delay)
	if program == nil || (s.timer != nil && s.deadline.Equal(deadline)) {
		return
	}
	s.deadline = deadline
	if s.timer == nil {
		s.timer = time.AfterFunc(deadline.Sub(now), func() { program.Send(playbackIdleTimeoutMsg{}) })
	} else {
		s.timer.Reset(deadline.Sub(now))
	}
}

// The filter still sees the playback page when handling the collapse input.
func (n *Netease) restartPlaybackIdle(back model.Page) {
	now := time.Now()
	n.playbackIdle.lastActivity = now
	cfg := configs.AppConfig.Main.PlaybackPage
	delay := cfg.IdleTimeout()
	if cfg.Enable && delay > 0 && back == n.Main() && n.player.State() == types.Playing {
		n.playbackIdle.schedule(n.program, now, delay)
	}
}

type enterPlaybackPageMsg struct {
	tick   tea.Msg
	manual bool
}

// PlaybackPageProgramOption observes input before modal and page dispatch.
func (n *Netease) PlaybackPageProgramOption() tea.ProgramOption {
	return tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		return n.filterPlaybackIdle(msg, time.Now())
	})
}

func (n *Netease) filterPlaybackIdle(msg tea.Msg, now time.Time) tea.Msg {
	if _, ok := msg.(showChangelogMsg); ok {
		// Never push another popup over a live match from a timer goroutine.
		if n.match == nil {
			showChangelogPopup(n.App)
		} else {
			n.match.afterClose = func() { showChangelogPopup(n.App) }
		}
		return nil
	}
	if size, ok := msg.(uv.CellSizeEvent); ok && size.Width > 0 && size.Height > 0 {
		n.terminalCellWidth, n.terminalCellHeight = size.Width, size.Height
	}
	idle := &n.playbackIdle
	_, expired := msg.(playbackIdleTimeoutMsg)
	if expired {
		msg = nil // Never forward a stale timeout to another page.
	}
	cfg := configs.AppConfig.Main.PlaybackPage
	delay := cfg.IdleTimeout()
	if !cfg.Enable || delay <= 0 {
		idle.stopTimer()
		return msg
	}
	playing := n.player.State() == types.Playing
	main := n.Main()
	current := n.CurPage()
	room, inRoom := current.(*TogetherRoomPage)
	eligible := main != nil && current == main && !main.IgnoreQuitKeyMsg(tea.KeyPressMsg{})
	if inRoom {
		// Start a fresh interval on entry, including returns from playback.
		eligible = room.started && !room.leaveConfirmed && !room.leaving && !room.chatOpen && !room.heardOpen
	}
	eligible = eligible && !n.HasPopup()
	input := false
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg, tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
		input = true
	}
	if input || !playing || !idle.wasPlaying || !eligible || idle.lastActivity.IsZero() {
		idle.lastActivity = now
	}
	idle.wasPlaying = playing
	if !playing || !eligible {
		// A key or click can dismiss a modal or return to the menu without
		// another message. Recheck eligibility when the timer fires.
		_, onPlayback := current.(*playbackpage.Page)
		_, key := msg.(tea.KeyPressMsg)
		_, click := msg.(tea.MouseClickMsg)
		if playing && !inRoom && !onPlayback && (key || click) {
			idle.schedule(n.program, now, delay)
		} else {
			idle.stopTimer()
		}
		return msg
	}
	if inRoom {
		// Consume the room's own tick on entry to avoid starting a second tick chain.
		idle.stopTimer()
		if tick, ok := msg.(roomTickMsg); ok && tick.page == room && now.Sub(idle.lastActivity) >= delay {
			tick.idle = true
			return tick
		}
		return msg
	}
	if expired && now.Sub(idle.lastActivity) >= delay {
		return enterPlaybackPageMsg{tick: main.Msg()}
	}
	idle.schedule(n.program, now, delay)
	return msg
}

// PlaybackPageMsgHandle preserves pending menu actions before entering the idle page.
func (n *Netease) PlaybackPageMsgHandle(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	if match, ok := msg.(*togetherMatch); ok {
		return n.updateTogetherMatch(match)
	}
	if refresh, ok := msg.(rssSubscriptionRefreshMsg); ok {
		return n.handleRSSSubscriptionRefresh(refresh, a)
	}
	if refresh, ok := msg.(rssFeedRefreshMsg); ok {
		return n.handleRSSFeedRefresh(refresh, a)
	}
	if expired, ok := msg.(progressHoverExpiredMsg); ok {
		if n.progressRenderer != nil && n.progressRenderer.expireHover(expired.generation) {
			return nil, a.RerenderCmd(false)
		}
		return nil, nil
	}
	request, ok := msg.(enterPlaybackPageMsg)
	if !ok {
		return nil, nil
	}
	main := a.MustMain()
	if !configs.AppConfig.Main.PlaybackPage.Enable || a.CurPage() != main || a.HasPopup() || main.IgnoreQuitKeyMsg(tea.KeyPressMsg{}) ||
		(!request.manual && configs.AppConfig.Main.PlaybackPage.IdleTimeout() <= 0) {
		return nil, nil
	}
	n.playbackIdle.stopTimer()
	page, cmd := main.Update(request.tick, a)
	state := n.player.State()
	if page != main || cmd != nil || a.HasPopup() || (state != types.Playing && (!request.manual || state != types.Paused)) {
		n.playbackIdle.lastActivity = time.Now()
		return page, cmd
	}
	if n.coverRenderer != nil {
		n.coverRenderer.ClearDisplayed()
	}
	a.ClearAppBackgroundExclusion()
	playback := n.playbackPage(main)
	return playback, tea.Batch(playback.Init(a), a.SetMousePointer("default"))
}
