package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const (
	PageTypeStylePreference model.PageType = "style_preference"

	stylePreferenceContentMaxWidth = 100
)

func stylePreferenceSelector() string {
	return pageInputPrompt()
}

func stylePreferencePrefix(selected bool) string {
	mark := symbol.Get(symbol.Checkbox)
	if mark == "" {
		return ""
	}
	if !selected {
		mark = strings.Repeat(" ", lipgloss.Width(mark))
	}
	return "[" + mark + "] "
}

func stylePreferenceArrowIndent() int {
	return lipgloss.Width(stylePreferenceSelector()) + lipgloss.Width(stylePreferencePrefix(false))
}

// contentLayout centers the reading column using its natural content width.
func (p *StylePreferencePage) contentLayout(a *model.App) (startX, width int) {
	width = max(
		lipgloss.Width(p.menuTitle.OriginString()),
		lipgloss.Width(stylePreferenceButton(model.T(MsgStylePreferenceSave), false)),
		lipgloss.Width(model.T(MsgStylePreferenceHint)),
	)
	tabsWidth := 0
	for i, category := range p.categories {
		if i > 0 {
			tabsWidth += lipgloss.Width(" " + symbol.Get(symbol.Vertical) + " ")
		}
		tabsWidth += lipgloss.Width(pageSymbolPrefix(stylePreferenceCategoryKey(category.Name)) + category.Name)
		for _, tag := range category.Tags {
			width = max(width, stylePreferenceArrowIndent()+lipgloss.Width(tag.Name))
		}
	}
	windowWidth := max(1, a.WindowWidth())
	width = min(max(width, tabsWidth), windowWidth, stylePreferenceContentMaxWidth)
	startX = (windowWidth - width) / 2
	return
}

func stylePreferenceTitleTargetRow(current int) int {
	return max(current+3, 1)
}

// stylePreferenceCategoryKey identifies the category's meaning.
func stylePreferenceCategoryKey(name string) symbol.Key {
	switch name {
	case "曲风":
		return symbol.Genre
	case "情绪":
		return symbol.Mood
	case "场景":
		return symbol.Scene
	case "语种":
		return symbol.Language
	case "主题":
		return symbol.Style
	default:
		return symbol.Tag
	}
}

func stylePreferenceCategoryIcon(name string) string {
	return symbol.Get(stylePreferenceCategoryKey(name))
}

// stylePreferencePrimaryStyle uses the active StyleSet's selected-item
// foreground instead of the legacy util.PrimaryColor, so the page follows the
// selected theme.
func stylePreferencePrimaryStyle() lipgloss.Style {
	return themePrimaryStyle()
}

func stylePreferenceButton(text string, hovered bool) string {
	if hovered {
		return themeButtonHoverView(text, true)
	}
	return themeButton(text, false)
}

func stylePreferenceTheme(_ bool) *huh.Styles {
	theme := huh.ThemeBase(style.HasDarkBackground())
	ss := style.CurrentStyleSet()
	primary := stylePreferencePrimaryStyle()

	theme.Focused.Base = lipgloss.NewStyle().PaddingLeft(1)
	theme.Focused.Title = ss.MenuTitle
	theme.Focused.Description = ss.Muted
	theme.Focused.Option = ss.MenuItem
	if indicator := symbol.Get(symbol.Error); indicator != "" {
		theme.Focused.ErrorIndicator = ss.Error.SetString(" " + indicator)
	} else {
		theme.Focused.ErrorIndicator = ss.Error.SetString("")
	}
	theme.Focused.NextIndicator = ss.Muted.SetString(pageSymbolPrefix(symbol.Right))
	theme.Focused.PrevIndicator = ss.Muted.SetString(pageSymbolPrefix(symbol.Left))
	theme.Focused.MultiSelectSelector = primary.SetString(stylePreferenceSelector())
	theme.Focused.SelectedPrefix = primary.SetString(stylePreferencePrefix(true))
	theme.Focused.UnselectedPrefix = ss.Muted.SetString(stylePreferencePrefix(false))
	theme.Focused.SelectedOption = primary.Bold(true)
	theme.Focused.UnselectedOption = ss.MenuItem

	theme.Blurred = theme.Focused
	theme.Blurred.Base = lipgloss.NewStyle().PaddingLeft(1)
	theme.Blurred.MultiSelectSelector = lipgloss.NewStyle().SetString(strings.Repeat(" ", lipgloss.Width(stylePreferenceSelector())))
	return theme
}

