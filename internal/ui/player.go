package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anhoder/foxful-cli/model"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/loudness"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	neteaseapi "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	control "github.com/go-musicfox/go-musicfox/internal/remote_control"
	"github.com/go-musicfox/go-musicfox/internal/reporter"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/go-musicfox/utils/netease"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// PlayDirection 下首歌的方向
type PlayDirection uint8

const (
	DurationNext PlayDirection = iota
	DurationPrev
)

type CtrlType string

type CtrlSignal struct {
	Type        CtrlType
	Duration    time.Duration
	RepeatType  any
	ShuffleType any
}

const (
	CtrlResume   CtrlType = "Resume"
	CtrlPaused   CtrlType = "Paused"
	CtrlStop     CtrlType = "Stop"
	CtrlToggle   CtrlType = "Toggle"
	CtrlPrevious CtrlType = "Previous"
	CtrlNext     CtrlType = "Next"
	CtrlSeek     CtrlType = "Seek"
	CtrlRerender CtrlType = "Rerender"
	CtrlShuffle  CtrlType = "Shuffle"
	CtrlRepeat   CtrlType = "Repeat"
)

// playerRendererState 提高 UI 渲染所需的歌曲信息
type playerRendererState interface {
	CurSong() structs.Song
	CurSongIndex() int
	PassedTime() time.Duration
	State() types.State
	Volume() int
	Mode() types.Mode
	Playlist() []structs.Song
}

// Player 网易云音乐播放器
type Player struct {
	netease *Netease
	cancel  context.CancelFunc

	playlistUpdateAt time.Time                // 播放列表更新时间
	playlistManager  playlist.PlaylistManager // 播放列表管理器
	lastMode         types.Mode
	playingMenuKey   string // 正在播放的菜单Key
	playingMenu      Menu

	lyricService *lyric.Service

	playErrCount int // 错误计数，当错误连续超过5次，停止播放
	stateHandler interface {
		SetPlayingInfo(control.PlayingInfo)
		SetPosition(time.Duration)
		EmitSeeked(time.Duration)
		Release()
	}
	playingInfoMu   sync.Mutex
	ctrl            chan CtrlSignal
	gaplessMu       sync.Mutex
	gaplessPending  int64
	gaplessLoading  bool
	gaplessTriedFor int64

	loudnessMu       sync.Mutex
	loudnessCache    *loudness.Cache
	loudnessLoading  bool
	loudnessTriedFor int64
	loudnessCancel   context.CancelFunc
	loudnessPrepared *preparedLoudness
	loudnessPlaySeq  atomic.Uint64
	loudnessPlayStop context.CancelFunc
	loudnessActive   func()
	loudnessRetired  func()

	// Test seams for loudness preloading and analysis.
	loudnessResolveFn     func(context.Context, structs.Song) (track.PlayableSource, error)
	loudnessPrepareFileFn func(context.Context, structs.Song, string, string) (string, func(), error)
	loudnessAnalyzeFn     func(context.Context, string, string) (loudness.Measurement, string, error)

	renderTicker    *tickerByPlayer // renderTicker 用于渲染
	controlActivity playbackpage.ControlActivity

	// mprisPosThrottle 限制 MPRIS Position 属性更新频率：每个时间 tick 都
	// 广播会以 UI 帧率灌满 DBus 会话总线（60fps 时 60 次/秒）。
	mprisPosThrottle mprisPositionThrottle

	player.Player // 播放器
	reporter      reporter.Service
}

