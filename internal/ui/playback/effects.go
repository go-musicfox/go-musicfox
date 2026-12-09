package playback

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/lyric"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func (p *Page) updateVisualEffects() {
	var start, end color.Color
	if p.hasCoverPalette() {
		start, end = p.accentColor(), p.secondaryColor()
	}
	p.deps.Visualizer.SetPalette(start, end)
}

func (p *Page) accentStyle() lipgloss.Style {
	return themePrimaryStyle().Foreground(p.accentColor())
}

func (p *Page) spectrumFrame() player.SpectrumFrame {
	if p.state != nil && p.state.State() == types.Paused {
		return p.frame
	}
	if !p.frameValid {
		p.frame = p.deps.Spectrum.Spectrum()
		p.frameValid = true
	}
	return p.frame
}

// breathingLine samples expanding rounded contours at terminal subpixel resolution.
// The image rectangle is excluded, so neither the cover nor its geometry animates.
const breathingRingCount = 3

func (p *Page) breathingLine(row, cols, rows int) string {
	if p.energy.Level == 0 || cols < 10 || rows < 6 {
		return strings.Repeat(" ", max(0, cols))
	}
	phase := math.Mod(p.energy.Clock*0.45, 1)
	var radii, strengths [breathingRingCount]float64
	for i := range radii {
		age := math.Mod(phase+float64(i)/float64(len(radii)), 1)
		radii[i] = 0.4 + age*3.1
		strengths[i] = math.Sin(math.Pi*age) * (0.35 + 0.65*p.energy.Level)
	}
	cellRatio := p.coverCellAspectRatio()
	base, density := brailleCharacters()
	accent := p.accentColor()
	muted := style.CurrentStyleSet().Muted.GetForeground()
	var line strings.Builder
	line.Grow(cols * 6)
	var lastColor color.RGBA
	colored := false
	for col := range cols {
		if col >= 4 && col < cols-4 && row >= 2 && row < rows-2 {
			line.WriteByte(' ')
			continue
		}
		var dots byte
		brightness := 0.0
		for sx := range 2 {
			for sy := range 4 {
				x := float64(col) + (float64(sx)+0.5)/2
				y := (float64(row) + (float64(sy)+0.5)/4) * cellRatio
				qx := math.Abs(x-float64(cols)/2) - (float64(cols)/2 - 4 - 1.2)
				qy := math.Abs(y-float64(rows)*cellRatio/2) - (float64(rows)*cellRatio/2 - 2*cellRatio - 1.2)
				distance := math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - 1.2
				for i, radius := range radii {
					if math.Abs(distance-radius) < 0.3 && strengths[i] > 0.08 {
						dots |= brailleDotBits[sx][sy]
						brightness = max(brightness, strengths[i])
					}
				}
			}
		}
		if dots == 0 {
			line.WriteByte(' ')
			continue
		}
		// Emit the foreground only when it changes: one escape per color run
		// instead of a full SGR pair per glyph keeps the renderer and terminal
		// parsing cheap at animation frame rates.
		c := playback.BlendRGBA(muted, accent, 0.25+0.65*brightness)
		if !colored || c != lastColor {
			writeTruecolorForeground(&line, c)
			lastColor, colored = c, true
		}
		line.WriteRune(brailleCell(dots, base, density))
	}
	if colored {
		line.WriteString("\x1b[m")
	}
	return line.String()
}

func playbackHasLyricContent(service *lyric.Service) bool {
	if service == nil {
		return false
	}
	state := service.State()
	if !state.IsRunning {
		return false
	}
	if state.YRCEnabled {
		for _, line := range state.YRCLines {
			for _, word := range line.Words {
				if strings.TrimSpace(word.Word) != "" {
					return true
				}
			}
		}
	} else {
		for _, line := range state.Fragments {
			if strings.TrimSpace(line.Content) != "" {
				return true
			}
		}
	}
	return false
}
