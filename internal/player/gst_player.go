//go:build !linux

package player

import "github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"

// NewGstPlayer returns ErrUnsupported on non-Linux platforms.
func NewGstPlayer(_ *GstConfig) (*gstPlayer, error) {
	return nil, gstreamer.ErrUnsupported
}
