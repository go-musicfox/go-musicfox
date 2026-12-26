//go:build darwin

package player

import (
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/avcore"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

type osxPlayer struct {
	l sync.Mutex

	player  *avcore.AVPlayer
	handler *playerHandler
	tracks  *track.Manager
	stream  *osxStream

	curMusic       URLMusic
	timer          *timex.Timer
	spectrum       *PCMAnalyzer
	renderInterval time.Duration

	volume    int
	trackGain float64
	state     types.State
	timeChan  chan time.Duration
	stateChan chan types.State
	startup   *osxStartup
	closed    bool

	pendingSeek    time.Duration
	hasPendingSeek bool
}

func NewOsxPlayer(tracks *track.Manager) *osxPlayer {
	p := &osxPlayer{
		tracks:    tracks,
		state:     types.Stopped,
		timeChan:  make(chan time.Duration, 1),
		stateChan: make(chan types.State, 10),
		volume:    100,
		trackGain: 1.0,
	}
	p.renderInterval = configs.AppConfig.Main.FrameRate.Interval()
	if configs.AppConfig.Main.Visualizer.Enable || (configs.AppConfig.Main.PlaybackPage.Enable && (configs.AppConfig.Main.PlaybackPage.ShowSpectrum || (configs.AppConfig.Main.PlaybackPage.ShowCover && configs.AppConfig.Main.PlaybackPage.EnergyBreathing))) || (configs.AppConfig.Main.Lyric.DesktopLyrics.Enable && configs.AppConfig.Main.Lyric.DesktopLyrics.SpectrumEnabled) {
		p.spectrum = NewPCMAnalyzer(spectrumAnalysisInterval(configs.AppConfig.Main))
	}

	handler := playerHandler_new(p)
	p.handler = &handler

	avPlayer := avcore.AVPlayer_alloc().Init()
	p.player = &avPlayer
	p.player.SetActionAtItemEnd(2) // do nothing => https://developer.apple.com/documentation/avfoundation/avplayeractionatitemend/avplayeractionatitemendnone?language=objc
	p.player.SetVolume(float32(p.volume) / 100.0)
	cocoa.NSNotificationCenter_defaultCenter().
		AddObserverSelectorNameObject(p.handler.ID, sel_handleFinish, core.String("AVPlayerItemDidPlayToEndTimeNotification"), p.player.CurrentItem().NSObject)
	cocoa.NSNotificationCenter_defaultCenter().
		AddObserverSelectorNameObject(p.handler.ID, sel_handleFailed, core.String("AVPlayerItemFailedToPlayToEndTimeNotification"), p.player.CurrentItem().NSObject)

	return p
}

// Each attempt owns the item until its clock starts. A new Play, Stop or
// Close invalidates both outstanding native probes and a slow URL refresh.
type osxStartup struct {
	refresh     func() (string, SongType)
	done        <-chan struct{}
	deadline    time.Time
	checking    bool
	failed      bool
	retried     bool
	downloading bool
}

func (s *osxStartup) roomEnded() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (p *osxPlayer) prepare(s *osxStartup, music URLMusic) {
	p.l.Lock()
	if p.startup != s {
		p.l.Unlock()
		return
	}
	p.curMusic = music
	source, _ := url.Parse(music.URL)
	remote := source != nil && (source.Scheme == "http" || source.Scheme == "https")
	if remote && !isLiveStream(music) && p.UsesSeekCache(music.Type) {
		p.stream = &osxStream{}
	}
	p.installItemLocked(s, music.URL, !remote)
}

// The original URL remains the track identity when a local copy is installed.
func (p *osxPlayer) installItemLocked(s *osxStartup, raw string, precise bool) {
	consume := p.audioConsumerLocked()
	if p.state == types.Buffering {
		p.watchLocked(s)
	}
	p.l.Unlock()
	core.Autorelease(func() {
		item := osxItem(raw, precise, consume)
		p.l.Lock()
		defer p.l.Unlock()
		if p.startup != s {
			return
		}
		if s.retried && s.roomEnded() {
			p.interruptLocked()
			return
		}
		p.player.ReplaceCurrentItemWithPlayerItem(item)
		p.timer = timex.NewTimer(timex.Options{
			Duration:       8760 * time.Hour,
			TickerInternal: p.renderInterval,
			OnRun:          func(bool) {},
			OnPause:        func() {},
			OnDone:         func(bool) {},
			OnTick: func() {
				select {
				case p.timeChan <- p.currentTime():
				default:
				}
			},
		})
		if p.hasPendingSeek && p.stream != nil && !p.stream.precise {
			p.beginStreamSeekLocked()
			return
		}
		if p.state == types.Buffering {
			p.player.Play()
		}
		if p.hasPendingSeek {
			p.seekWhenReadyLocked()
		}
	})
}

func (p *osxPlayer) watchLocked(s *osxStartup) {
	s.deadline = time.Now().Add(10 * time.Second)
	if !s.checking {
		s.checking = true
		go p.watchStartup(s)
	}
}

func (p *osxPlayer) watchStartup(s *osxStartup) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for now := range tick.C {
		p.l.Lock()
		if p.startup != s || p.state != types.Buffering {
			s.checking = false
			p.l.Unlock()
			return
		}
		var failed, playing bool
		var position time.Duration
		var code int
		var domain string
		core.Autorelease(func() {
			if p.timer == nil {
				return // Still preparing the new item; never probe the previous one.
			}
			item := p.player.CurrentItem()
			failed = s.failed || item.ID == 0 || item.Failed()
			playing = p.player.IsPlaying()
			position = cmTimeToDuration(p.player.CurrentTime())
			if failed {
				domain, code = item.ErrorInfo()
			}
		})
		if s.retried && s.roomEnded() {
			p.player.Pause()
			p.interruptLocked()
			p.l.Unlock()
			return
		}
		if !failed && playing && position > 0 {
			p.startup = nil
			if p.stream != nil && !p.stream.precise && p.tracks.CacheEnabled() {
				p.startSeekCacheLocked()
			}
			go p.timer.Run()
			p.setState(types.Playing)
			slog.Debug("AVPlayer started", "song_id", p.curMusic.Id, "position", position, "retried", s.retried)
			p.l.Unlock()
			return
		}
		if !failed && now.Before(s.deadline) {
			p.l.Unlock()
			continue
		}
		source, _ := url.Parse(p.curMusic.URL)
		var host string
		if source != nil {
			host = source.Hostname()
		}
		local := p.stream != nil && p.stream.path != ""
		slog.Warn("AVPlayer startup failed", "song_id", p.curMusic.Id, "host", host, "local_copy", local, "failed", failed, "error_domain", domain, "error_code", code, "position", position, "retried", s.retried)
		// CoreMedia maps HTTP 403 to NSURLErrorNoPermissionsToReadFile.
		// Only try a full download after the refreshed stream also failed.
		if s.retried && domain == "NSURLErrorDomain" && code == -1102 && p.stream != nil && !p.stream.precise {
			p.startLocalRecoveryLocked(s)
			p.l.Unlock()
			return
		}
		p.retryLocked(s)
		return
	}
}

