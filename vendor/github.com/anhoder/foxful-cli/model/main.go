package model

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/layout"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

type Main struct {
	options *Options

	app *App

	// state 是 L0 源状态（mainState，见 state.go）：Main 上所有渲染输入字段
	// 的归属地。渲染管线重构中，L1 派生视图（derive.go）依赖其 stateVersion
	// 做版本失效；本文件内一律通过 m.state.* 访问。
	state mainState

	menu Menu // current menu

	components []Component

	kbCtrls    []KeyboardController
	mouseCtrls []MouseController

	statusBar StatusBar

	// itemMemo/lineMemo 缓存每行菜单项与整行的渲染结果（L1 派生视图，见
	// derive.go），以 (stateVersion, index) 为槽位做版本失效。鼠标划过菜单时
	// hover 只影响单行，其余行的 lipgloss 渲染可整帧复用；否则每次 hover 变化
	// 都全量重渲染所有菜单行，CPU 被鼠标事件驱动到接近单核满载。
	// （L1 缓存字段随使用方 menuItemView/menuLineView（regions_menu.go）留在
	// Main；L0 源状态一律在 m.state，见 state.go。）
	itemMemo memoSlice
	lineMemo memoSlice

	// lastViewAt 记录 Main.View 最近一次执行时间，用于把鼠标 hover 引发的
	// 渲染合并到 tick 帧率（hover 状态即时更新，渲染 ≤33ms 延迟由 tick 兜底）。
	lastViewAt time.Time

	// damage/lastFrame 是帧调度（Task 15，见 schedule.go）的帧损伤区与缓存
	// 帧：渲染输入状态写入后由 bumpState 统一标记损伤；View 无损伤且无动画
	// 时直接返回 lastFrame（零渲染零输出），否则重渲染并刷新缓存。损伤只在
	// View 消费后 Reset——状态写入均在 Update 内（与 View 串行），一次写入
	// 引发的多次 View 只重渲染一次。
	damage    damageAccumulator
	lastFrame string

	// frameStyleGen 记录 lastFrame 渲染时刻的全局样式代数
	// （style.StyleGeneration：SetStyleSet / SetAccessibleMode 变更全局
	// 样式集时递增）。needRender 用它兜住不走 App 状态写入路径的样式变更
	// （Task 17 I-1：go-musicfox 主题切换直接 style.SetStyleSet 全局样式集，
	// 见 app.go SetStyleSet；SetAccessibleMode 重建全局样式集同理）——
	// 样式代数与渲染帧不一致即缓存帧过期，无论损伤是否被标记。
	frameStyleGen uint64

	// titleRegion/menuRegion 是 L2 区域（region.go）的标题栏与菜单列表
	// 实例，渲染逻辑在 regions_title.go / regions_menu.go（方法接收者仍为
	// *Main）。NewMain 组合根注册进区域树（见下方 newRegionTree 调用）；
	// 命中测试（events.go）经 titleRegionFor/menuRegionFor 访问。
	titleRegion *titleRegion
	menuRegion  *menuRegion

	// statusBarRegion/tabsRegion/popupRegion 是 L2 的状态栏 / Tab 栏 /
	// 弹窗覆盖层区域（regions_statusbar.go / regions_popup.go /
	// regions_misc.go），惰性创建并经 statusBarRegionFor/tabsRegionFor/
	// popupRegionFor 访问。
	statusBarRegion *statusBarRegion
	tabsRegion      *tabsRegion
	popupRegion     *popupRegion

	// regions 是 L2 区域树（region.go）：View 经 renderAllRegions 全量
	// 渲染其成员，每帧渲染后 ClearDirty 复位区域脏标记。帧级门控在
	// schedule.go 的 needRender（损伤 + 样式代数）；区域级门控未接线，
	// 脏跟踪仅为后续区域级细化预留。
	regions *regionTree

	// graphicRegions 是 L3.5 图形区域（graphic.go）：携带图像内容
	// （PixelBuffer）随帧输出的区域集合。当前无注册（NewMain 下零值
	// 为 nil → 图形输出恒为零），go-musicfox 二期把封面渲染器作为
	// GraphicRegion 挂入后启用。
	graphicRegions []GraphicRegion
}

func NewMain(app *App, options *Options) (m *Main) {
	var mainMenuTitle *MenuItem
	if options.MainMenuTitle != nil {
		mainMenuTitle = options.MainMenuTitle
	} else {
		mainMenuTitle = &MenuItem{Title: options.AppName}
	}

	m = &Main{
		app:     app,
		options: options,
		state: mainState{
			menuTitle:            mainMenuTitle,
			menuStack:            &util.Stack{},
			menuCurPage:          1,
			menuPageSize:         10,
			searchInput:          textinput.New(),
			hoveredBreadcrumbIdx: -1,
			hoveredMenuItemIdx:   -1,
			hoveredTabIdx:        -1,
			hoveredBackButton:    false,
			hoverPointerActive:   false,
		},
		menu:       options.MainMenu,
		components: options.Components,
		kbCtrls:    options.KBControllers,
		mouseCtrls: options.MouseControllers,
		statusBar:  options.StatusBar,
	}

	// Initialize multi-tab navigation if enabled
	if options.EnableTabs && len(options.TabConfigs) > 0 {
		// Create Tabs widget with titles extracted from TabConfigs
		titles := make([]string, len(options.TabConfigs))
		for i, cfg := range options.TabConfigs {
			titles[i] = cfg.Title
		}
		m.state.tabs = NewTabs(titles)
		m.state.tabs.SetBorder(true)
		m.state.tabs.Focus()

		// Initialize per-tab state snapshots
		m.state.tabStates = make([]tabState, len(options.TabConfigs))
		for i, cfg := range options.TabConfigs {
			m.state.tabStates[i] = tabState{
				menu:          cfg.Menu,
				menuTitle:     cfg.MenuTitle,
				menuList:      cfg.Menu.MenuViews(),
				selectedIndex: 0,
				menuCurPage:   1,
				menuStack:     &util.Stack{},
			}
		}

		// Load initial tab (tab 0)
		m.state.activeTab = 0
		firstState := m.state.tabStates[0]
		m.menu = firstState.menu
		m.state.menuTitle = firstState.menuTitle
		m.state.menuList = firstState.menuList
		m.state.menuStack = firstState.menuStack
		// selectedIndex, menuCurPage already default to 0/1
	} else {
		// Standard single-menu mode (EnableTabs=false or no TabConfigs)
		m.state.menuList = m.menu.MenuViews()
	}

	m.state.searchInput.Placeholder = " " + SearchPlaceholder
	m.state.searchInput.Prompt = util.GetFocusedPrompt()
	s := textinput.DefaultStyles(true)
	s.Focused.Text = util.GetPrimaryFontStyle(true)
	m.state.searchInput.SetStyles(s)
	m.state.searchInput.CharLimit = 32

	// L2 区域实例：持 Main 引用，渲染逻辑见 regions_*.go。区域树成员 =
	// 标题/Tabs/菜单/状态栏/背景/弹窗/Loading（视觉 z 序，见
	// renderAllRegions）；newRegionTree 构造时全部区域初始为脏。
	m.titleRegion = &titleRegion{main: m}
	m.menuRegion = &menuRegion{main: m}
	m.regions = newRegionTree(
		m.titleRegion,
		m.tabsRegionFor(),
		m.menuRegion,
		m.statusBarRegionFor(),
		&backgroundRegion{main: m},
		m.popupRegionFor(),
		&loadingRegion{main: m},
	)

	return
}

func (m *Main) RefreshMenuList() {
	m.state.menuList = m.menu.MenuViews()
}

func (m *Main) RefreshMenuTitle() {
	m.menu.FormatMenuItem(m.state.menuTitle)
}

func (m *Main) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return m.state.inSearching
}

func (m *Main) Type() PageType {
	return PtMain
}

func (m *Main) Msg() tea.Msg {
	return tickMainMsg{}
}

func (m *Main) Init(a *App) tea.Cmd {
	return a.Tick(time.Nanosecond)
}

func (m *Main) computeTitleStartRow() int {
	titleStartRow := 0
	if m.options.WhetherDisplayTitle && m.state.menuStartRow > 2 {
		if m.state.menuStartRow > 4 {
			titleStartRow = m.state.menuStartRow - 3
		} else {
			titleStartRow = 2
		}
	} else if !m.options.WhetherDisplayTitle && m.state.menuStartRow > 1 {
		// Keep at least one blank line between the top bar and the menu title;
		// menuStartRow == 4 used to collapse the gap to zero.
		titleStartRow = max(2, m.state.menuStartRow-3)
	}
	return titleStartRow
}

