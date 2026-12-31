package player

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	"github.com/go-musicfox/go-musicfox/utils/iox"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

const (
	sampleRate       = beep.SampleRate(44100)
	resampleQuiality = 4
)

type beepPlayer struct {
	// speakerMu serializes speaker lifecycle calls (Init/Play/Clear/Close) for
	// this player. Lock hierarchy is strictly: speakerMu -> speaker.mu -> l.
	speakerMu sync.Mutex
	l         sync.Mutex

	curMusic URLMusic
	timer    *timex.Timer

	cacheReader      *os.File
	cacheWriter      *os.File
	cacheDownloaded  bool
	gaplessCachePath string

	curStreamer beep.StreamSeekCloser
	curFormat   beep.Format

	state             atomic.Uint32 // types.State, atomically read/written (setState runs under p.l; State() is called from the UI thread)
	ctrl              *beep.Ctrl
	volume            *effects.Volume
	timeChan          chan time.Duration
	stateChan         chan types.State
	musicChan         chan URLMusic
	doneChan          chan struct{}
	httpClient        *http.Client
	gapless           *gaplessState
	gaplessOutput     beep.Streamer
	gaplessOutputRate beep.SampleRate

	close     chan struct{}
	closeOnce sync.Once
	closed    bool

	spectrum         *PCMAnalyzer
	spectrumConsumer func(sampleRate float64, samplesL, samplesR []float32)
}

