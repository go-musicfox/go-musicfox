package player

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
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
	case types.BeepPlayer:
		player = NewBeepPlayer()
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
		player = NewOsxPlayer(tracks)
	case types.WinMediaPlayer:
		player = NewWinMediaPlayer()
	case types.MpvPlayer:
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
	default:
		panic("unknown player engine")
	}

	return player
}
