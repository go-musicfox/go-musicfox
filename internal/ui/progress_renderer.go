package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/mattn/go-runewidth"

	"github.com/anhoder/foxful-cli/symbol"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

// ProgressRenderer is a dedicated UI component for rendering the playback progress bar.
type ProgressRenderer struct {
	netease *Netease
	state   playerRendererState

	progressLastWidth float64
	progressRamp      []color.Color
	progressRampGen   uint64

	cachedView      string
	cachedLines     int
	cachedPassedSec int // rounded to seconds
	cachedDuration  int // total seconds
	cachedWidth     int
	cachedStyleGen  uint64
	cachedSymbolGen uint64
	cachedLocked    bool
}

// NewProgressRenderer creates a new progress bar renderer component.
func NewProgressRenderer(netease *Netease, state playerRendererState) *ProgressRenderer {
	return &ProgressRenderer{
		netease: netease,
		state:   state,
	}
}

// Update handles UI messages.
func (r *ProgressRenderer) Update(msg tea.Msg, a *model.App) {}

func (r *ProgressRenderer) getRenderMode() progressRenderMode {
	if configs.AppConfig.Theme.Progress.RenderMode != "" {
		switch configs.AppConfig.Theme.Progress.RenderMode {
		case "smooth":
			return progressRenderModeSmooth
		case "wave":
			return progressRenderModeWave
		case "glow":
			return progressRenderModeGlow
		}
	}

	return progressRenderModeSmooth
}

// View renders the progress bar component.
func (r *ProgressRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
	song := r.state.CurSong()
	allDuration := int(song.Duration.Seconds())
	if allDuration == 0 {
		r.progressRamp = nil
		return "", 1
	}

	passedDuration := int(r.state.PassedTime().Seconds())
	displayDuration := passedDuration
	if displayDuration > allDuration {
		displayDuration = allDuration
	}

	var progressPct int
	if passedDuration > allDuration {
		progressPct = 100
	} else {
		progressPct = passedDuration * 100 / allDuration
	}
	progress := float64(progressPct) / 100.0

	width := r.netease.WindowWidth() - ProgressTimeDisplayWidth
	if width < 0 {
		width = 0
	}

	// Output caching: skip rebuild when progress has not ticked to the next second.
	// styleGen guards against replaying stale-colored output after a theme switch.
	styleGen := style.StyleGeneration()
	locked := r.netease.localPlaybackLocked()
	if passedDuration == r.cachedPassedSec && allDuration == r.cachedDuration &&
		width == r.cachedWidth && styleGen == r.cachedStyleGen && r.cachedSymbolGen == symbol.Generation() && locked == r.cachedLocked {
		return r.cachedView, r.cachedLines
	}

	fullSize := int(math.Round(float64(width) * progress))

	progressOptions := configs.AppConfig.Theme.Progress.ToModel()
	mode := r.getRenderMode()
	animationTime := r.state.PassedTime().Seconds()

	var progressView string
	switch {
	case locked:
		if width != len(r.progressRamp) || styleGen != r.progressRampGen || !r.cachedLocked {
			if cap(r.progressRamp) < width {
				r.progressRamp = make([]color.Color, width)
			} else {
				r.progressRamp = r.progressRamp[:width]
			}
			for i := range r.progressRamp {
				r.progressRamp[i] = style.CurrentStyleSet().Muted.GetForeground()
			}
			r.progressRampGen = styleGen
		}
		progressView = model.Progress(&progressOptions, width, fullSize, r.progressRamp)
	case mode == progressRenderModeWave || mode == progressRenderModeGlow:
		ramp := progressRampForMode(width, fullSize, animationTime, mode)
		progressView = model.Progress(&progressOptions, width, fullSize, ramp)
	default:
		if float64(width) != r.progressLastWidth || styleGen != r.progressRampGen || len(r.progressRamp) == 0 || r.cachedLocked {
			ramp := progressSmoothRamp(width)
			if ramp == nil {
				// No theme progress colors: keep the legacy random ramp.
				start, end := model.GetProgressColor()
				ramp = util.MakeRamp(start, end, float64(width))
			}
			r.progressRamp = ramp
			r.progressLastWidth = float64(width)
			r.progressRampGen = styleGen
		}
		progressView = model.Progress(&progressOptions, width, fullSize, r.progressRamp)
	}

	var times string
	if allDuration/60 >= ProgressLongDurationThreshold {
		times = fmt.Sprintf("%03d:%02d/%03d:%02d", displayDuration/60, displayDuration%60, allDuration/60, allDuration%60)
	} else {
		times = fmt.Sprintf("%02d:%02d/%02d:%02d", displayDuration/60, displayDuration%60, allDuration/60, allDuration%60)
	}
	// Paint the time text glyphs and every filler cell with the app background
	// resolved from the SAME (global) StyleSet that model.Progress uses for the
	// bar cells; mixing an app-scoped StyleSet here would leave the separator and
	// trailing fill transparent whenever the two stylesets diverge.
	appBg := style.CurrentStyleSet().AppBackground
	timesBg := configs.ResolveBackground(nil)
	timeColor := configs.SafeGetForegroundColor(configs.GetCurrentAppColors().PlaybarTime, util.GetPrimaryColor())
	var styledTimes string
	if timesBg != nil {
		styledTimes = util.SetFgBgStyle(times, timeColor, timesBg)
	} else {
		styledTimes = util.SetFgStyle(times, timeColor)
	}

	view = progressView + appBg.Render(" ") + styledTimes
	if allDuration/60 < ProgressLongDurationThreshold {
		view += appBg.Render(" ")
	}
	viewWidth := runewidth.StringWidth(stripAnsiCodes(view))
	windowWidth := r.netease.WindowWidth()
	remainingWidth := windowWidth - viewWidth
	if remainingWidth > 0 {
		view += appBg.Render(strings.Repeat(" ", remainingWidth))
	}

	// Store output cache
	r.cachedView = view
	r.cachedLines = 1
	r.cachedPassedSec = passedDuration
	r.cachedDuration = allDuration
	r.cachedWidth = width
	r.cachedStyleGen = styleGen
	r.cachedSymbolGen = symbol.Generation()
	r.cachedLocked = locked

	return r.cachedView, r.cachedLines
}
