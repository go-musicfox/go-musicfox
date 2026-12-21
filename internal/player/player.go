package player

import (
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
)

// Engine construction seams overridden in tests so factory fallback resolution
// can be verified without touching real audio backends.
var (
	gstProbe                = gstreamer.Probe
	newGstPlayerForConfig   = func(cfg *configs.Config) (Player, error) { return newGstPlayerFromConfig(cfg) }
	newBeepPlayerForFactory = func() Player { return NewBeepPlayer() }
	newOsxPlayerForFactory  = func(tracks *track.Manager) Player { return NewOsxPlayer(tracks) }
	newWinMediaForFactory   = func() Player { return NewWinMediaPlayer() }
)

type Player interface {
	Play(music URLMusic)
	CurMusic() URLMusic
	Pause()
	Resume()
	Stop()
	Toggle()
	Seek(duration time.Duration)
	PassedTime() time.Duration
	PlayedTime() time.Duration
	TimeChan() <-chan time.Duration
	State() types.State
	StateChan() <-chan types.State
	Volume() int
	SetVolume(volume int)
	UpVolume()
	DownVolume()
	Close()
}

// SeekCachePlayer owns the download and its lifetime for the indicated formats.
type SeekCachePlayer interface {
	UsesSeekCache(SongType) bool
}

// SourceRetryPlayer can refresh an unplayable source without starting a new
// logical track. The room lifetime limits retries, not ongoing playback.
type SourceRetryPlayer interface {
	PlayWithRetry(music URLMusic, done <-chan struct{}, refresh func() (string, SongType))
}

// GaplessTransition describes an audio-boundary switch completed by a player.
type GaplessTransition struct {
	Music      URLMusic
	PlayedTime time.Duration
}

// GaplessPlayer is implemented by players that can prepare the next track and
// switch streams without inserting silence between audio samples.
type GaplessPlayer interface {
	Preload(URLMusic)
	CancelPreload()
	GaplessTransitionChan() <-chan GaplessTransition
}

func NewPlayerFromConfig(tracks *track.Manager) Player {
	cfg := configs.AppConfig
	var player Player
	var err error
	switch cfg.Player.Engine {
	case "auto", "":
		player = newAutoPlayer(cfg, tracks)
	case types.BeepPlayer:
		player = newBeepPlayerForFactory()
	case types.MpdPlayer:
		if cfg.Player.Mpd.Network == "" || cfg.Player.Mpd.Addr == "" ||
			cfg.Player.Mpd.Bin == "" {
			panic("缺少MPD配置")
		}
		cmd := exec.Command(cfg.Player.Mpd.Bin, "--version")
		if err := cmd.Run(); err != nil {
			panic(err)
		}
		player = NewMpdPlayer(&MpdConfig{
			Bin:        cfg.Player.Mpd.Bin,
			ConfigFile: cfg.Player.Mpd.ConfigFile,
			Network:    cfg.Player.Mpd.Network,
			Address:    cfg.Player.Mpd.Addr,
			AutoStart:  cfg.Player.Mpd.AutoStart,
		})
	case types.OsxPlayer:
		player = newOsxPlayerForFactory(tracks)
	case types.WinMediaPlayer:
		player = newWinMediaForFactory()
	case types.MpvPlayer:
		// On Linux, prefer in-process libmpv via purego when no custom mpv binary
		// path is explicitly configured, falling back seamlessly to CLI IPC mode.
		if cfg.Player.Mpv.Bin == "" || cfg.Player.Mpv.Bin == "mpv" {
			libPlayer, libErr := NewLibMpvPlayer()
			if libErr == nil {
				player = libPlayer
				break
			}
			if !errors.Is(libErr, libmpv.ErrUnsupported) {
				slog.Debug("libmpv unavailable; falling back to mpv CLI", slogx.Error(libErr))
			}
		}
		cmd := exec.Command(cfg.Player.Mpv.Bin, "--version")
		output, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(output), "mpv") {
			panic(fmt.Sprintf("MPV不可用: %v, 输出: %s", err, string(output)))
		}
		player = NewMpvPlayer(&MpvConfig{
			BinPath: cfg.Player.Mpv.Bin,
		})
	case types.DlnaPlayer:
		if cfg.Player.Dlna.DeviceUrl == "" {
			panic("缺少DLNA配置: deviceUrl")
		}
		if cfg.Player.Dlna.LocalIP == "" {
			panic("缺少DLNA配置: localIP (必须指定本机局域网IP)")
		}
		player, err = NewDlnaPlayer(cfg.Player.Dlna.DeviceUrl, cfg.Player.Dlna.LocalIP)
		if err != nil {
			panic(err)
		}
	case types.GstPlayer:
		player, err = newGstPlayerForConfig(cfg)
		if err != nil {
			slog.Warn("gstreamer engine unavailable; falling back to beep", slogx.Error(err))
			cfg.Player.Engine = types.BeepPlayer
			player = newBeepPlayerForFactory()
		}
	default:
		panic("unknown player engine")
	}

	return player
}

