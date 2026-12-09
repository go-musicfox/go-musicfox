package playback

import (
	"image/color"
	"math/bits"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/anhoder/foxful-cli/util"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const terminalCellAspectRatio = 2

func themePrimaryStyle() lipgloss.Style {
	ss := style.CurrentStyleSet()
	if fg := ss.SelectedItem.GetForeground(); !configs.IsUnsetColor(fg) {
		return lipgloss.NewStyle().Foreground(fg)
	}
	return lipgloss.NewStyle().Foreground(ss.Button.GetForeground())
}

func pageButton(text string, focused bool) string {
	ss := style.CurrentStyleSet()
	buttonStyle := ss.ButtonBlurred
	if focused {
		buttonStyle = ss.Button
	}
	return buttonStyle.Render(text)
}

func themeButtonHoverView(text string, navigate bool) string {
	return style.CurrentStyleSet().Button.Underline(navigate).Render(text)
}

// likeButton renders the heart with the playbar's liked/unliked colors, or the
// primary hover color, while following the rest of the playback controls.
func likeButton(text string, liked, focused, hovered bool) string {
	colors := configs.GetCurrentAppColors()
	var fg color.Color
	switch {
	case hovered:
		fg = configs.SafeGetForegroundColor(colors.PlaybarHover, util.GetPrimaryColor())
	case liked:
		fg = configs.SafeGetForeground(colors.PlaybarHeartLiked, configs.PlaybarHeartLikedColor)
	default:
		fg = configs.SafeGetForeground(colors.PlaybarHeartUnliked, configs.PlaybarHeartUnlikedColor)
	}
	ss := style.CurrentStyleSet()
	buttonStyle := ss.ButtonBlurred
	if focused || hovered {
		buttonStyle = ss.Button
	}
	return buttonStyle.Foreground(fg).Render(text)
}

func lyricInactiveColor() color.Color {
	return configs.SafeGetForeground(configs.GetCurrentAppColors().LyricInactive, configs.LyricInactiveColor)
}

func playbarStateText(state types.State) string {
	key := symbol.PlaybackIdle
	if state == types.Playing {
		key = symbol.PlaybackActive
	}
	value := symbol.Get(key)
	if value == "" {
		return ""
	}
	return value + " "
}

var brailleDotBits = [2][4]byte{
	{0x01, 0x02, 0x04, 0x40},
	{0x08, 0x10, 0x20, 0x80},
}

func brailleCell(dots byte, base rune, density string) rune {
	if density != "" {
		index := (bits.OnesCount8(dots)*(len(density)-1) + 7) / 8
		return rune(density[index])
	}
	return base + rune(dots)
}

func brailleCharacters() (rune, string) {
	if symbol.CurrentPreset() == symbol.ASCII {
		return 0, symbol.Get(symbol.SpectrogramLevels)
	}
	return symbol.Rune(symbol.BrailleBase), ""
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// writeTruecolorForeground appends an SGR foreground escape without building
// an intermediate string; callers batch glyphs under the same color run.
func writeTruecolorForeground(builder *strings.Builder, fg color.RGBA) {
	builder.WriteString("\x1b[38;2;")
	var digits [3]byte
	builder.Write(strconv.AppendInt(digits[:0], int64(fg.R), 10))
	builder.WriteByte(';')
	builder.Write(strconv.AppendInt(digits[:0], int64(fg.G), 10))
	builder.WriteByte(';')
	builder.Write(strconv.AppendInt(digits[:0], int64(fg.B), 10))
	builder.WriteByte('m')
}
