package player

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/effects"
	"github.com/gopxl/beep/speaker"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/filex"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

const (
	sampleRate       = beep.SampleRate(44100)
	resampleQuiality = 4
)

type beepPlayer struct {
	l sync.Mutex

	startCancel context.CancelFunc
	curMusic    URLMusic
	timer       *timex.Timer

	cacheReader      *os.File
	cacheWriter      *os.File
	cacheDownloaded  bool
	cacheDone        <-chan struct{}
	gaplessCachePath string

	curStreamer beep.StreamSeekCloser
	curFormat   beep.Format

	state             atomic.Uint32 // types.State, atomically read/written (setState runs under p.l; State() is called from the UI thread)
	ctrl              *beep.Ctrl
	volume            *effects.Volume
	timeChan          chan time.Duration
	stateChan         chan types.State
	musicChan         chan URLMusic
	httpClient        *http.Client
	gapless           *gaplessState
	gaplessOutput     beep.Streamer
	gaplessOutputRate beep.SampleRate

	close chan struct{}

	spectrum         *PCMAnalyzer
	spectrumConsumer func(sampleRate float64, samplesL, samplesR []float32)
}

func NewBeepPlayer() *beepPlayer {
	p := &beepPlayer{
		timeChan:  make(chan time.Duration, 1),
		stateChan: make(chan types.State, 10),
		musicChan: make(chan URLMusic, 1),
		ctrl: &beep.Ctrl{
			Paused: false,
		},
		volume: &effects.Volume{
			Base:   2,
			Silent: false,
		},
		httpClient: &http.Client{},
		close:      make(chan struct{}),
	}
	if configs.AppConfig.Player.GaplessEnabled() {
		p.gapless = newGaplessState()
	}

	if configs.AppConfig.Main.Visualizer.Enable || (configs.AppConfig.Main.PlaybackPage.Enable && (configs.AppConfig.Main.PlaybackPage.ShowSpectrum || (configs.AppConfig.Main.PlaybackPage.ShowCover && configs.AppConfig.Main.PlaybackPage.EnergyBreathing))) || (configs.AppConfig.Main.Lyric.DesktopLyrics.Enable && configs.AppConfig.Main.Lyric.DesktopLyrics.SpectrumEnabled && desktopLyricsAvailable) {
		p.spectrum = NewPCMAnalyzer(spectrumAnalysisInterval(configs.AppConfig.Main))
	}

	p.state.Store(uint32(types.Stopped))

	errorx.WaitGoStart(p.listen)

	return p
}

