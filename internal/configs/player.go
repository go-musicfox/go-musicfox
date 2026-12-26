package configs

import (
	"math"

	"github.com/go-musicfox/netease-music/service"
)

const (
	DefaultLoudnessTargetLUFS     = -14.0
	MinLoudnessTargetLUFS         = -36.0
	MaxLoudnessTargetLUFS         = -5.0
	DefaultLoudnessPreloadSeconds = 15
)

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

	// LoudnessNormalize enables per-track linear loudness normalization (EBU R128 / ITU-R BS.1770-4).
	LoudnessNormalize bool `koanf:"loudnessNormalize"`
	// LoudnessTargetLUFS sets the target integrated loudness in LUFS (default -14.0).
	LoudnessTargetLUFS float64 `koanf:"loudnessTargetLUFS"`
	// LoudnessPreloadSeconds sets the remaining playback seconds before preloading and normalizing the next track (default 15s).
	LoudnessPreloadSeconds int `koanf:"loudnessPreloadSeconds"`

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

// LoudnessNormalizeEnabled reports whether per-track linear loudness normalization is enabled.
func (c *PlayerConfig) LoudnessNormalizeEnabled() bool {
	return c != nil && c.LoudnessNormalize
}

// EffectiveLoudnessTargetLUFS returns the target integrated loudness in LUFS,
// defaulting to -14.0 LUFS and clamping to [-36.0, -5.0].
func (c *PlayerConfig) EffectiveLoudnessTargetLUFS() float64 {
	if c == nil || c.LoudnessTargetLUFS == 0 || math.IsNaN(c.LoudnessTargetLUFS) || math.IsInf(c.LoudnessTargetLUFS, 0) {
		return DefaultLoudnessTargetLUFS
	}
	if c.LoudnessTargetLUFS < MinLoudnessTargetLUFS {
		return MinLoudnessTargetLUFS
	}
	if c.LoudnessTargetLUFS > MaxLoudnessTargetLUFS {
		return MaxLoudnessTargetLUFS
	}
	return c.LoudnessTargetLUFS
}

// EffectiveLoudnessPreloadSeconds returns the lead time in seconds for
// preloading and analyzing the next track's loudness (default 15s).
func (c *PlayerConfig) EffectiveLoudnessPreloadSeconds() int {
	if c != nil && c.LoudnessPreloadSeconds > 0 {
		return c.LoudnessPreloadSeconds
	}
	return DefaultLoudnessPreloadSeconds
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