func NewPlayer(n *Netease, lyricService *lyric.Service) *Player {
	reporterOptions := []reporter.Option{}
	if configs.AppConfig.Reporter.Lastfm.Enable {
		skipDjRadio := configs.AppConfig.Reporter.Lastfm.SkipDjRadio
		reporterOptions = append(reporterOptions, reporter.WithLastFM(n.lastfm.Tracker, skipDjRadio))
	}
	if configs.AppConfig.Reporter.Netease.Enable {
		reporterOptions = append(reporterOptions, reporter.WithNetease())
	}

	p := &Player{
		netease:         n,
		lyricService:    lyricService,
		playlistManager: playlist.NewPlaylistManager(),
		ctrl:            make(chan CtrlSignal, 10),
		loudnessCache:   loudness.NewCache(0),
		reporter:        reporter.NewService(reporterOptions...),
	}
	var ctx context.Context
	ctx, p.cancel = context.WithCancel(context.Background())

	p.Player = player.NewPlayerFromConfig(n.trackManager)
	if dl := n.DesktopLyrics(); dl != nil {
		provider, _ := player.HasSpectrum(p.Player)
		dl.SetSpectrumProvider(provider)
	}
	var gaplessTransitions <-chan player.GaplessTransition
	if gapless, ok := p.Player.(player.GaplessPlayer); ok {
		gaplessTransitions = gapless.GaplessTransitionChan()
	}
	p.stateHandler = control.NewRemoteControl(p, p.PlayingInfo())

	p.renderTicker = newTickerByPlayer(p)

	// remote control
	errorx.WaitGoStart(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case signal := <-p.ctrl:
				p.handleControlSignal(signal)
			}
		}
	})

	// 状态监听
	errorx.WaitGoStart(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case s := <-p.StateChan():
				p.updatePlayingInfo()
				p.updateDesktopLyrics()
				if s != types.Stopped || p.State() != types.Stopped {
					p.netease.Rerender(false)
					break
				}
				p.NextSong(false)
			}
		}
	})

	// 时间监听
	errorx.WaitGoStart(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case transition := <-gaplessTransitions:
				p.commitGaplessTransition(transition)
			case duration := <-p.TimeChan():
				if pos := p.PassedTime(); p.mprisPosThrottle.shouldEmit(pos, time.Now()) {
					p.stateHandler.SetPosition(pos)
				}
				// Duration 为 0 的直链（直播流）没有结束时间，不自动切歌。
				if curDuration := p.CurMusic().Duration; curDuration > 0 && duration.Seconds()-curDuration.Seconds() > 10 {
					p.NextSong(false)
				}
				p.maybePreloadNextTrack(duration)

				p.lyricService.UpdatePosition(duration)

				// Update desktop lyrics
				p.updateDesktopLyrics()

				// The playback page drives its own frame tick. Pushing the
				// player time tick as well would render every frame twice at
				// the configured frame rate.
				if p.renderTicker != nil && !p.onPlaybackPage() {
					select {
					case p.renderTicker.c <- time.Now():
					default:
					}
				}
			}
		}
	})

	return p
}

// InPlayingMenu 是否处于正在播放的菜单中
func (p *Player) InPlayingMenu() bool {
	key := p.netease.MustMain().CurMenu().GetMenuKey()
	return key == p.playingMenuKey || key == CurPlaylistKey
}

// CompareWithCurPlaylist 与当前播放列表对比，是否一致
func (p *Player) CompareWithCurPlaylist(playlist []structs.Song) bool {
	if len(playlist) != len(p.Playlist()) {
		return false
	}

	// 如果前20个一致，则认为相同
	for i := 0; i < 20 && i < len(playlist); i++ {
		if playlist[i].Id != p.Playlist()[i].Id {
			return false
		}
	}

	return true
}

// LocatePlayingSong 定位到正在播放的音乐
func (p *Player) LocatePlayingSong() {
	var (
		main        = p.netease.MustMain()
		curMenu, ok = main.CurMenu().(Menu)
	)
	if !ok {
		return
	}

	if !curMenu.IsLocatable() {
		return
	}

	menu, ok := curMenu.(SongsMenu)
	if !ok {
		return
	}
	if !p.InPlayingMenu() || !p.CompareWithCurPlaylist(menu.Songs()) {
		return
	}

	pageDelta := p.CurSongIndex()/main.PageSize() - (main.CurPage() - 1)
	if pageDelta > 0 {
		for i := 0; i < pageDelta; i++ {
			p.netease.MustMain().NextPage()
		}
	} else if pageDelta < 0 {
		for i := 0; i > pageDelta; i-- {
			p.netease.MustMain().PrePage()
		}
	}
	main.SetSelectedIndex(p.CurSongIndex())
}

