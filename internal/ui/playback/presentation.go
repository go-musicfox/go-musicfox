package playback

import (
	"image/color"
	"math/bits"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const terminalCellAspectRatio = 2

func themePrimaryStyle() lipgloss.Style {
	ss := style.CurrentStyleSet()
	if fg := ss.SelectedItem.GetForeground(); fg != nil {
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
	return "[ " + buttonStyle.Render(text) + " ]"
}

func themeButtonHoverView(text string, navigate bool) string {
	return "[ " + style.CurrentStyleSet().Button.Underline(navigate).Render(text) + " ]"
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

// spectrumFgGlyph preserves the visualizer's allocation-light truecolor encoding.
func spectrumFgGlyph(char string, fg color.Color) string {
	if fg == nil {
		return char
	}
	if _, noColor := fg.(lipgloss.NoColor); noColor {
		return char
	}
	r, g, b, _ := fg.RGBA()
	buf := append([]byte(nil), '\x1b', '[', '3', '8', ';', '2', ';')
	buf = strconv.AppendInt(buf, int64(r>>8), 10)
	buf = append(buf, ';')
	buf = strconv.AppendInt(buf, int64(g>>8), 10)
	buf = append(buf, ';')
	buf = strconv.AppendInt(buf, int64(b>>8), 10)
	buf = append(buf, 'm')
	buf = append(buf, char...)
	buf = append(buf, '\x1b', '[', 'm')
	return string(buf)
}