// Preserve the CDN host and signed request target on the single retry.
func retrySourceURL(raw string) string {
	u, err := url.Parse(raw)
	if err == nil && u.Scheme == "http" && u.Port() == "" && strings.HasSuffix(u.Hostname(), ".music.126.net") {
		return "https" + raw[len("http"):]
	}
	return raw
}

// Drop the lock during network I/O. Do not advance the queue on exhaustion:
// an unavailable single-song room must not cycle through automatic starts.
func (p *osxPlayer) retryLocked(s *osxStartup) {
	p.player.Pause()
	p.releaseStreamLocked()
	if s.refresh == nil || s.roomEnded() {
		p.interruptLocked()
		p.l.Unlock()
		return
	}
	music := p.curMusic
	retry := &osxStartup{retried: true, done: s.done}
	p.startup = retry
	p.timer = nil
	p.l.Unlock()
	music.URL, music.Type = s.refresh()
	music.URL = retrySourceURL(music.URL)
	p.l.Lock()
	if p.startup != retry {
		p.l.Unlock()
		return
	}
	if music.URL == "" || retry.roomEnded() {
		p.interruptLocked()
		p.l.Unlock()
		return
	}
	p.l.Unlock()
	p.prepare(retry, music)
}

func (p *osxPlayer) interruptLocked() {
	p.releaseStreamLocked()
	p.startup = nil
	p.hasPendingSeek = false
	p.setState(types.Interrupted)
}