// PlaySong 播放歌曲
func (p *Player) PlaySong(song structs.Song, direction PlayDirection) {
	var preloaded *preparedLoudness
	if configs.AppConfig.Player.LoudnessNormalizeEnabled() {
		preloaded = p.takePreparedLoudness(song.Id)
	}
	p.cancelGaplessPreload()
	p.cancelLoudnessPreload()
	p.reporter.ReportEnd(p.PlayedTime())

	// Live radio uses a synthetic negative id and a transient URL that is not
	// persisted. If such an entry comes from an old snapshot, fail visibly.
	// RSS episodes also use negative ids but carry RSS metadata.
	if song.Id < 0 && song.DirectURL == "" && song.RSS == nil {
		preloaded.close()
		go notify.Notify(notify.NotifyContent{
			Title: model.T(MsgBroadcastLiveExpired),
			Level: notify.ToastWarning,
		})
		return
	}
	// Room sync runs off the UI loop and can span the transition from the
	// search results to the room. Only menu playback owns the menu's tips.
	if p.netease.together == nil || !p.netease.together.Active() {
		loading := model.NewLoading(p.netease.MustMain())
		loading.Start()
		defer loading.Complete()
	}

	table := storage.NewTable()
	_ = table.SetByKVModel(storage.PlayerSnapshot{}, storage.NewPlayerSnapshot(p.CurSongIndex(), p.Playlist(), p.playlistUpdateAt))

	p.LocatePlayingSong()
	// Drop the previous song's lyrics before the playable URL resolves so MPRIS
	// does not keep publishing them during the track change. Players constructed
	// without a lyric service (tests) leave this untouched.
	var lyricLoadID uint64
	if p.lyricService != nil {
		lyricLoadID = p.lyricService.BeginSong(song.Id)
	}
	// Pause the engine directly. Player.Pause also records a toggle highlight,
	// which a track change should not show.
	p.Player.Pause()

	playSeq, playCtx, playCancel := p.beginLoudnessPlay()
	defer playCancel()

	var (
		rawURL       string
		musicType    string
		err          error
		source       track.PlayableSource
		loudnessGain = 1.0
		stageRelease func()
	)
	if preloaded != nil {
		rawURL = localFileURL(preloaded.localPath)
		musicType = preloaded.musicType
		loudnessGain = loudness.LinearGain(preloaded.measurement, configs.AppConfig.Player.EffectiveLoudnessTargetLUFS())
		stageRelease = preloaded.release
		preloaded.release = nil
	} else {
		source, err = p.resolveSongSource(playCtx, song)
		if err == nil && source.Info != nil {
			rawURL = source.Info.URL
			musicType = source.Info.MusicType
		}
	}

	if song.RSS != nil && err != nil {
		if stageRelease != nil {
			stageRelease()
		}
		go notify.Notify(notify.NotifyContent{
			Title: model.T(MsgRSSLoadFailed),
			Text:  err.Error(),
			Level: notify.ToastError,
		})
		return
	}

	var skip bool
	var host string
	if sourceURL, parseErr := url.Parse(rawURL); parseErr == nil {
		host = sourceURL.Hostname()
	}
	logger := slog.With("song_id", song.Id, "type", musicType, "host", host)
	if configs.AppConfig.UNM.SkipInvalidTracks {
		skip, _ = netease.HasBannedPathSuffix(rawURL)
	}

	if rawURL == "" || err != nil || skip {
		if stageRelease != nil {
			stageRelease()
		}
		p.playErrCount++
		if skip {
			logger.Info("已拦截无效播放")
		} else {
			logger.Error("Play song error", "error_type", fmt.Sprintf("%T", err))
		}
		if p.playErrCount >= configs.AppConfig.Player.MaxPlayErrCount {
			return
		}
		switch direction {
		case DurationPrev:
			p.PreviousSong(false)
		case DurationNext:
			p.NextSong(false)
		}
		return
	}
	// A feed may change its enclosure format after the snapshot was written.
	// Gate on the resolved type from the current feed.
	if song.RSS != nil && rssFormatUnsupported(musicType) {
		if stageRelease != nil {
			stageRelease()
		}
		notifyRSSUnsupported(song.Name, musicType)
		return
	}

	if preloaded == nil {
		if configs.AppConfig.Player.LoudnessNormalizeEnabled() && !isLiveSong(song) && loudness.SupportsFormat(musicType) {
			targetLUFS := configs.AppConfig.Player.EffectiveLoudnessTargetLUFS()
			if m, ok := p.getLoudnessCache().Get(song.Id); ok {
				loudnessGain = loudness.LinearGain(m, targetLUFS)
				p.scheduleBackgroundCache(source)
			} else {
				localPath, release, prepErr := p.ensureLocalAudioFile(playCtx, song, source)
				if playCtx.Err() != nil || p.loudnessPlaySeq.Load() != playSeq {
					if release != nil {
						release()
					}
					return
				}
				if prepErr != nil {
					slog.Warn("loudness cache prepare failed, playing without normalization", "song_id", song.Id, "error", prepErr)
					p.scheduleBackgroundCache(source)
				} else {
					m, detected, analyzeErr := p.measureOrCachedLoudness(playCtx, song.Id, localPath, musicType)
					if playCtx.Err() != nil || p.loudnessPlaySeq.Load() != playSeq {
						if release != nil {
							release()
						}
						return
					}
					if analyzeErr != nil {
						slog.Warn("loudness analysis failed, playing without normalization", "song_id", song.Id, "error", analyzeErr)
						if release != nil {
							release()
						}
						p.scheduleBackgroundCache(source)
					} else {
						if detected != "" {
							musicType = detected
						}
						loudnessGain = loudness.LinearGain(m, targetLUFS)
						rawURL = localFileURL(localPath)
						host = ""
						stageRelease = release
					}
				}
			}
		} else {
			p.scheduleBackgroundCache(source)
		}
	}

	if p.loudnessPlaySeq.Load() != playSeq {
		if stageRelease != nil {
			stageRelease()
		}
		return
	}
	p.setActiveLoudnessRelease(stageRelease)

	music := player.URLMusic{
		URL:          rawURL,
		Song:         song,
		Type:         player.SongTypeForFormat(musicType),
		LoudnessGain: loudnessGain,
	}
	if engine, ok := p.Player.(player.SourceRetryPlayer); ok && host != "" && song.Id > 0 && song.DirectURL == "" {
		var done <-chan struct{}
		if p.netease.together != nil {
			done = p.netease.together.Done()
		}
		engine.PlayWithRetry(music, done, func() (string, player.SongType) {
			fresh, format, err := p.getPlayInfo(song)
			if err != nil || fresh == "" || p.CurSong().Id != song.Id {
				return "", 0
			}
			if configs.AppConfig.UNM.SkipInvalidTracks {
				if banned, _ := netease.HasBannedPathSuffix(fresh); banned {
					return "", 0
				}
			}
			return fresh, player.SongTypeForFormat(format)
		})
	} else {
		p.Play(music)
	}
	if direction == DurationPrev {
		p.recordPlaybackControl(keybindings.OpPrevious)
	} else {
		p.recordPlaybackControl(keybindings.OpNext)
	}
	p.updatePlayingInfo()
	p.updateDesktopLyrics()
	// Live streams use a synthetic negative id and have no lyric document.
	if song.Id > 0 && p.lyricService != nil {
		p.loadLyrics(song, lyricLoadID)
	}
	logger.Info("Start play song")

	// 上报开始播放（直播流使用合成负数 ID，不上报）
	if song.Id > 0 {
		p.reporter.ReportStart(song)
	}

	go notify.Notify(notify.NotifyContent{
		Title:     "正在播放: " + song.Name,
		Text:      fmt.Sprintf("%s - %s", song.ArtistName(), song.Album.Name),
		Icon:      app.AddResizeParamForPicUrl(song.PicUrl, 60),
		Url:       songWebURL(song),
		GroupId:   types.GroupID,
		SkipInApp: suppressNowPlayingToast(p.netease.WindowHeight()),
	})

	p.playErrCount = 0
}

