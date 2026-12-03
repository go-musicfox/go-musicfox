package model

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/layout"
	"github.com/anhoder/foxful-cli/style"
	"github.com/mattn/go-runewidth"
)

// 本文件实现 L2 菜单列表区域（menuRegion）：原 Main 的 menuListView/
// menuItemView/menuLineView/formatEntry/forceEntryLength/centeredMenuView/
// centeredEntryLength/getPageStartIndex/getMaxIndexWidth/getNumColumns/
// menuTitleY/truncateVisualWidth（及随行迁移的缓存条目类型与 backButtonWidth
// 常量）全部原样迁移到本文件（接收者 *Main 不变），menuRegion 持有 main
// 引用调用它们，并负责把结果写入网格。

// menuRegion 是菜单列表区域（含分页、居中、双列、hover 命中）。
// 渲染逻辑 = 原 Main 的 menuListView/menuItemView/menuLineView/formatEntry
// /centeredMenuView/centeredEntryLength/forceEntryLength/getPageStartIndex
// /getMaxIndexWidth/getNumColumns——全部原样迁移到本文件（接收者 *Main 不变），
// menuRegion 持有 main 引用调用它们，并负责把结果写入网格。

type menuRegion struct {
	main  *Main
	dirty bool
}

func (r *menuRegion) Rect(_ *App, m *Main) RegionRect {
	// menuListView 的行自带内部左填充（menuLineView 的
	// PaddingLeft(menuStartColumn-4)，文本起始列 = menuStartColumn），
	// 因此区域从 X=0 起按全宽落行即可复现旧帧位置；若以
	// MenuStartColumn() 为 X 会把行整体右移并截断（与简报代码的偏差，
	// 见 task-10-report.md）。
	return RegionRect{
		X: 0,
		Y: m.MenuStartRow(),
		W: m.app.WindowWidth(),
		H: m.MenuBottomRow() - m.MenuStartRow() + 1,
	}
}

func (r *menuRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	if m.options.HideMenu {
		r.dirty = false
		return
	}
	rect := r.Rect(a, m)
	view := m.menuListView(a) // 已迁移到本文件，逻辑不变
	// 多 Tab 模式下旧 View 的扁平 sections 在菜单区上方多出 Tab 栏 3 行，
	// 而 state 布局（WindowSizeMsg）不含该偏移——渲染时补齐（见
	// Main.menuTabsOffset，main.go）。行数上界随偏移平移。
	off := m.menuTabsOffset()
	y := rect.Y + off
	for _, line := range splitLines(view) {
		writeStyledLine(g, rect.X, y, line)
		y++
		if y > rect.Y+rect.H+off {
			break
		}
	}
	r.dirty = false
}

func (r *menuRegion) Dirty() bool { return r.dirty }
func (r *menuRegion) MarkDirty()  { r.dirty = true }