// listen 开始监听
func (p *beepPlayer) listen() {
	var (
		done       = make(chan struct{}, 1)
		copied     <-chan error
		err        error
		ctx        context.Context
		cancel     context.CancelFunc
		prevSongId int64
		failures   int // Consecutive Beep failures, independent of URL resolution in the UI.
		doneHandle = func() {
			select {
			case done <- struct{}{}:
			case <-p.close:
			}
		}
	)

	if err = speaker.Init(sampleRate, sampleRate.N(time.Millisecond*200)); err != nil {
		panic(err)
	}

	// Clear outside p.l: the speaker callback takes that lock too.
	clearSpeaker := func() {
		speaker.Clear()
		// Drop the previous stream's completion if it raced with Clear.
		select {
		case <-done:
		default:
		}
	}
	failed := func(err error) {
		cancel()
		copied = nil
		prevSongId = 0
		p.reset()
		// Request errors may contain a signed media URL.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		slog.Error("audio playback failed", "song_id", p.curMusic.Id, "error", err)
		// Even if already stopped, notify the queue exactly once.
		failures++
		if failures < configs.AppConfig.Player.MaxPlayErrCount {
			p.setState(types.Stopped)
		} else {
			failures = 0
			p.setState(types.Interrupted)
		}
	}

	cacheFile := filepath.Join(app.RuntimeDir(), "beep_playing")
	for {
		select {
		case <-p.close:
			if cancel != nil {
				cancel()
			}
			return
		case <-done:
			p.Stop()
		case copyErr := <-copied:
			copied = nil
			p.l.Lock()
			if ctx.Err() != nil || p.curStreamer == nil || p.cacheDownloaded {
				p.l.Unlock()
				continue
			}
			if copyErr == nil && p.needsMP3Reload() {
				copyErr = p.reloadMP3(cacheFile)
			}
			// Wake any speaker retry before waiting for the mixer lock.
			cancel()
			if copyErr != nil {
				p.l.Unlock()
				clearSpeaker()
				p.l.Lock()
				failed(copyErr)
			} else {
				p.cacheDownloaded = true
				p.cacheDone = nil
				prevSongId = p.curMusic.Id
				failures = 0
			}
			p.l.Unlock()
		case music := <-p.musicChan:
			if cancel != nil {
				cancel()
			}
			clearSpeaker()
			p.l.Lock()
			select {
			case <-p.close:
				p.l.Unlock()
				return
			default:
			}
			// curMusic is read by CurMusic() (UI thread) under p.l, so assign
			// it while holding the lock too.
			p.curMusic = music
			p.pausedNoLock()
			copied = nil
			p.reset()
			ctx, cancel = context.WithCancel(context.Background())

			if prevSongId == 0 || prevSongId != p.curMusic.Id || !filex.FileOrDirExists(cacheFile) {
				prevSongId = 0
				// FIXME: 先这样处理，暂时没想到更好的办法
				_ = os.Remove(cacheFile)
				if p.cacheReader, err = os.OpenFile(cacheFile, os.O_CREATE|os.O_TRUNC|os.O_RDONLY, 0o666); err != nil {
					goto startFailed
				}
				if p.cacheWriter, err = os.OpenFile(cacheFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666); err != nil {
					goto startFailed
				}

				r, w := p.cacheReader, p.cacheWriter
				p.startCancel = cancel
				p.l.Unlock()
				copied, err = bufferBeepCache(ctx, p.httpClient, music.URL, r, w)
				p.l.Lock()
				p.startCancel = nil
				if ctx.Err() != nil {
					copied = nil
					p.reset()
					p.l.Unlock()
					continue
				}
				if err != nil {
					goto startFailed
				}
				p.cacheDownloaded = copied == nil
				if copied != nil {
					p.cacheDone = ctx.Done()
				}
			} else {
				// 单曲循环以及歌单只有一首歌时不再请求网络
				p.cacheDownloaded = true
				if p.cacheReader, err = os.OpenFile(cacheFile, os.O_RDONLY, 0o666); err != nil {
					goto startFailed
				}
			}

			// 音源声明（扩展名/API）可能与实际内容不符（如云盘 FLAC 声明为 mp3），
			// 解码前按内容嗅探修正类型，避免 gapless 重载分支与 Seek 门控误判。
			if t, sniffed := sniffFormat(p.cacheReader); sniffed {
				p.curMusic.Type = t
			}

			if p.curStreamer, p.curFormat, err = decodeSong(p.curMusic.Type, p.cacheReader, p.curMusic.Duration, p.cacheDownloaded); err != nil {
				goto startFailed
			}

			slog.Info("current song sample rate", slog.Int("sample_rate", int(p.curFormat.SampleRate)))

			if p.spectrum != nil {
				p.spectrumConsumer = p.spectrum.NewConsumer()
			}

			p.ctrl.Streamer = beep.Seq(p.resampleStreamer(p.curFormat.SampleRate), beep.Callback(doneHandle))
			p.volume.Streamer = p.ctrl
			speaker.Play(p.volume)

			// 计时器
			p.timer = timex.NewTimer(timex.Options{
				Duration:       8760 * time.Hour,
				TickerInternal: configs.AppConfig.Main.FrameRate.Interval(),
				OnRun:          func(started bool) {},
				OnPause:        func() {},
				OnDone:         func(stopped bool) {},
				OnTick: func() {
					// Guard with p.l: curStreamer/curFormat are replaced (and
					// curStreamer set to nil) under p.l by reset() during song
					// switches. Reading them lock-free from the timer goroutine
					// races with that and can panic on a nil interface.
					p.l.Lock()
					defer p.l.Unlock()
					if p.curStreamer == nil || p.curFormat.SampleRate == 0 {
						return
					}
					select {
					case p.timeChan <- time.Duration(p.curStreamer.Position()) * time.Second / time.Duration(p.curFormat.SampleRate):
					default:
					}
				},
			})
			p.resumeNoLock()
			if p.cacheDownloaded {
				prevSongId = p.curMusic.Id
			}
			// A streaming MP3 still has to pass the final indexed decode.
			if p.cacheDownloaded || !p.needsMP3Reload() {
				failures = 0
			}
			p.l.Unlock()
			continue

		startFailed:
			failed(err)
			p.l.Unlock()
		}
	}
}