func (p *Player) loadLyrics(song structs.Song, loadID uint64) {
	errorx.Go(func() {
		loaded, err := p.lyricService.SetSong(context.Background(), song, loadID)
		if err != nil {
			slog.Warn("Load lyric failed", slog.Int64("song_id", song.Id), slog.Any("error", err))
			return
		}
		if !loaded || p.CurSong().Id != song.Id {
			return
		}
		p.updatePlayingInfo()
		p.updateDesktopLyrics()
	}, true)
}

func (p *Player) StartPlay() {
	if index := p.CurSongIndex(); index < 0 || index >= len(p.Playlist()) {
		return
	}
	p.PlaySong(p.CurSong(), DurationNext)
}

// SyncPlayingInfo pushes the current track and playback state to the system
// remote control (MPRIS/Now Playing/SMTC). Call it after restoring the saved
// playlist snapshot so the last song can be controlled right after startup.
func (p *Player) SyncPlayingInfo() {
	if p.stateHandler == nil {
		return
	}
	p.updatePlayingInfo()
}

func (p *Player) Mode() types.Mode {
	return p.playlistManager.GetPlayMode()
}

func (p *Player) Playlist() []structs.Song {
	return p.playlistManager.GetPlaylist()
}

func (p *Player) InitSongManager(index int, playlist []structs.Song) {
	p.cancelGaplessPreload()
	p.cancelLoudnessPreload()
	_ = p.playlistManager.Initialize(index, playlist)
}

func (p *Player) CurSongIndex() int {
	return p.playlistManager.GetCurrentIndex()
}

func (p *Player) CurSong() structs.Song {
	// Read the song directly: copying the whole playlist here multiplied the
	// queue size by every per-frame caller (status, lyrics, palette, ripples).
	song, err := p.playlistManager.GetCurrentSong()
	if err != nil {
		return structs.Song{}
	}
	return song
}

// PlayingSongID returns the track loaded by the audio engine, not the queue selection.
func (p *Player) PlayingSongID() int64 {
	return p.Player.CurMusic().Id
}

// NextSong 下一曲
func (p *Player) NextSong(manual bool) {
	if manual && p.netease.blockLocalPlayback() {
		return
	}
	if p.netease.localPlaybackLocked() {
		playlist := p.Playlist()
		curSong := p.CurSong()
		nextIndex := p.CurSongIndex() + 1
		if nextIndex <= 0 || nextIndex >= len(playlist) || playlist[nextIndex].Id == curSong.Id {
			return
		}
		p.InitSongManager(nextIndex, playlist)
		p.PlaySong(playlist[nextIndex], DurationNext)
		return
	}
	index := p.CurSongIndex()
	playlistLen := len(p.Playlist())

	// 到达底部，则触发翻页或加载更多
	if p.Mode() != types.PmIntelligent && (playlistLen == 0 || index >= playlistLen-1) {
		main := p.netease.MustMain()
		if p.InPlayingMenu() {
			if main.IsDualColumn() && index%2 == 0 {
				p.netease.MustMain().MoveRight()
			} else {
				p.netease.MustMain().MoveDown()
			}
		} else if p.playingMenu != nil {
			if bottomHook := p.playingMenu.BottomOutHook(); bottomHook != nil {
				bottomHook(main)
			}
		}
	}

	// 尝试获取下一首歌曲
	song, err := p.playlistManager.NextSong(manual)
	if err != nil {
		if p.Mode() == types.PmIntelligent && errors.Is(err, playlist.ErrNoNextSong) {
			p.Intelligence(true)
			return
		}
		slog.Error("Get next song error", slog.Any("err", err), slog.String("play_mode", p.playlistManager.GetPlayMode().Name()))
		return
	}

	p.PlaySong(song, DurationNext)
}

