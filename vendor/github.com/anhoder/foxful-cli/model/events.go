package model

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// 本文件实现 L5 事件层：坐标 → 区域/行的命中测试，hover 行级失效。
// 语义参照 Chromium hit-test invalidation：命中变化不触发像素级重绘，
// 只失效命中行。
// hitRegion 返回 (x,y) 命中的区域；未命中返回 nil。
// 命中优先级：弹窗 > 状态栏 > Tabs > 标题 > 菜单。
func (m *Main) hitRegion(a *App, x, y int) Region {
	if x < 0 || y < 0 || x >= a.WindowWidth() || y >= a.WindowHeight() {
		return nil
	}
	// 弹窗最上层
	if a.HasPopup() {
		return m.popupRegionFor()
	}
	if m.statusBar != nil {
		if r := m.statusBarRegionFor(); y >= r.Rect(a, m).Y && y < r.Rect(a, m).Y+r.Rect(a, m).H {
			return r
		}
	}
	if m.options.EnableTabs && m.state.tabs != nil {
		if r := m.tabsRegionFor(); y >= r.Rect(a, m).Y && y < r.Rect(a, m).Y+r.Rect(a, m).H {
			return r
		}
	}
	if m.options.WhetherDisplayTitle {
		if r := m.titleRegionFor(); y == r.Rect(a, m).Y {
			return r
		}
	}
	if r := m.menuRegionFor(); y >= r.Rect(a, m).Y && y <= r.Rect(a, m).Y+r.Rect(a, m).H {
		return r
	}
	return nil
}

// hitMenuRow 在菜单区域内把坐标解析为行索引。
func (m *Main) hitMenuRow(a *App, x, y int) (int, bool) {
	r := m.menuRegionFor()
	rect := r.Rect(a, m)
	if y < rect.Y || y > rect.Y+rect.H {
		return 0, false
	}
	idx := m.menuItemAt(x, y) // 定义仍在 main.go（未迁移到 regions_menu.go）
	if idx < 0 {
		return 0, false
	}
	return idx, true
}

// markHoverRow 标记菜单行 hover：只失效该行的 memo 槽位并标记帧损伤。
// 不推进 stateVersion——hovered 是 memo 条目的键字段（menuItemView 的
// hovered / menuLineView 的 *Hovered，regions_menu.go），行级失效由渲染期
// 键字段校验 + 这里的单槽 invalidate 承担；版本推进会使整表版本失效，
// 扫过菜单退化为每帧全行重算（I-1，Task 5/14 评审）。上一 hover 行的
// 槽位在渲染期经键字段失配自愈，无需在此失效。同一行内的重复 motion
// 无状态变化：不失效、不标损伤（帧缓存命中，零重渲染）。
func (m *Main) markHoverRow(a *App, index int) {
	if index < 0 {
		return
	}
	if m.state.hoveredMenuItemIdx == index {
		return
	}
	v := m.state.stateVersion
	if m.itemMemo.invalidate(v, index) {
		m.itemMemo = memoSlice{} // 超过阈值 → 全量重建（等价清空）
	}
	// lineMemo 槽位按页内行号键控（menuLineView 以行号 set）：把绝对条目
	// 索引换算成页内行号再失效（Task 14 交接：绝对索引在 page>1/双列时
	// 错位，行级失效激活前惰性无害）。
	if line := m.hoverLineFor(index); line >= 0 {
		if m.lineMemo.invalidate(v, line) {
			m.lineMemo = memoSlice{}
		}
	}
	m.state.hoveredMenuItemIdx = index
	m.markFrameDamage()
}

// hoverLineFor 把条目绝对索引换算成其所在页内行号（menuLineView 的 memo
// 槽位键：行号 = 页内偏移 / 列数）；不在当前页可见行内时返回 -1（鼠标
// 命中必然落在当前页，纯防御）。可见行上界与 menuItemAt/menuListView 的
// maxLines 数学一致：单列 = pageSize 行，双列 = ceil(pageSize/2) 行。
func (m *Main) hoverLineFor(index int) int {
	start := m.getPageStartIndex()
	line := (index - start) / m.getNumColumns()
	maxLines := m.state.menuPageSize
	if m.state.isDualColumn {
		maxLines = (m.state.menuPageSize + 1) / 2
	}
	if line < 0 || line >= maxLines {
		return -1
	}
	return line
}