func (p *beepPlayer) needsMP3Reload() bool {
	return p.curMusic.Type == Mp3 && configs.AppConfig.Player.Beep.Mp3Decoder != types.BeepMiniMp3Decoder
}

// Build the full index on a separate cursor before replacing the live decoder.
func (p *beepPlayer) reloadMP3(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	next, format, err := decodeSong(Mp3, file, p.curMusic.Duration, true)
	if err != nil {
		_ = file.Close()
		return err
	}
	pos := min(p.curStreamer.Position(), next.Len()-1)
	if pos > 0 {
		if err := next.Seek(pos); err != nil {
			_ = next.Close()
			return err
		}
	}
	_ = p.curStreamer.Close()
	p.curStreamer, p.curFormat, p.cacheReader = next, format, file
	return nil
}

// Play 播放音乐
func (p *beepPlayer) Play(music URLMusic) {
	p.l.Lock()
	if p.startCancel != nil {
		p.startCancel()
	}
	p.l.Unlock()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case p.musicChan <- music:
	case <-timer.C:
	}
}

func (p *beepPlayer) Preload(music URLMusic) {
	if p.gapless != nil {
		p.l.Lock()
		fromID := p.curMusic.Id
		outputRate := p.gaplessOutputRate
		if outputRate == 0 {
			outputRate = p.curFormat.SampleRate
		}
		p.l.Unlock()
		p.gapless.preload(fromID, music, outputRate, p.httpClient, p.close)
	}
}

func (p *beepPlayer) CancelPreload() {
	if p.gapless != nil {
		p.gapless.cancel()
	}
}

func (p *beepPlayer) GaplessTransitionChan() <-chan GaplessTransition {
	if p.gapless == nil {
		return nil
	}
	return p.gapless.transitions
}

func (p *beepPlayer) CurMusic() URLMusic {
	p.l.Lock()
	defer p.l.Unlock()
	return p.curMusic
}

func (p *beepPlayer) setState(state types.State) {
	p.state.Store(uint32(state))
	select {
	case p.stateChan <- state:
	case <-time.After(time.Second * 2):
	}
}

// State 当前状态
func (p *beepPlayer) State() types.State {
	return types.State(p.state.Load())
}

// StateChan 状态发生变更
func (p *beepPlayer) StateChan() <-chan types.State {
	return p.stateChan
}

func (p *beepPlayer) PassedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.curStreamer == nil {
		return 0
	}
	return time.Duration(p.curStreamer.Position()) * time.Second / time.Duration(p.curFormat.SampleRate)
}

func (p *beepPlayer) PlayedTime() time.Duration {
	p.l.Lock()
	defer p.l.Unlock()
	if p.timer == nil {
		return 0
	}
	return p.timer.ActualRuntime()
}

// TimeChan 获取定时器
func (p *beepPlayer) TimeChan() <-chan time.Duration {
	return p.timeChan
}

func (p *beepPlayer) Seek(duration time.Duration) {
	if duration < 0 || !p.cacheDownloaded {
		return
	}
	// FIXME: 暂时仅对MP3格式提供跳转功能
	// FLAC格式(其他未测)跳转会占用大量CPU资源，比特率越高占用越高
	// 导致Seek方法卡住20-40秒的时间，之后方可随意跳转
	// minimp3未实现Seek
	if p.curStreamer == nil || p.curMusic.Type != Mp3 || configs.AppConfig.Player.Beep.Mp3Decoder == types.BeepMiniMp3Decoder {
		return
	}
	if types.State(p.state.Load()) == types.Playing || types.State(p.state.Load()) == types.Paused {
		speaker.Lock()
		newPos := p.curFormat.SampleRate.N(duration)

		if newPos < 0 {
			newPos = 0
		}
		if newPos >= p.curStreamer.Len() {
			newPos = p.curStreamer.Len() - 1
		}
		if p.curStreamer != nil {
			err := p.curStreamer.Seek(newPos)
			if err != nil {
				slog.Error("seek error", slogx.Error(err))
			}
		}
		if p.timer != nil {
			p.timer.SetPassed(duration)
		}
		speaker.Unlock()
	}
}

