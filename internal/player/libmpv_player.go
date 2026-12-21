//go:build !linux

package player

import "github.com/go-musicfox/go-musicfox/internal/linuxdriver/libmpv"

// NewLibMpvPlayer returns ErrUnsupported on non-Linux platforms.
func NewLibMpvPlayer() (*libmpvPlayer, error) {
	return nil, libmpv.ErrUnsupported
}
