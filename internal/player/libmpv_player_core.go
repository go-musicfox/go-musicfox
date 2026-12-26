package player

import (
	"log/slog"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

type libmpvPlayer struct {
	l sync.Mutex

	inst libmpv.Instance

	curMusic       URLMusic
	timer          *timex.Timer
	renderInterval time.Duration

	volume     atomic.Int32
	trackGain  atomic.Uint64 // math.Float64bits of per-track linear loudness gain
	state      atomic.Uint32 // types.State
	generation atomic.Uint64

	retryRefresh func() (string, SongType)
	retryDone    <-chan struct{}
	retryUsed    bool

	gaplessMu          sync.Mutex
	gaplessPending     *URLMusic
	gaplessWaitingLoad bool
	gaplessTransition  chan GaplessTransition

	timeChan  chan time.Duration
	stateChan chan types.State
	musicChan chan playRequest
	retryCh   chan retryRequest

	closeOnce sync.Once
	closeCh   chan struct{}
	wg        sync.WaitGroup
}

func libmpvRenderInterval() time.Duration {
	if configs.AppConfig != nil {
		if d := configs.AppConfig.Main.FrameRate.Interval(); d > 0 {
			return d
		}
	}
	return 200 * time.Millisecond
}

func newLibMpvPlayerWithInstance(inst libmpv.Instance, renderInterval time.Duration) *libmpvPlayer {
	if renderInterval <= 0 {
		renderInterval = 200 * time.Millisecond
	}
	p := &libmpvPlayer{
		inst:              inst,
		renderInterval:    renderInterval,
		gaplessTransition: make(chan GaplessTransition, 1),
		timeChan:          make(chan time.Duration, 1),
		stateChan:         make(chan types.State, 10),
		musicChan:         make(chan playRequest, 1),
		retryCh:           make(chan retryRequest, 1),
		closeCh:           make(chan struct{}),
	}
	p.volume.Store(100)
	p.trackGain.Store(math.Float64bits(1.0))
	p.state.Store(uint32(types.Stopped))

	if err := p.inst.SetPropertyDouble("volume", 100); err != nil {
		slog.Warn("libmpv: failed to initialize volume", slogx.Error(err))
	}

	p.wg.Add(2)
	errorx.WaitGoStart(func() {
		defer p.wg.Done()
		p.listen()
	})
	errorx.WaitGoStart(func() {
		defer p.wg.Done()
		p.eventLoop()
	})

	return p
}

func (p *libmpvPlayer) listen() {
	for {
		select {
		case <-p.closeCh:
			return
		case req := <-p.musicChan:
			p.startTrack(req)
		case rr := <-p.retryCh:
			if p.generation.Load() == rr.gen {
				p.startTrack(playRequest{music: rr.music, isRetry: true})
			}
		}
	}
}

func (p *libmpvPlayer) startTrack(req playRequest) {
	music := req.music
	p.clearGaplessState()
	gen := p.generation.Add(1)
	// Interrupt any in-flight WaitEvent carrying the previous generation so
	// events emitted for the new track are read under the updated generation.
	p.inst.Wakeup()

	p.l.Lock()
	if req.isRetry {
		// Keep retry metadata and the one-retry budget from the original PlayWithRetry.
	} else {
		p.retryRefresh = req.refresh
		p.retryDone = req.done
		p.retryUsed = false
	}
	if p.timer != nil {
		p.timer.SetPassed(0)
		p.timer.Stop()
		p.timer = nil
	}
	p.curMusic = music
	p.setTrackGain(music.LoudnessGain)
	p.l.Unlock()

	p.applyVolume()
	if err := p.inst.SetPropertyFlag("pause", false); err != nil {
		slog.Warn("libmpv: failed to clear pause before track start", slogx.Error(err))
	}
	if err := p.inst.Command("loadfile", music.URL, "replace"); err != nil {
		slog.Error("libmpv: loadfile failed", "url", music.URL, slogx.Error(err))
		if p.scheduleSourceRetry(music, gen) {
			return
		}
		p.setState(types.Interrupted)
		return
	}

	timer := p.newProgressTimer()
	p.l.Lock()
	p.timer = timer
	p.l.Unlock()

	go timer.Run()
	p.setState(types.Playing)
}

func (p *libmpvPlayer) newProgressTimer() *timex.Timer {
	return timex.NewTimer(timex.Options{
		Duration:       8760 * time.Hour,
		TickerInternal: p.renderInterval,
		OnRun:          func(bool) {},
		OnPause:        func() {},
		OnDone:         func(bool) {},
		OnTick: func() {
			secs, err := p.inst.GetPropertyDouble("time-pos")
			if err != nil || secs < 0 {
				return
			}
			pos := time.Duration(secs * float64(time.Second))
			select {
			case p.timeChan <- pos:
			default:
			}
		},
	})
}

func (p *libmpvPlayer) eventLoop() {
	for {
		select {
		case <-p.closeCh:
			return
		default:
		}

		gen := p.generation.Load()
		ev := p.inst.WaitEvent(100 * time.Millisecond)

		select {
		case <-p.closeCh:
			return
		default:
		}

		if p.generation.Load() != gen {
			continue
		}

		switch ev.ID {
		case libmpv.EventNone:
			continue
		case libmpv.EventShutdown:
			return
		case libmpv.EventFileLoaded:
			p.handleFileLoaded(gen)
		case libmpv.EventEndFile:
			p.handleEndFile(gen, ev)
		}
	}
}

func (p *libmpvPlayer) handleFileLoaded(gen uint64) {
	p.gaplessMu.Lock()
	if !p.gaplessWaitingLoad || p.gaplessPending == nil || p.generation.Load() != gen {
		p.gaplessMu.Unlock()
		return
	}
	next := *p.gaplessPending
	p.gaplessPending = nil
	p.gaplessWaitingLoad = false
	p.gaplessMu.Unlock()

	p.l.Lock()
	if p.generation.Load() != gen {
		p.l.Unlock()
		return
	}
	var played time.Duration
	if p.timer != nil {
		played = p.timer.ActualRuntime()
		p.timer.Stop()
	}
	p.curMusic = next
	p.setTrackGain(next.LoudnessGain)
	timer := p.newProgressTimer()
	p.timer = timer
	p.l.Unlock()

	p.applyVolume()
	go timer.Run()

	select {
	case p.gaplessTransition <- GaplessTransition{Music: next, PlayedTime: played}:
	default:
	}
}

func (p *libmpvPlayer) handleEndFile(gen uint64, ev libmpv.Event) {
	if p.generation.Load() != gen {
		return
	}
	switch ev.EndReason {
	case libmpv.EndFileReasonEOF:
		p.gaplessMu.Lock()
		hasGapless := p.gaplessPending != nil && p.generation.Load() == gen
		if hasGapless {
			p.gaplessWaitingLoad = true
		}
		p.gaplessMu.Unlock()
		if hasGapless {
			// Next track was appended to mpv's playlist and will fire EventFileLoaded.
			return
		}
		p.l.Lock()
		if p.generation.Load() != gen || types.State(p.state.Load()) == types.Stopped {
			p.l.Unlock()
			return
		}
		if p.timer != nil {
			p.timer.Pause()
		}
		p.l.Unlock()
		p.setState(types.Stopped)

	case libmpv.EndFileReasonError:
		slog.Error("libmpv: playback error", "code", ev.EndError, "message", ev.EndErrorString)
		p.clearGaplessState()
		p.l.Lock()
		if p.generation.Load() != gen {
			p.l.Unlock()
			return
		}
		if p.timer != nil {
			p.timer.Pause()
		}
		music := p.curMusic
		p.l.Unlock()
		if p.scheduleSourceRetry(music, gen) {
			return
		}
		p.setState(types.Interrupted)
	}
}

// scheduleSourceRetry starts a one-shot source refresh (SourceRetryPlayer) for
// the given generation.
func (p *libmpvPlayer) scheduleSourceRetry(music URLMusic, gen uint64) bool {
	p.l.Lock()
	if p.generation.Load() != gen || p.retryRefresh == nil || p.retryUsed {
		p.l.Unlock()
		return false
	}
	refresh := p.retryRefresh
	done := p.retryDone
	p.retryUsed = true
	p.l.Unlock()

	p.setState(types.Buffering)
	go p.runSourceRetry(gen, music, refresh, done)
	return true
}

func (p *libmpvPlayer) runSourceRetry(gen uint64, music URLMusic, refresh func() (string, SongType), done <-chan struct{}) {
	res, ok := refreshSourceWithCancel(done, refresh)
	select {
	case <-p.closeCh:
		return
	default:
	}
	if p.generation.Load() != gen {
		return
	}
	if !ok {
		p.setState(types.Interrupted)
		return
	}
	next := music
	next.URL = res.url
	next.Type = res.typ
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case p.retryCh <- retryRequest{gen: gen, music: next}:
	case <-p.closeCh:
	case <-timer.C:
		p.setState(types.Interrupted)
	}
}

