//go:build linux

package player

import (
	"log/slog"

	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"
)

// NewLibMpvPlayer creates an in-process libmpv player on Linux via purego.
func NewLibMpvPlayer() (*libmpvPlayer, error) {
	inst, err := libmpv.NewInstance(100)
	if err != nil {
		return nil, err
	}
	slog.Info("libmpv: initialized in-process playback engine", "library", libmpv.Probe().Library)
	return newLibMpvPlayerWithInstance(inst, libmpvRenderInterval()), nil
}
