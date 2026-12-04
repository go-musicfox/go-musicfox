package model

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/anhoder/foxful-cli/symbol"
)

// StatusBarPosition defines where the status bar is rendered.
type StatusBarPosition int

const (
	// StatusBarBottom renders the status bar at the bottom of the screen (default).
	StatusBarBottom StatusBarPosition = iota
	// StatusBarTop renders the status bar at the top, replacing the TitleView.
	StatusBarTop
)

// StatusBar is the interface for the bottom status bar.
// Downstream apps implement this to show playback status, progress, etc.
type StatusBar interface {
	View(a *App, m *Main) string
}

// StatusBarComponent is a renderable module injected into DefaultStatusBar's
// centered content area.
type StatusBarComponent interface {
	View(a *App, m *Main) string
}

// InteractiveStatusBarComponent is an optional extension for components that
// own mouse behavior. Coordinates are relative to the component's rendered text.
type InteractiveStatusBarComponent interface {
	StatusBarComponent
	HandleMouse(mouse tea.Mouse, x, y int) (handled bool, cmd tea.Cmd)
	IsMouseOver(x, y int) bool
}

// HoverableStatusBarComponent tracks local pointer coordinates; (-1, -1) clears hover.
type HoverableStatusBarComponent interface {
	StatusBarComponent
	UpdateHover(x, y int) bool
}

// DefaultStatusBar shows a "PATH" nugget, the breadcrumb path on bar background,
// injected centered components, and the current time on the right.
type DefaultStatusBar struct {
	Components []StatusBarComponent

	componentBounds []statusBarComponentBounds

	// 整栏渲染缓存（go-musicfox 定制）：组件文本每帧计算，但 nugget/
	// breadcrumb/时间/填充的 lipgloss 渲染只按 (宽度, 分钟, 样式代,
	// 组件文本, 面包屑内容, 面包屑 hover) 变化时重做——状态栏是全帧
	// 渲染的最后一个每帧 lipgloss 大头。
	cachedView            string
	cachedWidth           int
	cachedMinute          string
	cachedStyleGen        uint64
	cachedComponents      string
	cachedBreadcrumb      string
	cachedBreadcrumbHover int
	cachedBounds          []statusBarComponentBounds
}

type statusBarComponentBounds struct {
	component StatusBarComponent
	start     int
	end       int
}

const maxBreadcrumbSegmentWidth = 32