func splitLines(s string) []string {
	lines := []string{}
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// splitSectionRows 把旧 View 中作为单个 JoinVertical section 渲染的
// view 拆成逐行，保留尾部空行：section 行数 = count("\n")+1（非空时），
// 即 "…\n" 占 2 行。splitLines 会丢掉最后一个 "\n" 之后的空 part，等价
// 少计 1 行——go-musicfox 的 lyric 占位（"\n"*n）与 song-info（"…\n"）
// view 都以此结尾，丢行会把组件堆栈上移、进度条离开 h-1（Task 17a 回归）。
func splitSectionRows(view string) []string {
	if view == "" {
		return nil
	}
	lines := splitLines(view)
	if strings.HasSuffix(view, "\n") {
		lines = append(lines, "")
	}
	return lines
}

func (m *Main) getNumColumns() int {
	if m.state.isDualColumn {
		return 2
	}
	return 1
}
func (m *Main) forceEntryLength(item *MenuItem, targetLength int) string {
	// Case 1:
	// Only enough space for the main title. Not enough width for subtitle.
	titleWidth := layout.Width(item.Title)
	minSubtitleWidth := 5
	if titleWidth >= targetLength-minSubtitleWidth {
		// Truncate instead of letting lipgloss wrap: each entry must render as
		// exactly one row (the centered grid assumes one row per menu line), and
		// a wrapped title would emit a second line, shifting every following row
		// and pushing the last page rows out of the menu area. The caller applies
		// the menu/selected background over the whole entry, so keep it plain.
		title := truncateVisualWidth(item.Title, targetLength)
		if pad := targetLength - layout.Width(title); pad > 0 {
			title += strings.Repeat(" ", pad)
		}
		return title
	}
	// Case 2:
	// Enough space for everything. Keep the content plain: the caller applies
	// the menu/subtitle backgrounds over the whole entry, so any styles baked
	// in here would reset that background mid-entry.
	fullWidth := layout.Width(item.OriginString())
	if fullWidth <= targetLength {
		return lipgloss.NewStyle().Width(targetLength).Render(item.Title + " " + item.Subtitle)
	}
	// Case 3:
	// Enough space for main title. Need to scroll subtitle.
	subtitleSpace := targetLength - titleWidth - 1
	// Need 2 extra spaces for visual separation between end of subtitle and beginning.
	r := []rune(item.Subtitle + "  ")
	s := make([]rune, 0, subtitleSpace)
	indexStart := 0
	if m.options.Ticker != nil {
		indexStart = int(m.options.Ticker.PassedTime().Milliseconds() / 500 % int64(len(r)))
	}
	currentWidth := 0
	for i := indexStart; currentWidth < subtitleSpace; i = (i + 1) % len(r) {
		rw := layout.Width(string(r[i]))
		if currentWidth+rw > subtitleSpace {
			break
		}
		s = append(s, r[i])
		currentWidth += rw
	}
	subtitle := lipgloss.NewStyle().Width(subtitleSpace).MaxWidth(subtitleSpace).Render(string(s))
	return item.Title + " " + subtitle
}
func (m *Main) formatEntry(item *MenuItem, index int, targetLength int) string {
	if item == nil {
		return lipgloss.NewStyle().Inherit(style.CurrentStyleSet().MenuItem).Width(targetLength).Render("")
	}
	var fmtStart string
	if !m.state.inSearching && index == m.state.selectedIndex {
		fmtStart = " => "
	} else {
		fmtStart = "    "
	}
	titleLength := targetLength - m.getMaxIndexWidth() - 6
	songEntry := fmt.Sprintf(
		fmt.Sprintf("%s%%%dd. %%s", fmtStart, m.getMaxIndexWidth()),
		index,
		m.forceEntryLength(item, titleLength))
	if m.isSelected(index) {
		return style.CurrentStyleSet().SelectedItem.Render(songEntry)
	}
	return style.CurrentStyleSet().MenuItem.Render(songEntry)
}
func (m *Main) centeredMenuView(a *App, lines int) string {
	var allSongs []*MenuItem
	startIndex := m.getPageStartIndex()
	endIndex := startIndex + lines
	if m.state.isDualColumn {
		endIndex = startIndex + lines*2
	}
	var titleLengths []int
	for i := startIndex; i < endIndex; i++ {
		if i < len(m.state.menuList) {
			menuItem := m.state.menuList[i]
			length := layout.Width(menuItem.OriginString())
			titleLengths = append(titleLengths, length)
			allSongs = append(allSongs, &menuItem)
		} else {
			allSongs = append(allSongs, nil)
		}
	}
	allSongs = append(allSongs, nil)

	entryLength := m.centeredEntryLength(a, titleLengths)

	// Pad the centered row's leading/trailing cells explicitly with the app
	// background: lipgloss width padding lands after the entries' own SGR
	// resets, so those cells would otherwise fall back to the terminal
	// background.
	rowBg := style.CurrentStyleSet().AppBackground
	centerRow := func(row string) string {
		gap := max(a.windowWidth-lipgloss.Width(row), 0)
		left := gap / 2
		right := gap - left
		return rowBg.Render(strings.Repeat(" ", left)) + row + rowBg.Render(strings.Repeat(" ", right))
	}

	var rows []string
	for i := 0; i < lines; i++ {
		index := i * m.getNumColumns()
		menuIndex := m.getPageStartIndex() + index
		left := m.formatEntry(allSongs[index], menuIndex, entryLength)
		var row string
		if m.state.isDualColumn {
			right := m.formatEntry(allSongs[index+1], menuIndex+1, entryLength)
			row = layout.JoinHorizontal(lipgloss.Center, left, right)
		} else {
			row = left
		}
		rows = append(rows, centerRow(row))
	}
	return layout.JoinVertical(lipgloss.Left, rows...)
}
func (m *Main) centeredEntryLength(a *App, titleLengths []int) int {
	slices.Sort(titleLengths)

	maxTitleWidth := 0
	if len(titleLengths) > 0 {
		maxTitleWidth = titleLengths[len(titleLengths)-1]
	}
	if len(titleLengths) >= 6 && maxTitleWidth >= 30 {
		maxTitleWidth = titleLengths[int32(0.7*float32(len(titleLengths)))]
		if maxTitleWidth < 30 {
			maxTitleWidth = 30
		}
	}

	remainingWidth := a.windowWidth - 4
	extraPadding := (a.windowWidth - 40) / 5
	if extraPadding > 0 {
		remainingWidth -= extraPadding
	}

	itemMaxLength := remainingWidth / m.getNumColumns()
	entryLength := maxTitleWidth + 6 + m.getMaxIndexWidth()
	if entryLength > itemMaxLength {
		return itemMaxLength
	}
	return entryLength
}
func (m *Main) menuListView(a *App) string {
	var menuListBuilder strings.Builder
	if m.options.DynamicRowCount {
		m.state.menuCurPage = m.state.selectedIndex/m.state.menuPageSize + 1
	}
	menus := m.getCurPageMenus()
	var lines, maxLines int
	if m.state.isDualColumn {
		lines = int(math.Ceil(float64(len(menus)) / 2))
		maxLines = int(math.Ceil(float64(m.state.menuPageSize) / 2))
	} else {
		lines = len(menus)
		maxLines = m.state.menuPageSize
	}

	if m.options.CenterEverything {
		menuListBuilder.WriteString(m.centeredMenuView(a, lines))
	} else {
		// Each row is already fully rendered (styles baked in), so joining
		// with plain newlines is equivalent to lipgloss.JoinVertical but
		// avoids re-processing every row's ANSI content per frame.
		var menuLines []string
		for i := 0; i < lines; i++ {
			menuLines = append(menuLines, m.menuLineView(a, i))
		}
		menuListBuilder.WriteString(strings.Join(menuLines, "\n"))
	}

	// fill blanks to maintain fixed page size
	if maxLines > lines {
		var fillLines []string
		blankLine := style.CurrentStyleSet().AppBackground.Width(a.WindowWidth()).Render("")
		for i := lines; i < maxLines; i++ {
			fillLines = append(fillLines, blankLine)
		}
		if lines > 0 {
			menuListBuilder.WriteByte('\n')
		}
		menuListBuilder.WriteString(strings.Join(fillLines, "\n"))
	}

	return menuListBuilder.String()
}

// truncateVisualWidth truncates s to fit within maxWidth visual cells,
// handling CJK characters (width 2) and other wide runes correctly.
// Returns the original string if it already fits.
func truncateVisualWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	runes := []rune(s)
	var width int
	for i, r := range runes {
		rw := runewidth.RuneWidth(r)
		if width+rw > maxWidth {
			return string(runes[:i])
		}
		width += rw
	}
	return s
}