// PreviousSong 上一曲
func (p *Player) PreviousSong(manual bool) {
	if manual && p.netease.blockLocalPlayback() {
		return
	}
	if p.netease.localPlaybackLocked() {
		return
	}
	index := p.CurSongIndex()
	playlistLen := len(p.Playlist())
	if playlistLen == 0 || index >= playlistLen-1 {
		main := p.netease.MustMain()
		if p.InPlayingMenu() {
			if main.IsDualColumn() && index%2 == 0 {
				p.netease.MustMain().MoveUp()
			} else {
				p.netease.MustMain().MoveLeft()
			}
		} else if p.playingMenu != nil {
			if topHook := p.playingMenu.TopOutHook(); topHook != nil {
				topHook(main)
			}
		}
	}

	if song, err := p.playlistManager.PreviousSong(manual); err == nil {
		p.PlaySong(song, DurationPrev)
	}
}

func (p *Player) Seek(duration time.Duration) {
	p.Player.Seek(duration)
	p.updatePlayingInfo()
	p.stateHandler.EmitSeeked(duration)
}

// seekBy applies a relative seek and records the transport operation so the
// standalone playback page can highlight the matching direction.
func (p *Player) seekBy(op keybindings.OperateType, delta time.Duration) {
	target := p.PassedTime() + delta
	if target < 0 {
		target = 0
	}
	p.Seek(target)
	p.recordPlaybackControl(op)
}

// SetMode 设置播放模式
func (p *Player) SetMode(playMode types.Mode) {
	if p.netease.blockLocalPlayback() {
		return
	}
	p.cancelGaplessPreload()
	p.cancelLoudnessPreload()
	if p.lastMode != p.netease.player.Mode() {
		p.lastMode = p.netease.player.Mode()
	}

	// 直接使用PlaylistManager设置播放模式
	_ = p.playlistManager.SetPlayMode(playMode)

	table := storage.NewTable()
	_ = table.SetByKVModel(storage.PlayMode{}, playMode)
}

// SwitchMode 顺序切换播放模式
func (p *Player) SwitchMode() {
	mode := p.Mode()
	supportedModes := p.playlistManager.SupportedPlayModes()
	index := 0
	for i, m := range supportedModes {
		if mode != m {
			continue
		}
		index = i + 1
		break
	}

	for {
		if index >= len(supportedModes) {
			index = 0
		}
		if supportedModes[index] == types.PmIntelligent {
			index++
			continue
		}
		break
	}

	p.SetMode(supportedModes[index])
}

// toggleShuffle toggles between shuffle on (PmListRandom) and shuffle off (PmListLoop)
func (p *Player) toggleShuffle() {
	mode := p.Mode()
	if mode == types.PmListRandom {
		p.SetMode(types.PmListLoop)
	} else {
		p.SetMode(types.PmListRandom)
	}
}

// cycleRepeat cycles through repeat modes: PmOrdered -> PmListLoop -> PmSingleLoop -> PmOrdered
func (p *Player) cycleRepeat() {
	mode := p.Mode()
	switch mode {
	case types.PmOrdered:
		p.SetMode(types.PmListLoop)
	case types.PmListLoop:
		p.SetMode(types.PmSingleLoop)
	case types.PmSingleLoop:
		p.SetMode(types.PmOrdered)
	default:
		// For other modes (like PmListRandom), set to PmListLoop
		p.SetMode(types.PmListLoop)
	}
}

// setRepeat sets the repeat mode directly based on MPRepeatType
// repeatType should be int (0=off, 1=one, 2=all)
func (p *Player) setRepeat(repeatType any) {
	if repeatType == nil {
		return
	}
	mode, ok := repeatType.(int)
	if !ok {
		return
	}
	switch mode {
	case 0: // MPRepeatTypeOff
		p.SetMode(types.PmOrdered)
	case 1: // MPRepeatTypeOne
		p.SetMode(types.PmSingleLoop)
	case 2: // MPRepeatTypeAll
		p.SetMode(types.PmListLoop)
	}
}

