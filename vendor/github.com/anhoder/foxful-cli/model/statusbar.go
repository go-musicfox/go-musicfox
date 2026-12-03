package model

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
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

// DefaultStatusBar shows the centered components and a plain clock:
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
	// Breadcrumb content is rebuilt from m.state.menuStack + m.state.menuTitle on every
	// navigation, while nothing else in the key changes — so it must
	// participate in the cache key, or entering/returning submenus keeps the
	// stale breadcrumb until the next minute boundary, song change or theme
	// switch. Hover paints a highlight, so it participates too.
	breadcrumbKey := ""
	breadcrumbHover := -1
	if m != nil {
		breadcrumbHover = m.state.hoveredBreadcrumbIdx
		breadcrumbKey = m.state.menuTitle.Title
		if m.state.menuStack != nil {
			for _, item := range m.state.menuStack.ToSlice() {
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

	// Right: time as plain text. The status bar carries information only:
	// no PATH label, no breadcrumb and no Powerline nuggets.
	now := time.Now().Format("15:04")
	timeStyle := lipgloss.NewStyle().
		Foreground(ss.StatusBarText.GetForeground()).
		Background(ss.StatusBarText.GetBackground())
	timeNugget := timeStyle.Render(" " + now + " ")
	timeW := lipgloss.Width(timeNugget)
	labelW := 0
	bcrumbW := 0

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
	leftUsed := 0
	rightUsed := timeW

	// 状态栏信息左对齐（不再整体居中）：组件贴左侧，时钟在右侧。
	leftFillerW := 0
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

	bar := lipgloss.JoinHorizontal(lipgloss.Top, leftFiller, centerBlock, rightFiller, timeNugget)
	view := ss.StatusBar.Width(w).Render(bar)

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
