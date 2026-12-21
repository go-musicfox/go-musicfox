package playback

import (
	"image/color"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/configs"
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
		if sp, ok := player.HasSpectrum(p.deps.Spectrum); ok {
			p.frame = sp.Spectrum()
		} else {
			p.frame = player.SpectrumFrame{}
		}
		p.frameValid = true
	}
	return p.frame
}

// breathingLine renders the configured energy effect around the cover.
func (p *Page) breathingLine(row, cols, rows int) string {
	switch configs.AppConfig.Main.PlaybackPage.EnergyEffectStyle() {
	case configs.PlaybackEnergyEffectSpectrum:
		return p.spectralTrailLine(row, cols, rows)
	case configs.PlaybackEnergyEffectPulse:
		return p.pulseLine(row, cols, rows)
	default:
		return p.rippleLine(row, cols, rows)
	}
}

const (
	breathingRingCount    = 3
	breathingTrailSamples = 3
)

// temperatureColor applies the smoothed spectral centroid to an effect color.
func (p *Page) temperatureColor(c color.Color) color.RGBA {
	base := playback.RGBA(c)
	if !configs.AppConfig.Main.PlaybackPage.EnergyCentroid {
		return base
	}
	shifted := playback.TemperatureColor(base, p.energy.Centroid)
	if safe, ok := playback.ReadableColor(shifted, playbackPaletteBackground()); ok {
		return safe
	}
	return base
}