// setShuffle sets the shuffle mode directly based on MPShuffleType
// shuffleType should be int (0=off, 1=items, 2=collections)
func (p *Player) setShuffle(shuffleType any) {
	if shuffleType == nil {
		return
	}
	mode, ok := shuffleType.(int)
	if !ok {
		return
	}
	switch mode {
	case 0: // MPShuffleTypeOff
		// Keep current repeat mode but disable shuffle
		currentMode := p.Mode()
		if currentMode == types.PmListRandom {
			p.SetMode(types.PmListLoop)
		}
	case 1, 2: // MPShuffleTypeItems, MPShuffleTypeCollections
		p.SetMode(types.PmListRandom)
	}
}

// Close 关闭
func (p *Player) Close() error {
	// 退出前上报
	p.reporter.ReportEnd(p.PlayedTime())

	p.cancel()
	p.closeLoudness()
	p.lyricService.Stop()
	if p.stateHandler != nil {
		p.stateHandler.Release()
	}
	p.Player.Close()
	return nil
}

// songWebURL returns the user-facing page for a song or podcast episode.
func songWebURL(song structs.Song) string {
	if song.RSS != nil {
		if song.RSS.PageURL != "" {
			return song.RSS.PageURL
		}
		return song.RSS.FeedURL
	}
	if song.DjRadioEpisodeId > 0 {
		return netease.WebUrlOfProgram(song.DjRadioEpisodeId)
	}
	return netease.WebUrlOfSong(song.Id)
}

func (p *Player) scheduleBackgroundCache(source track.PlayableSource) {
	if source.Info == nil || p.netease == nil || p.netease.trackManager == nil {
		return
	}
	// The native player owns its seek file, including cancellation on track changes.
	if engine, ok := p.Player.(player.SeekCachePlayer); !ok || !engine.UsesSeekCache(player.SongTypeForFormat(source.Info.MusicType)) {
		p.netease.trackManager.CacheInBackground(context.Background(), source)
	}
}

func (p *Player) getPlayInfo(song structs.Song) (string, string, error) {
	ctx := context.Background()
	source, err := p.netease.trackManager.ResolveSongSource(ctx, song)
	if err != nil || source.Info == nil {
		return "", "", err
	}
	p.scheduleBackgroundCache(source)
	return source.Info.URL, source.Info.MusicType, nil
}

// intelligenceSelectedLikedSong returns the selected song when the current
// menu is the user's liked playlist. It is the first seed candidate for a
// heartbeat run started with P.
func (p *Player) intelligenceSelectedLikedSong(user *structs.User) (structs.Song, bool) {
	main := p.netease.MustMain()
	menu := main.CurMenu()
	detail, ok := menu.(*PlaylistDetailMenu)
	if !ok || detail.PlaylistId() != user.MyLikePlaylistID {
		return structs.Song{}, false
	}
	index := menu.RealDataIndex(main.SelectedIndex())
	songs := detail.Songs()
	if index < 0 || index >= len(songs) || songs[index].Id == 0 {
		return structs.Song{}, false
	}
	return songs[index], true
}