func stylePreferenceKeyMap() *huh.KeyMap {
	keys := huh.NewDefaultKeyMap()
	keys.MultiSelect.Up.SetHelp(symbol.Get(symbol.Up), "up")
	keys.MultiSelect.Down.SetHelp(symbol.Get(symbol.Down), "down")
	keys.MultiSelect.HalfPageUp.SetHelp("ctrl+u", "half page up")
	keys.MultiSelect.HalfPageDown.SetHelp("ctrl+d", "half page down")
	return keys
}

// StylePreferencePage edits the tags used by the daily style recommendation.
// Categories are switched with model.Tabs; the tag list is a huh.MultiSelect.
type StylePreferencePage struct {
	netease   *Netease
	menuTitle *model.MenuItem
	origin    *DailyStyleRecommendMenu

	categories []ne.StyleRecommendCategory
	active     int
	tabs       *model.Tabs
	multi      *huh.MultiSelect[int64]

	selected   []int64
	categoryID int64
	selections map[int64][]int64
	saving     bool

	backBtnRowY         int
	backBtnStartX       int
	saveRowY            int
	saveStartX          int
	saveEndX            int
	tabRowY             int
	multiRowY           int
	multiViewportHeight int
	multiWidth          int
	tabStarts           []int
	tabEnds             []int
	hoveredTab          int
	hoveredTag          int
	backHovered         bool
	saveHovered         bool
	mousePointer        string
	symbolGen           uint64
	styleGen            uint64
}

func NewStylePreferencePage(n *Netease, origin *DailyStyleRecommendMenu, cfg ne.StyleRecommendConfig) *StylePreferencePage {
	titles := make([]string, 0, len(cfg.Categories))
	active := 0
	for i, category := range cfg.Categories {
		titles = append(titles, category.Name)
		if category.ID == cfg.CategoryID {
			active = i
		}
	}

	page := &StylePreferencePage{
		netease:    n,
		menuTitle:  &model.MenuItem{Title: model.T(MsgStylePreference)},
		origin:     origin,
		categories: cfg.Categories,
		active:     active,
		tabs:       model.NewTabs(titles),
		hoveredTab: -1,
		hoveredTag: -1,
		selections: make(map[int64][]int64),
	}
	for _, id := range cfg.SelectedTagIDs {
		for _, category := range cfg.Categories {
			for _, tag := range category.Tags {
				if tag.TagID == id {
					page.selections[category.ID] = append(page.selections[category.ID], id)
					break
				}
			}
		}
	}
	page.tabs.SetBorder(false)
	page.tabs.SetActive(active)
	page.tabs.Focus()
	page.selectCategory(active)
	return page
}

func (p *StylePreferencePage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return false
}

func (p *StylePreferencePage) Type() model.PageType {
	return PageTypeStylePreference
}

func (p *StylePreferencePage) Msg() tea.Msg {
	return nil
}

// selectCategory loads the saved selection for the given category. Switching
// tabs preserves per-category selections; selecting a tag in another category
// replaces the saved selection because the API accepts one category per save.
func (p *StylePreferencePage) selectCategory(index int) {
	if index < 0 || index >= len(p.categories) {
		return
	}
	p.active = index
	p.hoveredTag = -1
	category := p.categories[index]
	p.selected = append([]int64(nil), p.selections[category.ID]...)
	p.categoryID = category.ID
	p.newMulti(80, p.multiHeight())
}

// syncSelections copies the active multi-select value into the per-category
// map. The API accepts one category per save, so selecting tags in the active
// category replaces any local selection from other categories.
func (p *StylePreferencePage) syncSelections() {
	if p.active < 0 || p.active >= len(p.categories) {
		return
	}
	categoryID := p.categories[p.active].ID
	if len(p.selected) == 0 {
		delete(p.selections, categoryID)
		return
	}
	p.selections = map[int64][]int64{
		categoryID: append([]int64(nil), p.selected...),
	}
}

