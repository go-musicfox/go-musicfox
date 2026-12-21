package audioformat

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestDetect(t *testing.T) {
	tests := []struct {
		url, mime, want string
	}{
		{"https://x/ep.mp3", "audio/mpeg", MP3},
		{"https://x/ep?id=1", "audio/mp4", M4A},
		{"https://x/ep.aac", "audio/aac", AAC},
		{"https://x/ep.ogg", "audio/ogg; codecs=opus", Opus},
		{"https://x/ep.m4a?token=1", "", M4A},
		{"https://x/live/index.m3u8", "", HLS},
		{"https://x/ep", "application/octet-stream", Unknown},
		{"https://x/ep.m4a", "audio/mpeg", M4A},
	}
	for _, tt := range tests {
		if got := Detect(tt.url, tt.mime); got != tt.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", tt.url, tt.mime, got, tt.want)
		}
	}
}

func TestSupports(t *testing.T) {
	tests := []struct {
		engine, format string
		want           bool
	}{
		{types.BeepPlayer, MP3, true},
		{types.BeepPlayer, M4A, false},
		{types.BeepPlayer, Opus, false},
		{types.OsxPlayer, M4A, true},
		{types.OsxPlayer, WebM, false},
		{types.OsxPlayer, HLS, true},
		{types.MpvPlayer, WebM, true},
		{types.GstPlayer, M4A, true},
		{types.GstPlayer, Opus, true},
		{types.GstPlayer, HLS, true},
		{types.WinMediaPlayer, AAC, true},
		{types.WinMediaPlayer, OGG, false},
		{types.MpdPlayer, WebM, true},
		{types.DlnaPlayer, M4A, true},
	}
	for _, tt := range tests {
		if got := Supports(tt.engine, tt.format); got != tt.want {
			t.Errorf("Supports(%q, %q) = %v, want %v", tt.engine, tt.format, got, tt.want)
		}
	}
}