// UpVolume 调大音量
func (p *beepPlayer) UpVolume() {
	if p.volume.Volume >= 0 {
		return
	}
	p.l.Lock()
	defer p.l.Unlock()

	p.volume.Silent = false
	p.volume.Volume += 0.25
}

// DownVolume 调小音量
func (p *beepPlayer) DownVolume() {
	if p.volume.Volume <= -5 {
		return
	}

	p.l.Lock()
	defer p.l.Unlock()

	p.volume.Volume -= 0.25
	if p.volume.Volume <= -5 {
		p.volume.Silent = true
	}
}

func (p *beepPlayer) Volume() int {
	p.l.Lock()
	defer p.l.Unlock()
	floatVolume := (p.volume.Volume + 5) * 100 / 5
	return int(math.Floor(floatVolume + 0.5 + 1e-9)) // 转为0~100存储
}

func (p *beepPlayer) SetVolume(volume int) {
	if volume > 100 {
		volume = 100
	}
	if volume < 0 {
		volume = 0
	}

	p.l.Lock()
	defer p.l.Unlock()
	p.volume.Volume = float64(volume)*5/100 - 5
}

func (p *beepPlayer) pausedNoLock() {
	if types.State(p.state.Load()) != types.Playing {
		return
	}
	p.ctrl.Paused = true
	if p.timer != nil {
		p.timer.Pause()
	}
	p.setState(types.Paused)
}

// Pause 暂停播放
func (p *beepPlayer) Pause() {
	p.l.Lock()
	defer p.l.Unlock()
	p.pausedNoLock()
}

func (p *beepPlayer) resumeNoLock() {
	if types.State(p.state.Load()) == types.Playing {
		return
	}
	// Without a timer no song has been decoded yet; keep the Stopped state so
	// a later Pause/Stop can't dereference a nil timer and so listen() starts
	// the timer once the first song is ready.
	if p.timer == nil {
		return
	}
	p.ctrl.Paused = false
	go p.timer.Run()
	p.setState(types.Playing)
}

// Resume 继续播放
func (p *beepPlayer) Resume() {
	p.l.Lock()
	defer p.l.Unlock()
	p.resumeNoLock()
}

func (p *beepPlayer) stopNoLock() {
	if types.State(p.state.Load()) == types.Stopped {
		return
	}
	p.ctrl.Paused = true
	if p.timer != nil {
		p.timer.Pause()
	}
	p.setState(types.Stopped)
}

// Stop 停止
func (p *beepPlayer) Stop() {
	p.l.Lock()
	defer p.l.Unlock()
	if p.startCancel != nil {
		p.startCancel()
	}
	p.stopNoLock()
}

// Toggle 切换状态
func (p *beepPlayer) Toggle() {
	switch p.State() {
	case types.Paused, types.Stopped:
		p.Resume()
	case types.Playing:
		p.Pause()
	default:
		p.Resume()
	}
}

// Close 关闭
func (p *beepPlayer) Close() {
	p.l.Lock()
	select {
	case <-p.close:
		p.l.Unlock()
		return
	default:
		close(p.close)
	}
	if p.startCancel != nil {
		p.startCancel()
	}
	p.l.Unlock()
	speaker.Clear()
	p.l.Lock()
	p.reset()
	if p.spectrum != nil {
		p.spectrum.Close()
	}
	p.l.Unlock()
	speaker.Close()
}

func (p *beepPlayer) reset() {
	p.CancelPreload()
	// 关闭旧计时器
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.cacheReader != nil {
		_ = p.cacheReader.Close()
		p.cacheReader = nil
	}
	if p.cacheWriter != nil {
		_ = p.cacheWriter.Close()
		p.cacheWriter = nil
	}
	if p.gaplessCachePath != "" {
		_ = os.Remove(p.gaplessCachePath)
		p.gaplessCachePath = ""
	}
	if p.curStreamer != nil {
		_ = p.curStreamer.Close()
		p.curStreamer = nil
	}
	p.cacheDownloaded = false
	p.cacheDone = nil
	p.spectrumConsumer = nil
	p.gaplessOutput = nil
	p.gaplessOutputRate = 0
}