func (p *StylePreferencePage) newMulti(width, height int) {
	category := p.categories[p.active]
	options := make([]huh.Option[int64], 0, len(category.Tags))
	for _, tag := range category.Tags {
		options = append(options, huh.NewOption(tag.Name, tag.TagID))
	}

	multi := huh.NewMultiSelect[int64]().
		Options(options...).
		Value(&p.selected).
		Filterable(false)
	multi.WithTheme(huh.ThemeFunc(stylePreferenceTheme))
	multi.WithKeyMap(stylePreferenceKeyMap())
	multi.WithWidth(width)
	multi.WithHeight(height)
	multi.Focus()
	p.multi = multi
	p.multiWidth = 0
}

func (p *StylePreferencePage) visibleMultiHeight() int {
	if p.multiViewportHeight > 0 {
		return p.multiViewportHeight
	}
	return p.multiHeight()
}

func (p *StylePreferencePage) multiHeight() int {
	if p.active < 0 || p.active >= len(p.categories) {
		return 3
	}
	count := len(p.categories[p.active].Tags)
	switch {
	case count < 3:
		return 3
	case count > 10:
		return 10
	default:
		return count
	}
}

func (p *StylePreferencePage) categoryChanged() {
	p.selectCategory(p.tabs.Active())
}

func (p *StylePreferencePage) backPage() model.Page {
	return p.netease.MustMain()
}

// tabsView renders a simple tab bar with visible separators. It is used
// instead of model.Tabs.View so the page can add separators and hit-test tabs.
func (p *StylePreferencePage) tabsView(startX, maxWidth int) string {
	ss := style.CurrentStyleSet()
	p.tabStarts = p.tabStarts[:0]
	p.tabEnds = p.tabEnds[:0]

	var builder strings.Builder
	x := startX

	for i, category := range p.categories {

		titleStyle := ss.MenuItem
		switch i {
		case p.active:
			titleStyle = ss.SelectedItem
		case p.hoveredTab:
			titleStyle = ss.MenuItemHover
		}
		if i == p.hoveredTab {
			titleStyle = titleStyle.Underline(false)
		}

		label := pageSymbolPrefix(stylePreferenceCategoryKey(category.Name)) + category.Name
		width := lipgloss.Width(label)
		separator := ""
		if i > 0 {
			separator = ss.Muted.Render(" " + symbol.Get(symbol.Vertical) + " ")
		}
		if x-startX+lipgloss.Width(separator)+width > maxWidth {
			if x == startX && maxWidth > 0 {
				label = truncateDisplay(label, maxWidth)
				rendered := titleStyle.Render(label)
				p.tabStarts = append(p.tabStarts, x)
				x += lipgloss.Width(rendered)
				p.tabEnds = append(p.tabEnds, x)
				builder.WriteString(rendered)
			}
			break
		}
		builder.WriteString(separator)
		x += lipgloss.Width(separator)
		rendered := titleStyle.Render(label)
		p.tabStarts = append(p.tabStarts, x)
		x += lipgloss.Width(rendered)
		p.tabEnds = append(p.tabEnds, x)
		builder.WriteString(rendered)
	}
	return builder.String()
}

func (p *StylePreferencePage) tabAt(x, y int) int {
	if y != p.tabRowY {
		return -1
	}
	for i := range p.tabStarts {
		if x >= p.tabStarts[i] && x < p.tabEnds[i] {
			return i
		}
	}
	return -1
}

// matchTagLine returns the index of the tag rendered by the given row, or -1.
func matchTagLine(line string, tags []ne.StyleRecommendTag) int {
	line = strings.TrimRight(line, " ")
	if strings.TrimSpace(line) == "" {
		return -1
	}
	best, bestLen := -1, -1
	for i, tag := range tags {
		width := len([]rune(tag.Name))
		if strings.HasSuffix(line, tag.Name) && width > bestLen {
			best, bestLen = i, width
		}
	}
	return best
}