func (p *osxPlayer) setState(state types.State) {
	p.state = state
	select {
	case p.stateChan <- state:
	case <-time.After(time.Second * 2):
	}
}

func (p *osxPlayer) Play(music URLMusic) {
	p.PlayWithRetry(music, nil, nil)
}

func (p *osxPlayer) PlayWithRetry(music URLMusic, done <-chan struct{}, refresh func() (string, SongType)) {
	p.l.Lock()
	defer p.l.Unlock()
	if p.closed {
		return
	}
	p.player.Pause()
	p.releaseStreamLocked()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.hasPendingSeek = false
	p.curMusic = music
	p.trackGain = EffectiveLoudnessGain(music.LoudnessGain)
	p.applyVolumeLocked()
	p.startup = &osxStartup{refresh: refresh, done: done}
	p.setState(types.Buffering)
	go p.prepare(p.startup, music)
}

func (p *osxPlayer) CurMusic() URLMusic {
	p.l.Lock()
	defer p.l.Unlock()
	return p.curMusic
}

func (p *osxPlayer) Pause() {
	p.l.Lock()
	defer p.l.Unlock()
	if p.state != types.Playing && p.state != types.Buffering {
		return
	}
	p.player.Pause()
	if p.state == types.Playing {
		p.timer.Pause()
	}
	p.setState(types.Paused)
}

func (p *osxPlayer) Resume() {
	p.l.Lock()
	defer p.l.Unlock()
	if p.closed || p.state != types.Paused {
		return
	}
	if p.waitingForSeekLocked() {
		p.setState(types.Buffering)
		return
	}
	if p.startup != nil {
		p.setState(types.Buffering)
		if p.startup.downloading {
			return
		}
		if p.timer != nil {
			p.player.Play()
		}
		p.watchLocked(p.startup)
		return
	}
	go p.timer.Run()
	p.player.Play()
	p.setState(types.Playing)
}

func (p *osxPlayer) Stop() {
	p.l.Lock()
	defer p.l.Unlock()
	p.stopLocked()
}

func (p *osxPlayer) stopLocked() {
	if p.closed || p.state == types.Stopped {
		return
	}
	p.startup = nil
	p.hasPendingSeek = false
	p.player.Pause()
	p.releaseStreamLocked()
	if p.state == types.Playing {
		p.timer.Pause()
	}
	p.setState(types.Stopped)
}

func (p *osxPlayer) Toggle() {
	switch p.State() {
	case types.Paused, types.Stopped:
		p.Resume()
	case types.Playing, types.Buffering:
		p.Pause()
	default:
		p.Resume()
	}
}

func (p *osxPlayer) Seek(duration time.Duration) {
	p.l.Lock()
	defer p.l.Unlock()
	if p.closed || p.state == types.Stopped || p.state == types.Interrupted || isLiveStream(p.curMusic) {
		return
	}
	p.pendingSeek = duration
	if p.hasPendingSeek {
		return
	}
	p.hasPendingSeek = true
	if p.timer == nil {
		return // prepare will apply the latest target to the new item.
	}
	if p.stream != nil && !p.stream.precise {
		p.beginStreamSeekLocked()
		return
	}
	p.seekWhenReadyLocked()
}

// seekLocked seeks only when the current AVPlayerItem has a valid duration.
// The item is replaced asynchronously after Play, so an immediate seek after
// StartPlay often lands before it exists.
func (p *osxPlayer) seekLocked(duration time.Duration) bool {
	item := p.player.CurrentItem()
	if item.ID == 0 || item.Failed() {
		return false
	}
	scale := item.Duration().Timescale
	if scale == 0 {
		return false
	}
	p.player.SeekToTime(avcore.CMTime{
		Value:     int64(float64(scale) * duration.Seconds()),
		Timescale: scale,
		Flags:     1,
	})
	p.timer.SetPassed(duration)
	return true
}

func (p *osxPlayer) seekWhenReadyLocked() {
	if p.applyPendingSeekLocked() {
		return
	}
	timer := p.timer
	timeout := 3 * time.Second
	if p.waitingForSeekLocked() {
		timeout = time.Minute // A precise remote asset may need to scan the entire file.
	}
	go func() {
		deadline := time.Now().Add(timeout)
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for now := range tick.C {
			p.l.Lock()
			if timer != p.timer || !p.hasPendingSeek || p.applyPendingSeekLocked() {
				p.l.Unlock()
				return
			}
			if now.After(deadline) || p.player.CurrentItem().Failed() {
				if p.waitingForSeekLocked() {
					p.interruptLocked()
				}
				p.hasPendingSeek = false
				p.l.Unlock()
				return
			}
			p.l.Unlock()
		}
	}()
}