// menuItemViewCacheEntry 是 menuItemView 单行渲染的缓存条目。键是渲染输入
// 的一个子集：内容（title/subtitle）、选中/hover 状态、窗口尺寸、样式代与
// subtitle 滚动相位。任一变化（翻页、hover、主题切换、滚动、数据刷新）都
// 会自然失效。
type menuItemViewCacheEntry struct {
	title         string
	subtitle      string
	selected      bool
	hovered       bool
	windowWidth   int
	maxIndexWidth int
	dualColumn    bool
	styleGen      uint64
	scrollPhase   int64
	view          string
	width         int
}

func (m *Main) menuItemView(a *App, index int) (string, int) {
	var (
		menuItemBuilder strings.Builder
		menuTitle       string
		itemMaxLen      int
		menuName        string
		windowWidth     = a.WindowWidth()
		maxIndexWidth   = m.getMaxIndexWidth()
	)

	isSelected := m.isSelected(index)
	isHovered := !m.state.inSearching && index == m.state.hoveredMenuItemIdx

	// Row-level render cache: a mouse sweep changes only
	// the hovered row; re-rendering every menu line with lipgloss on each
	// hover change dominated CPU during mouse sweeps at high frame rates.
	// L1 memoized view：槽位按 (stateVersion, index) 版本失效；命中后仍需
	// 校验键字段——部分渲染输入（subtitle 滚动相位、动态行数页号修正）不
	// 推进版本，只能靠键字段区分。
	v := m.state.stateVersion
	if index >= 0 && index < len(m.state.menuList) {
		if e, ok := m.itemMemo.get(v, index); ok {
			entry := e.(menuItemViewCacheEntry)
			item := &m.state.menuList[index]
			var scrollPhase int64
			if m.options.Ticker != nil {
				scrollPhase = m.options.Ticker.PassedTime().Milliseconds() / 500
			}
			if entry.title == item.Title && entry.subtitle == item.Subtitle &&
				entry.selected == isSelected && entry.hovered == isHovered &&
				entry.windowWidth == windowWidth && entry.maxIndexWidth == maxIndexWidth &&
				entry.dualColumn == m.state.isDualColumn &&
				entry.styleGen == style.StyleGeneration() && entry.scrollPhase == scrollPhase {
				return entry.view, entry.width
			}
			// 版本内键字段失配：该槽位已失效，计入脏比例；超过阈值时整表
			// 重建（与原实现整表清空行为等价）。
			if m.itemMemo.invalidate(v, index) {
				m.itemMemo = memoSlice{}
			}
		}
	}

	// Resolve title style based on selection + hover state
	ss := style.CurrentStyleSet()
	titleStyle := ss.MenuItem
	switch {
	case isHovered && isSelected:
		titleStyle = ss.SelectedItemHover
	case isHovered:
		titleStyle = ss.MenuItemHover
	case isSelected:
		titleStyle = ss.SelectedItem
	}

	if isSelected {
		menuTitle = fmt.Sprintf(fmt.Sprintf("=> %%%dd. %%s", maxIndexWidth), index, stripEmojiText(m.state.menuList[index].Title))
	} else {
		menuTitle = fmt.Sprintf(fmt.Sprintf("    %%%dd. %%s", maxIndexWidth), index, stripEmojiText(m.state.menuList[index].Title))
		// if len(m.state.menuList[index].Subtitle) != 0 {
		menuTitle += " "
		// }
	}

	if m.state.isDualColumn {
		if windowWidth <= 88 {
			itemMaxLen = (windowWidth - m.state.menuStartColumn - 4) / 2
		} else {
			// 宽屏双列：两列等宽，块宽固定 92，便于整体精确居中。
			itemMaxLen = 44
		}
	} else {
		itemMaxLen = windowWidth - m.state.menuStartColumn
	}

	menuTitleLen := lipgloss.Width(menuTitle)
	menuSubtitleLen := lipgloss.Width(m.state.menuList[index].Subtitle)

	leftSep := ss.MenuSelectedSepLeft
	if leftSep == "" {
		leftSep = " "
	}
	rightSep := ss.MenuSelectedSepRight
	if rightSep == "" {
		rightSep = " "
	}

	if isSelected {
		separatorBudget := max(itemMaxLen, 0)
		leftSep = truncateVisualWidth(leftSep, separatorBudget)
		separatorBudget -= lipgloss.Width(leftSep)
		rightSep = truncateVisualWidth(rightSep, separatorBudget)
	}
	sepWidth := 0
	if isSelected {
		sepWidth = lipgloss.Width(leftSep) + lipgloss.Width(rightSep)
	}
	contentMaxLen := max(itemMaxLen-sepWidth, 0)

	renderTitlePart := func(title string) string {
		if !isSelected {
			return titleStyle.Render(title)
		}
		selBg := titleStyle.GetBackground()
		sepBg := ss.MenuItem.GetBackground()
		return lipgloss.NewStyle().Foreground(selBg).Background(sepBg).Render(leftSep) +
			titleStyle.Render(title) +
			lipgloss.NewStyle().Foreground(selBg).Background(sepBg).Render(rightSep)
	}

	var tmp string
	if menuTitleLen > contentMaxLen {
		truncated := truncateVisualWidth(menuTitle, contentMaxLen)
		menuName = renderTitlePart(truncated)
		// truncateVisualWidth may stop before a wide (CJK/full-width) rune,
		// leaving the item 1 cell short of contentMaxLen. Pad the gap so the
		// column keeps its fixed width and neighbouring columns stay aligned.
		if pad := contentMaxLen - lipgloss.Width(truncated); pad > 0 {
			menuName += ss.Subtitle.Render(strings.Repeat(" ", pad))
		}
	} else if menuTitleLen+menuSubtitleLen > contentMaxLen {
		subWidth := contentMaxLen - menuTitleLen
		if subWidth == 0 {
			menuName = renderTitlePart(menuTitle)
		} else {
			r := []rune(m.state.menuList[index].Subtitle + "   ")
			s := make([]rune, 0, subWidth)
			indexStart := 0
			if m.options.Ticker != nil {
				indexStart = int(m.options.Ticker.PassedTime().Milliseconds() / 500 % int64(len(r)))
			}
			currentWidth := 0
			for i := indexStart; currentWidth < subWidth; i = (i + 1) % len(r) {
				rw := lipgloss.Width(string(r[i]))
				if currentWidth+rw > subWidth {
					break
				}
				s = append(s, r[i])
				currentWidth += rw
			}
			tmp = lipgloss.NewStyle().Width(subWidth).MaxWidth(subWidth).Render(string(s))
			menuName = renderTitlePart(menuTitle) + ss.Subtitle.Render(tmp)
		}
	} else {
		subWidth := contentMaxLen - menuTitleLen
		tmp = lipgloss.NewStyle().
			Width(subWidth).
			Render(m.state.menuList[index].Subtitle)
		menuName = renderTitlePart(menuTitle) + ss.Subtitle.Render(tmp)
	}

	menuItemBuilder.WriteString(menuName)

	view := menuItemBuilder.String()

	// Store the row render in the cache. memoSlice 槽位范围超过两页时整表
	// 清空（等价于原 map 的整表重建：翻页后旧条目无用，同时兜住内存上界）。
	if index >= 0 && index < len(m.state.menuList) {
		if len(m.itemMemo.values) > m.state.menuPageSize*2 {
			m.itemMemo = memoSlice{}
		}
		item := &m.state.menuList[index]
		var scrollPhase int64
		if m.options.Ticker != nil {
			scrollPhase = m.options.Ticker.PassedTime().Milliseconds() / 500
		}
		m.itemMemo.set(v, index, menuItemViewCacheEntry{
			title:         item.Title,
			subtitle:      item.Subtitle,
			selected:      isSelected,
			hovered:       isHovered,
			windowWidth:   windowWidth,
			maxIndexWidth: maxIndexWidth,
			dualColumn:    m.state.isDualColumn,
			styleGen:      style.StyleGeneration(),
			scrollPhase:   scrollPhase,
			view:          view,
			width:         itemMaxLen,
		})
	}

	return view, itemMaxLen
}