// visibleTagBounds returns the first and last tag visible in the current
// multi-select viewport. huh does not expose its viewport offset, so the
// rendered rows are matched back to the active category.
func (p *StylePreferencePage) visibleTagBounds(view string) (first, last int, ok bool) {
	if p.active < 0 || p.active >= len(p.categories) {
		return 0, 0, false
	}
	tags := p.categories[p.active].Tags
	first, last = -1, -1
	for _, line := range strings.Split(ansi.Strip(view), "\n") {
		index := matchTagLine(line, tags)
		if index < 0 {
			continue
		}
		if first < 0 {
			first = index
		}
		last = index
	}
	return first, last, first >= 0
}

func (p *StylePreferencePage) tagRowView(index int, cursorTag int64) string {
	tag := p.categories[p.active].Tags[index]
	selected := slices.Contains(p.selected, tag.TagID)
	cursor := cursorTag == tag.TagID
	hovered := p.hoveredTag == index

	ss := style.CurrentStyleSet()
	primary := stylePreferencePrimaryStyle()

	selector := strings.Repeat(" ", lipgloss.Width(stylePreferenceSelector()))
	selectorStyle := ss.Muted
	if cursor {
		selector = stylePreferenceSelector()
		selectorStyle = primary
	}
	prefix := stylePreferencePrefix(false)
	prefixStyle := ss.Muted
	if selected {
		prefix = stylePreferencePrefix(true)
		prefixStyle = primary
	}

	textStyle := ss.MenuItem
	if selected {
		textStyle = primary.Bold(true)
	} else if hovered {
		textStyle = ss.MenuItemHover
	} else if cursor {
		textStyle = primary
	}
	if hovered {
		selectorStyle = selectorStyle.Underline(false)
		prefixStyle = prefixStyle.Underline(false)
		textStyle = textStyle.Underline(false)
	}

	return selectorStyle.Render(selector) + prefixStyle.Render(prefix) + textStyle.Render(tag.Name)
}

// tagIndexAt finds the tag rendered on the given screen row.
func (p *StylePreferencePage) tagIndexAt(y int) int {
	if p.multi == nil || p.active < 0 || p.active >= len(p.categories) {
		return -1
	}
	row := y - p.multiRowY
	if row < 0 || row >= p.visibleMultiHeight() {
		return -1
	}
	lines := strings.Split(ansi.Strip(p.multi.View()), "\n")
	if row >= len(lines) {
		return -1
	}
	return matchTagLine(lines[row], p.categories[p.active].Tags)
}

