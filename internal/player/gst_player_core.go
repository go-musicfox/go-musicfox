package player

import (
	"context"
	"log/slog"
	"math"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

// GstSourceMode controls how GStreamer pulls audio streams.
type GstSourceMode string

const (
	GstSourceModeAuto   GstSourceMode = "auto"
	GstSourceModeURI    GstSourceMode = "uri"
	GstSourceModeAppSrc GstSourceMode = "appsrc"
)

func parseGstSourceMode(raw string) GstSourceMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(GstSourceModeURI):
		return GstSourceModeURI
	case string(GstSourceModeAppSrc):
		return GstSourceModeAppSrc
	default:
		return GstSourceModeAuto
	}
}

// GstConfig configures the GStreamer playback engine.
type GstConfig struct {
	AudioSink        string
	SourceMode       GstSourceMode
	BufferDurationMs int
}

type gstPlayer struct {
	l sync.Mutex // guards curMusic, timer, buffering, userPaused, trackCancel

	pipeline   gstreamer.Pipeline
	sourceMode GstSourceMode
	openSource func(ctx context.Context, rawURL string) (gstreamer.StreamSource, error)

	ctx         context.Context
	cancel      context.CancelFunc
	trackCancel context.CancelFunc

	curMusic       URLMusic
	timer          *timex.Timer
	renderInterval time.Duration

	volume                atomic.Int32
	trackGain             atomic.Uint64 // math.Float64bits of per-track linear loudness gain
	state                 atomic.Uint32 // types.State
	generation            atomic.Uint64
	acceptingEvents       atomic.Bool
	buffering             bool
	bufferingPausePending int
	userPaused            bool

	// SourceRetryPlayer state (guarded by l for retryRefresh/retryDone/retryUsed).
	retryRefresh func() (string, SongType)
	retryDone    <-chan struct{}
	retryUsed    bool

	// gaplessMu is kept separate from l and never held across pipeline calls
	// so GStreamer's streaming thread (about-to-finish) cannot deadlock with
	// gst_element_set_state transitions.
	gaplessMu         sync.Mutex
	gaplessNext       *URLMusic
	gaplessNextSrc    gstreamer.StreamSource
	gaplessQueued     *URLMusic
	gaplessTransition chan GaplessTransition

	timeChan  chan time.Duration
	stateChan chan types.State
	musicChan chan playRequest
	retryCh   chan retryRequest

	spectrum          *PCMAnalyzer
	spectrumAvailable atomic.Bool

	closeOnce sync.Once
	closeCh   chan struct{}
	wg        sync.WaitGroup
}

func gstSpectrumWanted() bool {
	if configs.AppConfig == nil {
		return false
	}
	mainCfg := configs.AppConfig.Main
	return mainCfg.Visualizer.Enable ||
		(mainCfg.PlaybackPage.Enable && (mainCfg.PlaybackPage.ShowSpectrum || (mainCfg.PlaybackPage.ShowCover && mainCfg.PlaybackPage.EnergyBreathing))) ||
		(mainCfg.Lyric.DesktopLyrics.Enable && mainCfg.Lyric.DesktopLyrics.SpectrumEnabled && desktopLyricsAvailable)
}

func gstRenderInterval() time.Duration {
	if configs.AppConfig != nil {
		if d := spectrumAnalysisInterval(configs.AppConfig.Main); d > 0 {
			return d
		}
	}
	return 200 * time.Millisecond
}