// Intelligence starts or extends the heartbeat mode.
//
// When appendMode is false (P), the seed is chosen in priority order: the
// selected song in the liked playlist, the actively playing song when it is
// liked, or a random liked song. The queue is replaced with the seed followed
// by recommendations. If the seed is already loaded and playing, only the
// queue is replaced and playback keeps its current position.
//
// When appendMode is true (the heartbeat queue is exhausted), a random liked
// song is used only for the recommendation request and the returned songs are
// appended to the existing queue before advancing to the first new one.
func (p *Player) Intelligence(appendMode bool) model.Page {
	if p.netease.blockLocalPlayback() {
		return nil
	}
	fail := func() model.Page {
		notify.Notify(notify.NotifyContent{Title: model.T(MsgIntelligenceFailed), Level: notify.ToastError})
		return nil
	}
	login := func() model.Page {
		// A continuation must not interrupt playback with a login page.
		if appendMode {
			return fail()
		}
		page, _ := p.netease.ToLoginPage(func() model.Page {
			return p.Intelligence(appendMode)
		})
		return page
	}
	if _struct.CheckUserInfo(p.netease.user) == _struct.NeedLogin {
		return login()
	}

	user := p.netease.user
	if user.MyLikePlaylistID == 0 {
		// Resolve the liked playlist lazily when the cached user lacks it; the
		// first playlist of the account is the liked one.
		code, playlists, _ := neteaseapi.FetchUserPlaylists(user.UserId, 1, 0)
		if code == _struct.NeedLogin {
			return login()
		}
		if code != _struct.Success || len(playlists) == 0 {
			return fail()
		}
		user.MyLikePlaylistID = playlists[0].Id
	}

	// P-triggered runs choose a seed by priority; continuation runs only need a
	// random liked song for the recommendation request.
	var (
		songID    int64
		seedSong  structs.Song
		playingID int64
		playing   bool
	)
	if !appendMode {
		playingID = p.PlayingSongID()
		playing = p.State() == types.Playing
		if selected, ok := p.intelligenceSelectedLikedSong(user); ok {
			seedSong = selected
			songID = selected.Id
		}
		// Only an actively playing track keeps its position. A loaded track
		// that is not playing is discarded and falls back to the random branch
		// instead of being resumed.
		if seedSong.Id != 0 && seedSong.Id == playingID && !playing {
			seedSong = structs.Song{}
			songID = 0
		}
	}
	if songID == 0 {
		// Ensure the liked cache before checking the playing track or picking a
		// random song: a cold cache cannot tell whether it is liked.
		if likelist.RandomSongID(user.UserId) == 0 {
			code := likelist.RefreshLikeList(user.UserId)
			if code == _struct.NeedLogin {
				return login()
			}
			if code != _struct.Success {
				return fail()
			}
		}
		// Second priority: the actively playing song when it is liked.
		if playing && playingID > 0 && likelist.IsLikeSong(playingID) {
			seedSong = p.Player.CurMusic().Song
			songID = playingID
		}
		if songID == 0 {
			// Third priority, or fallback when an earlier candidate was
			// discarded.
			songID = likelist.RandomSongID(user.UserId)
			if songID == 0 {
				notify.Notify(notify.NotifyContent{Title: model.T(MsgIntelligenceEmpty), Level: notify.ToastWarning})
				return nil
			}
		}
	}
	if !appendMode && seedSong.Id == 0 {
		// Menu and playing seeds are already complete; a random seed still
		// needs its details fetched before it can be queued.
		seedSongs, seedCode := neteaseapi.FetchSongsByIDs([]int64{songID})
		if seedCode == _struct.NeedLogin {
			return login()
		}
		if seedCode != _struct.Success || len(seedSongs) == 0 {
			return fail()
		}
		seedSong = seedSongs[0]
	}

	// Use the liked playlist as the taste scope; the seed doubles as
	// startMusicId.
	intelligenceService := service.PlaymodeIntelligenceListService{
		SongId:       strconv.FormatInt(songID, 10),
		PlaylistId:   strconv.FormatInt(user.MyLikePlaylistID, 10),
		StartMusicId: strconv.FormatInt(songID, 10),
	}
	code, response := intelligenceService.PlaymodeIntelligenceList()
	codeType := _struct.CheckCode(code)
	if codeType == _struct.NeedLogin {
		return login()
	} else if codeType != _struct.Success {
		return fail()
	}
	songs := _struct.GetIntelligenceSongs(response)

	var song structs.Song
	if appendMode {
		// The heartbeat queue is exhausted: append a new batch and advance to
		// its first song without disturbing the existing queue.
		if len(songs) == 0 {
			return fail()
		}
		_ = p.playlistManager.Initialize(p.CurSongIndex(), append(p.Playlist(), songs...))
		p.playlistUpdateAt = time.Now()
		var err error
		song, err = p.playlistManager.NextSong(true)
		if err != nil {
			return nil
		}
	} else {
		// A new heartbeat run replaces the queue with the seed plus
		// recommendations, starting at the seed.
		p.SetMode(types.PmIntelligent)
		p.playingMenuKey = "Intelligent"
		_ = p.playlistManager.Initialize(0, append([]structs.Song{seedSong}, songs...))
		p.playlistUpdateAt = time.Now()
		// Keep the audio untouched when the seed is already playing: only the
		// queue is replaced, so progress and play state are preserved.
		if playing && seedSong.Id == playingID {
			return nil
		}
		song = seedSong
	}

	p.PlaySong(song, DurationNext)
	return nil
}

func (p *Player) UpVolume() {
	p.Player.UpVolume()

	if v, ok := p.Player.(storage.VolumeStorable); ok {
		table := storage.NewTable()
		_ = table.SetByKVModel(storage.Volume{}, v.Volume())
	}

	p.updatePlayingInfo()
}

func (p *Player) DownVolume() {
	p.Player.DownVolume()

	if v, ok := p.Player.(storage.VolumeStorable); ok {
		table := storage.NewTable()
		_ = table.SetByKVModel(storage.Volume{}, v.Volume())
	}

	p.updatePlayingInfo()
}

func (p *Player) SetVolume(volume int) {
	p.Player.SetVolume(volume)

	p.updatePlayingInfo()
}

// resumeOrStart resumes when audio is already loaded; otherwise it starts the
// current song from the beginning, which covers startup with a restored track.
func (p *Player) resumeOrStart() {
	if state := p.State(); state == types.Stopped || state == types.Unknown || state == types.Interrupted {
		p.StartPlay()
		return
	}
	p.Resume()
}