func (p *libmpvPlayer) clearGaplessState() {
	p.gaplessMu.Lock()
	p.gaplessPending = nil
	p.gaplessWaitingLoad = false
	p.gaplessMu.Unlock()
}

func (p *libmpvPlayer) setState(state types.State) {
	p.state.Store(uint32(state))
	select {
	case p.stateChan <- state:
	case <-p.closeCh:
	case <-time.After(2 * time.Second):
	}
}

func (p *libmpvPlayer) Play(music URLMusic) {
	p.sendMusic(playRequest{music: music})
}

func (p *libmpvPlayer) PlayWithRetry(music URLMusic, done <-chan struct{}, refresh func() (string, SongType)) {
	p.sendMusic(playRequest{music: music, refresh: refresh, done: done})
}

func (p *libmpvPlayer) sendMusic(req playRequest) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case p.musicChan <- req:
	case <-p.closeCh:
	case <-timer.C:
	}
}

func (p *libmpvPlayer) CurMusic() URLMusic {
	p.l.Lock()
	defer p.l.Unlock()
	return p.curMusic
}

func (p *libmpvPlayer) Pause() {
	p.l.Lock()
	if types.State(p.state.Load()) != types.Playing {
		p.l.Unlock()
		return
	}
	if p.timer != nil {
		p.timer.Pause()
	}
	p.l.Unlock()

	if err := p.inst.SetPropertyFlag("pause", true); err != nil {
		slog.Warn("libmpv: failed to pause playback", slogx.Error(err))
	}
	p.setState(types.Paused)
}

