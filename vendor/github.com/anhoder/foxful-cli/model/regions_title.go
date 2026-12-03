package model

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/layout"
	"github.com/anhoder/foxful-cli/style"
	"github.com/mattn/go-runewidth"
)

// 本文件实现 L2 标题栏区域（titleRegion）：原 Main.TitleView 的字符串组装
// 逻辑原样迁移到本文件（titleViewContent/backButtonIcon/menuTitleViewContent/
// buildBreadcrumb/tabIndexAt），方法接收者保持 *Main 不动——区域通过 main
// 字段持有 Main 引用；Main.TitleView（公共 API）改为委托 titleViewContent，
// 输出不变。

// titleRegion 是标题栏区域。渲染逻辑 = 原 Main.TitleView 的字符串组装，
// 但结果写入网格。Rect 由 Main 的布局计算给出。

type titleRegion struct {
	main  *Main
	dirty bool
}

func (r *titleRegion) Rect(_ *App, m *Main) RegionRect {
	return RegionRect{
		X: 0,
		Y: m.MenuTitleStartRow(),
		W: m.app.WindowWidth(),
		H: 1,
	}
}

func (r *titleRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	// 旧 View 的条件渲染保持：顶置状态栏替代标题栏；WhetherDisplayTitle
	// 关闭时不画标题（否则行 0 会被标题占住，遮挡 tabs/菜单区首行）。
	if m.statusBar != nil && m.StatusBarPosition() == StatusBarTop {
		r.dirty = false
		return
	}
	if !m.options.WhetherDisplayTitle {
		r.dirty = false
		return
	}
	// 复用原组装逻辑（TitleView 迁移到本文件，Main.TitleView 委托过来）
	rect := r.Rect(a, m)
	view := m.titleViewContent(a)
	writeStyledLine(g, rect.X, rect.Y, view)
	r.dirty = false
}

func (r *titleRegion) Dirty() bool { return r.dirty }
func (r *titleRegion) MarkDirty()  { r.dirty = true }