func (p *osxPlayer) applyPendingSeekLocked() bool {
	if !p.seekLocked(p.pendingSeek) {
		return false
	}
	if p.waitingForSeekLocked() {
		p.stream.precise = true
		p.startup = &osxStartup{}
		if p.state != types.Paused {
			p.player.Play()
			p.watchLocked(p.startup)
		}
	}
	p.hasPendingSeek = false
	return true
}

func (p *osxPlayer) PassedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.hasPendingSeek {
		return p.pendingSeek
	}
	if p.timer == nil {
		return 0
	}
	return p.currentTime()
}

// currentTime converts AVPlayer's CMTime once so progress, lyrics and MPRIS
// all read the same position. AVPlayer reports sub-second positions at the
// item timescale (FLAC items typically use 44100), so dropping the fractional
// seconds here shifts seeks by up to a second.
func (p *osxPlayer) currentTime() time.Duration {
	var curTime time.Duration
	core.Autorelease(func() {
		curTime = cmTimeToDuration(p.player.CurrentTime())
	})
	return curTime
}

// cmTimeToDuration keeps AVPlayer's millisecond precision. Integer division to
// seconds loses up to 999ms, which becomes visible after seeking.
func cmTimeToDuration(t avcore.CMTime) time.Duration {
	if t.Timescale <= 0 {
		return 0
	}
	return time.Duration(t.Value*1000/int64(t.Timescale)) * time.Millisecond
}

func (p *osxPlayer) PlayedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.ActualRuntime()
}

func (p *osxPlayer) TimeChan() <-chan time.Duration {
	return p.timeChan
}

func (p *osxPlayer) State() types.State {
	p.l.Lock()
	defer p.l.Unlock()
	return p.state
}

func (p *osxPlayer) StateChan() <-chan types.State {
	return p.stateChan
}

func (p *osxPlayer) Spectrum() SpectrumFrame {
	if p.spectrum == nil {
		return SpectrumFrame{}
	}
	return p.spectrum.Spectrum()
}

func (p *osxPlayer) RawSamples(dst RawSampleFrame) RawSampleFrame {
	if p.spectrum == nil {
		return RawSampleFrame{}
	}
	return p.spectrum.RawSamples(dst)
}

func (p *osxPlayer) UpVolume() {
	p.l.Lock()
	defer p.l.Unlock()
	if p.volume+5 >= 100 {
		p.volume = 100
	} else {
		p.volume += 5
	}
	if p.player != nil {
		p.applyVolumeLocked()
	}
}

func (p *osxPlayer) DownVolume() {
	p.l.Lock()
	defer p.l.Unlock()
	if p.volume-5 <= 0 {
		p.volume = 0
	} else {
		p.volume -= 5
	}
	if p.player != nil {
		p.applyVolumeLocked()
	}
}

func (p *osxPlayer) Volume() int {
	return p.volume
}

func (p *osxPlayer) SetVolume(volume int) {
	if volume > 100 {
		volume = 100
	}
	if volume < 0 {
		volume = 0
	}
	p.l.Lock()
	defer p.l.Unlock()
	p.volume = volume
	if p.player != nil {
		p.applyVolumeLocked()
	}
}

func (p *osxPlayer) applyVolumeLocked() {
	if p.player != nil {
		p.player.SetVolume(float32(linearEffectiveVolume(p.volume, p.trackGain, 1.0)))
	}
}

func (p *osxPlayer) Close() {
	p.l.Lock()
	defer p.l.Unlock()

	if p.timer != nil {
		p.timer.Stop()
	}

	p.closed = true
	p.startup = nil
	p.hasPendingSeek = false
	p.player.Pause()
	p.releaseStreamLocked()
	if p.spectrum != nil {
		p.spectrum.Close()
	}
	// Skip ObjC Release calls during shutdown to avoid SIGSEGV.
	// During app termination the ObjC runtime may be in an inconsistent
	// state, and calling release on ObjC objects can cause a segfault in
	// the purego cgo bridge. The OS reclaims resources on process exit.
}
