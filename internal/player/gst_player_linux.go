//go:build linux

package player

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
)

// NewGstPlayer creates a native Linux GStreamer playback engine.
func NewGstPlayer(conf *GstConfig) (*gstPlayer, error) {
	opts := gstreamer.PipelineOptions{
		EnableSpectrum: gstSpectrumWanted(),
	}
	sourceMode := GstSourceModeAuto
	if conf != nil {
		opts.AudioSink = conf.AudioSink
		if conf.SourceMode != "" {
			sourceMode = conf.SourceMode
		}
		if conf.BufferDurationMs > 0 {
			opts.BufferDuration = time.Duration(conf.BufferDurationMs) * time.Millisecond
		}
	}

	pipeline, err := gstreamer.NewPipeline(opts)
	if err != nil {
		if errors.Is(err, gstreamer.ErrUnsupported) {
			return nil, fmt.Errorf("GStreamer 播放器仅支持 64 位 Linux（当前架构请改用 auto 或 beep 引擎）: %w", err)
		}
		return nil, fmt.Errorf("GStreamer 播放器不可用: %w (Debian/Ubuntu 可安装 gstreamer1.0-plugins-base gstreamer1.0-plugins-good; Fedora 安装 gstreamer1-plugins-base gstreamer1-plugins-good; Arch 安装 gst-plugins-base gst-plugins-good)", err)
	}

	return newGstPlayerWithPipeline(pipeline, opts.EnableSpectrum, gstRenderInterval(), sourceMode), nil
}