// mouse handle
func (m *Main) mouseMsgHandle(msg tea.MouseMsg, a *App) (Page, tea.Cmd) {
	mouse := msg.Mouse()

	// External controllers — run first, they have priority
	var (
		newPage         Page
		lastCmd         tea.Cmd
		stopPropagation bool
	)
	for _, c := range m.mouseCtrls {
		stopPropagation, newPage, lastCmd = c.MouseMsgHandle(msg, a)
		if stopPropagation {
			break
		}
	}
	if stopPropagation {
		if newPage != nil {
			return newPage, func() tea.Msg { return newPage.Msg() }
		}
		if lastCmd == nil {
			lastCmd = a.Tick(time.Nanosecond)
		}
		return m, lastCmd
	}

	// Only process concrete message types for built-in menu handling.
	// Bubbletea v2 sends both MouseClickMsg + MouseReleaseMsg per physical click;
	// we must ignore MouseReleaseMsg to avoid false double-click detection.
	switch msg.(type) {
	case tea.MouseClickMsg:
		return m.mouseClickHandle(mouse, a)
	case tea.MouseMotionMsg:
		return m.mouseMotionHandle(mouse, a)
	case tea.MouseReleaseMsg:
		// Ignore — hover and pointer state are driven by mouseMotionHandle.
		// Clearing them here would flicker the pointer when clicking a menu
		// item (mouse still over clickable area after release).
		return m, a.Tick(time.Nanosecond)
	case tea.MouseWheelMsg:
		return m.mouseWheelHandle(mouse, a)
	}

	// Nothing handled — tick to keep the event loop alive
	return m, a.Tick(time.Nanosecond)
}

// mouseClickHandle processes mouse click events for the built-in menu.
func (m *Main) mouseClickHandle(mouse tea.Mouse, a *App) (Page, tea.Cmd) {
	if m.state.inSearching {
		return m, a.Tick(time.Nanosecond)
	}

	switch mouse.Button {
	case tea.MouseLeft:
		// Check tab bar click (when multi-tab mode enabled)
		if m.options.EnableTabs && m.state.tabs != nil {
			if tabIdx := m.tabIndexAt(mouse.X, mouse.Y, a); tabIdx >= 0 {
				if tabIdx != m.state.activeTab {
					m.switchTab(tabIdx)
					return m, a.RerenderCmd(true)
				}
				return m, a.Tick(time.Nanosecond)
			}
		}

		if statusBar, ok := m.statusBar.(*DefaultStatusBar); ok {
			if cmd, handled := statusBar.handleComponentClick(mouse, a, m); handled {
				if cmd != nil {
					return m, cmd
				}
				return m, a.Tick(time.Nanosecond)
			}
		}

		// Check back button click (navigate back to parent menu)
		if m.isOverBackButton(mouse.X, mouse.Y, a) {
			newPage := m.BackMenu()
			if newPage != nil {
				return newPage, a.RerenderCmd(true)
			}
			return m, a.RerenderCmd(true)
		}

		// Check menu area click (existing behavior)
		if m.mouseInMenuArea(mouse.Y) {
			idx := m.menuItemAt(mouse.X, mouse.Y)
			if idx < 0 || idx >= len(m.state.menuList) {
				break
			}

			now := time.Now()
			doubleClickInterval := m.doubleClickInterval()

			// Position tolerance (±2px)
			deltaX := mouse.X - m.state.lastClickX
			if deltaX < 0 {
				deltaX = -deltaX
			}
			deltaY := mouse.Y - m.state.lastClickY
			if deltaY < 0 {
				deltaY = -deltaY
			}

			// Double-click: within interval AND close position
			if now.Sub(m.state.lastClickTime) <= doubleClickInterval &&
				deltaX <= 2 && deltaY <= 2 {
				// Double-click → enter submenu or execute custom action
				m.state.selectedIndex = idx
				m.state.lastClickTime = time.Time{} // reset
				m.bumpState()

				return m.activateSelectedItemWithLoading(a)
			}

			// Single click → just focus/select, never enter
			m.state.selectedIndex = idx
			m.state.lastClickTime = now
			m.state.lastClickX = mouse.X
			m.state.lastClickY = mouse.Y
			m.bumpState()
			return m, a.RerenderCmd(true)
		}

		// Check status bar breadcrumb click
		if newPage := m.handleBreadcrumbClick(mouse.X, mouse.Y, a); newPage != nil {
			return newPage, a.RerenderCmd(true)
		}

	case tea.MouseBackward:
		if !m.mouseInMenuArea(mouse.Y) {
			break
		}
		// Back button: return to parent menu
		newPage := m.BackMenu()
		if newPage != nil {
			return newPage, a.RerenderCmd(true)
		}
		return m, a.RerenderCmd(true)

	case tea.MouseForward:
		if !m.mouseInMenuArea(mouse.Y) {
			break
		}
		// Forward button: enter selected item's submenu
		newPage := m.enterMenuWithLoading(nil, nil)
		if m.state.pendingEnterMenu != nil {
			return m, a.RerenderCmd(true)
		}
		if newPage != nil {
			return newPage, nil
		}
		return m, a.RerenderCmd(true)

	case tea.MouseMiddle:
		if !m.mouseInMenuArea(mouse.Y) {
			break
		}
		newPage := m.BackMenu()
		if newPage != nil {
			return newPage, a.RerenderCmd(true)
		}
		return m, a.RerenderCmd(true)

	case tea.MouseRight:
		idx := m.menuItemAt(mouse.X, mouse.Y)
		if idx < 0 || idx >= len(m.state.menuList) {
			idx = -1 // 空白区域
		}
		items := m.menu.ContextMenuItems(a, idx)
		if len(items) == 0 {
			break
		}
		if idx >= 0 {
			m.state.selectedIndex = idx
			m.bumpState()
		}
		if m.options.ContextMenuOpener != nil {
			exec := func(item ContextMenuItem) tea.Cmd {
				page, cmd := m.menu.ContextMenuAction(a, idx, item)
				if page != nil {
					a.SetPage(page)
				}
				if cmd == nil {
					cmd = a.RerenderCmd(true)
				}
				return cmd
			}
			if m.options.ContextMenuOpener(items, exec) {
				return m, a.RerenderCmd(true)
			}
		}
		contextMenu := newContextMenu(m.menu, idx, items, mouse.X, mouse.Y, m.options.ContextMenuOptions)
		a.pushModal(contextMenu)
		return m, a.RerenderCmd(true)

	}

	return m, a.Tick(time.Nanosecond)
}