// toggleTagAt handles a click on a visible tag row. It drives huh's keymap
// (home + down + space) because the field has no public cursor setter.
func (p *StylePreferencePage) toggleTagAt(y int) bool {
	index := p.tagIndexAt(y)
	if index < 0 || p.multi == nil {
		return false
	}
	p.multi.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	for range index {
		p.multi.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	p.multi.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	p.syncSelections()
	return true
}

func (p *StylePreferencePage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.backHovered = false
		p.saveHovered = false
		p.hoveredTab = -1
		p.hoveredTag = -1
		p.mousePointer = "default"
		return p, tea.Batch(p.netease.RerenderCmd(true), a.SetMousePointer(p.mousePointer))

	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		oldBack, oldSave, oldTab, oldTag, oldPointer := p.backHovered, p.saveHovered, p.hoveredTab, p.hoveredTag, p.mousePointer
		bcChanged, bcOver := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)

		p.backHovered = mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X)
		p.saveHovered = mouse.Y == p.saveRowY && mouse.X >= p.saveStartX && mouse.X < p.saveEndX
		p.hoveredTab = p.tabAt(mouse.X, mouse.Y)
		p.hoveredTag = p.tagIndexAt(mouse.Y)
		tagHit := p.hoveredTag >= 0
		p.mousePointer = "default"
		if p.backHovered || p.saveHovered || p.hoveredTab >= 0 || tagHit || bcOver {
			p.mousePointer = "pointer"
		}
		if p.backHovered != oldBack || p.saveHovered != oldSave || p.hoveredTab != oldTab || p.hoveredTag != oldTag || p.mousePointer != oldPointer || bcChanged {
			return p, a.SetMousePointer(p.mousePointer)
		}
		return p, nil

	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return p, nil
		}
		if newPage := pageBreadcrumbClick(a, p.netease.MustMain(), mouse.X, mouse.Y); newPage != nil {
			return newPage, p.netease.RerenderCmd(true)
		}
		if mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X) {
			return p.backPage(), p.netease.RerenderCmd(true)
		}
		if tab := p.tabAt(mouse.X, mouse.Y); tab >= 0 {
			p.tabs.SetActive(tab)
			p.categoryChanged()
			return p, p.netease.RerenderCmd(true)
		}
		if p.toggleTagAt(mouse.Y) {
			return p, p.netease.RerenderCmd(true)
		}
		if mouse.Y == p.saveRowY && mouse.X >= p.saveStartX && mouse.X < p.saveEndX {
			return p.save(a)
		}
		return p, nil

	case tea.MouseWheelMsg:
		mouse := msg.Mouse()
		if mouse.Y < p.multiRowY || mouse.Y >= p.multiRowY+p.visibleMultiHeight() {
			return p, nil
		}
		code := tea.KeyDown
		if mouse.Button == tea.MouseWheelUp {
			code = tea.KeyUp
		}
		for range 3 {
			p.multi.Update(tea.KeyPressMsg{Code: code})
		}
		return p, p.netease.RerenderCmd(true)

	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "b":
			return p.backPage(), p.netease.RerenderCmd(true)
		case "s", "ctrl+s":
			return p.save(a)
		case "tab", "right", "l":
			p.tabs.Next()
			p.categoryChanged()
			return p, nil
		case "shift+tab", "left", "h":
			p.tabs.Prev()
			p.categoryChanged()
			return p, nil
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			index := int(msg.String()[0] - '1')
			if index < len(p.categories) {
				p.tabs.SetActive(index)
				p.categoryChanged()
			}
			return p, nil
		}
	}

	if p.multi != nil {
		_, cmd := p.multi.Update(msg)
		p.syncSelections()
		return p, cmd
	}
	return p, nil
}

func (p *StylePreferencePage) save(a *model.App) (model.Page, tea.Cmd) {
	if p.saving {
		return p, nil
	}
	p.saving = true
	defer func() { p.saving = false }()

	loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
	loading.DisplayNotOnlyOnMain()
	loading.Start()
	code, message := ne.SaveStyleRecommend(append([]int64(nil), p.selected...), p.categoryID)
	loading.Complete()

	if code == _struct.NeedLogin {
		page, _ := p.netease.ToLoginPage(func() model.Page {
			return p
		})
		return page, nil
	}
	if code != _struct.Success {
		if message == "" {
			message = model.T(MsgStylePreferenceFailed)
		}
		notify.Notify(notify.NotifyContent{
			Title: message,
			Level: notify.ToastError,
		})
		return p, p.netease.RerenderCmd(true)
	}

	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgStylePreferenceSaved),
		Level: notify.ToastSuccess,
	})
	if p.origin != nil {
		p.origin.reset()
	}
	main := p.netease.MustMain()
	main.RefreshMenuWithLoading()
	return main, p.netease.RerenderCmd(true)
}