func (p *libmpvPlayer) Resume() {
	p.l.Lock()
	curState := types.State(p.state.Load())
	if curState == types.Playing {
		p.l.Unlock()
		return
	}
	// Stop() / EOF / Error leave libmpv idle with no active file; reload the
	// track cleanly rather than unpausing an idle instance.
	if curState == types.Stopped || curState == types.Interrupted {
		curMusic := p.curMusic
		p.l.Unlock()
		if curMusic.URL != "" {
			p.Play(curMusic)
		}
		return
	}
	timer := p.timer
	p.l.Unlock()

	if err := p.inst.SetPropertyFlag("pause", false); err != nil {
		slog.Error("libmpv: failed to resume playback", slogx.Error(err))
		p.setState(types.Interrupted)
		return
	}
	if timer != nil {
		go timer.Run()
	}
	p.setState(types.Playing)
}

func (p *libmpvPlayer) Stop() {
	p.clearGaplessState()

	p.l.Lock()
	if types.State(p.state.Load()) == types.Stopped {
		p.l.Unlock()
		return
	}
	p.generation.Add(1)
	if p.timer != nil {
		p.timer.Pause()
	}
	p.l.Unlock()

	if err := p.inst.Command("stop"); err != nil {
		slog.Warn("libmpv: failed to stop playback", slogx.Error(err))
	}
	p.setState(types.Stopped)
}

func (p *libmpvPlayer) Toggle() {
	switch p.State() {
	case types.Paused, types.Stopped:
		p.Resume()
	case types.Playing:
		p.Pause()
	default:
		p.Resume()
	}
}

