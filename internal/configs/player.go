package configs

import "github.com/go-musicfox/netease-music/service"

type PlayerOptions struct {
	Engine          string // 播放引擎
	BeepMp3Decoder  string // beep mp3解码器
	MpdBin          string // mpd路径
	MpdConfigFile   string // mpd配置文件
	MpdNetwork      string // mpd网络类型: tcp、unix
	MpdAddr         string // mpd地址
	MpdAutoStart    bool   // mpd自动启动
	MaxPlayErrCount int    // 最大错误重试次数
	MpvBin          string // mpv路径
}

// PlayerConfig 播放器引擎与行为配置
type PlayerConfig struct {
	// 播放引擎
	Engine string `koanf:"engine"`
	// 最大错误重试次数
	MaxPlayErrCount int `koanf:"maxPlayErrCount"`
	// 歌曲音质级别
	SongLevel service.SongQualityLevel `koanf:"songLevel"`
	// 显示歌单下所有歌曲
	ShowAllSongsOfPlaylist bool `koanf:"showAllSongsOfPlaylist"`

	// 鼠标滚轮单次滚动调节的音量值 (取值范围 1-20)
	MouseVolumeStep int `koanf:"mouseVolumeStep"`

	// Gapless enables gapless playback for engines implementing GaplessPlayer (beep, gstreamer, libmpv).
	Gapless bool `koanf:"gapless"`
	// GaplessPreloadSeconds sets the remaining playback seconds before preloading the next track (0 falls back to beep.gaplessPreloadSeconds / 15s).
	GaplessPreloadSeconds int `koanf:"gaplessPreloadSeconds"`

	Beep      BeepConfig      `koanf:"beep"`
	Mpd       MpdConfig       `koanf:"mpd"`
	Mpv       MpvConfig       `koanf:"mpv"`
	Dlna      DlnaConfig      `koanf:"dlna"`
	Gstreamer GstreamerConfig `koanf:"gstreamer"`
}

// GaplessEnabled reports whether gapless playback is enabled via either the
// shared [player].gapless option or the legacy [player.beep].gapless option.
func (c *PlayerConfig) GaplessEnabled() bool {
	if c == nil {
		return false
	}
	return c.Gapless || c.Beep.Gapless
}

// EffectiveGaplessPreloadSeconds returns the preload lead time in seconds,
// preferring [player].gaplessPreloadSeconds and falling back to
// [player.beep].gaplessPreloadSeconds (default 15s).
func (c *PlayerConfig) EffectiveGaplessPreloadSeconds() int {
	if c != nil {
		if c.GaplessPreloadSeconds > 0 {
			return c.GaplessPreloadSeconds
		}
		if c.Beep.GaplessPreloadSeconds > 0 {
			return c.Beep.GaplessPreloadSeconds
		}
	}
	return 15
}

// GstreamerConfig holds Linux GStreamer playback engine settings.
type GstreamerConfig struct {
	// AudioSink selects the GStreamer audio sink ("auto", "pipewiresink", "pulsesink", "alsasink").
	AudioSink string `koanf:"audioSink"`
	// SourceMode selects stream ingestion ("auto", "uri", "appsrc").
	SourceMode string `koanf:"sourceMode"`
	// BufferDurationMs sets playbin's network buffer-duration in milliseconds (0 keeps GStreamer's default).
	BufferDurationMs int `koanf:"bufferDurationMs"`
}

// BeepConfig `beep` 引擎专属配置
type BeepConfig struct {
	// beep mp3解码器
	Mp3Decoder string `koanf:"mp3Decoder"`
	// 是否启用无缝播放
	Gapless bool `koanf:"gapless"`
	// 提前多少秒预加载下一首
	GaplessPreloadSeconds int `koanf:"gaplessPreloadSeconds"`
}

// MpdConfig `mpd` 引擎专属配置
type MpdConfig struct {
	// mpd路径
	Bin string `koanf:"bin"`
	// mpd配置文件
	ConfigFile string `koanf:"configFile"`
	// mpd网络类型: tcp、unix
	Network string `koanf:"network"`
	// mpd地址
	Addr string `koanf:"addr"`
	// mpd自动启动
	AutoStart bool `koanf:"autoStart"`
}

// MpvConfig `mpv` 引擎专属配置
type MpvConfig struct {
	// mpv路径
	Bin string `koanf:"bin"`
}

// DlnaConfig `dlna` 引擎专属配置
type DlnaConfig struct {
	DeviceUrl string `koanf:"deviceUrl"`
	LocalIP   string `koanf:"localIP"`
}