func NewBeepPlayer() *beepPlayer {
	p := &beepPlayer{
		timeChan:  make(chan time.Duration, 1),
		stateChan: make(chan types.State, 10),
		musicChan: make(chan URLMusic, 1),
		doneChan:  make(chan struct{}, 1),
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

// initSpeaker initializes the global speaker unless Close() has already run.
// Must not be called while holding p.l.
func (p *beepPlayer) initSpeaker() bool {
	p.speakerMu.Lock()
	defer p.speakerMu.Unlock()

	p.l.Lock()
	closed := p.closed
	p.l.Unlock()
	if closed {
		return false
	}

	if err := speaker.Init(sampleRate, sampleRate.N(time.Millisecond*200)); err != nil {
		panic(err)
	}
	return true
}

// clearSpeaker detaches all streams from the speaker.
// Must not be called while holding p.l.
func (p *beepPlayer) clearSpeaker() {
	p.speakerMu.Lock()
	speaker.Clear()
	p.speakerMu.Unlock()
}

// trackDoneCallback returns a non-blocking completion callback safe to invoke
// from beep.Callback while speaker.mu is held.
func (p *beepPlayer) trackDoneCallback() func() {
	done := p.doneChan
	return func() {
		select {
		case done <- struct{}{}:
		default:
		}
	}
}

// clearSpeakerForTrackSwitch detaches the previous stream from the speaker and
// drains any stale EOF signal it may have posted before being detached.
// Must not be called while holding p.l.
func (p *beepPlayer) clearSpeakerForTrackSwitch() {
	p.clearSpeaker()
	select {
	case <-p.doneChan:
	default:
	}
}

// playSpeaker resumes playback and registers p.volume with the speaker unless
// Close() has already run. Must not be called while holding p.l.
func (p *beepPlayer) playSpeaker() bool {
	p.speakerMu.Lock()
	defer p.speakerMu.Unlock()

	p.l.Lock()
	if p.closed {
		p.l.Unlock()
		return false
	}
	p.resumeNoLock()
	vol := p.volume
	p.l.Unlock()

	speaker.Play(vol)
	return true
}

// listen 开始监听
func (p *beepPlayer) listen() {
	if p.doneChan == nil {
		p.doneChan = make(chan struct{}, 1)
	}
	var (
		resp       *http.Response
		reader     io.ReadCloser
		err        error
		ctx        context.Context
		cancel     context.CancelFunc
		prevSongId int64
		doneHandle = p.trackDoneCallback()
	)
	if !p.initSpeaker() {
		return
	}

	cacheFile := filepath.Join(app.RuntimeDir(), "beep_playing")
	for {
		select {
		case <-p.close:
			if cancel != nil {
				cancel()
			}
			return
		case <-p.doneChan:
			p.Stop()
		case music := <-p.musicChan:
			// Clear speaker outside p.l to preserve the lock hierarchy
			// (speakerMu -> speaker.mu -> l) before resetting stream state.
			p.clearSpeakerForTrackSwitch()

			p.l.Lock()
			if p.closed {
				p.l.Unlock()
				if cancel != nil {
					cancel()
				}
				return
			}
			// curMusic is read by CurMusic() (UI thread) under p.l, so assign
			// it while holding the lock too.
			p.curMusic = music
			p.pausedNoLock()
			if p.timer != nil {
				p.timer.SetPassed(0)
			}
			// 清理上一轮
			if cancel != nil {
				cancel()
			}
			p.resetNoLock()
			ctx, cancel = context.WithCancel(context.Background())

			if prevSongId != p.curMusic.Id || !filex.FileOrDirExists(cacheFile) {
				// FIXME: 先这样处理，暂时没想到更好的办法
				_ = os.Remove(cacheFile)
				if p.cacheReader, err = os.OpenFile(cacheFile, os.O_CREATE|os.O_TRUNC|os.O_RDONLY, 0o666); err != nil {
					p.l.Unlock()
					panic(err)
				}
				if p.cacheWriter, err = os.OpenFile(cacheFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666); err != nil {
					p.l.Unlock()
					panic(err)
				}

				if strings.HasPrefix(p.curMusic.URL, "file://") {
					reader, err = os.Open(strings.TrimPrefix(p.curMusic.URL, "file://"))
					if err != nil {
						p.l.Unlock()
						panic(err)
					}
				} else if resp, err = p.httpClient.Get(p.curMusic.URL); err != nil {
					p.stopNoLock()
					p.l.Unlock()
					continue
				} else {
					reader = resp.Body
				}

				// 边下载边播放
				go func(ctx context.Context, cacheWFile *os.File, read io.ReadCloser) {
					_, _ = iox.CopyClose(ctx, cacheWFile, read)
					var lastStreamer beep.StreamSeekCloser
					defer func() {
						if lastStreamer != nil {
							_ = lastStreamer.Close()
						}
					}()

					speaker.Lock()
					defer speaker.Unlock()
					p.l.Lock()
					defer p.l.Unlock()
					if ctx.Err() != nil || p.closed || p.curStreamer == nil {
						// nil说明外层解析还没开始或解析失败，这里直接退出
						return
					}
					// 除了MP3格式，其他格式无需重载
					if p.curMusic.Type == Mp3 && configs.AppConfig.Player.Beep.Mp3Decoder != types.BeepMiniMp3Decoder {
						// 需再开一次文件，保证其指针变化，否则将概率导致 p.ctrl.Streamer = beep.Seq(……) 直接停止播放
						cacheReader, _ := os.OpenFile(cacheFile, os.O_RDONLY, 0o666)
						// 使用新的文件后需手动Seek到上次播放处
						lastStreamer = p.curStreamer
						pos := lastStreamer.Position()
						var decodeErr error
						if p.curStreamer, p.curFormat, decodeErr = decodeSong(p.curMusic.Type, cacheReader, p.curMusic.Duration, true); decodeErr != nil {
							p.curStreamer = nil
							p.stopNoLock()
							return
						}
						if pos >= p.curStreamer.Len() {
							pos = p.curStreamer.Len() - 1
						}
						if pos < 0 {
							pos = 1
						}
						_ = p.curStreamer.Seek(pos)
						p.ctrl.Streamer = beep.Seq(p.resampleStreamer(p.curFormat.SampleRate), beep.Callback(doneHandle))
					}
					p.cacheDownloaded = true
				}(ctx, p.cacheWriter, reader)

				N := 512
				if p.curMusic.Type == Flac {
					N *= 4
				}
				if err = iox.WaitForNBytes(p.cacheReader, N, time.Millisecond*100, 50); err != nil {
					slog.Error("WaitForNBytes err", slogx.Error(err))
					p.stopNoLock()
					p.l.Unlock()
					continue
				}
			} else {
				// 单曲循环以及歌单只有一首歌时不再请求网络
				p.cacheDownloaded = true
				if p.cacheReader, err = os.OpenFile(cacheFile, os.O_RDONLY, 0o666); err != nil {
					p.l.Unlock()
					panic(err)
				}
			}

			// 音源声明（扩展名/API）可能与实际内容不符（如云盘 FLAC 声明为 mp3），
			// 解码前按内容嗅探修正类型，避免 gapless 重载分支与 Seek 门控误判。
			if t, sniffed := sniffFormat(p.cacheReader); sniffed {
				p.curMusic.Type = t
			}

			if p.curStreamer, p.curFormat, err = decodeSong(p.curMusic.Type, p.cacheReader, p.curMusic.Duration, p.cacheDownloaded); err != nil {
				p.stopNoLock()
				p.l.Unlock()
				continue
			}

			slog.Info("current song sample rate", slog.Int("sample_rate", int(p.curFormat.SampleRate)))

			if p.spectrum != nil {
				p.spectrumConsumer = p.spectrum.NewConsumer()
			}

			p.ctrl.Streamer = beep.Seq(p.resampleStreamer(p.curFormat.SampleRate), beep.Callback(doneHandle))
			p.volume.Streamer = p.ctrl

			// 计时器
			p.timer = timex.NewTimer(timex.Options{
				Duration:       8760 * time.Hour,
				TickerInternal: configs.AppConfig.Main.FrameRate.Interval(),
				OnRun:          func(started bool) {},
				OnPause:        func() {},
				OnDone:         func(stopped bool) {},
				OnTick: func() {
					// Guard with p.l: curStreamer/curFormat are replaced (and
					// curStreamer set to nil) under p.l by resetNoLock() during song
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
			prevSongId = p.curMusic.Id
			p.l.Unlock()

			if !p.playSpeaker() {
				if cancel != nil {
					cancel()
				}
				return
			}
		}
	}
}

// Play 播放音乐
func (p *beepPlayer) Play(music URLMusic) {
	select {
	case <-p.close:
		return
	default:
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case p.musicChan <- music:
	case <-p.close:
	case <-timer.C:
	}
}

func (p *beepPlayer) Preload(music URLMusic) {
	if p.gapless != nil {
		p.l.Lock()
		if p.closed {
			p.l.Unlock()
			return
		}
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
	timer := time.NewTimer(time.Second * 2)
	defer timer.Stop()
	select {
	case p.stateChan <- state:
	case <-p.close:
	case <-timer.C:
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
	if p.curStreamer == nil || p.curFormat.SampleRate == 0 {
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
	if duration < 0 {
		return
	}
	if configs.AppConfig != nil && configs.AppConfig.Player.Beep.Mp3Decoder == types.BeepMiniMp3Decoder {
		return
	}

	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()

	if p.closed || !p.cacheDownloaded {
		return
	}
	// FIXME: 暂时仅对MP3格式提供跳转功能
	// FLAC格式(其他未测)跳转会占用大量CPU资源，比特率越高占用越高
	// 导致Seek方法卡住20-40秒的时间，之后方可随意跳转
	// minimp3未实现Seek
	if p.curStreamer == nil || p.curMusic.Type != Mp3 {
		return
	}
	state := types.State(p.state.Load())
	if state == types.Playing || state == types.Paused {
		newPos := p.curFormat.SampleRate.N(duration)

		if newPos < 0 {
			newPos = 0
		}
		if length := p.curStreamer.Len(); length > 0 && newPos >= length {
			newPos = length - 1
		}
		if err := p.curStreamer.Seek(newPos); err != nil {
			slog.Error("seek error", slogx.Error(err))
		}
		if p.timer != nil {
			p.timer.SetPassed(duration)
		}
	}
}

// UpVolume 调大音量
func (p *beepPlayer) UpVolume() {
	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()

	if p.volume == nil || p.volume.Volume >= 0 {
		return
	}
	p.volume.Silent = false
	p.volume.Volume += 0.25
}

// DownVolume 调小音量
func (p *beepPlayer) DownVolume() {
	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()

	if p.volume == nil || p.volume.Volume <= -5 {
		return
	}
	p.volume.Volume -= 0.25
	if p.volume.Volume <= -5 {
		p.volume.Silent = true
	}
}

func (p *beepPlayer) Volume() int {
	p.l.Lock()
	defer p.l.Unlock()
	if p.volume == nil {
		return 0
	}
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

	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()
	if p.volume == nil {
		return
	}
	p.volume.Volume = float64(volume)*5/100 - 5
}

func (p *beepPlayer) pausedNoLock() {
	if p.closed || types.State(p.state.Load()) != types.Playing {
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
	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()
	p.pausedNoLock()
}

func (p *beepPlayer) resumeNoLock() {
	if p.closed || types.State(p.state.Load()) == types.Playing {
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
	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()
	p.resumeNoLock()
}

func (p *beepPlayer) stopNoLock() {
	if p.closed || types.State(p.state.Load()) == types.Stopped {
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
	speaker.Lock()
	defer speaker.Unlock()
	p.l.Lock()
	defer p.l.Unlock()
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
	p.closeOnce.Do(func() {
		// Signal p.close first so any goroutine blocked in setState() under p.l
		// or in streamer()'s retry wait under speaker.mu unblocks immediately.
		if p.close != nil {
			close(p.close)
		}

		// Mark closed and detach stream state under p.l before touching the
		// global speaker. Never call speaker.* while holding p.l: oto's audio
		// callback holds speaker.mu and acquires p.l in streamer().
		p.l.Lock()
		p.closed = true
		p.state.Store(uint32(types.Stopped))
		timer := p.timer
		p.timer = nil
		cacheReader := p.cacheReader
		p.cacheReader = nil
		cacheWriter := p.cacheWriter
		p.cacheWriter = nil
		gaplessCachePath := p.gaplessCachePath
		p.gaplessCachePath = ""
		curStreamer := p.curStreamer
		p.curStreamer = nil
		p.cacheDownloaded = false
		p.spectrumConsumer = nil
		p.gaplessOutput = nil
		p.gaplessOutputRate = 0
		p.l.Unlock()

		p.CancelPreload()
		if timer != nil {
			timer.Stop()
		}
		if p.spectrum != nil {
			p.spectrum.Close()
		}

		p.speakerMu.Lock()
		speaker.Clear()
		speaker.Close()
		p.speakerMu.Unlock()

		if curStreamer != nil {
			_ = curStreamer.Close()
		}
		if cacheReader != nil {
			_ = cacheReader.Close()
		}
		if cacheWriter != nil {
			_ = cacheWriter.Close()
		}
		if gaplessCachePath != "" {
			_ = os.Remove(gaplessCachePath)
		}
	})
}

func (p *beepPlayer) resetNoLock() {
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
	p.spectrumConsumer = nil
	p.gaplessOutput = nil
	p.gaplessOutputRate = 0
}

func (p *beepPlayer) streamer(samples [][2]float64) (n int, ok bool) {
	filled := 0
	retry := 4
	for {
		p.l.Lock()
		if p.closed || p.curStreamer == nil {
			p.l.Unlock()
			return filled, false
		}
		if filled >= len(samples) {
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
		if err == nil && (streamOK || downloaded) {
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
		p.l.Unlock()
		retryTimer := time.NewTimer(time.Second * 5)
		select {
		case <-retryTimer.C:
			retry--
		case <-p.close:
			retryTimer.Stop()
			return filled, false
		}
		p.l.Lock()
		if !p.closed && p.curStreamer != nil {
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