// menuLineViewCacheEntry 缓存 menuLineView 整行的组装结果。键覆盖左右列的
// 内容、选中/hover 状态、窗口尺寸与样式代——鼠标划过只失效 hover 行，其余
// 行整帧直接复用。
type menuLineViewCacheEntry struct {
	leftIndex, rightIndex        int
	leftTitle, leftSubtitle      string
	leftSelected, leftHovered    bool
	rightTitle, rightSubtitle    string
	rightSelected, rightHovered  bool
	windowWidth, menuStartColumn int
	dualColumn                   bool
	styleGen                     uint64
	scrollPhase                  int64
	view                         string
}

func (m *Main) menuLineView(a *App, line int) string {
	var index int
	if m.state.isDualColumn {
		index = line*2 + m.getPageStartIndex()
	} else {
		index = line + m.getPageStartIndex()
	}
	if index >= len(m.state.menuList) {
		return "" // beyond menu bounds — empty row
	}

	// Row-level render cache: assembling the row (gap +
	// padding + JoinVertical) with lipgloss on every frame for every row was
	// the remaining per-frame cost during mouse sweeps.
	// L1 memoized view：槽位按 (stateVersion, line) 版本失效，命中后仍需
	// 校验键字段（同 menuItemView）。
	{
		var rightIndex = -1
		var rightItem *MenuItem
		if m.state.isDualColumn && index+1 < len(m.state.menuList) {
			rightIndex = index + 1
			rightItem = &m.state.menuList[rightIndex]
		}
		var scrollPhase int64
		if m.options.Ticker != nil {
			scrollPhase = m.options.Ticker.PassedTime().Milliseconds() / 500
		}
		gen := style.StyleGeneration()
		v := m.state.stateVersion
		if e, ok := m.lineMemo.get(v, line); ok {
			entry := e.(menuLineViewCacheEntry)
			leftItem := &m.state.menuList[index]
			keyMatch := entry.leftIndex == index &&
				entry.leftTitle == leftItem.Title && entry.leftSubtitle == leftItem.Subtitle &&
				entry.leftSelected == m.isSelected(index) && entry.leftHovered == (!m.state.inSearching && index == m.state.hoveredMenuItemIdx) &&
				entry.windowWidth == a.WindowWidth() && entry.menuStartColumn == m.state.menuStartColumn &&
				entry.dualColumn == m.state.isDualColumn && entry.styleGen == gen && entry.scrollPhase == scrollPhase
			if keyMatch && rightItem == nil {
				return entry.view
			}
			if keyMatch && rightItem != nil && entry.rightIndex == rightIndex &&
				entry.rightTitle == rightItem.Title && entry.rightSubtitle == rightItem.Subtitle &&
				entry.rightSelected == m.isSelected(rightIndex) && entry.rightHovered == (!m.state.inSearching && rightIndex == m.state.hoveredMenuItemIdx) {
				return entry.view
			}
			if m.lineMemo.invalidate(v, line) {
				m.lineMemo = memoSlice{}
			}
		}
	}

	menuItemStr, firstColumnWidth := m.menuItemView(a, index)

	var row string
	if m.state.isDualColumn {
		var secondMenuItemStr string
		if index+1 < len(m.state.menuList) {
			secondMenuItemStr, _ = m.menuItemView(a, index+1)
		} else {
			secondMenuItemStr = style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", max(0, a.WindowWidth()-m.state.menuStartColumn-firstColumnWidth)))
		}
		// Fixed 4-space gap between columns, painted with the app background so
		// the gap doesn't reveal content rendered beneath the TUI cells.
		row = menuItemStr + style.CurrentStyleSet().AppBackground.Render("    ") + secondMenuItemStr
	} else {
		row = menuItemStr
	}
	// Left-align row at menuStartColumn (offset by -4 to account for " => "/"    " prefix).
	// Inherit AppBackground so the padding is painted with the app background.
	if m.state.menuStartColumn > 4 {
		row = lipgloss.NewStyle().Inherit(style.CurrentStyleSet().AppBackground).PaddingLeft(m.state.menuStartColumn - 4).Render(row)
	}

	// Pad the assembled row to the window width with the app background before
	// it is written into the frame. Otherwise the trailing cells stay
	// transparent in opaque themes (go-musicfox#676: the black block on the
	// right of single-column and narrow dual-column menus).
	if pad := a.WindowWidth() - lipgloss.Width(row); pad > 0 {
		row += style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", pad))
	}

	// Store the assembled row, with the same cap as the
	// per-item cache: page changes invalidate naturally via the key fields.
	if len(m.lineMemo.values) > m.state.menuPageSize*2 {
		m.lineMemo = memoSlice{}
	}
	entry := menuLineViewCacheEntry{
		leftIndex:       index,
		leftTitle:       m.state.menuList[index].Title,
		leftSubtitle:    m.state.menuList[index].Subtitle,
		leftSelected:    m.isSelected(index),
		leftHovered:     !m.state.inSearching && index == m.state.hoveredMenuItemIdx,
		rightIndex:      -1,
		windowWidth:     a.WindowWidth(),
		menuStartColumn: m.state.menuStartColumn,
		dualColumn:      m.state.isDualColumn,
		styleGen:        style.StyleGeneration(),
		view:            row,
	}
	if m.state.isDualColumn && index+1 < len(m.state.menuList) {
		entry.rightIndex = index + 1
		entry.rightTitle = m.state.menuList[index+1].Title
		entry.rightSubtitle = m.state.menuList[index+1].Subtitle
		entry.rightSelected = m.isSelected(index + 1)
		entry.rightHovered = !m.state.inSearching && index+1 == m.state.hoveredMenuItemIdx
	}
	if m.options.Ticker != nil {
		entry.scrollPhase = m.options.Ticker.PassedTime().Milliseconds() / 500
	}
	m.lineMemo.set(m.state.stateVersion, line, entry)
	return row
}
func (m *Main) getPageStartIndex() int {
	return (m.state.menuCurPage - 1) * m.state.menuPageSize
}
func (m *Main) getMaxIndexWidth() int {
	// A page holding one entry ends at index 0; log10(0) is -Inf and would
	// corrupt the Sprintf format string used for menu items.
	lastIndex := m.state.menuPageSize*m.state.menuCurPage - 1
	if lastIndex <= 0 {
		return 1
	}
	return int(math.Log10(float64(lastIndex))) + 1
}

