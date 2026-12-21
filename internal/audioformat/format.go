// Package audioformat normalizes podcast audio formats and maps them to the
// playback engines compiled into the application.
package audioformat

import (
	"net/url"
	"path"
	"strings"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

const (
	Unknown = "unknown"
	MP3     = "mp3"
	M4A     = "m4a"
	AAC     = "aac"
	OGG     = "ogg"
	Opus    = "opus"
	FLAC    = "flac"
	WAV     = "wav"
	AIFF    = "aiff"
	WebM    = "webm"
	HLS     = "hls"
	WMA     = "wma"
	ALAC    = "alac"
)

var knownFormats = map[string]struct{}{
	MP3: {}, M4A: {}, AAC: {}, OGG: {}, Opus: {}, FLAC: {},
	WAV: {}, AIFF: {}, WebM: {}, HLS: {}, WMA: {}, ALAC: {},
}

// Normalize lowercases a format name and resolves common aliases.
func Normalize(format string) string {
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "mpeg", "mp3vbr", "x-mp3":
		return MP3
	case "mp4", "m4b", "m4r", "x-m4a", "mp4a-latm":
		return M4A
	case "aacp", "x-aac":
		return AAC
	case "vorbis", "oga":
		return OGG
	case "aif", "x-aiff":
		return AIFF
	case "weba":
		return WebM
	case "m3u8", "mpegurl":
		return HLS
	case "x-ms-wma":
		return WMA
	case "x-alac":
		return ALAC
	}
	return format
}

// FromMIME maps an enclosure MIME type to a canonical audio format.
func FromMIME(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if mime == "" {
		return Unknown
	}
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		params := mime[i+1:]
		mime = strings.TrimSpace(mime[:i])
		if strings.Contains(params, "opus") {
			return Opus
		}
	}
	switch mime {
	case "audio/mpeg", "audio/mp3", "audio/x-mpeg", "audio/x-mp3", "audio/mpeg3":
		return MP3
	case "audio/mp4", "audio/x-m4a", "audio/m4a":
		return M4A
	case "audio/aac", "audio/aacp", "audio/x-aac":
		return AAC
	case "audio/ogg", "application/ogg":
		return OGG
	case "audio/opus":
		return Opus
	case "audio/flac", "audio/x-flac":
		return FLAC
	case "audio/wav", "audio/x-wav", "audio/wave":
		return WAV
	case "audio/aiff", "audio/x-aiff":
		return AIFF
	case "audio/webm", "video/webm":
		return WebM
	case "application/vnd.apple.mpegurl", "application/x-mpegurl", "audio/mpegurl", "audio/x-mpegurl":
		return HLS
	case "audio/x-ms-wma", "audio/wma":
		return WMA
	case "audio/alac", "audio/x-alac":
		return ALAC
	}
	return Unknown
}

// FromURL maps a URL path extension to a canonical audio format.
func FromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return Unknown
	}
	return Normalize(strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), "."))
}

// Detect prefers the URL extension because feeds often advertise a generic
// audio/mpeg MIME for m4a or aac enclosures. MIME still wins when it identifies
// a codec inside a container (for example Ogg Opus) or when the URL has no
// useful extension.
func Detect(rawURL, mime string) string {
	mimeFormat := FromMIME(mime)
	if mimeFormat == Opus {
		return Opus
	}
	if format := FromURL(rawURL); IsKnown(format) {
		return format
	}
	if mimeFormat != Unknown {
		return mimeFormat
	}
	return Unknown
}

// IsKnown reports whether the format has a defined playback capability.
func IsKnown(format string) bool {
	_, ok := knownFormats[Normalize(format)]
	return ok
}

// Supports reports whether the selected engine can play a known format.
// Unknown formats return true so callers do not block a stream they cannot
// classify; use IsKnown first when a warning is required.
func Supports(engine, format string) bool {
	format = Normalize(format)
	if !IsKnown(format) {
		return true
	}
	switch engine {
	case types.BeepPlayer:
		switch format {
		case MP3, WAV, OGG, FLAC:
			return true
		}
		return false
	case types.OsxPlayer:
		switch format {
		case MP3, M4A, AAC, OGG, Opus, FLAC, WAV, AIFF, ALAC, HLS:
			return true
		}
		return false
	case types.WinMediaPlayer:
		switch format {
		case MP3, M4A, AAC, FLAC, WAV, WMA, ALAC:
			return true
		}
		return false
	case types.MpvPlayer, types.GstPlayer:
		return true
	case types.MpdPlayer, types.DlnaPlayer:
		// The MPD server and DLNA renderer own decoding; the app only passes
		// the URL through and cannot know their codec set.
		return true
	default:
		return true
	}
}