func (p *beepPlayer) streamer(samples [][2]float64) (n int, ok bool) {
	filled := 0
	retry := 4
	for {
		p.l.Lock()
		if p.curStreamer == nil || filled >= len(samples) {
			p.l.Unlock()
			return filled, filled == len(samples)
		}

		current := beep.Streamer(p.curStreamer)
		if p.gaplessOutput != nil {
			current = p.gaplessOutput
		}
		var prepared *preparedGapless
		chunk, streamOK, switched := streamAcrossBoundary(samples[filled:], current, func() beep.Streamer {
			if p.gapless != nil {
				prepared = p.gapless.takeIfReady(p.curMusic.Id)
			}
			if prepared == nil {
				return nil
			}
			return prepared.stream
		})
		filled += chunk
		if switched {
			p.finishGapless(prepared)
		}

		// Spectrum: feed PCM samples to analyzer.
		if p.spectrumConsumer != nil && chunk > 0 {
			samplesL := make([]float32, chunk)
			samplesR := make([]float32, chunk)
			for i := 0; i < chunk; i++ {
				samplesL[i] = float32(samples[filled-chunk+i][0])
				samplesR[i] = float32(samples[filled-chunk+i][1])
			}
			p.spectrumConsumer(float64(sampleRate), samplesL, samplesR)
		}

		err := p.curStreamer.Err()
		downloaded := p.cacheDownloaded
		// Linux libFLAC exposes normal end of stream through Err().
		// A completed cache cannot gain more samples by waiting.
		if (downloaded && err == io.EOF) || (err == nil && (streamOK || downloaded)) {
			p.l.Unlock()
			return filled, streamOK
		}
		if filled == len(samples) {
			p.l.Unlock()
			if err == nil && !downloaded {
				return filled, true
			}
			return filled, streamOK
		}
		if retry == 0 {
			p.resumeNoLock()
			p.l.Unlock()
			return filled, streamOK
		}

		p.pausedNoLock()
		cacheDone := p.cacheDone
		p.l.Unlock()
		var finished bool
		select {
		case <-cacheDone:
			finished = true
		case <-time.After(time.Second * 5):
			retry--
		case <-p.close:
			return filled, streamOK
		}
		p.l.Lock()
		if finished && !p.cacheDownloaded {
			p.l.Unlock()
			return filled, false
		}
		if p.curStreamer != nil {
			errorx.ResetError(p.curStreamer)
			p.resumeNoLock()
		}
		p.l.Unlock()
	}
}

func (p *beepPlayer) finishGapless(prepared *preparedGapless) {
	old := p.curStreamer
	var playedTime time.Duration
	if p.timer != nil {
		playedTime = p.timer.ActualRuntime()
	}
	if p.cacheReader != nil {
		_ = p.cacheReader.Close()
	}
	if p.cacheWriter != nil {
		_ = p.cacheWriter.Close()
		p.cacheWriter = nil
	}
	if p.gaplessCachePath != "" {
		_ = os.Remove(p.gaplessCachePath)
	}
	p.curMusic = prepared.music
	p.curStreamer = prepared.raw
	p.curFormat = prepared.format
	p.gaplessOutput = prepared.stream
	p.cacheReader = prepared.file
	p.gaplessCachePath = prepared.file.Name()
	p.cacheDownloaded = true
	if p.timer != nil {
		p.timer.Reset()
	}
	if old != nil {
		_ = old.Close()
	}
	select {
	case p.gapless.transitions <- GaplessTransition{Music: prepared.music, PlayedTime: playedTime}:
	default:
	}
}

func (p *beepPlayer) resampleStreamer(old beep.SampleRate) beep.Streamer {
	if p.gapless != nil {
		p.gaplessOutputRate = old
	}
	if old == sampleRate {
		return beep.StreamerFunc(p.streamer)
	}
	return beep.Resample(resampleQuiality, old, sampleRate, beep.StreamerFunc(p.streamer))
}

func (p *beepPlayer) Spectrum() SpectrumFrame {
	if p.spectrum == nil {
		return SpectrumFrame{}
	}
	return p.spectrum.Spectrum()
}

func (p *beepPlayer) RawSamples(dst RawSampleFrame) RawSampleFrame {
	if p.spectrum == nil {
		return RawSampleFrame{}
	}
	return p.spectrum.RawSamples(dst)
}