// toggleOrStart toggles play/pause when audio is loaded; otherwise it starts
// the current song.
func (p *Player) toggleOrStart() {
	if state := p.State(); state == types.Stopped || state == types.Unknown || state == types.Interrupted {
		p.StartPlay()
		return
	}
	p.Toggle()
}

func (p *Player) handleControlSignal(signal CtrlSignal) {
	if p.netease.localPlaybackLocked() && signal.Type != CtrlRerender {
		return
	}
	switch signal.Type {
	case CtrlPaused:
		p.Pause()
	case CtrlResume:
		p.resumeOrStart()
	case CtrlStop:
		p.Stop()
	case CtrlToggle:
		p.toggleOrStart()
	case CtrlPrevious:
		p.PreviousSong(true)
	case CtrlNext:
		p.NextSong(true)
	case CtrlSeek:
		forward := signal.Duration >= p.PassedTime()
		p.Seek(signal.Duration)
		if forward {
			p.recordPlaybackControl(keybindings.OpSeekForward5s)
		} else {
			p.recordPlaybackControl(keybindings.OpSeekBackward5s)
		}
	case CtrlRerender:
		p.netease.Rerender(false)
	case CtrlShuffle:
		if signal.ShuffleType != 0 {
			p.setShuffle(signal.ShuffleType)
		} else {
			p.toggleShuffle()
		}
	case CtrlRepeat:
		if signal.RepeatType != 0 {
			p.setRepeat(signal.RepeatType)
		} else {
			p.cycleRepeat()
		}
	}
}

func (p *Player) updatePlayingInfo() {
	if p.stateHandler == nil {
		return
	}
	p.playingInfoMu.Lock()
	defer p.playingInfoMu.Unlock()
	p.stateHandler.SetPlayingInfo(p.PlayingInfo())
}

func (p *Player) PlayingInfo() control.PlayingInfo {
	song := p.CurSong()
	loopStatus, shuffle := modeToLoopStatusAndShuffle(p.Mode())
	var lrcText string
	if p.lyricService != nil {
		if state := p.lyricService.State(); state.CurrentSongID == song.Id {
			lrcText = state.FormatAsLRC()
		}
	}
	return control.PlayingInfo{
		TotalDuration:  song.Duration,
		PassedDuration: p.PassedTime(),
		State:          p.State(),
		Volume:         p.Volume(),
		TrackID:        song.Id,
		QueueIndex:     p.CurSongIndex(),
		QueueCount:     len(p.Playlist()),
		Liked:          song.CanLike() && likelist.IsLikeSong(song.Id),
		PicUrl:         song.PicUrl,
		Name:           song.Name,
		Album:          song.Album.Name,
		Artist:         song.ArtistName(),
		AlbumArtist:    song.Album.ArtistName(),
		LRCText:        lrcText,
		LoopStatus:     loopStatus,
		Shuffle:        shuffle,
	}
}

// modeToLoopStatusAndShuffle converts types.Mode to MPRIS LoopStatus and Shuffle values.
func modeToLoopStatusAndShuffle(mode types.Mode) (loopStatus string, shuffle bool) {
	switch mode {
	case types.PmOrdered:
		return "None", false
	case types.PmListLoop, types.PmInfRandom, types.PmIntelligent:
		return "Playlist", false
	case types.PmSingleLoop:
		return "Track", false
	case types.PmListRandom:
		return "Playlist", true
	default:
		return "None", false
	}
}

// onPlaybackPage reports whether the standalone playback page is active; that
// page owns its render cadence, so player time ticks must not force a redraw.
func (p *Player) onPlaybackPage() bool {
	if p.netease == nil {
		return false
	}
	page := p.netease.CurPage()
	return page != nil && page.Type() == playbackpage.PageType
}

func (p *Player) RenderTicker() model.Ticker {
	return p.renderTicker
}

func (p *Player) updateDesktopLyrics() {
	dl := p.netease.DesktopLyrics()
	if dl == nil {
		return
	}

	state := p.State()
	curLine, nextLine, currentIndex := p.netease.GetDesktopLyricsLines()
	hasContent := curLine.Text != "" || len(curLine.Words) > 0
	currentTimeMs := p.PassedTime().Milliseconds()
	if configs.AppConfig.Main.Lyric.DesktopLyrics.HideOnPause && state == types.Paused {
		dl.Update(curLine, nextLine, currentIndex, currentTimeMs, false)
		dl.Hide()
		return
	}

	// Show/hide based on playback state
	switch state {
	case types.Playing:
		if hasContent {
			if !dl.IsVisible() {
				dl.Show()
			}
			dl.Update(curLine, nextLine, currentIndex, currentTimeMs, true)
		}
	case types.Paused:
		if hasContent {
			dl.Update(curLine, nextLine, currentIndex, currentTimeMs, false)
		}
	case types.Stopped:
		dl.Hide()
	}
}