func (d *DefaultStatusBar) View(a *App, m *Main) string {
	w := a.WindowWidth()
	if w <= 0 {
		return ""
	}
	d.componentBounds = d.componentBounds[:0]

	// Render the injected components first — their text may change per frame.
	// If nothing else changed, reuse the fully rendered bar.
	componentViews := make([]string, 0, len(d.Components))
	for _, component := range d.Components {
		if component == nil {
			continue
		}
		componentViews = append(componentViews, component.View(a, m))
	}
	gen := style.StyleGeneration()
	minute := time.Now().Format("15:04")
	componentsKey := strings.Join(componentViews, "\x00")
	// Breadcrumb content is rebuilt from m.menuStack + m.menuTitle on every
	// navigation, while nothing else in the key changes — so it must
	// participate in the cache key, or entering/returning submenus keeps the
	// stale breadcrumb until the next minute boundary, song change or theme
	// switch. Hover paints a highlight, so it participates too.
	breadcrumbKey := ""
	breadcrumbHover := -1
	if m != nil {
		breadcrumbHover = m.hoveredBreadcrumbIdx
		breadcrumbKey = m.menuTitle.Title
		if m.menuStack != nil {
			for _, item := range m.menuStack.ToSlice() {
				if si, ok := item.(*menuStackItem); ok {
					breadcrumbKey += "\x00" + si.menuTitle.Title
				}
			}
		}
	}
	if d.cachedView != "" && d.cachedWidth == w && d.cachedMinute == minute &&
		d.cachedStyleGen == gen && d.cachedComponents == componentsKey &&
		d.cachedBreadcrumb == breadcrumbKey &&
		d.cachedBreadcrumbHover == breadcrumbHover {
		d.componentBounds = append(d.componentBounds, d.cachedBounds...)
		return d.cachedView
	}

	ss := style.CurrentStyleSet()

	// Left: "PATH" label nugget
	pathLabel := ss.StatusBarNuggetLabel.Render(symbolSurround(symbol.Get(symbol.PathLabel)))
	labelW := lipgloss.Width(pathLabel)

	// Breadcrumb right-end separator
	breadcrumbBg := ss.StatusBarBreadcrumbBg.GetBackground()
	breadcrumbEndSepStyle := lipgloss.NewStyle().Foreground(breadcrumbBg).Background(ss.StatusBar.GetBackground())

	// Right: time nugget with Powerline separators
	now := time.Now().Format("15:04")
	timeBg := ss.StatusBarTime.GetBackground()
	timeStyle := lipgloss.NewStyle().
		Foreground(ss.StatusBarTime.GetForeground()).
		Background(timeBg)
	sepStyle := lipgloss.NewStyle().Foreground(timeBg).Background(ss.StatusBar.GetBackground())
	timeSepLeft := ss.StatusBarTimeSepLeft
	timeNugget := sepStyle.Render(timeSepLeft) + timeStyle.Render(symbolSuffix(symbol.Get(symbol.Clock))+now+" ")
	timeW := lipgloss.Width(timeNugget)

	maxBreadcrumbW := breadcrumbWidth(w, labelW, len(d.Components) > 0)
	path := buildBreadcrumbPath(m, ss, maxBreadcrumbW)

	var breadcrumbBlock string
	if path != "" {
		bcSepRight := ss.StatusBarBreadcrumbSepRight
		breadcrumbBlock = lipgloss.NewStyle().
			Inherit(ss.StatusBarBreadcrumbBg).
			PaddingLeft(1).
			Render(path) + breadcrumbEndSepStyle.Render(bcSepRight)
	}
	bcrumbW := lipgloss.Width(breadcrumbBlock)

	// Center: injected components.
	type renderedComponent struct {
		component StatusBarComponent
		width     int
	}
	renderedComponents := make([]renderedComponent, 0, len(d.Components))
	centerBlocks := make([]string, 0, len(d.Components))
	compIdx := 0
	for _, component := range d.Components {
		if component == nil {
			continue
		}
		content := componentViews[compIdx]
		compIdx++
		if content == "" {
			continue
		}
		renderedComponents = append(renderedComponents, renderedComponent{
			component: component,
			width:     lipgloss.Width(content),
		})
		centerBlocks = append(centerBlocks, lipgloss.NewStyle().
			Inherit(ss.StatusBarText).
			Padding(0, 1).
			Render(content))
	}
	centerBlock := lipgloss.JoinHorizontal(lipgloss.Top, centerBlocks...)
	centerW := lipgloss.Width(centerBlock)

	// If total content exceeds window width, progressively hide time then center.
	if labelW+bcrumbW+centerW+timeW > w {
		if timeW > 0 {
			timeNugget = ""
			timeW = 0
		}
	}
	if labelW+bcrumbW+centerW+timeW > w {
		if centerW > 0 {
			centerBlock = ""
			centerW = 0
		}
	}

	// Layout: label + breadcrumb + leftFiller + center + rightFiller + time
	leftUsed := labelW + bcrumbW
	rightUsed := timeW

	leftFillerW := (w-centerW)/2 - leftUsed
	if leftFillerW < 0 {
		leftFillerW = 0
	}
	rightFillerW := w - leftUsed - leftFillerW - centerW - rightUsed
	if rightFillerW < 0 {
		rightFillerW = 0
		leftFillerW = w - leftUsed - centerW - rightUsed
		if leftFillerW < 0 {
			leftFillerW = 0
		}
	}
	if centerW > 0 {
		componentStart := leftUsed + leftFillerW
		for _, component := range renderedComponents {
			componentStart++ // left padding
			d.componentBounds = append(d.componentBounds, statusBarComponentBounds{
				component: component.component,
				start:     componentStart,
				end:       componentStart + component.width,
			})
			componentStart += component.width + 1 // content + right padding
		}
	}

	leftFiller := lipgloss.NewStyle().
		Inherit(ss.StatusBarText).
		Width(leftFillerW).
		Render("")
	rightFiller := lipgloss.NewStyle().
		Inherit(ss.StatusBarText).
		Width(rightFillerW).
		Render("")

	bar := lipgloss.JoinHorizontal(lipgloss.Top, pathLabel, breadcrumbBlock, leftFiller, centerBlock, rightFiller, timeNugget)
	view := ss.StatusBar.Width(w).Render(ansi.Truncate(bar, w, ""))

	// Store the rendered bar (go-musicfox 定制), including the component
	// bounds used for mouse hit-testing.
	d.cachedView = view
	d.cachedWidth = w
	d.cachedMinute = minute
	d.cachedStyleGen = gen
	d.cachedComponents = componentsKey
	d.cachedBreadcrumb = breadcrumbKey
	d.cachedBreadcrumbHover = breadcrumbHover
	d.cachedBounds = append(d.cachedBounds[:0], d.componentBounds...)
	return view
}