func (m *Main) Update(msg tea.Msg, a *App) (Page, tea.Cmd) {
	// Deliver every message to registered components after primary handling.
	// Components read from the original tea.Msg and mutate their own state.
	defer m.updateComponents(msg, a)

	switch msg := msg.(type) {
	case tea.KeyMsg:
		return m.keyMsgHandle(msg, a)
	case tea.MouseMsg:
		return m.mouseMsgHandle(msg, a)
	case tickMainMsg:
		// Priority 1: invoke the selected item's Action after rendering its loading state.
		if m.state.pendingMenuAction != nil {
			p := m.state.pendingMenuAction
			m.state.pendingMenuAction = nil
			m.bumpState()

			actionPage, actionCmd := p.menu.Action(m.app, p.index)
			if actionPage != nil || actionCmd != nil {
				p.loading.Complete()
				return actionPage, actionCmd
			}

			submenu := p.menu.SubMenu(m.app, p.index)
			if submenu == nil {
				p.loading.Complete()
				return m, a.RerenderCmd(true)
			}

			p.loading.Complete()
			newPage := m.enterMenuWithLoading(submenu, &p.item)
			if m.state.pendingEnterMenu != nil {
				return m, a.RerenderCmd(true)
			}
			if newPage != nil {
				return newPage, func() tea.Msg { return newPage.Msg() }
			}
			return m, a.RerenderCmd(true)
		}

		// Priority 2: run a generic deferred action.
		if m.state.pendingAction != nil {
			p := m.state.pendingAction
			m.state.pendingAction = nil
			m.bumpState()

			shouldContinue, newPage := p.action(m)
			p.loading.Complete()

			if !shouldContinue && newPage != nil {
				return newPage, func() tea.Msg { return newPage.Msg() }
			}
			return m, a.RerenderCmd(true)
		}
		if m.state.pendingRefreshMenu != nil {
			p := m.state.pendingRefreshMenu
			m.state.pendingRefreshMenu = nil
			m.bumpState()

			if hook := p.menu.BeforeEnterMenuHook(); hook != nil {
				if res, newPage := hook(m); !res {
					p.loading.Complete()
					if newPage != nil {
						return newPage, func() tea.Msg { return newPage.Msg() }
					}
					return m, a.RerenderCmd(true)
				}
			}
			m.state.menuList = p.menu.MenuViews()
			m.bumpState()
			p.loading.Complete()
			return m, a.RerenderCmd(true)
		}
		if m.state.pendingEnterMenu != nil {
			p := m.state.pendingEnterMenu
			m.state.pendingEnterMenu = nil
			m.bumpState()

			var res bool
			var newPage Page
			if hook := p.newMenu.BeforeEnterMenuHook(); hook != nil {
				if res, newPage = hook(m); !res {
					p.loading.Complete()
					m.state.menuStack.Pop()
					if newPage != nil {
						return newPage, func() tea.Msg { return newPage.Msg() }
					}
					return m, nil
				}
			}
			p.loading.Complete()

			if p.newMenu != nil {
				p.newMenu.FormatMenuItem(p.newTitle)
			}
			m.state.hoveredMenuItemIdx = -1
			menuList := p.newMenu.MenuViews()
			m.menu = p.newMenu
			m.state.menuList = menuList
			m.state.menuTitle = p.newTitle
			m.state.selectedIndex = 0
			m.state.menuCurPage = 1
			m.bumpState()

			if newPage != nil {
				return newPage, func() tea.Msg { return newPage.Msg() }
			}
			return m, a.RerenderCmd(true)
		}
		// 动画 tick（Task 15）：组件（频谱/歌词等）随 tick 推进内部状态并画进
		// Main 帧。注册了组件时每个 tick 都必须重渲染——组件状态无版本号可
		// 查，只能保守标记整帧；无组件时 tick 不产生损伤，View 命中缓存
		// 零渲染（组件改动经 a.Rerender → p.Msg() 仍汇入 tickMainMsg）。
		for _, c := range m.components {
			if c != nil {
				m.markFrameDamage()
				break
			}
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.state.isDualColumn = msg.Width >= 75 && m.options.DualColumn
		m.state.menuStartRow = msg.Height / 3
		if m.options.MaxMenuStartRow > 0 {
			if m.state.menuStartRow > m.options.MaxMenuStartRow {
				m.state.menuStartRow = m.options.MaxMenuStartRow
			}
		}
		if !m.options.WhetherDisplayTitle && m.state.menuStartRow > 1 {
			m.state.menuStartRow--
		}
		// When status bar is at top, it replaces the title bar (forced override).
		if m.statusBar != nil && m.options.StatusBarPosition == StatusBarTop {
			m.options.WhetherDisplayTitle = false
		}
		if m.state.isDualColumn {
			switch {
			case msg.Width < 100:
				m.state.menuStartColumn = msg.Width / 5
			case msg.Width < 150:
				m.state.menuStartColumn = msg.Width / 4
			default:
				m.state.menuStartColumn = msg.Width / 3
			}
		} else {
			if msg.Width < 100 {
				m.state.menuStartColumn = msg.Width / 3
			} else {
				m.state.menuStartColumn = msg.Width * 2 / 5
			}
		}
		if m.state.menuStartColumn < 5 {
			m.state.menuStartColumn = 5
		}
		// 菜单整体居中，宽度保持不变：左留白 = 原偏移/2，右留白与之相等。
		if !m.options.CenterEverything {
			s0 := m.state.menuStartColumn
			if m.state.isDualColumn && msg.Width > 88 {
				// 两列各 44 + 4 列间距 = 92，按实际内容宽度居中。
				m.state.menuStartColumn = max((msg.Width-92)/2+4, 5)
			} else {
				m.state.menuStartColumn = s0/2 + 4
			}
		}

		bottomHeight := 13
		if m.options.BottomHeight > 0 {
			bottomHeight = m.options.BottomHeight
		}
		// Reserve space for status bar (DefaultStatusBar = 1 row).
		if m.statusBar != nil {
			bottomHeight++
		}
		// A menu page must never claim more rows than remain above the reserved
		// bottom area: on short terminals the menu yields rows to the playbar
		// and lyrics instead of pushing them off-screen.
		maxEntries := (msg.Height - m.state.menuStartRow - bottomHeight) * m.getNumColumns()
		maxEntries = max(maxEntries, 1)
		if m.options.DynamicRowCount {
			m.state.menuPageSize = maxEntries
		} else {
			m.state.menuPageSize = min(10, maxEntries)
		}

		// Compute actual menu list start row and bottom row for hit-testing
		titleStartRow := m.computeTitleStartRow()

		// Leading rows before the menu list:
		// - Title bar (if displayed): 1 row
		// - Status bar at top (if configured): 1 row (replaces title bar, same layout effect)
		// - Filler blank rows: titleStartRow-1 rows (a single "" is one row)
		// - Menu title: 1 row
		// - Gap "": empty string renders as 1 visual row in JoinVertical
		leadingRows := 0
		if m.options.WhetherDisplayTitle {
			leadingRows++
		}
		// When status bar is at top, it occupies row 0 like the title bar does,
		// so leadingRows must account for it even though WhetherDisplayTitle is forced false.
		if m.statusBar != nil && m.options.StatusBarPosition == StatusBarTop {
			leadingRows++
		}
		if titleStartRow > 1 {
			leadingRows += titleStartRow - 1
		}
		leadingRows += 2 // menu title (1) + gap "" (1 visual row, see line 429)

		m.state.menuListStartRow = leadingRows

		menuDisplayLines := m.state.menuPageSize
		if m.state.isDualColumn {
			menuDisplayLines = int(math.Ceil(float64(m.state.menuPageSize) / 2))
		}
		m.state.menuBottomRow = m.state.menuListStartRow + menuDisplayLines

		if m.state.menuCurPage > 0 {
			maxPage := int(math.Ceil(float64(len(m.state.menuList)) / float64(m.state.menuPageSize)))
			if m.state.menuCurPage > maxPage {
				m.state.menuCurPage = maxPage
			}
			// A smaller page can leave the selection past the current page end;
			// follow it so the highlighted item stays visible after a resize.
			if m.state.selectedIndex >= m.state.menuCurPage*m.state.menuPageSize {
				m.state.menuCurPage = m.state.selectedIndex/m.state.menuPageSize + 1
			}
		}
		m.bumpState()
		return m, a.RerenderCmd(true)
	}

	// Unknown-message fallback: let an optional hook dispatch messages this
	// Main.Update does not recognize (e.g. async frontend commands navigating
	// to a new page). Nil keeps the previous behavior of ignoring them.
	if m.options.UnknownMsgHandler != nil {
		if page, cmd := m.options.UnknownMsgHandler(msg, a); page != nil || cmd != nil {
			return page, cmd
		}
	}
	return m, nil
}

// updateComponents dispatches a message to every registered component so they
// can maintain their own internal state. Components render below the menu list
// (e.g. spectrum, lyrics). Nil entries are skipped.
func (m *Main) updateComponents(msg tea.Msg, a *App) {
	for _, component := range m.components {
		if component == nil {
			continue
		}
		component.Update(msg, a)
	}
}

func (m *Main) View(a *App) string {
	w, h := a.WindowWidth(), a.WindowHeight()
	if w <= 0 || h <= 0 {
		return ""
	}
	// Track the last frame time so hover state changes can merge their
	// render into the frame-rate cycle instead of re-rendering per event.
	m.lastViewAt = time.Now()

	a.ClearAppBackgroundExclusion()
	// 帧调度（Task 15）：空闲（无损伤、无动画 tick）直接返回缓存帧——
	// 零渲染零输出（foxfulRenderer 对相同内容不做终端写入）。
	if !m.needRender(a) {
		return m.lastFrame
	}
	m.lastFrame = m.renderAllRegions(a)
	m.damage.Reset()
	m.frameStyleGen = style.StyleGeneration()
	return m.lastFrame
}

// renderAllRegions 把全部区域渲染进网格并序列化（View 主体；Task 8 的
// 整帧字符串桥由此替代，输出内容等价（ANSI 剥离比对）由 golden/差分锁定）。
// 区域顺序 = 视觉 z 序：标题 → Tabs → 菜单 → 状态栏 → 背景 → 弹窗。
// 帧级调度（schedule.go needRender）按损伤/动画/样式代数决定整帧是否
// 重渲；真实渲染时区域树内所有区域每帧全量渲染，帧末 ClearDirty 复位
// 区域脏标记（区域级门控未接线，见 regions 字段注释）。
// 尚未收编进区域的旧 sections 行（菜单标题行、搜索/帮助行、组件行）在
// 内容区域之后、背景铺底之前按旧布局写入（renderMenuAux），后续任务
// 逐步收编。
func (m *Main) renderAllRegions(a *App) string {
	interner := newStyleInterner()
	g := NewScreenGrid(a.WindowWidth(), a.WindowHeight(), interner)

	// 底置状态栏时内容裁到 h-barH（旧 View 先渲染 bar 得 statusBarH，
	// 再按 targetHeight 整行裁 body——评审回归：只靠"状态栏后写覆盖"
	// 会在窄 bar 时残留组件内容）。DefaultStatusBar 带缓存，区域第二遍
	// 渲染时命中缓存、输出一致。
	trimY := g.Height()
	if m.statusBar != nil && m.StatusBarPosition() == StatusBarBottom {
		if barH := lipgloss.Height(m.statusBar.View(a, m)); barH > 0 {
			trimY -= barH
		}
	}
	if trimY < 0 {
		trimY = 0
	}

	// 第一遍：主体内容区域（视觉 z 序：标题 → Tabs → 菜单）。背景铺底
	// 基于整帧字符串再填充、弹窗画在最顶层，两者（连同状态栏）推迟到
	// 第二遍——组件等过渡内容（renderMenuAux）在状态栏之前写入，且按
	// trimY 整行裁（等价旧 targetHeight 语义）。
	for _, r := range m.regions.All() {
		switch r.(type) {
		case *statusBarRegion, *backgroundRegion, *popupRegion:
			continue
		}
		r.RenderInto(g, a, m)
	}
	m.renderMenuAux(g, a, trimY)
	// 第二遍：状态栏 → 背景铺底 → 弹窗覆盖（最顶层）。
	for _, r := range m.regions.All() {
		switch r.(type) {
		case *statusBarRegion, *backgroundRegion, *popupRegion:
			r.RenderInto(g, a, m)
		}
	}
	padFrameRows(g)
	m.regions.ClearDirty()

	return Serialize(g)
}

// padFrameRows 把每行补齐到本帧最宽内容行（≤ 帧宽）：旧 View 的
// lipgloss.JoinVertical 会把所有行 pad 到最宽行，超出帧宽的行在网格
// 解析时被裁到帧宽——净效果是每行末尾补足空格。colored 主题下背景
// 区域已铺满全行（pad 无操作）；透明/无背景主题下补纯空格（与旧帧
// 内容一致（ANSI 剥离比对），行尾空格会被 Serialize 原样输出）。
func padFrameRows(g *ScreenGrid) {
	if g == nil || g.Width() <= 0 {
		return
	}
	maxW := 0
	for y := 0; y < g.Height(); y++ {
		row := g.Row(y)
		for x := len(row) - 1; x >= 0; x-- {
			if row[x].R != 0 || row[x].St != 0 {
				if x+1 > maxW {
					maxW = x + 1
				}
				break
			}
		}
	}
	if maxW > g.Width() {
		maxW = g.Width()
	}
	space := Cell{R: ' ', W: 1}
	for y := 0; y < g.Height(); y++ {
		row := g.Row(y)
		for x := 0; x < maxW; x++ {
			if row[x].R != 0 || row[x].St != 0 {
				continue
			}
			// 跳过双宽字符的右半格（前一格 W==2）：那是 CJK 字符占位，
			// 不能填空格；空格 cell 与空 cell 的零值无法自区分，只能看左邻。
			if x > 0 && row[x-1].W == 2 {
				continue
			}
			row[x] = space
		}
	}
}

// menuTabsOffset 返回多 Tab 模式下菜单区相对 state 布局（WindowSizeMsg
// 的 leadingRows 数学不含 Tab 栏）的帧内行偏移。旧 View 的扁平 sections
// 中 Tab 栏（带边框 3 行）位于标题栏与菜单区之间，渲染需补该偏移；
// 命中测试仍按 state 值（既有语义，mouseInMenuArea 等不变）。
func (m *Main) menuTabsOffset() int {
	if m.options.EnableTabs && m.state.tabs != nil {
		return 3
	}
	return 0
}

// renderMenuAux 写入尚未收编进区域的旧 sections 行（保持旧布局的行号
// 与内容不变，行号由 state 布局推导，见 WindowSizeMsg 的 leadingRows
// 数学；字节级 SGR 编码差异见 docs/delivery-render-pipeline.md §7）：
//   - 菜单标题行：menuListStartRow-2（= 标题/顶置状态栏 + titleStartRow
//     空隙 + 标题行后的 "" 空隙），内容含 loadingTips 注入与面包屑；
//   - 搜索/帮助行：searchInputView 两行（pad + 内容），自 menuBottomRow 起；
//   - 组件行：紧随其后（searchInputView 为空时直接跟在列表区之后）。
func (m *Main) renderMenuAux(g *ScreenGrid, a *App, trimY int) {
	// trimY：内容（body）可写的行下界（旧 View 的 targetHeight 裁行——
	// 底置状态栏时 h-barH，否则 h）。所有写入行 < trimY，行 >= trimY 整行
	// 不写（残留会泄漏进状态栏行）。
	off := m.menuTabsOffset()

	if !m.options.HideMenu {
		// 1. 菜单标题行：与旧 View 相同的 mt 推导（loadingTips 注入 +
		// 面包屑）后写 menuTitleViewContent。
		mt := m.menuTitleForRender()
		if titleRow := m.state.menuListStartRow - 2 + off; titleRow >= 0 && titleRow < trimY {
			writeStyledLine(g, 0, titleRow, m.menuTitleViewContent(a, mt))
		}
	}

	// 2. 搜索/帮助行 + 3. 组件行。
	y := m.state.menuBottomRow + off
	if m.options.HideMenu {
		// 旧 View 以 "\n\n\n"（4 空行）占住菜单区，组件紧随其后，不渲染
		// 菜单标题/搜索/帮助行（评审回归：search 写入曾在此分支外无条件
		// 执行，帮助行泄漏进 HideMenu 帧并把组件挤下两行）。
		y = off + 4
		if (m.statusBar != nil && m.StatusBarPosition() == StatusBarTop) || m.options.WhetherDisplayTitle {
			y++
		}
	} else if searchView := m.searchInputView(a); searchView != "" {
		for _, line := range splitSectionRows(searchView) {
			if y >= trimY {
				break
			}
			writeStyledLine(g, 0, y, line)
			y++
		}
	}
	for _, component := range m.components {
		if component == nil {
			continue
		}
		view, _ := component.View(a, m)
		if view == "" {
			continue
		}
		// 组件 view 旧语义 = 独立 JoinVertical section：尾部 "\n" 的空行
		// 也算一行（splitSectionRows）。只拆行会把组件堆栈顶高，底置组件
		// （进度条）离开末行（Task 17a 回归，见 splitSectionRows 注释）。
		for _, line := range splitSectionRows(view) {
			if y >= trimY {
				break
			}
			writeStyledLine(g, 0, y, line)
			y++
		}
	}
}

// renderAppBackground fills the frame with the app background. Rewritten to
// avoid running lipgloss's full wrap/align/grapheme pipeline over the whole
// frame on every render — that was the dominant per-frame cost during mouse
// sweeps (components already paint their own cells with the background, so
// only empty, plain-text and short rows need explicit filling).
func renderAppBackground(content string, width int, background lipgloss.Style, exclusion backgroundRect) string {
	bg := background.GetBackground()
	if bg == nil || width <= 0 {
		return content
	}
	// Transparent/empty backgrounds paint nothing — skip all processing.
	// lipgloss.Color("") (unconfigured theme background) returns NoColor, and
	// a NoColor RGBA() is indistinguishable from black, so detect it by type.
	if _, isNoColor := bg.(lipgloss.NoColor); isNoColor {
		return content
	}
	// Build the background SGR prefix once. NoColor must be detected by type
	// assertion: its RGBA() returns (0,0,0,65535), indistinguishable from a
	// legitimate black background. Note: this path always emits truecolor —
	// ansi.BasicColor/IndexedColor (palette themes) have non-zero RGBA() and
	// do NOT fall back to the lipgloss path below; lipgloss would emit
	// "48;5;n" for those, an accepted difference.
	var bgSGR string
	if _, isNoColor := bg.(lipgloss.NoColor); !isNoColor {
		if r, g, b, a := bg.RGBA(); a != 0 {
			bgSGR = fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
		}
	}
	if bgSGR == "" {
		// Keep the original lipgloss path for unusual background colors.
		return renderAppBackgroundLipgloss(content, width, background, exclusion)
	}
	const resetSGR = "\x1b[m"

	lines := strings.Split(content, "\n")
	overwide := false
	for y, line := range lines {
		// Exclusion row (cover image placeholder): fill the segments around
		// the excluded span, leave the span itself untouched. Pad the row to
		// the frame width first, matching the original full-frame Width pass.
		// NB: SetAppBackgroundExclusion currently has no callers in
		// go-musicfox, so this branch is unreachable in practice (cover
		// rendering uses its own clear mechanism); kept for API parity.
		if exclusion.w > 0 && exclusion.h > 0 && y >= exclusion.y && y < exclusion.y+exclusion.h {
			start := max(exclusion.x, 0)
			end := min(exclusion.x+exclusion.w, width)
			if start < end {
				if lw := ansi.StringWidth(line); lw > width {
					overwide = true
				} else if lw < width {
					line += bgSGR + strings.Repeat(" ", width-lw) + resetSGR
				}
				left := ansi.Cut(line, 0, start)
				mid := ansi.Cut(line, start, end)
				right := ansi.Cut(line, end, width)
				lines[y] = bgSGR + left + resetSGR + mid + bgSGR + right + resetSGR
				continue
			}
		}

		switch {
		case line == "":
			// Empty row: fast path, no width computation needed.
			lines[y] = bgSGR + strings.Repeat(" ", width) + resetSGR
		case !strings.Contains(line, "\x1b"):
			// Plain-text row: pad with runewidth (no ANSI to parse) and paint.
			if lw := runewidth.StringWidth(line); lw > width {
				overwide = true
			} else if lw < width {
				line += strings.Repeat(" ", width-lw)
				lines[y] = bgSGR + line + resetSGR
			} else {
				lines[y] = bgSGR + line + resetSGR
			}
		default:
			// ANSI row: byte length is not a reliable width proxy (a row of
			// many short styled segments can exceed width*2 bytes while still
			// leaving unfilled cells), so measure the visible width and pad
			// precisely. The leading SGR is a fallback for cells without an
			// explicit background; styled cells carry their own.
			if lw := ansi.StringWidth(line); lw > width {
				overwide = true
			} else if lw < width {
				line += bgSGR + strings.Repeat(" ", width-lw) + resetSGR
			}
			lines[y] = bgSGR + line + resetSGR
		}
	}
	if overwide {
		// An over-wide row wraps into extra lines under the original lipgloss
		// Width() pass, shifting every subsequent row, so the manual filler
		// cannot reproduce it line-by-line. Fall back to the full lipgloss
		// pipeline (rare: components are expected to keep rows within the
		// frame width).
		return renderAppBackgroundLipgloss(content, width, background, exclusion)
	}
	return strings.Join(lines, "\n")
}

// renderAppBackgroundLipgloss is the original full-frame lipgloss
// implementation, kept for background color types that cannot be expressed as
// raw RGB SGR (fallback path of renderAppBackground).
func renderAppBackgroundLipgloss(content string, width int, background lipgloss.Style, exclusion backgroundRect) string {
	content = lipgloss.NewStyle().Width(width).Render(content)
	if exclusion.w <= 0 || exclusion.h <= 0 {
		return background.Render(content)
	}

	lines := strings.Split(content, "\n")
	for y, line := range lines {
		start := max(exclusion.x, 0)
		end := min(exclusion.x+exclusion.w, width)
		if y < exclusion.y || y >= exclusion.y+exclusion.h || start >= end {
			lines[y] = background.Render(line)
			continue
		}
		lines[y] = background.Render(ansi.Cut(line, 0, start)) +
			ansi.Cut(line, start, end) +
			background.Render(ansi.Cut(line, end, width))
	}
	return strings.Join(lines, "\n")
}

// RenderAppBackground fills a standalone page with the current explicit app
// background. Themes without a background, including transparent themes, leave
// the page unpainted.
func RenderAppBackground(content string, width int) string {
	background := style.CurrentStyleSet().AppBackground
	color := background.GetBackground()
	if color == nil {
		return content
	}
	if _, transparent := color.(lipgloss.NoColor); transparent {
		return content
	}
	return fillMissingBackground(renderAppBackground(content, width, background, backgroundRect{}), color)
}

// MenuTitleStartColumn returns the horizontal column where the menu title starts.
func (m *Main) MenuTitleStartColumn() int {
	return m.state.menuStartColumn
}

// MenuTitleStartRow returns the row where the menu title starts.
// Computed dynamically in View() since it was removed as a struct field.
// Returns 0 as a sensible default; downstream should use lipgloss layout instead.
func (m *Main) MenuTitleStartRow() int {
	return 0
}

// MenuStartColumn returns the horizontal column where menu items start.
func (m *Main) MenuStartColumn() int {
	return m.state.menuStartColumn
}

func (m *Main) MenuStartRow() int {
	return m.state.menuListStartRow
}

func (m *Main) MenuBottomRow() int {
	return m.state.menuBottomRow
}

// titleRegionFor 返回标题栏区域（L2 区域树接口，见 region.go）。
func (m *Main) titleRegionFor() Region {
	return m.titleRegion
}

// menuRegionFor 返回菜单列表区域（L2 区域树接口，见 region.go）。
func (m *Main) menuRegionFor() Region {
	return m.menuRegion
}

func (m *Main) StatusBar() StatusBar {
	return m.statusBar
}

func (m *Main) StatusBarPosition() StatusBarPosition {
	return m.options.StatusBarPosition
}

// EffectiveWindowHeight returns the available height for page content
// excluding the status bar (if present). Components should use this for
// layout calculations instead of a.WindowHeight() when positioning content
// that should not overlap the status bar.
func (m *Main) EffectiveWindowHeight(a *App) int {
	h := a.WindowHeight()
	if m.statusBar == nil {
		return h
	}

	// Status bar at bottom always consumes 1 extra row
	if m.options.StatusBarPosition == StatusBarBottom {
		return h - 1
	}

	// Status bar at top occupies row 0 but leaves the bottom row free.
	// Whether it replaces a title bar or sits alone doesn't affect the
	// bottom boundary — content can always extend to row h-1.
	return h
}

// statusBarRowY returns the 0-based screen row where the status bar is rendered.
// Returns -1 if no status bar is configured.
func (m *Main) statusBarRowY(a *App) int {
	if m.statusBar == nil {
		return -1
	}

	switch m.options.StatusBarPosition {
	case StatusBarTop:
		return 0 // Top row
	case StatusBarBottom:
		return a.WindowHeight() - 1 // Last row
	default:
		return -1
	}
}

func (m *Main) IsDualColumn() bool {
	return m.state.isDualColumn
}

func (m *Main) CenterEverything() bool {
	return m.options.CenterEverything
}

func (m *Main) MenuTitle() *MenuItem {
	return m.state.menuTitle
}

func (m *Main) CurMenu() Menu {
	return m.menu
}

func (m *Main) CurPage() int {
	return m.state.menuCurPage
}

func (m *Main) PageSize() int {
	return m.state.menuPageSize
}

func (m *Main) SelectedIndex() int {
	return m.state.selectedIndex
}

func (m *Main) SetSelectedIndex(i int) {
	m.state.selectedIndex = i
	m.bumpState()
}

// switchTab switches to the specified tab index, saving current tab state and
// restoring the target tab's state. Calls TabConfig.OnActivate hook if defined.
func (m *Main) switchTab(newIndex int) {
	if newIndex == m.state.activeTab || newIndex < 0 || newIndex >= len(m.state.tabStates) {
		return
	}

	prevIndex := m.state.activeTab

	// 1. Save current tab's state
	m.state.tabStates[m.state.activeTab] = tabState{
		menu:          m.menu,
		menuTitle:     m.state.menuTitle,
		menuList:      m.state.menuList,
		selectedIndex: m.state.selectedIndex,
		menuCurPage:   m.state.menuCurPage,
		menuStack:     m.state.menuStack.DeepCopy(),
	}
	m.bumpState()

	// 2. Call OnActivate hook (if defined) — can veto the switch
	if m.options.TabConfigs[newIndex].OnActivate != nil {
		if !m.options.TabConfigs[newIndex].OnActivate(m, prevIndex) {
			return // Hook vetoed the switch
		}
	}

	// 3. Restore new tab's state
	m.state.activeTab = newIndex
	state := m.state.tabStates[newIndex]
	m.menu = state.menu
	m.state.menuTitle = state.menuTitle
	m.state.menuList = state.menuList
	m.state.selectedIndex = state.selectedIndex
	m.state.menuCurPage = state.menuCurPage
	m.state.menuStack = state.menuStack

	// 4. Update Tabs widget active index
	m.state.tabs.SetActive(newIndex)

	// 5. Clear transient state
	m.state.inSearching = false
	m.state.searchInput.Reset()
	m.state.searchInput.Blur()
	m.state.hoveredMenuItemIdx = -1
	m.state.hoveredBreadcrumbIdx = -1
	m.bumpState()
}

// TitleView renders the app name as a decorative bar with dashes on both sides.
// 内容组装已原样迁移到 regions_title.go 的 titleViewContent，此处保留薄委托
// 维持公共 API（输出不变）；titleRegion.RenderInto 直接调用 titleViewContent。
func (m *Main) TitleView(a *App) string {
	return m.titleViewContent(a)
}

// MenuTitleView menu title
func (m *Main) MenuTitleView(a *App) string {
	return m.menuTitleViewContent(a, m.state.menuTitle)
}

func (m *Main) MenuList() []MenuItem {
	return m.state.menuList
}

// isOverBackButton checks if the given screen position falls within the back
// button area shown before the menu title when inside a submenu.
func (m *Main) isOverBackButton(x, y int, a *App) bool {
	if m.state.menuStack.Len() <= 0 {
		return false
	}
	if y != m.menuTitleY() {
		return false
	}
	var iconCol int
	if m.options.CenterEverything {
		// The back button and title are centered together, so the icon column
		// follows the rendered line width (same content the title row draws).
		mt := m.menuTitleForRender()
		if mt == nil {
			return false
		}
		content := m.centeredMenuTitleContent(a, mt)
		iconCol = max((a.WindowWidth()-lipgloss.Width(content))/2, 0)
	} else {
		// The back icon "←" is rendered at column (menuStartColumn - backButtonWidth).
		iconCol = m.state.menuStartColumn - backButtonWidth
	}
	return iconCol >= 0 && x >= iconCol && x < iconCol+backButtonWidth
}

// mouseInMenuArea checks if the given Y coordinate falls within the menu list bounds.
func (m *Main) mouseInMenuArea(y int) bool {
	return y >= m.state.menuListStartRow && y < m.state.menuBottomRow
}

// menuItemAt maps a screen (x, y) coordinate to a menuList index.
// Returns -1 if the coordinate is outside any menu item.
func (m *Main) menuItemAt(x, y int) int {
	row := y - m.state.menuListStartRow
	numCols := m.getNumColumns()

	maxLines := m.state.menuPageSize
	if m.state.isDualColumn {
		maxLines = int(math.Ceil(float64(m.state.menuPageSize) / 2))
	}
	if row < 0 || row >= maxLines {
		return -1
	}

	col := 0
	if m.state.isDualColumn {
		if m.options.CenterEverything {
			// In centered mode, columns are centered — split at midpoint
			if x > m.app.WindowWidth()/2 {
				col = 1
			}
		} else {
			// In left-aligned mode, columns start at menuStartColumn-4.
			// The left column occupies up to leftItemWidth, then 4-space gap,
			// then the right column.
			leftItemWidth := 44
			if m.app.WindowWidth() <= 88 {
				leftItemWidth = (m.app.WindowWidth() - m.state.menuStartColumn - 4) / 2
			}
			splitX := m.state.menuStartColumn - 4 + leftItemWidth + 2
			if x >= splitX {
				col = 1
			}
		}
	}

	idx := m.getPageStartIndex() + row*numCols + col
	if idx < 0 || idx >= len(m.state.menuList) || !m.menuItemHasTextAt(x, idx) {
		return -1
	}
	return idx
}

func (m *Main) menuItemHasTextAt(x, index int) bool {
	start, end, ok := m.menuItemTextBounds(index)
	return ok && x >= start && x < end
}

func (m *Main) menuItemTextBounds(index int) (start, end int, ok bool) {
	if index < 0 || index >= len(m.state.menuList) || m.app == nil {
		return 0, 0, false
	}
	if m.options.CenterEverything {
		return m.centeredMenuItemTextBounds(index)
	}

	item, _ := m.menuItemView(m.app, index)
	start, end, ok = visibleTextBounds(item)
	if !ok {
		return 0, 0, false
	}

	start += m.state.menuStartColumn - 4
	end += m.state.menuStartColumn - 4
	if m.state.isDualColumn && (index-m.getPageStartIndex())%2 == 1 {
		_, leftWidth := m.menuItemView(m.app, index-1)
		start += leftWidth + 4
		end += leftWidth + 4
	}
	return start, end, true
}

func (m *Main) centeredMenuItemTextBounds(index int) (start, end int, ok bool) {
	menus := m.getCurPageMenus()
	titleLengths := make([]int, len(menus))
	for i, item := range menus {
		titleLengths[i] = layout.Width(item.OriginString())
	}
	entryLength := m.centeredEntryLength(m.app, titleLengths)
	entry := m.formatEntry(&m.state.menuList[index], index, entryLength)
	start, end, ok = visibleTextBounds(entry)
	if !ok {
		return 0, 0, false
	}

	column := (index - m.getPageStartIndex()) % m.getNumColumns()
	if m.state.isDualColumn {
		start += (m.app.WindowWidth()-entryLength*2)/2 + column*entryLength
		end += (m.app.WindowWidth()-entryLength*2)/2 + column*entryLength
	} else {
		start += (m.app.WindowWidth() - entryLength) / 2
		end += (m.app.WindowWidth() - entryLength) / 2
	}
	return start, end, true
}

func visibleTextBounds(view string) (start, end int, ok bool) {
	column := 0
	start = -1
	for _, r := range ansi.Strip(view) {
		width := runewidth.RuneWidth(r)
		if !unicode.IsSpace(r) {
			if start < 0 {
				start = column
			}
			end = column + width
		}
		column += width
	}
	return start, end, start >= 0
}

func (m *Main) isSelected(index int) bool {
	return !m.state.inSearching && index == m.state.selectedIndex
}

func (m *Main) searchInputView(app *App) string {
	var (
		windowWidth = app.WindowWidth()
		ss          = style.CurrentStyleSet()
	)

	if !m.state.inSearching {
		// Help hint bar: shows per-menu keyboard shortcuts when search is inactive.
		// Each Menu can override HelpHints() to customize the displayed shortcuts.
		hints := m.menu.HelpHints()
		if len(hints) == 0 {
			return "" // menu opted out of help bar
		}
		appBg := ss.AppBackground
		hintKey := ss.HintKey.Inherit(appBg)
		hintDesc := ss.Muted.Inherit(appBg)
		var parts []string
		for _, h := range hints {
			// Paint each hint segment over the app background so the fg-only
			// HintKey/Muted styles don't leave transparent cells that reveal
			// content rendered beneath the TUI (e.g. the cover image).
			parts = append(parts, hintKey.Render("  "+h.Key)+hintDesc.Render(" "+h.Desc))
		}
		hint := layout.JoinHorizontal(layout.Top, parts...)
		return lipgloss.NewStyle().
			Inherit(ss.AppBackground).
			Width(windowWidth).
			Align(lipgloss.Center).
			PaddingTop(1).
			Render(hint)
	}

	// Search input: left-aligned with menu, same row as the help bar.
	inputView := m.state.searchInput.View()
	inputView = lipgloss.NewStyle().
		Width(windowWidth).
		PaddingLeft(m.state.menuStartColumn).
		PaddingTop(1).
		Render(inputView)

	return inputView
}

func (m *Main) getCurPageMenus() []MenuItem {
	start := m.getPageStartIndex()
	end := int(math.Min(float64(len(m.state.menuList)), float64(m.state.menuCurPage*m.state.menuPageSize)))

	return m.state.menuList[start:end]
}

// key handle
func (m *Main) keyMsgHandle(msg tea.KeyMsg, a *App) (Page, tea.Cmd) {
	if m.state.inSearching {
		switch msg.String() {
		case "esc":
			m.state.inSearching = false
			m.state.searchInput.Blur()
			m.state.searchInput.Reset()
			m.bumpState()
			return m, a.RerenderCmd(true)
		case "enter":
			m.searchMenuHandle()
			return m, a.RerenderCmd(true)
		}
		var cmd tea.Cmd
		m.state.searchInput, cmd = m.state.searchInput.Update(msg)
		m.bumpState()
		return m, tea.Batch(cmd)
	}

	// Tab switching (when tabs enabled and not in search mode)。
	// 输入控件（命令行）激活时不抢键，交给控制器。
	if m.options.EnableTabs && m.state.tabs != nil && len(m.state.tabStates) > 0 &&
		(m.options.InputCapture == nil || !m.options.InputCapture(msg)) {
		key := msg.String()
		switch key {
		case "ctrl+tab":
			m.switchTab((m.state.activeTab + 1) % len(m.state.tabStates))
			return m, a.RerenderCmd(true)
		case "ctrl+shift+tab":
			newIndex := m.state.activeTab - 1
			if newIndex < 0 {
				newIndex = len(m.state.tabStates) - 1
			}
			m.switchTab(newIndex)
			return m, a.RerenderCmd(true)
		case "ctrl+right":
			m.switchTab((m.state.activeTab + 1) % len(m.state.tabStates))
			return m, a.RerenderCmd(true)
		case "ctrl+left":
			newIndex := m.state.activeTab - 1
			if newIndex < 0 {
				newIndex = len(m.state.tabStates) - 1
			}
			m.switchTab(newIndex)
			return m, a.RerenderCmd(true)
		}
	}

	var (
		key             = msg.String()
		newPage         Page
		lastCmd         tea.Cmd
		stopPropagation bool
	)
	for _, c := range m.kbCtrls {
		stopPropagation, newPage, lastCmd = c.KeyMsgHandle(msg, a)
		if stopPropagation {
			if newPage != nil {
				return newPage, func() tea.Msg { return newPage.Msg() }
			}
			if lastCmd == nil {
				lastCmd = a.Tick(time.Nanosecond)
			}
			return m, lastCmd
		}
	}

	switch key {
	case "j", "J", "down":
		newPage = m.MoveDown()
	case "k", "K", "up":
		newPage = m.MoveUp()
	case "h", "H", "left":
		newPage = m.MoveLeft()
	case "l", "L", "right":
		newPage = m.MoveRight()
	case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9":
		num, _ := strconv.Atoi(key)
		start := m.getPageStartIndex()
		if start+num >= len(m.state.menuList) {
			break
		}
		target := start + num
		if m.state.selectedIndex == target {
			newPage = m.enterMenuWithLoading(nil, nil)
			if m.state.pendingEnterMenu != nil {
				return m, a.RerenderCmd(true)
			}
		} else {
			m.state.selectedIndex = target
			m.bumpState()
		}
	case "g":
		newPage = m.MoveTop()
	case "G":
		newPage = m.MoveBottom()
	case "n", "N", "enter":
		if m.state.selectedIndex < 0 {
			break
		}
		return m.activateSelectedItemWithLoading(a)
	case "b", "B", "esc":
		newPage = m.BackMenu()
	case "r", "R":
		return m, a.RerenderCmd(true)
	case "/", "／", "、":
		if m.menu.IsSearchable() {
			m.state.inSearching = true
			m.state.searchInput.Focus()
			m.bumpState()
		}
	}

	if newPage != nil {
		return newPage, func() tea.Msg { return newPage.Msg() }
	}
	return m, a.Tick(time.Nanosecond)
}

// doubleClickInterval returns the OS-specific double-click interval threshold.
func (m *Main) doubleClickInterval() time.Duration {
	switch runtime.GOOS {
	case "darwin":
		return 400 * time.Millisecond
	case "windows":
		return 500 * time.Millisecond
	default:
		return 300 * time.Millisecond
	}
}

func (m *Main) searchMenuHandle() {
	m.state.inSearching = false
	searchMenu := m.options.LocalSearchMenu
	if m.options.LocalSearchMenu == nil {
		searchMenu = DefaultSearchMenu()
	}
	searchMenu.Search(m.menu, m.state.searchInput.Value())
	m.EnterMenu(searchMenu, &MenuItem{Title: SearchResult, Subtitle: m.state.searchInput.Value()})
	m.state.searchInput.Blur()
	m.state.searchInput.Reset()
	m.bumpState()
}

type menuStackItem struct {
	menuList      []MenuItem
	selectedIndex int
	menuCurPage   int
	menuTitle     *MenuItem
	menu          Menu
}

func (m *Main) MoveUp() Page {
	var (
		topHook = m.menu.TopOutHook()
		newPage Page
		res     bool
	)
	if m.state.isDualColumn {
		if m.state.selectedIndex-2 < 0 && topHook != nil {
			loading := NewLoading(m)
			loading.Start()
			if res, newPage = topHook(m); !res {
				loading.Complete()
				return newPage
			}
			// update menu ui
			m.state.menuList = m.menu.MenuViews()
			m.bumpState()
			loading.Complete()
		}
		if m.state.selectedIndex-2 < 0 {
			return nil
		}
		m.state.selectedIndex -= 2
		m.bumpState()
	} else {
		if m.state.selectedIndex-1 < 0 && topHook != nil {
			loading := NewLoading(m)
			loading.Start()
			if res, newPage = topHook(m); !res {
				loading.Complete()
				return newPage
			}
			m.state.menuList = m.menu.MenuViews()
			m.bumpState()
			loading.Complete()
		}
		if m.state.selectedIndex-1 < 0 {
			return nil
		}
		m.state.selectedIndex--
		m.bumpState()
	}
	if m.state.selectedIndex < m.getPageStartIndex() {
		newPage = m.PrePage()
	}
	return newPage
}

func (m *Main) MoveDown() Page {
	var (
		bottomHook = m.menu.BottomOutHook()
		newPage    Page
		res        bool
	)
	// Initial state: no item selected — select first item
	if m.state.selectedIndex < 0 {
		m.state.selectedIndex = 0
		m.bumpState()
		return nil
	}
	if m.state.isDualColumn {
		if m.state.selectedIndex+2 > len(m.state.menuList)-1 && bottomHook != nil {
			loading := NewLoading(m)
			loading.Start()
			if res, newPage = bottomHook(m); !res {
				loading.Complete()
				return newPage
			}
			m.state.menuList = m.menu.MenuViews()
			m.bumpState()
			loading.Complete()
		}
		if m.state.selectedIndex+2 > len(m.state.menuList)-1 {
			return nil
		}
		m.state.selectedIndex += 2
		m.bumpState()
	} else {
		if m.state.selectedIndex+1 > len(m.state.menuList)-1 && bottomHook != nil {
			loading := NewLoading(m)
			loading.Start()
			if res, newPage = bottomHook(m); !res {
				loading.Complete()
				return newPage
			}
			m.state.menuList = m.menu.MenuViews()
			m.bumpState()
			loading.Complete()
		}
		if m.state.selectedIndex+1 > len(m.state.menuList)-1 {
			return nil
		}
		m.state.selectedIndex++
		m.bumpState()
	}
	if m.state.selectedIndex >= m.state.menuCurPage*m.state.menuPageSize {
		newPage = m.NextPage()
	}
	return newPage
}

func (m *Main) MoveLeft() Page {
	if !m.state.isDualColumn || m.state.selectedIndex%2 == 0 || m.state.selectedIndex-1 < 0 {
		return nil
	}
	m.state.selectedIndex--
	m.bumpState()
	return nil
}

func (m *Main) MoveRight() Page {
	if !m.state.isDualColumn || m.state.selectedIndex%2 != 0 {
		return nil
	}
	var (
		newPage Page
		res     bool
	)
	if bottomHook := m.menu.BottomOutHook(); m.state.selectedIndex >= len(m.state.menuList)-1 && bottomHook != nil {
		loading := NewLoading(m)
		loading.Start()
		if res, newPage = bottomHook(m); !res {
			loading.Complete()
			return newPage
		}
		m.state.menuList = m.menu.MenuViews()
		m.bumpState()
		loading.Complete()
	}
	if m.state.selectedIndex >= len(m.state.menuList)-1 {
		return nil
	}
	m.state.selectedIndex++
	m.bumpState()
	return newPage
}

func (m *Main) MoveTop() Page {
	if m.state.isDualColumn {
		m.state.selectedIndex = m.state.selectedIndex % 2
	} else {
		m.state.selectedIndex = 0
	}
	m.state.menuCurPage = 1
	m.bumpState()
	return nil
}

func (m *Main) MoveBottom() Page {
	if m.state.isDualColumn && len(m.state.menuList)%2 == 0 {
		m.state.selectedIndex = len(m.state.menuList) + (m.state.selectedIndex%2 - 2)
	} else if m.state.isDualColumn && m.state.selectedIndex%2 != 0 {
		m.state.selectedIndex = len(m.state.menuList) - 2
	} else {
		m.state.selectedIndex = len(m.state.menuList) - 1
	}
	m.state.menuCurPage = int(math.Ceil(float64(len(m.state.menuList)) / float64(m.state.menuPageSize)))
	if m.state.isDualColumn && m.state.selectedIndex%2 != 0 && len(m.state.menuList)%m.state.menuPageSize == 1 {
		m.state.menuCurPage -= 1
	}
	m.bumpState()
	return nil
}

func (m *Main) PrePage() Page {
	var (
		newPage Page
		res     bool
	)
	if prePageHook := m.menu.BeforePrePageHook(); prePageHook != nil {
		loading := NewLoading(m)
		loading.Start()
		if res, newPage = prePageHook(m); !res {
			loading.Complete()
			return newPage
		}
		loading.Complete()
	}
	if m.state.menuCurPage <= 1 {
		return nil
	}
	m.state.menuCurPage--
	m.state.hoveredMenuItemIdx = -1
	m.bumpState()
	return newPage
}

func (m *Main) NextPage() Page {
	var (
		res     bool
		newPage Page
	)
	if nextPageHook := m.menu.BeforeNextPageHook(); nextPageHook != nil {
		loading := NewLoading(m)
		loading.Start()
		if res, newPage = nextPageHook(m); !res {
			loading.Complete()
			return newPage
		}
		loading.Complete()
	}
	if m.state.menuCurPage >= int(math.Ceil(float64(len(m.state.menuList))/float64(m.state.menuPageSize))) {
		return nil
	}

	m.state.menuCurPage++
	m.state.hoveredMenuItemIdx = -1
	m.bumpState()
	return newPage
}

// enterMenuWithLoading initiates a deferred submenu entry. Unlike EnterMenu
// which runs the BeforeEnterMenuHook synchronously, this method defers the hook
// to the next tickMainMsg cycle. This gives the current View() cycle a chance
// to render the loadingTips text before the (potentially slow) API call in the
// hook blocks the event loop.
//
// Returns nil on success (the actual menu transition happens in the tick handler).
// Returns a non-nil Page on immediate failure (e.g., login required).
func (m *Main) enterMenuWithLoading(newMenu Menu, newTitle *MenuItem) Page {
	if m.state.pendingEnterMenu != nil {
		return nil // already pending, wait for completion
	}

	if newMenu == nil {
		newMenu = m.menu.SubMenu(m.app, m.state.selectedIndex)
	}
	if newTitle == nil && m.state.selectedIndex >= 0 && m.state.selectedIndex < len(m.state.menuList) {
		newTitle = &m.state.menuList[m.state.selectedIndex]
	}

	if newMenu == nil || newTitle == nil {
		return nil
	}

	m.state.hoveredBreadcrumbIdx = -1
	m.state.hoveredMenuItemIdx = -1
	m.state.hoveredBackButton = false

	stackItem := &menuStackItem{
		menuList:      m.state.menuList,
		selectedIndex: m.state.selectedIndex,
		menuCurPage:   m.state.menuCurPage,
		menuTitle:     m.state.menuTitle,
		menu:          m.menu,
	}
	m.state.menuStack.Push(stackItem)

	loading := NewLoading(m)
	loading.Start() // sets m.state.loadingTips so the next View() shows progress

	m.state.pendingEnterMenu = &enterMenuDeferred{
		newMenu:   newMenu,
		newTitle:  newTitle,
		loading:   loading,
		stackItem: stackItem,
	}
	m.bumpState()

	return nil
}

// activateSelectedItemWithLoading defers Action until the loading state has rendered.
// A nil Action result retains the existing fallback to the selected item's submenu.
func (m *Main) activateSelectedItemWithLoading(a *App) (Page, tea.Cmd) {
	if m.state.selectedIndex < 0 || m.state.selectedIndex >= len(m.state.menuList) {
		return m, a.Tick(time.Nanosecond)
	}
	if m.state.pendingMenuAction != nil || m.state.pendingEnterMenu != nil || m.state.pendingRefreshMenu != nil || m.state.pendingAction != nil {
		return m, nil
	}

	loading := NewLoading(m)
	loading.Start()
	m.state.pendingMenuAction = &menuActionDeferred{
		menu:    m.menu,
		index:   m.state.selectedIndex,
		item:    m.state.menuList[m.state.selectedIndex],
		loading: loading,
	}
	m.bumpState()
	return m, a.RerenderCmd(true)
}

// DeferWithLoading 在下一次 tick 执行延迟动作，并先显示加载提示。
//
// action 的返回值语义：
//   - (true, nil)：正常完成，结束加载并重绘
//   - (false, nil)：中途取消或失败，结束加载并重绘
//   - (false, newPage)：结束加载并跳转到 newPage
//
// 如果当前已有其他待执行操作，静默返回 false。
// 所有状态写入均在 Update 内完成，避免与 View 并发访问。
func (m *Main) DeferWithLoading(action func(*Main) (bool, Page)) bool {
	if m.state.pendingMenuAction != nil || m.state.pendingEnterMenu != nil || m.state.pendingRefreshMenu != nil || m.state.pendingAction != nil {
		return false
	}

	loading := NewLoading(m)
	loading.Start()
	m.state.pendingAction = &actionDeferred{
		action:  action,
		loading: loading,
	}
	m.bumpState()
	return true
}

// RefreshMenuWithLoading 在下一次 tick 刷新当前菜单，并先显示加载提示。
// 所有状态写入均在 Update 内完成，避免与 View 并发访问。
func (m *Main) RefreshMenuWithLoading() {
	m.DeferWithLoading(func(m *Main) (bool, Page) {
		if hook := m.menu.BeforeEnterMenuHook(); hook != nil {
			if res, newPage := hook(m); !res {
				return false, newPage
			}
		}
		m.state.menuList = m.menu.MenuViews()
		m.bumpState()
		return true, nil
	})
}

func (m *Main) EnterMenu(newMenu Menu, newTitle *MenuItem) Page {
	if (newMenu == nil || newTitle == nil) && m.state.selectedIndex >= len(m.state.menuList) {
		return nil
	}

	if newMenu == nil {
		newMenu = m.menu.SubMenu(m.app, m.state.selectedIndex)
	}
	if newTitle == nil {
		if m.state.selectedIndex >= 0 {
			newTitle = &m.state.menuList[m.state.selectedIndex]
		}
	}

	m.state.hoveredBreadcrumbIdx = -1
	m.state.hoveredMenuItemIdx = -1
	m.state.hoveredBackButton = false
	m.bumpState()

	stackItem := &menuStackItem{
		menuList:      m.state.menuList,
		selectedIndex: m.state.selectedIndex,
		menuCurPage:   m.state.menuCurPage,
		menuTitle:     m.state.menuTitle,
		menu:          m.menu,
	}
	m.state.menuStack.Push(stackItem)
	m.bumpState()

	if newMenu == nil {
		m.state.menuStack.Pop()
		m.bumpState()
		return nil
	}

	var (
		res     bool
		newPage Page
	)
	if enterMenuHook := newMenu.BeforeEnterMenuHook(); enterMenuHook != nil {
		loading := NewLoading(m)
		loading.Start()
		if res, newPage = enterMenuHook(m); !res {
			loading.Complete()
			m.state.menuStack.Pop()
			m.bumpState()
			return newPage
		}
		loading.Complete()
	}
	if newMenu != nil {
		newMenu.FormatMenuItem(newTitle)
	}

	menuList := newMenu.MenuViews()

	m.menu = newMenu
	m.state.menuList = menuList
	m.state.menuTitle = newTitle
	m.state.selectedIndex = 0
	m.state.menuCurPage = 1
	m.bumpState()

	return newPage
}

func (m *Main) BackMenu() Page {
	if m.state.menuStack.Len() <= 0 {
		return nil
	}

	m.state.hoveredBreadcrumbIdx = -1
	m.state.hoveredMenuItemIdx = -1
	m.state.hoveredBackButton = false
	m.bumpState()

	var (
		stackItem = m.state.menuStack.Pop()
		newPage   Page
		res       bool
	)
	if backMenuHook := m.menu.BeforeBackMenuHook(); backMenuHook != nil {
		loading := NewLoading(m)
		loading.Start()
		if res, newPage = backMenuHook(m); !res {
			loading.Complete()
			m.state.menuStack.Push(stackItem)
			m.bumpState()
			return newPage
		}
		loading.Complete()
	}
	m.bumpState()
	m.menu.FormatMenuItem(m.state.menuTitle)

	stackMenu, ok := stackItem.(*menuStackItem)
	if !ok {
		return nil
	}

	m.state.menuList = stackMenu.menuList
	m.menu = stackMenu.menu
	m.state.menuTitle = stackMenu.menuTitle
	m.menu.FormatMenuItem(m.state.menuTitle)
	m.state.selectedIndex = stackMenu.selectedIndex
	m.state.menuCurPage = stackMenu.menuCurPage
	m.bumpState()

	return newPage
}

// BackToMenu pops count levels from the menu stack (or until the stack is
// empty). The current menu's BeforeBackMenuHook is called first; intermediate
// menus that are skipped over do NOT get their hooks called. Must only be
// called from the mouse click handler after hit-testing breadcrumb segments.
func (m *Main) BackToMenu(count int) Page {
	if count <= 0 {
		return nil
	}
	if m.state.menuStack.Len() <= 0 {
		return nil
	}

	m.state.hoveredBreadcrumbIdx = -1
	m.state.hoveredMenuItemIdx = -1
	m.state.hoveredBackButton = false
	m.bumpState()

	// Call hook on the current (deepest) menu once
	var newPage Page
	if backMenuHook := m.menu.BeforeBackMenuHook(); backMenuHook != nil {
		loading := NewLoading(m)
		loading.Start()
		var res bool
		if res, newPage = backMenuHook(m); !res {
			loading.Complete()
			// Hook refused — don't pop anything
			if newPage == nil {
				return nil
			}
			return newPage
		}
		loading.Complete()
	}
	m.menu.FormatMenuItem(m.state.menuTitle)

	// Pop count levels, keeping the last popped item as the target state.
	var targetStackItem *menuStackItem
	for i := 0; i < count; i++ {
		if m.state.menuStack.Len() <= 0 {
			break
		}
		item := m.state.menuStack.Pop()
		if si, ok := item.(*menuStackItem); ok {
			targetStackItem = si
		}
	}
	m.bumpState()
	if targetStackItem == nil {
		return nil
	}

	// Restore the target state
	m.state.menuList = targetStackItem.menuList
	m.menu = targetStackItem.menu
	m.state.menuTitle = targetStackItem.menuTitle
	m.menu.FormatMenuItem(m.state.menuTitle)
	m.state.selectedIndex = targetStackItem.selectedIndex
	m.state.menuCurPage = targetStackItem.menuCurPage
	m.bumpState()

	return newPage
}

// breadcrumbSegmentAt returns the breadcrumb segment display index and depth
// index at the given screen position (x, y). Returns (-1, 0, false) when no
// clickable ancestor segment is at that position. Only works for
// DefaultStatusBar layout — returns false for other status bars.
func (m *Main) breadcrumbSegmentAt(x, y int, a *App) (int, int, bool) {
	// 状态栏只承载信息：面包屑不再渲染，也不再响应点击与悬停。
	return -1, 0, false
}

// isOverClickableElement returns true if the given screen position is over
// an interactive/clickable element that should show a pointer cursor.
func (m *Main) isOverClickableElement(x, y int, a *App) bool {
	// 1. Back button (clickable to navigate back to parent menu)
	if m.isOverBackButton(x, y, a) {
		return true
	}

	// 2. Breadcrumb ancestor segment (clickable to navigate back)
	if _, _, ok := m.breadcrumbSegmentAt(x, y, a); ok {
		return true
	}

	if statusBar, ok := m.statusBar.(*DefaultStatusBar); ok && statusBar.isOverComponent(x, y, a, m) {
		return true
	}

	// 3. Tab bar (when multi-tab mode enabled)
	if m.options.EnableTabs && m.state.tabs != nil {
		if tabIdx := m.tabIndexAt(x, y, a); tabIdx >= 0 {
			return true
		}
	}

	// 4. Menu list area (single-click selects, double-click enters)
	if !m.state.inSearching && m.mouseInMenuArea(y) {
		idx := m.menuItemAt(x, y)
		if idx >= 0 && idx < len(m.state.menuList) {
			return true
		}
	}

	return false
}

// handleBreadcrumbClick handles a left-click on the status bar breadcrumb.
// Navigates back to the clicked menu level. Returns nil if no clickable
// breadcrumb segment was hit.
// UpdateBreadcrumbHover updates the breadcrumb hover state based on the given
// screen position and returns whether the hovered segment changed (so the
// caller should re-render) and whether the position is over a clickable
// breadcrumb segment (so the caller should show a pointer cursor).
//
// This is exported for custom pages (search/login/QR) that render the top
// status bar via pageTitleView but handle their own mouse events instead of
// going through Main.MouseMsgHandle. Callers must only invoke this when the
// top status bar is actually rendered on their page.
func (m *Main) UpdateBreadcrumbHover(x, y int, a *App) (changed bool, over bool) {
	old := m.state.hoveredBreadcrumbIdx
	segIdx, _, ok := m.breadcrumbSegmentAt(x, y, a)
	if ok {
		m.state.hoveredBreadcrumbIdx = segIdx
	} else {
		m.state.hoveredBreadcrumbIdx = -1
	}
	m.bumpState()
	return m.state.hoveredBreadcrumbIdx != old, ok
}

// HandleBreadcrumbClick is the exported entry point for custom pages to
// delegate a breadcrumb left-click to Main. Returns the target page (Main
// navigated back to the clicked level) or nil when no clickable segment was
// hit.
func (m *Main) HandleBreadcrumbClick(x, y int, a *App) Page {
	return m.handleBreadcrumbClick(x, y, a)
}

func (m *Main) handleBreadcrumbClick(x, y int, a *App) Page {
	_, depthIdx, ok := m.breadcrumbSegmentAt(x, y, a)
	if !ok {
		return nil
	}

	// Compute full path length for pop count
	fullPathLen := m.state.menuStack.Len()
	if m.state.menuStack.Len() > 0 {
		stackItems := m.state.menuStack.ToSlice()
		lastItem := stackItems[len(stackItems)-1].(*menuStackItem)
		if lastItem.menuTitle.Title != m.state.menuTitle.Title {
			fullPathLen++
		}
	} else {
		fullPathLen = 1
	}

	popCount := fullPathLen - 1 - depthIdx
	return m.BackToMenu(popCount)
}

func TickMain(duration time.Duration) tea.Cmd {
	return tea.Tick(duration, func(time.Time) tea.Msg {
		return tickMainMsg{}
	})
}