func newGstPlayerWithPipeline(pipeline gstreamer.Pipeline, enableSpectrum bool, renderInterval time.Duration, sourceMode GstSourceMode) *gstPlayer {
	if renderInterval <= 0 {
		renderInterval = 200 * time.Millisecond
	}
	if sourceMode == "" {
		sourceMode = GstSourceModeAuto
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &gstPlayer{
		pipeline:   pipeline,
		sourceMode: sourceMode,
		openSource: func(ctx context.Context, rawURL string) (gstreamer.StreamSource, error) {
			return gstreamer.OpenStreamSource(ctx, rawURL, nil)
		},
		ctx:               ctx,
		cancel:            cancel,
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

	if enableSpectrum && pipeline.SpectrumAvailable() {
		p.spectrum = NewPCMAnalyzer(renderInterval)
		p.spectrumAvailable.Store(true)
	}

	if err := p.pipeline.SetVolume(1.0); err != nil {
		slog.Warn("gstreamer: failed to initialize volume", slogx.Error(err))
	}
	p.pipeline.SetAboutToFinish(p.onAboutToFinish)

	p.wg.Add(2)
	errorx.WaitGoStart(func() {
		defer p.wg.Done()
		p.listen()
	})
	errorx.WaitGoStart(func() {
		defer p.wg.Done()
		p.busLoop()
	})

	return p
}

func (p *gstPlayer) listen() {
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

func (p *gstPlayer) startTrack(req playRequest) {
	music := req.music
	p.clearGapless()

	// Pause bus event dispatch and bump generation before tearing down the
	// previous track so stale EOS/ERROR events cannot corrupt the new track.
	p.acceptingEvents.Store(false)
	gen := p.generation.Add(1)

	p.l.Lock()
	if req.isRetry {
		// Keep retry metadata and the one-retry budget from the original PlayWithRetry.
	} else {
		p.retryRefresh = req.refresh
		p.retryDone = req.done
		p.retryUsed = false
	}
	if p.trackCancel != nil {
		p.trackCancel()
	}
	trackCtx, trackCancel := context.WithCancel(p.ctx)
	p.trackCancel = trackCancel
	p.buffering = false
	p.bufferingPausePending = 0
	p.userPaused = false
	if p.timer != nil {
		p.timer.SetPassed(0)
		p.timer.Stop()
		p.timer = nil
	}
	p.curMusic = music
	p.setTrackGain(music.LoudnessGain)
	var consumer gstreamer.PCMHandler
	if p.spectrum != nil {
		consumer = WrapVolumeCompensatedPCM(p.Volume, p.spectrum.NewConsumer())
	}
	p.l.Unlock()

	if err := p.pipeline.SetState(gstreamer.StateReady); err != nil {
		slog.Warn("gstreamer: failed to reset pipeline to READY before track start", slogx.Error(err))
	}
	p.applyVolume()
	// Drain stale EOS/ERROR/BUFFERING messages from the previous track before
	// loading the next source so they cannot corrupt the new track's state.
	p.pipeline.FlushBus()
	if consumer != nil {
		p.pipeline.SetPCMHandler(consumer)
	}

	if err := p.loadSource(trackCtx, music.URL); err != nil {
		if trackCtx.Err() != nil {
			// Canceled by Close() or a newer track request.
			return
		}
		slog.Error("gstreamer: failed to load track source", "url", music.URL, slogx.Error(err))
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

	p.acceptingEvents.Store(true)
	if err := p.pipeline.SetState(gstreamer.StatePlaying); err != nil {
		p.acceptingEvents.Store(false)
		slog.Error("gstreamer: failed to start playback", "url", music.URL, slogx.Error(err))
		p.l.Lock()
		if p.timer == timer {
			p.timer.Stop()
			p.timer = nil
		}
		p.l.Unlock()
		if p.scheduleSourceRetry(music, gen) {
			return
		}
		p.setState(types.Interrupted)
		return
	}

	go timer.Run()
	p.setState(types.Playing)
}

// scheduleSourceRetry starts a one-shot source refresh (SourceRetryPlayer) for
// the given generation. It reports false when no refresh is available, the
// generation is stale, or this logical track was already retried once.
func (p *gstPlayer) scheduleSourceRetry(music URLMusic, gen uint64) bool {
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

func (p *gstPlayer) runSourceRetry(gen uint64, music URLMusic, refresh func() (string, SongType), done <-chan struct{}) {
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

func (p *gstPlayer) shouldUseAppSrc(rawURL string) bool {
	if !p.pipeline.AppSrcAvailable() {
		return false
	}
	switch p.sourceMode {
	case GstSourceModeAppSrc:
		return true
	case GstSourceModeURI:
		return false
	default:
		return isHTTPURL(rawURL) && !p.pipeline.HTTPURIAvailable()
	}
}

func (p *gstPlayer) loadSource(ctx context.Context, rawURL string) error {
	if p.shouldUseAppSrc(rawURL) {
		src, err := p.openSource(ctx, rawURL)
		if err != nil {
			return err
		}
		return p.pipeline.SetAppSrc(src)
	}
	return p.pipeline.SetURI(normalizeGstURI(rawURL))
}

func (p *gstPlayer) newProgressTimer() *timex.Timer {
	return timex.NewTimer(timex.Options{
		Duration:       8760 * time.Hour,
		TickerInternal: p.renderInterval,
		OnRun:          func(bool) {},
		OnPause:        func() {},
		OnDone:         func(bool) {},
		OnTick: func() {
			pos, ok := p.pipeline.QueryPosition()
			if !ok {
				return
			}
			select {
			case p.timeChan <- pos:
			default:
			}
		},
	})
}

func (p *gstPlayer) busLoop() {
	for {
		select {
		case <-p.closeCh:
			return
		default:
		}

		if !p.acceptingEvents.Load() {
			timer := time.NewTimer(5 * time.Millisecond)
			select {
			case <-p.closeCh:
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}

		gen := p.generation.Load()
		ev, ok := p.pipeline.PollBus(100 * time.Millisecond)
		if !ok {
			continue
		}

		select {
		case <-p.closeCh:
			return
		default:
		}

		if p.generation.Load() != gen {
			continue
		}

		switch ev.Kind {
		case gstreamer.BusEventEOS:
			p.handleEOS(gen)
		case gstreamer.BusEventError:
			p.handleError(gen, ev.ErrMessage, ev.DebugInfo)
		case gstreamer.BusEventBuffering:
			p.handleBuffering(gen, ev.BufferingPercent)
		case gstreamer.BusEventStreamStart:
			p.handleStreamStart(gen)
		case gstreamer.BusEventStateChanged:
			if ev.FromPipeline {
				slog.Debug("gstreamer: pipeline state changed",
					"old", ev.OldState.String(),
					"new", ev.NewState.String(),
					"pending", ev.PendingState.String(),
				)
				if ev.PendingState == gstreamer.StateVoidPending {
					p.handleStateChanged(gen, ev.NewState)
				}
			}
		}
	}
}

func (p *gstPlayer) handleStateChanged(gen uint64, newState gstreamer.State) {
	p.l.Lock()
	if p.generation.Load() != gen || !p.acceptingEvents.Load() {
		p.l.Unlock()
		return
	}
	curState := types.State(p.state.Load())
	switch newState {
	case gstreamer.StatePaused:
		if p.buffering {
			if p.bufferingPausePending > 0 {
				p.bufferingPausePending--
			}
			p.l.Unlock()
			return
		}
		// Absorb a delayed async StatePaused emitted by our own earlier
		// buffering pause even if percent>=100 already cleared p.buffering.
		if p.bufferingPausePending > 0 {
			p.bufferingPausePending--
			p.l.Unlock()
			return
		}
		if curState != types.Playing {
			p.l.Unlock()
			return
		}
		if p.timer != nil {
			p.timer.Pause()
		}
		p.l.Unlock()
		p.setState(types.Paused)
	case gstreamer.StatePlaying:
		p.bufferingPausePending = 0
		if p.buffering || curState != types.Paused || p.userPaused {
			p.l.Unlock()
			return
		}
		timer := p.timer
		p.l.Unlock()
		if timer != nil {
			go timer.Run()
		}
		p.setState(types.Playing)
	case gstreamer.StateReady, gstreamer.StateNull:
		if p.buffering || (curState != types.Playing && curState != types.Paused) {
			p.l.Unlock()
			return
		}
		p.bufferingPausePending = 0
		if p.timer != nil {
			p.timer.Pause()
		}
		p.l.Unlock()
		p.setState(types.Stopped)
	default:
		p.l.Unlock()
	}
}

func (p *gstPlayer) handleEOS(gen uint64) {
	p.l.Lock()
	if p.generation.Load() != gen {
		p.l.Unlock()
		return
	}
	curState := types.State(p.state.Load())
	if curState == types.Stopped || curState == types.Interrupted {
		p.l.Unlock()
		return
	}
	p.acceptingEvents.Store(false)
	p.buffering = false
	p.bufferingPausePending = 0
	if p.timer != nil {
		p.timer.Pause()
	}
	p.l.Unlock()

	p.clearGapless()
	if err := p.pipeline.SetState(gstreamer.StateReady); err != nil {
		slog.Warn("gstreamer: failed to set READY after EOS", slogx.Error(err))
	}
	if p.generation.Load() == gen {
		p.setState(types.Stopped)
	}
}

func (p *gstPlayer) handleError(gen uint64, errMsg, debugInfo string) {
	p.l.Lock()
	if p.generation.Load() != gen {
		p.l.Unlock()
		return
	}
	slog.Error("gstreamer: playback error", "message", errMsg, "debug", debugInfo)
	p.acceptingEvents.Store(false)
	p.buffering = false
	p.bufferingPausePending = 0
	if p.timer != nil {
		p.timer.Pause()
	}
	music := p.curMusic
	p.l.Unlock()

	p.clearGapless()
	if err := p.pipeline.SetState(gstreamer.StateNull); err != nil {
		slog.Warn("gstreamer: failed to set NULL after playback error", slogx.Error(err))
	}
	if p.generation.Load() != gen {
		return
	}
	if p.scheduleSourceRetry(music, gen) {
		return
	}
	p.setState(types.Interrupted)
}

func (p *gstPlayer) handleBuffering(gen uint64, percent int) {
	p.l.Lock()
	if p.generation.Load() != gen {
		p.l.Unlock()
		return
	}
	if percent < 100 {
		if !p.buffering && !p.userPaused && types.State(p.state.Load()) == types.Playing {
			p.buffering = true
			p.bufferingPausePending++
			if p.timer != nil {
				p.timer.Pause()
			}
			p.l.Unlock()
			if err := p.pipeline.SetState(gstreamer.StatePaused); err != nil {
				slog.Warn("gstreamer: failed to pause pipeline for buffering", slogx.Error(err))
				p.l.Lock()
				if p.generation.Load() == gen && p.bufferingPausePending > 0 {
					p.bufferingPausePending--
				}
				p.l.Unlock()
			}
			return
		}
		p.l.Unlock()
		return
	}

	if p.buffering {
		p.buffering = false
		shouldResume := !p.userPaused && types.State(p.state.Load()) == types.Playing
		timer := p.timer
		p.l.Unlock()
		if shouldResume {
			if err := p.pipeline.SetState(gstreamer.StatePlaying); err != nil {
				slog.Warn("gstreamer: failed to resume pipeline after buffering", slogx.Error(err))
				return
			}
			if timer != nil {
				go timer.Run()
			}
		}
		return
	}
	p.l.Unlock()
}

func (p *gstPlayer) onAboutToFinish() {
	p.gaplessMu.Lock()
	if p.gaplessNext == nil {
		p.gaplessMu.Unlock()
		return
	}
	next := *p.gaplessNext
	nextSrc := p.gaplessNextSrc
	p.gaplessNext = nil
	p.gaplessNextSrc = nil
	p.gaplessQueued = &next
	p.gaplessMu.Unlock()

	var err error
	if nextSrc != nil {
		err = p.pipeline.SetAppSrc(nextSrc)
	} else if !p.shouldUseAppSrc(next.URL) {
		err = p.pipeline.SetURI(normalizeGstURI(next.URL))
	} else {
		// Preload did not supply an opened StreamSource; avoid blocking GStreamer's
		// streaming thread on network I/O and let normal EOS advance cleanly.
		err = gstreamer.ErrAppSrcUnavailable
	}
	if err != nil {
		slog.Warn("gstreamer: gapless transition queue failed", "url", next.URL, slogx.Error(err))
		p.gaplessMu.Lock()
		p.gaplessQueued = nil
		p.gaplessMu.Unlock()
	}
}

func (p *gstPlayer) handleStreamStart(gen uint64) {
	p.gaplessMu.Lock()
	if p.gaplessQueued == nil || p.generation.Load() != gen {
		p.gaplessMu.Unlock()
		return
	}
	next := *p.gaplessQueued
	p.gaplessQueued = nil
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

	transition := GaplessTransition{
		Music:      next,
		PlayedTime: played,
	}
	select {
	case p.gaplessTransition <- transition:
	default:
	}
}

func (p *gstPlayer) clearGapless() {
	p.gaplessMu.Lock()
	oldSrc := p.gaplessNextSrc
	p.gaplessNext = nil
	p.gaplessNextSrc = nil
	p.gaplessQueued = nil
	p.gaplessMu.Unlock()

	if oldSrc != nil {
		_ = oldSrc.Close()
	}
}

func (p *gstPlayer) setState(state types.State) {
	p.state.Store(uint32(state))
	select {
	case p.stateChan <- state:
	case <-p.closeCh:
	case <-time.After(2 * time.Second):
	}
}

func (p *gstPlayer) Play(music URLMusic) {
	p.sendMusic(playRequest{music: music})
}

func (p *gstPlayer) PlayWithRetry(music URLMusic, done <-chan struct{}, refresh func() (string, SongType)) {
	p.sendMusic(playRequest{music: music, refresh: refresh, done: done})
}

func (p *gstPlayer) sendMusic(req playRequest) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case p.musicChan <- req:
	case <-p.closeCh:
	case <-timer.C:
	}
}

func (p *gstPlayer) CurMusic() URLMusic {
	p.l.Lock()
	defer p.l.Unlock()
	return p.curMusic
}

func (p *gstPlayer) Pause() {
	p.l.Lock()
	if types.State(p.state.Load()) != types.Playing {
		p.l.Unlock()
		return
	}
	p.userPaused = true
	p.buffering = false
	p.bufferingPausePending = 0
	if p.timer != nil {
		p.timer.Pause()
	}
	p.l.Unlock()

	if err := p.pipeline.SetState(gstreamer.StatePaused); err != nil {
		slog.Warn("gstreamer: failed to pause pipeline", slogx.Error(err))
	}
	p.setState(types.Paused)
}

func (p *gstPlayer) Resume() {
	p.l.Lock()
	curState := types.State(p.state.Load())
	if curState == types.Playing {
		p.l.Unlock()
		return
	}
	// Stop() / EOS / Error move the pipeline to READY/NULL and tear down appsrc;
	// reload the current track cleanly rather than unpausing an empty pipeline.
	if curState == types.Stopped || curState == types.Interrupted {
		curMusic := p.curMusic
		p.l.Unlock()
		if curMusic.URL != "" {
			p.Play(curMusic)
		}
		return
	}
	p.userPaused = false
	p.buffering = false
	timer := p.timer
	p.l.Unlock()

	if err := p.pipeline.SetState(gstreamer.StatePlaying); err != nil {
		slog.Error("gstreamer: failed to resume playback", slogx.Error(err))
		p.setState(types.Interrupted)
		return
	}
	if timer != nil {
		go timer.Run()
	}
	p.setState(types.Playing)
}

func (p *gstPlayer) Stop() {
	p.clearGapless()

	p.l.Lock()
	if types.State(p.state.Load()) == types.Stopped {
		p.l.Unlock()
		return
	}
	if p.trackCancel != nil {
		p.trackCancel()
		p.trackCancel = nil
	}
	p.acceptingEvents.Store(false)
	p.generation.Add(1)
	p.userPaused = true
	p.buffering = false
	p.bufferingPausePending = 0
	if p.timer != nil {
		p.timer.Pause()
	}
	p.l.Unlock()

	if err := p.pipeline.SetState(gstreamer.StateReady); err != nil {
		slog.Warn("gstreamer: failed to stop pipeline", slogx.Error(err))
	}
	p.setState(types.Stopped)
}

func (p *gstPlayer) Toggle() {
	switch p.State() {
	case types.Paused, types.Stopped:
		p.Resume()
	case types.Playing:
		p.Pause()
	default:
		p.Resume()
	}
}

func (p *gstPlayer) Seek(duration time.Duration) {
	if duration < 0 {
		duration = 0
	}
	if !p.pipeline.Seek(duration) {
		slog.Warn("gstreamer: seek failed", "position", duration)
		return
	}
	p.l.Lock()
	if p.timer != nil {
		p.timer.SetPassed(duration)
	}
	p.l.Unlock()
}

func (p *gstPlayer) PassedTime() time.Duration {
	if pos, ok := p.pipeline.QueryPosition(); ok {
		return pos
	}
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.Passed()
}

func (p *gstPlayer) PlayedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.ActualRuntime()
}

func (p *gstPlayer) TimeChan() <-chan time.Duration {
	return p.timeChan
}

func (p *gstPlayer) State() types.State {
	return types.State(p.state.Load())
}

func (p *gstPlayer) StateChan() <-chan types.State {
	return p.stateChan
}

func (p *gstPlayer) Spectrum() SpectrumFrame {
	if p.spectrum == nil {
		return SpectrumFrame{}
	}
	return p.spectrum.Spectrum()
}

func (p *gstPlayer) RawSamples(dst RawSampleFrame) RawSampleFrame {
	if p.spectrum == nil {
		return RawSampleFrame{}
	}
	return p.spectrum.RawSamples(dst)
}

func (p *gstPlayer) SpectrumAvailable() bool {
	return p.spectrumAvailable.Load()
}

func (p *gstPlayer) UpVolume() {
	p.SetVolume(p.Volume() + 5)
}

func (p *gstPlayer) DownVolume() {
	p.SetVolume(p.Volume() - 5)
}

func (p *gstPlayer) Volume() int {
	return int(p.volume.Load())
}

func (p *gstPlayer) SetVolume(volume int) {
	if volume > 100 {
		volume = 100
	}
	if volume < 0 {
		volume = 0
	}
	p.volume.Store(int32(volume))
	p.applyVolume()
}

func (p *gstPlayer) setTrackGain(gain float64) {
	p.trackGain.Store(math.Float64bits(EffectiveLoudnessGain(gain)))
}

func (p *gstPlayer) getTrackGain() float64 {
	return EffectiveLoudnessGain(math.Float64frombits(p.trackGain.Load()))
}

func (p *gstPlayer) applyVolume() {
	if p.pipeline == nil {
		return
	}
	vol := int(p.volume.Load())
	effective := linearEffectiveVolume(vol, p.getTrackGain(), gstMaxLinearVolume)
	if err := p.pipeline.SetVolume(effective); err != nil {
		slog.Warn("gstreamer: failed to set volume", "volume", vol, "effective", effective, slogx.Error(err))
	}
}

func (p *gstPlayer) Preload(music URLMusic) {
	var openedSrc gstreamer.StreamSource
	if p.shouldUseAppSrc(music.URL) {
		src, err := p.openSource(p.ctx, music.URL)
		if err != nil {
			slog.Warn("gstreamer: gapless appsrc preload open failed", "url", music.URL, slogx.Error(err))
			return
		}
		openedSrc = src
	}

	var oldSrc gstreamer.StreamSource
	p.gaplessMu.Lock()
	select {
	case <-p.closeCh:
		p.gaplessMu.Unlock()
		if openedSrc != nil {
			_ = openedSrc.Close()
		}
		return
	default:
	}
	oldSrc = p.gaplessNextSrc
	m := music
	p.gaplessNext = &m
	p.gaplessNextSrc = openedSrc
	p.gaplessMu.Unlock()

	if oldSrc != nil {
		_ = oldSrc.Close()
	}
}

func (p *gstPlayer) CancelPreload() {
	p.clearGapless()
}

func (p *gstPlayer) GaplessTransitionChan() <-chan GaplessTransition {
	return p.gaplessTransition
}

func (p *gstPlayer) Close() {
	p.closeOnce.Do(func() {
		close(p.closeCh)
		p.cancel()
		p.clearGapless()

		p.l.Lock()
		if p.trackCancel != nil {
			p.trackCancel()
			p.trackCancel = nil
		}
		if p.timer != nil {
			p.timer.Stop()
			p.timer = nil
		}
		p.l.Unlock()

		// Wake PollBus and wait for listen/busLoop goroutines to exit BEFORE
		// closing the native GStreamer pipeline to avoid C object UAF.
		if p.pipeline != nil {
			p.pipeline.Wakeup()
		}
		p.wg.Wait()

		if p.pipeline != nil {
			p.pipeline.Close()
		}
		if p.spectrum != nil {
			p.spectrum.Close()
		}
	})
}

func isHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://")
}

// normalizeGstURI converts local filesystem paths into RFC 3986 file:// URIs
// while passing through strings that already carry a URI scheme (http, https,
// file, etc.).
func normalizeGstURI(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "://") {
		return trimmed
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		absPath = trimmed
	}
	u := url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(absPath),
	}
	return u.String()
}