func (d *DefaultStatusBar) handleComponentClick(mouse tea.Mouse, a *App, m *Main) (tea.Cmd, bool) {
	if mouse.Y != m.statusBarRowY(a) {
		return nil, false
	}
	for _, bounds := range d.componentBounds {
		if mouse.X < bounds.start || mouse.X >= bounds.end {
			continue
		}
		if component, ok := bounds.component.(InteractiveStatusBarComponent); ok {
			handled, cmd := component.HandleMouse(mouse, mouse.X-bounds.start, 0)
			return cmd, handled
		}
		return nil, false
	}
	return nil, false
}

func (d *DefaultStatusBar) isOverComponent(x, y int, a *App, m *Main) bool {
	if y != m.statusBarRowY(a) {
		return false
	}
	for _, bounds := range d.componentBounds {
		if x < bounds.start || x >= bounds.end {
			continue
		}
		component, ok := bounds.component.(InteractiveStatusBarComponent)
		return ok && component.IsMouseOver(x-bounds.start, 0)
	}
	return false
}

func (d *DefaultStatusBar) updateComponentHover(x, y int, a *App, m *Main) bool {
	changed := false
	for _, component := range d.Components {
		hoverable, ok := component.(HoverableStatusBarComponent)
		if !ok {
			continue
		}
		localX, localY := -1, -1
		if y == m.statusBarRowY(a) {
			for _, bounds := range d.componentBounds {
				if bounds.component == component && x >= bounds.start && x < bounds.end {
					localX, localY = x-bounds.start, 0
					break
				}
			}
		}
		if hoverable.UpdateHover(localX, localY) {
			changed = true
		}
	}
	return changed
}

// breadcrumbSegmentInfo describes a single segment in the breadcrumb display.
type breadcrumbSegmentInfo struct {
	// DisplayTitle is the title after truncation (may include ellipsis suffix).
	DisplayTitle string
	// DisplayWidth is the visual width of the title segment.
	DisplayWidth int
	// DepthIndex is the index into the full breadcrumb path (0 = root).
	DepthIndex int
	// IsLast is true for the current (deepest) menu level.
	IsLast bool
	// IsEllipsis is true when this segment is the "..." truncation placeholder.
	IsEllipsis bool
}

// computeBreadcrumbSegments returns the display-ready breadcrumb segments
// without rendering. Shared between the status bar view and mouse hit-testing.
func computeBreadcrumbSegments(m *Main) []breadcrumbSegmentInfo {
	stackItems := m.menuStack.ToSlice()
	var fullPath []string
	for _, item := range stackItems {
		if stackItem, ok := item.(*menuStackItem); ok {
			fullPath = append(fullPath, stackItem.menuTitle.Title)
		}
	}

	// Avoid duplicating the current title when the stack was just pushed but
	// the deferred tick hasn't updated m.menuTitle yet (enterMenuWithLoading).
	lastIdx := len(fullPath) - 1
	if lastIdx < 0 || fullPath[lastIdx] != m.menuTitle.Title {
		fullPath = append(fullPath, m.menuTitle.Title)
	}

	if len(fullPath) <= 0 {
		return nil
	}

	// Limit to last 3 levels
	var display []string
	if len(fullPath) > 3 {
		display = append(display, symbol.Get(symbol.Ellipsis))
		display = append(display, fullPath[len(fullPath)-3:]...)
	} else {
		display = fullPath
	}

	// Compute segments with truncated titles
	truncated := len(fullPath) > 3
	segments := make([]breadcrumbSegmentInfo, 0, len(display))
	for i, title := range display {
		isLast := i == len(display)-1
		isDots := truncated && i == 0

		var displayTitle string
		if isDots {
			displayTitle = title
		} else {
			displayTitle = title
			if lipgloss.Width(displayTitle) > maxBreadcrumbSegmentWidth {
				displayTitle = ansi.Truncate(displayTitle, maxBreadcrumbSegmentWidth, symbol.Get(symbol.Ellipsis))
			}
		}

		// Map display index back to full-path index
		var depthIdx int
		if isDots {
			depthIdx = 0 // unused — ellipsis is not clickable
		} else if truncated {
			// After "...", segments align to the last N entries of fullPath
			depthIdx = len(fullPath) - (len(display) - i)
		} else {
			depthIdx = i
		}

		segments = append(segments, breadcrumbSegmentInfo{
			DisplayTitle: displayTitle,
			DisplayWidth: lipgloss.Width(displayTitle),
			DepthIndex:   depthIdx,
			IsLast:       isLast,
			IsEllipsis:   isDots,
		})
	}

	return segments
}