// rippleLine samples expanding rounded contours at terminal subpixel resolution.
// The image rectangle is excluded, so neither the cover nor its geometry animates.
func (p *Page) rippleLine(row, cols, rows int) string {
	if p.energy.Level == 0 || cols < 10 || rows < 6 {
		return strings.Repeat(" ", max(0, cols))
	}
	cfg := &configs.AppConfig.Main.PlaybackPage
	samples := 1
	interval := 0.0
	if cfg.RippleTrail && p.energy.Interval >= 25*time.Millisecond {
		samples = breathingTrailSamples
		interval = p.energy.Interval.Seconds()
	}
	rate := 0.45 + 0.75*playback.Clamp(p.energy.Level, 0, 1)
	var radii, strengths [breathingTrailSamples][breathingRingCount]float64
	for sample := range samples {
		span := 0.0
		if samples > 1 {
			span = interval * float64(sample) / float64(samples-1)
		}
		phase := math.Mod((p.energy.Clock-span*rate)*0.45, 1)
		if phase < 0 {
			phase++
		}
		weight := 1 - 0.45*float64(sample)/float64(max(1, samples-1))
		for i := range radii[sample] {
			age := math.Mod(phase+float64(i)/float64(breathingRingCount), 1)
			radii[sample][i] = 0.4 + age*3.1
			strengths[sample][i] = math.Sin(math.Pi*age) * (0.35 + 0.65*p.energy.Level) * weight
		}
	}
	cellRatio := p.coverCellAspectRatio()
	base, density := brailleCharacters()
	accent := p.temperatureColor(p.accentColor())
	muted := style.CurrentStyleSet().Muted.GetForeground()
	pan := 0.0
	if cfg.EnergyStereo {
		pan = p.energy.Pan
	}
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
				distance := roundedCoverDistance(x, y, float64(cols), float64(rows), cellRatio)
				sideStrength := 1.0
				if pan != 0 {
					if x < float64(cols)/2 {
						sideStrength = 1 + 0.45*pan
					} else {
						sideStrength = 1 - 0.45*pan
					}
					sideStrength = playback.Clamp(sideStrength, 0.5, 1.5)
				}
				for sample := range samples {
					for i, radius := range radii[sample] {
						strength := strengths[sample][i] * sideStrength
						if strength > 1 {
							strength = 1
						}
						if math.Abs(distance-radius) < 0.3 && strength > 0.08 {
							dots |= brailleDotBits[sx][sy]
							brightness = max(brightness, strength)
						}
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

const (
	pulseShockLife    = 0.9
	pulseRingWidth    = 0.32
	pulseRingCapacity = playback.PulseShockCount*2 + 2
)

// pulseLine draws one ring per recent onset plus a short impact flash. The
// pool stays bounded, so fast tracks cannot build an unbounded trail.
func (p *Page) pulseLine(row, cols, rows int) string {
	if cols < 10 || rows < 6 {
		return strings.Repeat(" ", max(0, cols))
	}
	cfg := &configs.AppConfig.Main.PlaybackPage
	cellRatio := p.coverCellAspectRatio()
	base, density := brailleCharacters()
	accent := p.temperatureColor(p.accentColor())
	muted := style.CurrentStyleSet().Muted.GetForeground()
	pan := 0.0
	if cfg.EnergyStereo {
		pan = p.energy.Pan
	}
	samples := 1
	echoGap := 0.0
	if p.energy.Interval >= 25*time.Millisecond {
		samples = 2
		echoGap = p.energy.Interval.Seconds() / 2
	}
	var radii, strengths [pulseRingCapacity]float64
	count := 0
	for i := range playback.PulseShockCount {
		started, strength := p.pulses.Shock(i)
		if strength <= 0 {
			continue
		}
		for sample := range samples {
			age := p.energy.Elapsed - started - echoGap*float64(sample)
			if age < 0 || age >= pulseShockLife {
				continue
			}
			progress := age / pulseShockLife
			radii[count] = 0.4 + progress*3.2
			strengths[count] = strength * math.Pow(1-progress, 1.6) * (1 - 0.35*float64(sample))
			count++
			if count == len(radii) {
				break
			}
		}
		if count == len(radii) {
			break
		}
	}
	if p.energy.Punch > 0.04 && count < len(radii) {
		radii[count] = 0.45 + 0.3*p.energy.Punch
		strengths[count] = 0.9 * p.energy.Punch
		count++
	}
	if p.energy.Level > 0.04 && count < len(radii) {
		radii[count] = 0.6 + 0.5*p.energy.Level
		strengths[count] = 0.22 * p.energy.Level
		count++
	}
	if count == 0 {
		return strings.Repeat(" ", max(0, cols))
	}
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
				distance := roundedCoverDistance(x, y, float64(cols), float64(rows), cellRatio)
				sideStrength := 1.0
				if pan != 0 {
					if x < float64(cols)/2 {
						sideStrength = 1 + 0.45*pan
					} else {
						sideStrength = 1 - 0.45*pan
					}
					sideStrength = playback.Clamp(sideStrength, 0.5, 1.5)
				}
				for ring := range count {
					strength := strengths[ring] * sideStrength
					if strength > 1 {
						strength = 1
					}
					if math.Abs(distance-radii[ring]) < pulseRingWidth && strength > 0.08 {
						dots |= brailleDotBits[sx][sy]
						brightness = max(brightness, strength)
					}
				}
			}
		}
		if dots == 0 {
			line.WriteByte(' ')
			continue
		}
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

// roundedCoverDistance returns the signed distance from the inset cover
// rectangle, measured in terminal cell widths. The image rectangle is the zero
// contour; the surrounding band grows to roughly four units.
func roundedCoverDistance(x, y, cols, rows, cellRatio float64) float64 {
	qx := math.Abs(x-cols/2) - (cols/2 - 4 - 1.2)
	centerY := rows * cellRatio / 2
	qy := math.Abs(y-centerY) - (centerY - 2*cellRatio - 1.2)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - 1.2
}

const (
	spectralTrailColorBuckets = 6
	// spectralTrailWidth covers the four-column band on each side of the image.
	spectralTrailWidth = 4.0
)

// spectralTrailDither breaks a single band level into dot density, so a narrow
// binary braille band can show a gradient instead of a solid block.
var spectralTrailDither = [2][4]float64{
	{0.00, 0.50, 0.13, 0.63},
	{0.75, 0.25, 0.88, 0.38},
}

// spectralTrailLine maps recent spectrum frames to angle and depth, so slow
// frame rates accumulate visible history instead of jumping between samples.
func (p *Page) spectralTrailLine(row, cols, rows int) string {
	if cols < 10 || rows < 6 || p.trail.Filled() == 0 {
		return strings.Repeat(" ", max(0, cols))
	}
	cfg := &configs.AppConfig.Main.PlaybackPage
	cellRatio := p.coverCellAspectRatio()
	base, density := brailleCharacters()
	accent, secondary := p.temperatureColor(p.accentColor()), p.temperatureColor(p.secondaryColor())
	muted := style.CurrentStyleSet().Muted.GetForeground()
	stereo := cfg.EnergyStereo && p.trail.Stereo()
	var colors [playback.SpectralTrailBands][spectralTrailColorBuckets]color.RGBA
	for band := range colors {
		baseColor := playback.BlendRGBA(accent, secondary, float64(band)/float64(playback.SpectralTrailBands-1))
		for bucket := range colors[band] {
			mix := 0.18 + 0.82*float64(bucket)/float64(spectralTrailColorBuckets-1)
			colors[band][bucket] = playback.BlendRGBA(muted, baseColor, mix)
		}
	}
	centerX, centerY := float64(cols)/2, float64(rows)*cellRatio/2
	trailWidth := max(spectralTrailWidth, 2*cellRatio)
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
		bestLevel := 0.0
		bestBand := 0
		for sx := range 2 {
			for sy := range 4 {
				x := float64(col) + (float64(sx)+0.5)/2
				y := (float64(row) + (float64(sy)+0.5)/4) * cellRatio
				distance := roundedCoverDistance(x, y, float64(cols), float64(rows), cellRatio)
				if distance < 0.15 || distance > trailWidth {
					continue
				}
				age := int(min(distance/trailWidth, 0.999) * float64(playback.SpectralTrailDepth))
				if age >= p.trail.Filled() {
					continue
				}
				angle := math.Atan2(y-centerY, x-centerX) + math.Pi/2
				if angle < 0 {
					angle += 2 * math.Pi
				}
				if angle > math.Pi {
					angle = 2*math.Pi - angle
				}
				band := int(angle / math.Pi * float64(playback.SpectralTrailBands))
				if band >= playback.SpectralTrailBands {
					band = playback.SpectralTrailBands - 1
				}
				level := p.trail.Level(age, band)
				if stereo {
					side := 0
					if x >= centerX {
						side = 1
					}
					level = p.trail.LevelSide(age, band, side)
				}
				if level < 0.02 {
					continue
				}
				level *= 1 - 0.7*float64(age)/float64(playback.SpectralTrailDepth-1)
				if level <= spectralTrailDither[sx][sy] {
					continue
				}
				dots |= brailleDotBits[sx][sy]
				if level > bestLevel {
					bestLevel, bestBand = level, band
				}
			}
		}
		if dots == 0 {
			line.WriteByte(' ')
			continue
		}
		bucket := int(bestLevel*float64(spectralTrailColorBuckets-1) + 0.5)
		bucket = min(max(bucket, 0), spectralTrailColorBuckets-1)
		c := colors[bestBand][bucket]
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
