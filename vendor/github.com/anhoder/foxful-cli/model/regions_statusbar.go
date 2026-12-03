package model

// 本文件实现 L2 状态栏区域（statusBarRegion）与 Main 的其余区域访问器
// （Task 14 事件命中测试使用）。状态栏行内容 = m.statusBar.View(a, m)
// 的整行渲染（DefaultStatusBar 为单行全宽），按 StatusBarPosition 落在
// 帧顶或帧底；写法与 titleRegion/menuRegion 一致走 writeStyledLine
// （SGR 收编为样式 cell，见 regions_title.go）。

// statusBarRegion 渲染状态栏（顶部或底部）。
type statusBarRegion struct {
	main  *Main
	dirty bool
}

func (r *statusBarRegion) Rect(_ *App, m *Main) RegionRect {
	w := m.app.WindowWidth()
	if m.StatusBarPosition() == StatusBarTop {
		return RegionRect{X: 0, Y: 0, W: w, H: 1}
	}
	y := m.app.WindowHeight() - 1
	if y < 0 {
		y = 0
	}
	return RegionRect{X: 0, Y: y, W: w, H: 1}
}

func (r *statusBarRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	if m.statusBar == nil {
		return
	}
	rect := r.Rect(a, m)
	view := m.statusBar.View(a, m)
	lines := splitLines(view)
	// 逐行写（writeStyledLine 不处理内嵌 '\n'——多行 bar 曾把换行当普通
	// rune 写入 cell）。底置多行 bar 从底边向上排（rect.Y = h-1 是末行）。
	y := rect.Y
	if m.StatusBarPosition() == StatusBarBottom {
		y = rect.Y - (len(lines) - 1)
	}
	if y < 0 {
		y = 0
	}
	for _, line := range lines {
		if y >= g.Height() {
			break
		}
		writeStyledLine(g, rect.X, y, line)
		y++
	}
	r.dirty = false
}

func (r *statusBarRegion) Dirty() bool { return r.dirty }
func (r *statusBarRegion) MarkDirty()  { r.dirty = true }

// statusBarRegionFor 返回状态栏区域（L2 区域树接口，见 region.go）。
func (m *Main) statusBarRegionFor() Region {
	if m.statusBarRegion == nil {
		m.statusBarRegion = &statusBarRegion{main: m}
	}
	return m.statusBarRegion
}

// tabsRegionFor 返回 Tab 栏区域（L2 区域树接口，见 region.go）。
func (m *Main) tabsRegionFor() Region {
	if m.tabsRegion == nil {
		m.tabsRegion = &tabsRegion{main: m}
	}
	return m.tabsRegion
}

// popupRegionFor 返回弹窗覆盖层区域（L2 区域树接口，见 region.go）。
func (m *Main) popupRegionFor() Region {
	if m.popupRegion == nil {
		m.popupRegion = &popupRegion{app: m.app}
	}
	return m.popupRegion
}
