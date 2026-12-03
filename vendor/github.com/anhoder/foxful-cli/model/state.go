package model

import (
	"time"

	"charm.land/bubbles/v2/textinput"
	"github.com/anhoder/foxful-cli/util"
)

// 以下为 L0 状态辅助类型（Task 12 自 main.go 原样迁入，逻辑零改动）：
// mainState 的 tabStates/pending* 字段以它们为类型；mainState 本身见下方声明。
//
// tabState holds the per-tab navigation state that is saved/restored on tab switch.
// This allows each tab to maintain its own menu hierarchy, scroll position, and submenu stack.
type tabState struct {
	menu          Menu
	menuTitle     *MenuItem
	menuList      []MenuItem
	selectedIndex int
	menuCurPage   int
	menuStack     *util.Stack
}

type tickMainMsg struct{}

// enterMenuDeferred holds the state for a deferred submenu entry.
// Instead of executing BeforeEnterMenuHook synchronously (which blocks the
// Update cycle), the hook is deferred to the next tick. This gives the
// View() cycle a chance to render loadingTips before the hook runs.
type enterMenuDeferred struct {
	newMenu   Menu
	newTitle  *MenuItem
	loading   *Loading
	stackItem *menuStackItem
}

// refreshMenuDeferred 保存延迟刷新当前菜单所需的状态。
type refreshMenuDeferred struct {
	menu    Menu
	loading *Loading
}

// actionDeferred 保存通用延迟动作的状态。
type actionDeferred struct {
	action  func(*Main) (bool, Page) // 延迟执行的逻辑，返回（是否继续、目标页面）
	loading *Loading                 // 加载提示控制器
}

// menuActionDeferred holds an activated menu item until its loading state has rendered.
type menuActionDeferred struct {
	menu    Menu
	index   int
	item    MenuItem
	loading *Loading
}

// mainState 是 L0 源状态：纯数据结构，不含任何渲染逻辑。
// 所有字段为 Main 既有字段的迁移；行为保持逐字节一致。
// stateVersion 单调递增，供 L1 派生视图（derive.go）做版本失效。
type mainState struct {
	menuTitle        *MenuItem
	menuList         []MenuItem
	menuStack        *util.Stack
	selectedIndex    int
	menuCurPage      int
	menuPageSize     int
	inSearching      bool
	searchInput      textinput.Model
	loadingTips      string
	isDualColumn     bool
	menuStartRow     int
	menuStartColumn  int
	menuBottomRow    int
	menuListStartRow int

	tabs      *Tabs
	activeTab int
	tabStates []tabState

	lastClickTime time.Time
	lastClickX    int
	lastClickY    int

	hoveredBreadcrumbIdx int
	hoveredMenuItemIdx   int
	hoveredTabIdx        int
	hoveredBackButton    bool
	hoverPointerActive   bool

	pendingEnterMenu   *enterMenuDeferred
	pendingRefreshMenu *refreshMenuDeferred
	pendingMenuAction  *menuActionDeferred
	pendingAction      *actionDeferred

	stateVersion uint64
}

// bumpVersion 递增状态版本并返回新值。所有改变渲染输入的字段写入必须调用它。
func (s *mainState) bumpVersion() uint64 {
	s.stateVersion++
	return s.stateVersion
}
