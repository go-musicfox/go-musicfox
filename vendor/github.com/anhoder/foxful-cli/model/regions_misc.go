package model

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
)

// 本文件实现 L2 的 Tabs / Loading / Background 三个辅助区域：
// tabsRegion 渲染多 Tab 模式的 Tab 栏（行内容 = m.state.tabs.View()）；
// loadingRegion 是 no-op 哨兵——不渲染内容，只把"菜单标题行内联了
// loadingTips（注入点在 main.go 的 renderMenuAux）"这一依赖表达为脏信号；
// backgroundRegion 复刻原 renderAppBackground 的整帧背景铺底（帧内容
// 序列化 → 背景填充 → 重新解析进同一 interner）。

// tabsRegion 渲染多 Tab 模式下的 Tab 栏。
type tabsRegion struct {
	main  *Main
	dirty bool
}

func (r *tabsRegion) Rect(_ *App, m *Main) RegionRect {
	if !m.options.EnableTabs || m.state.tabs == nil {
		return RegionRect{}
	}
	return RegionRect{X: 0, Y: r.y(), W: m.app.WindowWidth(), H: 3}
}

func (r *tabsRegion) y() int {
	if r.main.StatusBarPosition() == StatusBarTop && r.main.statusBar != nil {
		return 1
	}
	if r.main.options.WhetherDisplayTitle {
		return 1
	}
	return 0
}

func (r *tabsRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	if !m.options.EnableTabs || m.state.tabs == nil {
		return
	}
	rect := r.Rect(a, m)
	// 水合顺序与旧 View 一致：先 SetSize/SetHovered 再取 View。
	m.state.tabs.SetSize(m.app.WindowWidth(), 0)
	m.state.tabs.SetHovered(m.state.hoveredTabIdx)
	view := m.state.tabs.View()
	y := rect.Y
	for _, line := range splitLines(view) {
		writeStyledLine(g, rect.X, y, line)
		y++
		if y > rect.Y+rect.H {
			break
		}
	}
	r.dirty = false
}

func (r *tabsRegion) Dirty() bool { return r.dirty }
func (r *tabsRegion) MarkDirty()  { r.dirty = true }

// loadingRegion 是 no-op 标记区域（Rect/RenderInto 均为空实现，不渲染
// 任何内容）：loadingTips 实际内联在菜单标题行的 subtitle 里，由 main.go
// 的 renderMenuAux 注入后经 menuTitleViewContent 渲染，不经本区域。
// Dirty() 在 loadingTips 非空时恒真，表达"loading 在屏期间帧必须重渲"
// 这一依赖（帧级调度另在 needRender 直接检查 loadingTips）。
type loadingRegion struct {
	main  *Main
	dirty bool
}

func (r *loadingRegion) Rect(_ *App, _ *Main) RegionRect           { return RegionRect{} }
func (r *loadingRegion) RenderInto(_ *ScreenGrid, _ *App, _ *Main) {}
func (r *loadingRegion) Dirty() bool {
	return r.main.state.loadingTips != "" || r.dirty
}
func (r *loadingRegion) MarkDirty() { r.dirty = true }

// backgroundRegion 渲染整帧背景（原 renderAppBackground 逻辑）。
type backgroundRegion struct {
	main  *Main
	dirty bool
}

func (r *backgroundRegion) Rect(_ *App, m *Main) RegionRect {
	return RegionRect{X: 0, Y: 0, W: m.app.WindowWidth(), H: m.app.WindowHeight()}
}

func (r *backgroundRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	ss := style.CurrentStyleSet()
	bg := ss.AppBackground.GetBackground()
	// 透明/未配置背景：不填充（等价 renderAppBackground 的 NoColor 早退）。
	if bg == nil {
		r.dirty = false
		return
	}
	if _, isNoColor := bg.(lipgloss.NoColor); isNoColor {
		r.dirty = false
		return
	}
	// exclusion 激活（SetAppBackgroundExclusion，go-musicfox 当前无调用方）或
	// 罕见背景色：走旧字符串路径保持 API 语义逐字节一致。
	if a.appBackgroundExclusion.w > 0 || a.appBackgroundExclusion.h > 0 {
		view := renderAppBackground(Serialize(g), g.Width(), ss.AppBackground, a.appBackgroundExclusion)
		*g = *gridFromString(view, g.Width(), g.styles)
		r.dirty = false
		return
	}
	// 常规路径：网格直填（省去整帧 Serialize→解析往返，曾占每帧 ~1/3 成本）。
	// 语义与 renderAppBackground 快速路径一致：每行从最后一个非空 cell 之后
	// 铺到帧宽（空行整行铺）。背景总是真彩色编码（palette 主题的接受差异）。
	bgSGR := ""
	if r_, g_, b_, a_ := bg.RGBA(); a_ != 0 {
		bgSGR = fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r_>>8, g_>>8, b_>>8)
	}
	if bgSGR == "" {
		view := renderAppBackgroundLipgloss(Serialize(g), g.Width(), ss.AppBackground, a.appBackgroundExclusion)
		*g = *gridFromString(view, g.Width(), g.styles)
		r.dirty = false
		return
	}
	bgID := g.styles.Intern(bgSGR)
	for y := 0; y < g.height; y++ {
		row := g.Row(y)
		last := -1
		for x := 0; x < len(row); x++ {
			if row[x].R != 0 || row[x].St != 0 {
				last = x
			}
		}
		for x := last + 1; x < g.width; x++ {
			g.Set(x, y, ' ', 1, bgID)
		}
	}
	r.dirty = false
}

func (r *backgroundRegion) Dirty() bool { return r.dirty }
func (r *backgroundRegion) MarkDirty()  { r.dirty = true }