func newGstPlayerFromConfig(cfg *configs.Config) (*gstPlayer, error) {
	return NewGstPlayer(&GstConfig{
		AudioSink:        cfg.Player.Gstreamer.AudioSink,
		SourceMode:       parseGstSourceMode(cfg.Player.Gstreamer.SourceMode),
		BufferDurationMs: cfg.Player.Gstreamer.BufferDurationMs,
	})
}

func newAutoPlayer(cfg *configs.Config, tracks *track.Manager) Player {
	return newAutoPlayerForOS(runtime.GOOS, cfg, tracks)
}

func newAutoPlayerForOS(goos string, cfg *configs.Config, tracks *track.Manager) Player {
	switch goos {
	case "darwin":
		cfg.Player.Engine = types.OsxPlayer
		return newOsxPlayerForFactory(tracks)
	case "windows":
		cfg.Player.Engine = types.WinMediaPlayer
		return newWinMediaForFactory()
	case "linux":
		if probe := gstProbe(); probe.Ready {
			gstPlayer, err := newGstPlayerForConfig(cfg)
			if err == nil {
				cfg.Player.Engine = types.GstPlayer
				return gstPlayer
			}
			slog.Warn("gstreamer initialization failed on linux; falling back to beep", slogx.Error(err))
		} else {
			slog.Info("gstreamer unavailable on linux; falling back to beep", "reason", probe.Summary())
		}
		cfg.Player.Engine = types.BeepPlayer
		return newBeepPlayerForFactory()
	default:
		cfg.Player.Engine = types.BeepPlayer
		return newBeepPlayerForFactory()
	}
}

// playRequest carries a track switch plus optional source-retry metadata.
type playRequest struct {
	music   URLMusic
	refresh func() (string, SongType)
	done    <-chan struct{}
	isRetry bool
}

// retryRequest asks a player's listen loop to restart a refreshed source. The
// generation guards against restarting after a newer Play/Stop/Close.
type retryRequest struct {
	gen   uint64
	music URLMusic
}

// refreshedSource holds the URL and format resolved by a SourceRetryPlayer
// refresh callback.
type refreshedSource struct {
	url string
	typ SongType
}

// refreshSourceWithCancel invokes refresh in a goroutine and reports the
// refreshed source, aborting promptly when done is closed. It returns false
// when canceled or when refresh yields an empty URL.
func refreshSourceWithCancel(done <-chan struct{}, refresh func() (string, SongType)) (refreshedSource, bool) {
	if done != nil {
		select {
		case <-done:
			return refreshedSource{}, false
		default:
		}
	}
	resultCh := make(chan refreshedSource, 1)
	go func() {
		url, typ := refresh()
		resultCh <- refreshedSource{url: url, typ: typ}
	}()
	var res refreshedSource
	if done != nil {
		select {
		case <-done:
			return refreshedSource{}, false
		case res = <-resultCh:
		}
	} else {
		res = <-resultCh
	}
	if res.url == "" {
		return refreshedSource{}, false
	}
	return res, true
}