func (p *libmpvPlayer) Seek(duration time.Duration) {
	if duration < 0 {
		duration = 0
	}
	secs := strconv.FormatFloat(duration.Seconds(), 'f', 3, 64)
	if err := p.inst.Command("seek", secs, "absolute"); err != nil {
		slog.Warn("libmpv: seek failed", "duration", duration, slogx.Error(err))
		return
	}
	p.l.Lock()
	if p.timer != nil {
		p.timer.SetPassed(duration)
	}
	p.l.Unlock()
}

func (p *libmpvPlayer) PassedTime() time.Duration {
	if secs, err := p.inst.GetPropertyDouble("time-pos"); err == nil && secs >= 0 {
		return time.Duration(secs * float64(time.Second))
	}
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.Passed()
}

func (p *libmpvPlayer) PlayedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.ActualRuntime()
}

func (p *libmpvPlayer) TimeChan() <-chan time.Duration {
	return p.timeChan
}

func (p *libmpvPlayer) State() types.State {
	return types.State(p.state.Load())
}

func (p *libmpvPlayer) StateChan() <-chan types.State {
	return p.stateChan
}

func (p *libmpvPlayer) UpVolume() {
	p.SetVolume(p.Volume() + 5)
}

func (p *libmpvPlayer) DownVolume() {
	p.SetVolume(p.Volume() - 5)
}

func (p *libmpvPlayer) Volume() int {
	return int(p.volume.Load())
}

func (p *libmpvPlayer) SetVolume(volume int) {
	if volume > 100 {
		volume = 100
	}
	if volume < 0 {
		volume = 0
	}
	p.volume.Store(int32(volume))
	p.applyVolume()
}

func (p *libmpvPlayer) setTrackGain(gain float64) {
	p.trackGain.Store(math.Float64bits(EffectiveLoudnessGain(gain)))
}

func (p *libmpvPlayer) getTrackGain() float64 {
	return EffectiveLoudnessGain(math.Float64frombits(p.trackGain.Load()))
}

func (p *libmpvPlayer) applyVolume() {
	if p.inst == nil {
		return
	}
	vol := int(p.volume.Load())
	effective := mpvEffectiveVolume(vol, p.getTrackGain())
	if err := p.inst.SetPropertyDouble("volume", effective); err != nil {
		slog.Warn("libmpv: failed to set volume", "volume", vol, "effective", effective, slogx.Error(err))
	}
}

func (p *libmpvPlayer) Preload(music URLMusic) {
	p.gaplessMu.Lock()
	defer p.gaplessMu.Unlock()
	if p.gaplessPending != nil {
		// Clear any previously appended next track before queueing the new one
		// so mpv's playlist order stays aligned with gaplessPending.
		if err := p.inst.Command("playlist-clear"); err != nil {
			slog.Warn("libmpv: failed to clear previous preloaded entry", slogx.Error(err))
		}
		p.gaplessPending = nil
		p.gaplessWaitingLoad = false
	}
	if err := p.inst.Command("loadfile", music.URL, "append"); err != nil {
		slog.Warn("libmpv: gapless preload append failed", "url", music.URL, slogx.Error(err))
		return
	}
	m := music
	p.gaplessPending = &m
	p.gaplessWaitingLoad = false
}

func (p *libmpvPlayer) CancelPreload() {
	p.gaplessMu.Lock()
	defer p.gaplessMu.Unlock()
	hadPending := p.gaplessPending != nil
	p.gaplessPending = nil
	p.gaplessWaitingLoad = false
	if hadPending {
		if err := p.inst.Command("playlist-clear"); err != nil {
			slog.Warn("libmpv: failed to clear preloaded playlist entry", slogx.Error(err))
		}
	}
}

func (p *libmpvPlayer) GaplessTransitionChan() <-chan GaplessTransition {
	return p.gaplessTransition
}

func (p *libmpvPlayer) Close() {
	p.closeOnce.Do(func() {
		close(p.closeCh)

		p.l.Lock()
		if p.timer != nil {
			p.timer.Stop()
			p.timer = nil
		}
		p.l.Unlock()

		if p.inst != nil {
			p.inst.Wakeup()
		}
		p.wg.Wait()
		if p.inst != nil {
			p.inst.Close()
		}
	})
}