// backButtonWidth is the display width of the back button icon including padding.
const backButtonWidth = 2 // "←"

// menuTitleY returns the 0-indexed Y position of the menu title row in the
// rendered output. Used for mouse hit-testing the back button. It mirrors the
// row renderMenuAux writes the title to (menuListStartRow-2) plus the tab-bar
// offset, so rendering and hit-testing can never drift apart.
func (m *Main) menuTitleY() int {
	row := m.state.menuListStartRow - 2 + m.menuTabsOffset()
	return max(row, 0)
}

// EmojiText 由上层注册，用于把 emoji 转成纯文本；为 nil 时直接删除。
var EmojiText func(string) string

// SetEmojiText 注册 emoji 替换函数（上层提供 gemoji 表）。
func SetEmojiText(f func(string) string) { EmojiText = f }

// stripEmojiText 去掉 emoji / 变体选择符 / 零宽连接符，避免缺字形与宽度不一致。
func stripEmojiText(s string) string {
	if EmojiText != nil {
		return EmojiText(s)
	}
	if s == "" {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r == '\uFE0F' || r == '\u200D' || r == '\u20E3' {
			continue
		}
		if unicode.Is(unicode.So, r) ||
			(r >= 0x1F000 && r <= 0x1FAFF) ||
			(r >= 0x2600 && r <= 0x27BF) ||
			(r >= 0x2B00 && r <= 0x2BFF) ||
			(r >= 0xFE00 && r <= 0xFE0F) ||
			(r >= 0x1F3FB && r <= 0x1F3FF) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
