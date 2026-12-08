// Package playback renders the standalone playback page and its theme effects.
package playback

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
)

const (
	backgroundReset = "\x1b[m"
	spacesChunk     = "                                                                "
)

// writeSpaces appends count spaces without allocating a padding string.
func writeSpaces(builder *strings.Builder, count int) {
	for count > 0 {
		n := min(count, len(spacesChunk))
		builder.WriteString(spacesChunk[:n])
		count -= n
	}
}

// frameBackgroundPrefix returns the truecolor background SGR that the playback
// frame must carry, or "" when the theme leaves the background transparent.
func frameBackgroundPrefix() string {
	bg := style.CurrentStyleSet().AppBackground.GetBackground()
	if _, transparent := bg.(lipgloss.NoColor); transparent {
		return ""
	}
	return backgroundPrefix(bg)
}

// writeBackgrounded appends text, re-applying prefix after every SGR reset so
// styled segments never fall back to the terminal's default background.
func writeBackgrounded(builder *strings.Builder, text, prefix string) {
	if prefix == "" {
		builder.WriteString(text)
		return
	}
	for {
		escape := strings.IndexByte(text, '\x1b')
		if escape < 0 {
			builder.WriteString(text)
			return
		}
		end := strings.IndexByte(text[escape:], 'm')
		if end < 0 {
			builder.WriteString(text)
			return
		}
		end += escape
		builder.WriteString(text[:end+1])
		if resetsBackground(text[escape+2 : end]) {
			builder.WriteString(prefix)
		}
		text = text[end+1:]
	}
}

// backgroundPrefix returns the truecolor background SGR for bg, or "" when the
// color cannot be painted (fully transparent).
func backgroundPrefix(bg color.Color) string {
	r, g, b, a := bg.RGBA()
	if a == 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
}

// resetsBackground reports whether an SGR parameter list clears the cell
// background (empty/"0" resets everything, "49" restores the default).
func resetsBackground(params string) bool {
	if params == "" {
		return true
	}
	for i := 0; i <= len(params); {
		part := params[i:]
		if end := strings.IndexByte(part, ';'); end >= 0 {
			part = part[:end]
			i += end + 1
		} else {
			i = len(params) + 1
		}
		if part == "0" || part == "49" {
			return true
		}
	}
	return false
}