// writeStyledLine 把一条含 SGR 的行解析进网格 (x,y) 起始处。语义与 render.go
// 的 gridFromString 一致：\x1b[...m 序列经 g 的 interner 收编为样式 ID
// （region 与整帧共享同一 interner，Serialize 才能还原样式），其余转义
// 序列整体跳过。区域渲染的输入是 lipgloss.Render 过的整行字符串，不能按
// 裸 rune 写（grid.WriteString）：转义字节会占用 cell 预算，真彩色长 SGR
// 会把行尾内容挤出帧宽（实测 80 格标题被截到 73）。
func writeStyledLine(g *ScreenGrid, x, y int, line string) {
	if y < 0 || y >= g.height {
		return
	}
	var state sgrState
	lastCanon := ""
	lastID := uint32(0)
	col := x
	for i := 0; i < len(line); i++ {
		if line[i] == '\x1b' {
			// 尝试匹配 CSI 序列 \x1b[ <params> <final>
			j := i + 1
			if j < len(line) && line[j] == '[' {
				k := j + 1
				for k < len(line) && !(line[k] >= 0x40 && line[k] <= 0x7e) {
					k++
				}
				if k < len(line) && line[k] == 'm' {
					state.apply(line[i : k+1]) // SGR：按语义累积状态
					i = k
					continue
				}
				if k < len(line) {
					i = k // 非 SGR：跳过整个序列
				} else {
					i = len(line) - 1
				}
				continue
			}
			i++ // 孤立 ESC：跳过
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if r == utf8.RuneError && size == 1 {
			r = rune(line[i])
		}
		if canon := state.canonical(); canon != lastCanon {
			lastCanon = canon
			if canon != "" {
				lastID = g.styles.Intern(canon)
			} else {
				lastID = 0
			}
		}
		stID := lastID
		if col >= g.width {
			break // 行已到帧右缘：裁剪（与区域矩形语义一致）
		}
		rw := runewidth.RuneWidth(r)
		if rw == 0 {
			rw = 1
		}
		g.Set(col, y, r, rw, stID)
		if rw == 2 && col+1 < g.width {
			g.Set(col+1, y, 0, 0, 0) // 双宽右半格：无独立样式
		}
		col += rw
		i += size - 1
	}
}

// titleViewContent 是 Main.TitleView 的私有内容组装（迁移自原 TitleView，方法体原样）。
// Main.TitleView（公共 API，main.go）委托到本方法；titleRegion.RenderInto 直接调用。
func (m *Main) titleViewContent(a *App) string {
	appName := " " + m.options.AppName + " "
	w := a.WindowWidth()
	titleLen := layout.Width(appName)
	prefixLen := (w - titleLen) / 2
	suffixLen := w - prefixLen - titleLen

	var b strings.Builder
	if prefixLen > 0 {
		b.WriteString(strings.Repeat("─", prefixLen))
	}
	b.WriteString(appName)
	if suffixLen > 0 {
		b.WriteString(strings.Repeat("─", suffixLen))
	}
	ss := style.CurrentStyleSet()
	return ss.Title.Inherit(ss.AppBackground).Render(b.String())
}

// backButtonIcon returns the styled back button icon suitable for prepending
// to the menu title when inside a submenu.
func (m *Main) backButtonIcon() string {
	ss := style.CurrentStyleSet()
	st := ss.BackButton
	if m.state.hoveredBackButton {
		st = ss.BackButtonHover
	}
	// Paint the icon cell explicitly: its foreground SGR resets any background
	// inherited from the enclosing row, which would leave a transparent cell
	// (terminal/cover bleed-through) in opaque themes.
	if bg := ss.AppBackground.GetBackground(); bg != nil {
		if _, transparent := bg.(lipgloss.NoColor); !transparent {
			// lipgloss reports an unset background as the NoColor sentinel
			// rather than nil, so treat that as "no themed background".
			cur := st.GetBackground()
			_, curTransparent := cur.(lipgloss.NoColor)
			if cur == nil || curTransparent {
				st = st.Background(bg)
			}
		}
	}
	return st.Render("<-")
}

// menuTitleForRender returns the menu title that the menu title row renders:
// the loading tips and, when tabs are enabled inside a submenu, the breadcrumb
// trail are already applied. Render and hit-testing both go through it so
// centered-layout math stays in sync with what is actually drawn.
func (m *Main) menuTitleForRender() *MenuItem {
	mt := m.state.menuTitle
	if mt == nil {
		return nil
	}
	if m.options.EnableTabs && m.state.menuStack.Len() > 0 {
		mt = m.buildBreadcrumb()
	}
	if m.state.loadingTips != "" {
		tmp := *mt
		if tmp.Subtitle != "" {
			tmp.Subtitle = tmp.Subtitle + " " + m.state.loadingTips
		} else {
			tmp.Subtitle = m.state.loadingTips
		}
		mt = &tmp
	}
	return mt
}

// centeredMenuTitleContent builds the centered title line content — the
// optional back button followed by the styled, truncated title — without the
// surrounding centering padding.
func (m *Main) centeredMenuTitleContent(a *App, menuTitle *MenuItem) string {
	windowWidth := a.WindowWidth()
	ss := style.CurrentStyleSet()
	realString := menuTitle.OriginString()
	formatString := menuTitle.String()

	var titleText string
	if lipgloss.Width(realString) > windowWidth-4 {
		tmp := *menuTitle
		titleLen := lipgloss.Width(tmp.Title)
		subTitleLen := lipgloss.Width(tmp.Subtitle)
		maxTitleLen := windowWidth - 4
		if titleLen >= maxTitleLen-1 {
			tmp.Title = lipgloss.NewStyle().MaxWidth(maxTitleLen - 1).Render(tmp.Title)
			tmp.Subtitle = ""
		} else if subTitleLen >= maxTitleLen-titleLen-1 {
			tmp.Subtitle = lipgloss.NewStyle().MaxWidth(maxTitleLen - titleLen - 1).Render(tmp.Subtitle)
		}
		titleText = tmp.String()
	} else {
		titleText = formatString
	}
	styledTitle := ss.MenuTitle.Render(titleText)

	content := styledTitle
	if m.state.menuStack.Len() > 0 {
		content = m.backButtonIcon() + ss.AppBackground.Render(" ") + styledTitle
	}
	return content
}

// menuTitleViewContent renders the menu title content string, left-aligned
// at menuStartColumn to match the menu items' horizontal position. In
// CenterEverything mode the title (and back button) is centered instead.
// The loading tips should be injected by the caller (see renderMenuAux).
func (m *Main) menuTitleViewContent(a *App, menuTitle *MenuItem) string {
	if menuTitle == nil {
		menuTitle = m.state.menuTitle
	}
	windowWidth := a.WindowWidth()
	startCol := m.state.menuStartColumn
	ss := style.CurrentStyleSet()

	if m.options.CenterEverything {
		content := m.centeredMenuTitleContent(a, menuTitle)
		// Center manually: layout.Place pads with unstyled spaces, which fall
		// back to the terminal background and leave holes in opaque themes.
		gap := max(windowWidth-lipgloss.Width(content), 0)
		left := gap / 2
		right := gap - left
		var b strings.Builder
		if left > 0 {
			b.WriteString(ss.AppBackground.Render(strings.Repeat(" ", left)))
		}
		b.WriteString(content)
		if right > 0 {
			b.WriteString(ss.AppBackground.Render(strings.Repeat(" ", right)))
		}
		return b.String()
	}

	// When in a submenu, show a back button to the left of the title.
	// The back button is positioned at startCol - backButtonWidth so the
	// title itself remains at its original startCol position.
	showBack := m.state.menuStack.Len() > 0

	maxLen := windowWidth - startCol
	realString := menuTitle.OriginString()
	formatString := menuTitle.String()

	var titleText string
	if lipgloss.Width(realString) > maxLen {
		// Truncate long titles: prioritize title, clip subtitle if needed
		tmp := *menuTitle
		titleLen := lipgloss.Width(tmp.Title)
		subTitleLen := lipgloss.Width(tmp.Subtitle)
		if titleLen >= maxLen-1 {
			tmp.Title = lipgloss.NewStyle().Width(maxLen - 1).MaxWidth(maxLen - 1).Render(tmp.Title)
			tmp.Subtitle = ""
		} else if subTitleLen >= maxLen-titleLen-1 {
			tmp.Subtitle = lipgloss.NewStyle().Width(maxLen - titleLen - 1).MaxWidth(maxLen - titleLen - 1).Render(tmp.Subtitle)
		}
		titleText = tmp.String()
	} else {
		titleText = lipgloss.NewStyle().Inherit(ss.AppBackground).Width(maxLen).Render(formatString)
	}

	// Style the title independently — back button must NOT affect its color.
	styledTitle := ss.MenuTitle.Render(titleText)

	if showBack {
		// Back button at startCol - backButtonWidth, title unchanged at startCol.
		// Layout: [padding]←[space][title...]
		// backIcon and styledTitle are pre-rendered and emit their own reset
		// sequences, which clear the outer AppBackground mid-line; paint the
		// separating space explicitly so it never reveals content beneath the TUI.
		backIcon := m.backButtonIcon()
		padding := startCol - backButtonWidth
		if padding < 0 {
			padding = 0
		}
		sep := ss.AppBackground.Render(" ")
		return lipgloss.NewStyle().Inherit(ss.AppBackground).Render(strings.Repeat(" ", padding) + backIcon + sep + styledTitle)
	}

	// No back button: original padding + title
	if startCol > 0 {
		styledTitle = lipgloss.NewStyle().Inherit(ss.AppBackground).PaddingLeft(startCol).Render(styledTitle)
	}
	return styledTitle
}

// buildBreadcrumb constructs a breadcrumb trail from the current tab title
// and menu stack hierarchy. Used when EnableTabs=true to show navigation context.
func (m *Main) buildBreadcrumb() *MenuItem {
	if !m.options.EnableTabs || m.state.tabs == nil {
		return m.state.menuTitle
	}

	var parts []string

	// Start with active tab title
	if m.state.activeTab >= 0 && m.state.activeTab < len(m.options.TabConfigs) {
		parts = append(parts, m.options.TabConfigs[m.state.activeTab].Title)
	}

	// Add menu stack path (each menuStackItem's title)
	if m.state.menuStack.Len() > 0 {
		stackItems := m.state.menuStack.ToSlice()
		for _, item := range stackItems {
			if si, ok := item.(*menuStackItem); ok && si.menuTitle != nil {
				parts = append(parts, si.menuTitle.Title)
			}
		}
	}

	// Add current menu title
	if m.state.menuTitle != nil && m.state.menuTitle.Title != "" {
		parts = append(parts, m.state.menuTitle.Title)
	}

	if len(parts) == 0 {
		return &MenuItem{Title: ""}
	}

	// Join with " > " separator
	breadcrumb := strings.Join(parts, " > ")

	// Truncate if too long (optional: could implement smart truncation here)
	return &MenuItem{Title: breadcrumb, Subtitle: ""}
}

// tabIndexAt returns the tab index at the given mouse coordinates, or -1 if not over any tab.
// Calculates the horizontal layout of tabs (with borders and padding) and checks if the click
// falls within a tab's rendered region.
func (m *Main) tabIndexAt(x, y int, a *App) int {
	if !m.options.EnableTabs || m.state.tabs == nil || len(m.state.tabStates) == 0 {
		return -1
	}

	// Calculate tab bar starting row in the view
	// Rendering order from View(): [Title bar (optional)] + [Tab bar] + [vertical gap] + [menu title] + ...
	tabBarStartRow := 0
	if m.options.WhetherDisplayTitle {
		tabBarStartRow++ // Title bar takes 1 row
	}
	if m.statusBar != nil && m.options.StatusBarPosition == StatusBarTop {
		tabBarStartRow++
	}

	// Tab bar with borders occupies ~3 rows (top border + content + bottom border)
	// Check if mouse Y is within tab bar region
	tabBarHeight := 3 // conservative estimate for bordered tabs
	if y < tabBarStartRow || y >= tabBarStartRow+tabBarHeight {
		return -1
	}

	// Calculate horizontal position of each tab to determine which was clicked
	// Match the rendering logic from tabs.go renderTabBar()
	ss := style.CurrentStyleSet()

	activeTabBorder := lipgloss.Border{
		Top:         "─",
		Bottom:      " ",
		Left:        "│",
		Right:       "│",
		TopLeft:     "╭",
		TopRight:    "╮",
		BottomLeft:  "┘",
		BottomRight: "└",
	}

	tabBorder := lipgloss.Border{
		Top:         "─",
		Bottom:      "─",
		Left:        "│",
		Right:       "│",
		TopLeft:     "╭",
		TopRight:    "╮",
		BottomLeft:  "┴",
		BottomRight: "┴",
	}

	borderColor := ss.SelectedItem.GetForeground()
	if !m.state.tabs.Focused() {
		borderColor = ss.Border.GetForeground()
	}

	tab := lipgloss.NewStyle().
		Border(tabBorder, true).
		BorderForeground(borderColor).
		Padding(0, 1)

	activeTab := lipgloss.NewStyle().
		Border(activeTabBorder, true).
		BorderForeground(borderColor).
		Padding(0, 1)

	// Calculate cumulative width for each tab to determine click boundaries
	currentX := 0
	for i := 0; i < len(m.options.TabConfigs); i++ {
		title := m.options.TabConfigs[i].Title

		var tabContent string
		var renderedTab string
		if i == m.state.activeTab {
			tabContent = ss.SelectedItem.Render(title)
			renderedTab = activeTab.Render(tabContent)
		} else {
			tabContent = ss.MenuItem.Render(title)
			renderedTab = tab.Render(tabContent)
		}

		tabWidth := lipgloss.Width(renderedTab)

		// Check if click falls within this tab's horizontal range
		if x >= currentX && x < currentX+tabWidth {
			return i
		}

		currentX += tabWidth
	}

	return -1
}