// mouseWheelHandle processes mouse wheel events for the built-in menu.
func (m *Main) mouseWheelHandle(mouse tea.Mouse, a *App) (Page, tea.Cmd) {
	if m.state.inSearching {
		return m, a.Tick(time.Nanosecond)
	}

	switch mouse.Button {
	case tea.MouseWheelUp:
		if !m.mouseInMenuArea(mouse.Y) {
			break
		}
		newPage := m.MoveUp()
		if newPage != nil {
			return newPage, a.RerenderCmd(true)
		}
		return m, a.RerenderCmd(true)
	case tea.MouseWheelDown:
		if !m.mouseInMenuArea(mouse.Y) {
			break
		}
		newPage := m.MoveDown()
		if newPage != nil {
			return newPage, a.RerenderCmd(true)
		}
		return m, a.RerenderCmd(true)
	}

	return m, a.Tick(time.Nanosecond)
}

// mouseMotionHandle processes mouse motion events for hover effects and
// terminal mouse pointer shape changes. It updates both the breadcrumb
// hover rendering state and the global pointer cursor.
func (m *Main) mouseMotionHandle(mouse tea.Mouse, a *App) (Page, tea.Cmd) {
	oldBreadcrumbHover := m.state.hoveredBreadcrumbIdx
	oldTabHover := m.state.hoveredTabIdx
	oldPointerActive := m.state.hoverPointerActive
	oldBackButtonHover := m.state.hoveredBackButton

	if m.state.inSearching {
		stateChanged := false
		if oldBreadcrumbHover != -1 {
			m.state.hoveredBreadcrumbIdx = -1
			stateChanged = true
		}
		if m.state.hoveredMenuItemIdx != -1 {
			m.state.hoveredMenuItemIdx = -1
			stateChanged = true
		}
		if m.state.hoveredTabIdx != -1 {
			m.state.hoveredTabIdx = -1
			stateChanged = true
		}
		if m.state.hoveredBackButton {
			m.state.hoveredBackButton = false
			stateChanged = true
		}
		if oldPointerActive {
			m.state.hoverPointerActive = false
			stateChanged = true
		}
		if stateChanged {
			m.bumpState()
			// 与下方 hover 渲染合并逻辑一致：不立即全量重渲染（go-musicfox 定制）。
			var cmds []tea.Cmd
			if time.Since(m.lastViewAt) >= hoverRenderInterval {
				cmds = append(cmds, a.RerenderCmd(true))
			}
			return m, tea.Sequence(append(cmds, a.SetMousePointer("default"))...)
		}
		return m, nil
	}

	// Update breadcrumb hover (visual underline effect)
	segIdx, _, bcOk := m.breadcrumbSegmentAt(mouse.X, mouse.Y, a)
	if bcOk {
		m.state.hoveredBreadcrumbIdx = segIdx
	} else {
		m.state.hoveredBreadcrumbIdx = -1
	}

	// Update tab hover (when multi-tab mode enabled)
	if m.options.EnableTabs && m.state.tabs != nil {
		m.state.hoveredTabIdx = m.tabIndexAt(mouse.X, mouse.Y, a)
	} else {
		m.state.hoveredTabIdx = -1
	}

	// Update menu item hover
	oldMenuItemHover := m.state.hoveredMenuItemIdx
	if !m.state.inSearching && m.mouseInMenuArea(mouse.Y) {
		idx := m.menuItemAt(mouse.X, mouse.Y)
		if idx >= 0 && idx < len(m.state.menuList) {
			m.markHoverRow(a, idx)
		} else {
			m.state.hoveredMenuItemIdx = -1
		}
	} else {
		m.state.hoveredMenuItemIdx = -1
	}

	// Update back button hover
	m.state.hoveredBackButton = m.isOverBackButton(mouse.X, mouse.Y, a)

	// Update global pointer state
	m.state.hoverPointerActive = m.isOverClickableElement(mouse.X, mouse.Y, a)

	// I-1（Task 5/14 评审）：hover 是 memo 键字段，不得每 motion 无条件
	// bumpState——版本推进 = itemMemo/lineMemo 整表版本失效，鼠标扫过菜单
	// 时每次渲染都全行重算。hover 字段实际变化只标帧损伤（View 据此重渲
	// 染，行级重算由 memo 键字段校验承担）；无变化的事件零损伤 → View
	// 命中缓存帧零渲染。hoverPointerActive 只驱动指针形状命令，不改变帧
	// 内容，不参与损伤判定。
	hoverChanged := m.state.hoveredBreadcrumbIdx != oldBreadcrumbHover ||
		m.state.hoveredMenuItemIdx != oldMenuItemHover ||
		m.state.hoveredTabIdx != oldTabHover ||
		m.state.hoveredBackButton != oldBackButtonHover
	if hoverChanged {
		m.markFrameDamage()
	}

	// Compute commands for state changes
	var cmds []tea.Cmd
	if m.state.hoveredBreadcrumbIdx != oldBreadcrumbHover || m.state.hoveredMenuItemIdx != oldMenuItemHover || m.state.hoveredBackButton != oldBackButtonHover || m.state.hoveredTabIdx != oldTabHover {
		// Hover rendering is merged into the frame-rate render cycle: a mouse
		// sweep changes the hovered row every frame, and rendering the full
		// view per change drives CPU to a single core. State updates are
		// cheap; the render fires only when the last frame is older than
		// hoverRenderInterval (the ticker renders during playback anyway, so
		// this only matters while idle). This bounds the render rate to the
		// frame rate architecturally — mouse events never drive rendering.
		//（go-musicfox 定制）。
		if time.Since(m.lastViewAt) >= hoverRenderInterval {
			cmds = append(cmds, a.RerenderCmd(true))
		}
	}
	if m.state.hoverPointerActive != oldPointerActive {
		if m.state.hoverPointerActive {
			cmds = append(cmds, a.SetMousePointer("pointer"))
		} else {
			cmds = append(cmds, a.SetMousePointer("default"))
		}
	}

	if len(cmds) > 0 {
		return m, tea.Sequence(cmds...)
	}
	return m, nil
}

// hoverRenderInterval 是 hover 状态变化触发渲染的最小间隔。渲染频率被限制
// 在帧率量级：播放时由 tick 驱动，空闲时 hover 变化至多按此间隔补一次渲染。
// 必须明显大于 30fps 的 tick 间隔（33.33ms），否则每次 hover 变化都会在
// 边界上越过阈值，合并失效（go-musicfox 定制）。
const hoverRenderInterval = 50 * time.Millisecond