func (p *StylePreferencePage) View(a *model.App) string {
	var (
		builder   strings.Builder
		top       int
		lineCount int
		main      = p.netease.MustMain()
	)
	write := func(text string) {
		builder.WriteString(text)
		lineCount += strings.Count(text, "\n")
	}
	writeIndent := func(startX int) {
		if startX > 0 {
			write(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
		}
	}
	writeIndentedBlock := func(text string, indent int) {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			if i > 0 {
				write("\n")
			}
			writeIndent(indent)
			write(line)
		}
	}

	if configs.AppConfig.Theme.ShowTitle {
		write(pageTitleView(a, main, &top))
	} else {
		write("\n")
		top++
	}

	startX, contentWidth := p.contentLayout(a)
	rowTop := lineCount
	write(pageMenuTitleViewWithBackAtRow(
		a, main, &rowTop, p.menuTitle, p.backHovered, startX,
		stylePreferenceTitleTargetRow(rowTop),
	))
	lineCount = rowTop
	p.backBtnRowY = rowTop
	p.backBtnStartX = pageBackButtonStart(a.WindowWidth(), startX)
	write("\n\n")

	gap := 2
	if a.WindowHeight() <= 16 {
		gap = 1
	}

	p.tabRowY = lineCount
	writeIndentedBlock(p.tabsView(startX, contentWidth), startX)
	write(strings.Repeat("\n", gap))

	availableHeight := max(1, a.WindowHeight()-lineCount-2*gap)
	if len(p.categories[p.active].Tags) > min(p.multiHeight(), availableHeight) {
		// Reserve a row for each overflow arrow, including when scrolled midway.
		availableHeight = max(1, availableHeight-2)
	}
	multiHeight := min(p.multiHeight(), availableHeight)
	if p.multiWidth != contentWidth || p.multiViewportHeight != multiHeight || p.symbolGen != symbol.Generation() || p.styleGen != style.StyleGeneration() {
		p.multiWidth = contentWidth
		p.multiViewportHeight = multiHeight
		p.symbolGen = symbol.Generation()
		p.styleGen = style.StyleGeneration()
		p.multi.WithKeyMap(stylePreferenceKeyMap())
		// The huh viewport only tracks rows; render and clip the actual rows below.
		// Keep tag names intact here so prefix width never hides them from matching.
		viewportWidth := contentWidth
		for _, tag := range p.categories[p.active].Tags {
			viewportWidth = max(viewportWidth, stylePreferenceArrowIndent()+lipgloss.Width(tag.Name)+1)
		}
		p.multi.WithWidth(viewportWidth).WithHeight(multiHeight)
		// Refresh the dependency's content before asking it to reveal the cursor.
		p.multi.View()
		// A neutral key update makes huh reveal the cursor after resizing without
		// moving it or changing the selection.
		p.multi.Update(tea.KeyPressMsg{})
	}
	multiView := p.multi.View()
	first, last, hasTags := p.visibleTagBounds(multiView)
	tags := p.categories[p.active].Tags
	showTop := hasTags && first > 0
	showBottom := hasTags && last < len(tags)-1

	p.multiRowY = lineCount
	if showTop {
		writeIndent(startX + min(stylePreferenceArrowIndent(), max(0, contentWidth-lipgloss.Width(symbol.Get(symbol.Up)))))
		write(style.CurrentStyleSet().Muted.Render(ansi.Truncate(symbol.Get(symbol.Up), contentWidth, "")))
		write("\n")
		p.multiRowY = lineCount
	}

	rows := 0
	if hasTags {
		cursorTag, _ := p.multi.Hovered()
		for i := first; i <= last; i++ {
			if rows > 0 {
				write("\n")
			}
			writeIndent(startX)
			write(ansi.Truncate(p.tagRowView(i, cursorTag), contentWidth, ""))
			rows++
		}
	}
	for rows < p.visibleMultiHeight() {
		write("\n")
		rows++
	}
	if showBottom {
		write("\n")
		writeIndent(startX + min(stylePreferenceArrowIndent(), max(0, contentWidth-lipgloss.Width(symbol.Get(symbol.Down)))))
		write(style.CurrentStyleSet().Muted.Render(ansi.Truncate(symbol.Get(symbol.Down), contentWidth, "")))
	}
	write(strings.Repeat("\n", gap))

	writeIndent(startX)
	p.saveRowY = lineCount
	saveText := model.T(MsgStylePreferenceSave)
	saveButton := ansi.Truncate(stylePreferenceButton(saveText, p.saveHovered), contentWidth, "")
	p.saveStartX = startX
	p.saveEndX = startX + lipgloss.Width(saveButton)
	write(saveButton)
	write(strings.Repeat("\n", gap))

	writeIndent(startX)
	write(style.CurrentStyleSet().Muted.Render(truncateDisplay(model.T(MsgStylePreferenceHint), contentWidth)))
	return finishCustomPageView(&builder, a)
}