// buildBreadcrumbPath builds the styled breadcrumb path string for the status bar.
// Applies hover/click effects based on m.hoveredBreadcrumbIdx.
// maxWidth is the maximum visual width allowed; 0 means no constraint.
// When constrained, leftmost segments are dropped and replaced with "..." to keep
// the rightmost (current) segment visible.
func buildBreadcrumbPath(m *Main, ss style.StyleSet, maxWidth int) string {
	segments := fittedBreadcrumbSegments(m, maxWidth)
	if len(segments) == 0 {
		return ""
	}

	separator := lipgloss.NewStyle().
		Inherit(ss.StatusBarBreadcrumbSep).
		Foreground(ss.StatusBarBreadcrumbSep.GetForeground()).
		Render(symbolSurround(symbol.Get(symbol.BreadcrumbSeparator)))
	breadcrumbBase := ss.StatusBarBreadcrumb

	parts := make([]string, 0, len(segments))
	for i, seg := range segments {
		isHovered := !seg.IsLast && !seg.IsEllipsis && i == m.hoveredBreadcrumbIdx

		var styled string
		switch {
		case seg.IsEllipsis:
			styled = breadcrumbBase.Render(seg.DisplayTitle)
		case seg.IsLast:
			styled = breadcrumbBase.Bold(true).Render(seg.DisplayTitle)
		case isHovered:
			styled = ss.StatusBarBreadcrumbHover.Underline(true).Render(seg.DisplayTitle)
		default:
			styled = breadcrumbBase.Render(seg.DisplayTitle)
		}
		parts = append(parts, styled)
	}

	return strings.Join(parts, separator)
}

func breadcrumbWidth(windowWidth, labelWidth int, hasComponents bool) int {
	if hasComponents {
		windowWidth /= 2
	}
	return max(windowWidth-labelWidth-1, 1)
}

func fittedBreadcrumbSegments(m *Main, maxWidth int) []breadcrumbSegmentInfo {
	segments := computeBreadcrumbSegments(m)
	if maxWidth <= 0 {
		return segments
	}
	sepWidth := lipgloss.Width(symbolSurround(symbol.Get(symbol.BreadcrumbSeparator)))
	for len(segments) > 1 {
		width := (len(segments) - 1) * sepWidth
		for _, seg := range segments {
			width += seg.DisplayWidth
		}
		if width <= maxWidth {
			return segments
		}
		if segments[0].IsEllipsis {
			if len(segments) == 2 {
				segments = segments[1:]
				break
			}
			segments = append(segments[:1], segments[2:]...)
		} else {
			segments[0] = breadcrumbSegmentInfo{
				DisplayTitle: symbol.Get(symbol.Ellipsis),
				DisplayWidth: lipgloss.Width(symbol.Get(symbol.Ellipsis)),
				IsEllipsis:   true,
			}
		}
	}
	if len(segments) == 1 {
		segments[0].DisplayTitle = ansi.Truncate(segments[0].DisplayTitle, maxWidth, symbol.Get(symbol.Ellipsis))
		segments[0].DisplayWidth = lipgloss.Width(segments[0].DisplayTitle)
	}
	return segments
}
