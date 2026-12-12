package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/clipboard"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const (
	PageTypeCommentList model.PageType = "comment_list"

	commentFloorPageSize = 20
	commentOneLineLimit  = 60
	commentPreviewLines  = 6

	commentContentMaxWidth = 100
)

// commentContentLayout 返回评论页固定阅读列的起始列与宽度（超宽终端居中）。
func commentContentLayout(a *model.App) (startX, width int) {
	windowWidth := max(1, a.WindowWidth())
	width = min(windowWidth, commentContentMaxWidth)
	startX = max(0, (windowWidth-width)/2)
	return
}

// commentTitleTargetRow 让评论页标题贴近顶部状态栏并保留 3 行空白，
// 不沿用 Main 菜单的 1/3 高度偏移，避免顶部大块留白。
func commentTitleTargetRow(current int) int {
	return max(current+3, 1)
}

type tickCommentListMsg struct{}

// commentMoreLoadedMsg 携带异步拉取到的下一页评论。
// seq 与页面当前代次不一致时丢弃，避免旧请求回填覆盖重载后的列表。
type commentMoreLoadedMsg struct {
	seq      uint64
	pageNo   int
	comments []structs.Comment
	cursor   string
	more     bool
	code     _struct.ResCode
}

type commentRowKind int

const (
	rowPost commentRowKind = iota
	rowComment
	rowReply
	rowMoreReplies
	rowCollapse
)

type commentRow struct {
	kind    commentRowKind
	comment structs.Comment
	rootID  int64 // 回复行 / 更多行 / 收起行所属的顶层评论
}

type commentBodyKey struct {
	id    int64
	width int
}

type commentBodyEntry struct {
	lines     []string
	truncated bool
}

// commentRowLinesSig 记录生成 rowLines 时的输入，View 在输入未变时复用已有行。
type commentRowLinesSig struct {
	width    int
	selected int
	hovered  int
	rowsGen  uint64
	styleGen uint64
}

// CommentListPage 以自定义页面而非菜单展示评论列表。
// 页面自行维护选择、滚动、鼠标命中与操作弹窗，不受菜单栈限制。
type CommentListPage struct {
	netease   *Netease
	menuTitle *model.MenuItem

	resourceType  ne.CommentResourceType
	resourceID    int64
	resourceTitle string

	comments []structs.Comment
	rows     []commentRow
	sort     ne.CommentSort
	pageNo   int
	cursor   string
	hasMore  bool
	total    int64
	loadErr  string

	expanded    map[int64]bool
	replies     map[int64][]structs.Comment
	floorMore   map[int64]bool
	floorCursor map[int64]string

	selected       int
	scrollOffset   int
	viewportHeight int

	rowY         []int // 每个行在屏幕上的起始行（0-based），由 View 填充
	rowH         []int // 每个行实际渲染的高度
	rowLines     [][]string
	rowLinesSig  commentRowLinesSig
	rowsGen      uint64
	scrollable   bool
	lastSelected int
	likeX0       []int
	likeX1       []int
	listWidth    int

	bodyCache   map[commentBodyKey]commentBodyEntry
	lastWheelAt time.Time

	backBtnRowY   int
	backBtnStartX int
	backHovered   bool
	hovered       int
	mousePointer  string

	pendingPage  model.Page
	lastClickRow int
	lastClickAt  time.Time

	loadingMore bool
	loadSeq     uint64

	scrollbarX        int
	scrollbarTop      int
	scrollbarH        int
	scrollbarThumbTop int
	scrollbarThumbH   int
	scrollbarDragging bool
	scrollbarGrab     int
}

func NewCommentListPage(n *Netease, t ne.CommentResourceType, id int64, title string) *CommentListPage {
	page := &CommentListPage{
		netease:       n,
		menuTitle:     &model.MenuItem{Title: model.T(MsgCommentListTitle), Subtitle: title},
		resourceType:  t,
		resourceID:    id,
		resourceTitle: title,
		sort:          ne.CommentSortRecommend,
		pageNo:        1,
		expanded:      make(map[int64]bool),
		replies:       make(map[int64][]structs.Comment),
		floorMore:     make(map[int64]bool),
		floorCursor:   make(map[int64]string),
		lastClickRow:  -1,
		hovered:       -1,
		scrollbarX:    -1,
		bodyCache:     make(map[commentBodyKey]commentBodyEntry),
	}
	page.rebuildRows()
	return page
}

func (p *CommentListPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return false
}

func (p *CommentListPage) Type() model.PageType {
	return PageTypeCommentList
}

func (p *CommentListPage) Msg() tea.Msg {
	return tickCommentListMsg{}
}

// load 在页面显示前同步拉取第一页（由 openCommentListPage 的 loading 包裹）。
func (p *CommentListPage) load() {
	p.reload()
}

func (p *CommentListPage) reload() {
	p.loadSeq++
	p.loadingMore = false
	p.pageNo = 1
	p.cursor = ""
	p.comments = nil
	p.loadErr = ""
	p.hasMore = false
	p.total = 0

	page, code := ne.FetchComments(p.resourceType, p.resourceID, p.sort, 1, "")
	if code != _struct.Success {
		p.loadErr = commentLoadErrorText(code)
		p.rebuildRows()
		p.selected = 0
		p.scrollOffset = 0
		return
	}
	p.comments = page.Comments
	p.total = page.Total
	p.hasMore = page.HasMore
	p.cursor = page.Cursor
	p.rebuildRows()
	p.selected = 0
	p.scrollOffset = 0
}

func (p *CommentListPage) reloadWithLoading() {
	loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
	loading.DisplayNotOnlyOnMain()
	loading.Start()
	defer loading.Complete()
	p.reload()
}

// requestMoreComments 异步拉取下一页；同一时刻最多一个请求，且到达列表尾部才触发。
func (p *CommentListPage) requestMoreComments() tea.Cmd {
	if p.loadingMore || !p.hasMore {
		return nil
	}
	p.loadingMore = true
	var (
		seq          = p.loadSeq
		nextPage     = p.pageNo + 1
		cursor       = p.cursor
		resourceType = p.resourceType
		resourceID   = p.resourceID
		sort         = p.sort
	)
	return func() tea.Msg {
		page, code := ne.FetchComments(resourceType, resourceID, sort, nextPage, cursor)
		return commentMoreLoadedMsg{
			seq:      seq,
			pageNo:   nextPage,
			comments: page.Comments,
			cursor:   page.Cursor,
			more:     page.HasMore,
			code:     code,
		}
	}
}

func (p *CommentListPage) applyMoreComments(msg commentMoreLoadedMsg) {
	if msg.seq != p.loadSeq {
		return
	}
	p.loadingMore = false
	if msg.code != _struct.Success {
		// 失败后停止自动翻页，避免滚动时反复请求同一页。
		p.hasMore = false
		return
	}
	p.pageNo = msg.pageNo
	p.comments = mergeComments(p.comments, msg.comments)
	p.cursor = msg.cursor
	p.hasMore = msg.more
	p.rebuildRows()
	p.clampSelection()
}

func (p *CommentListPage) rebuildRows() {
	rows := make([]commentRow, 0, len(p.comments)+1)
	rows = append(rows, commentRow{kind: rowPost})
	for _, comment := range p.comments {
		rows = append(rows, commentRow{kind: rowComment, comment: comment})
		if comment.ReplyCount <= 0 {
			continue
		}
		if !p.expanded[comment.Id] {
			rows = append(rows, commentRow{kind: rowMoreReplies, rootID: comment.Id})
			continue
		}
		for _, reply := range p.replies[comment.Id] {
			rows = append(rows, commentRow{kind: rowReply, comment: reply, rootID: comment.Id})
		}
		if p.floorMore[comment.Id] {
			rows = append(rows, commentRow{kind: rowMoreReplies, rootID: comment.Id})
		} else {
			rows = append(rows, commentRow{kind: rowCollapse, rootID: comment.Id})
		}
	}
	p.rows = rows
	p.rowsGen++
}

// allowWheel 丢弃冷却期内的连续滚轮事件，避免高频事件堆积导致同步分页与整页重绘阻塞。
func (p *CommentListPage) allowWheel() bool {
	return p.lastWheelAt.IsZero() || time.Since(p.lastWheelAt) >= commentWheelCooldown
}

func (p *CommentListPage) clampSelection() {
	if len(p.rows) == 0 {
		p.selected, p.scrollOffset = 0, 0
		return
	}
	p.selected = min(max(p.selected, 0), len(p.rows)-1)
	p.scrollOffset = min(max(p.scrollOffset, 0), p.selected)
}

func (p *CommentListPage) rowHeight(i int) int {
	if i >= 0 && i < len(p.rowLines) && len(p.rowLines[i]) > 0 {
		return len(p.rowLines[i])
	}
	return 1
}

func (p *CommentListPage) pageStep() int {
	step := p.viewportHeight / 2
	if step < 1 {
		step = 5
	}
	return step
}

func (p *CommentListPage) moveSelection(delta int) tea.Cmd {
	if delta > 0 && p.selected == len(p.rows)-1 && p.hasMore {
		return p.requestMoreComments()
	}
	p.selected = min(max(p.selected+delta, 0), max(0, len(p.rows)-1))
	return nil
}

// contentViewportHeight 返回内容区实际可用的行数（翻页状态行占一行）。
func (p *CommentListPage) contentViewportHeight() int {
	height := p.viewportHeight
	if p.loadingMore && height > 1 {
		height--
	}
	return height
}

// maxScrollOffset 返回可滚动的首个可见行索引上限。
func (p *CommentListPage) maxScrollOffset(viewportHeight int) int {
	if viewportHeight <= 0 || len(p.rows) == 0 || p.rowLinesHeight() <= viewportHeight {
		return 0
	}
	return len(p.rows) - 1
}

// scrollViewport 按行滚动可视区，不改变当前选中行。
func (p *CommentListPage) scrollViewport(delta, viewportHeight int) {
	p.scrollOffset = min(max(p.scrollOffset+delta, 0), p.maxScrollOffset(viewportHeight))
}

// clampScrollOffset 约束滚轮产生的滚动位置，内容放得下时回到顶部。
func (p *CommentListPage) clampScrollOffset(viewportHeight int) {
	p.scrollOffset = min(max(p.scrollOffset, 0), p.maxScrollOffset(viewportHeight))
}

func (p *CommentListPage) ensureVisible(viewportHeight int) {
	if viewportHeight <= 0 {
		return
	}
	if p.selected < p.scrollOffset {
		p.scrollOffset = p.selected
	}
	for p.scrollOffset < p.selected {
		used := 0
		for i := p.scrollOffset; i <= p.selected && i < len(p.rows); i++ {
			used += p.rowHeight(i)
		}
		if used <= viewportHeight {
			break
		}
		p.scrollOffset++
	}
	p.scrollOffset = min(max(p.scrollOffset, 0), max(0, len(p.rows)-1))
}

func (p *CommentListPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	if p.pendingPage != nil {
		page := p.pendingPage
		p.pendingPage = nil
		return page, nil
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// 宽度变化后 Markdown 行宽缓存失效，行高/标题行需在下一帧重算。
		p.bodyCache = make(map[commentBodyKey]commentBodyEntry)
		p.rowLines = nil
		p.rowY = nil
		p.rowH = nil
		p.hovered = -1
		p.lastSelected = -1
		return p, nil

	case tickCommentListMsg:
		return p, nil

	case commentMoreLoadedMsg:
		p.applyMoreComments(msg)
		return p, nil

	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		if p.scrollbarDragging {
			p.dragScrollbarTo(mouse.Y)
			return p, nil
		}
		oldBackHovered, oldPointer, oldHoveredRow := p.backHovered, p.mousePointer, p.hovered
		bcChanged, bcOver := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
		p.backHovered = mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X)
		overScrollbar := p.inScrollbar(mouse.X, mouse.Y)
		p.hovered = -1
		if !overScrollbar {
			p.hovered = p.rowAt(mouse.Y)
		}
		p.mousePointer = "default"
		if p.backHovered || bcOver || overScrollbar || p.hovered >= 0 {
			p.mousePointer = "pointer"
		}
		if p.backHovered != oldBackHovered || p.mousePointer != oldPointer || p.hovered != oldHoveredRow || bcChanged {
			return p, a.SetMousePointer(p.mousePointer)
		}

	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		switch mouse.Button {
		case tea.MouseLeft:
			if p.inScrollbar(mouse.X, mouse.Y) {
				if p.inScrollbarThumb(mouse.X, mouse.Y) {
					p.scrollbarDragging = true
					p.scrollbarGrab = mouse.Y - (p.scrollbarTop + p.scrollbarThumbTop)
				} else {
					p.scrollbarGrab = p.scrollbarThumbH / 2
					p.dragScrollbarTo(mouse.Y)
				}
				return p, nil
			}
			if newPage := pageBreadcrumbClick(a, p.netease.MustMain(), mouse.X, mouse.Y); newPage != nil {
				return newPage, p.netease.RerenderCmd(true)
			}
			if mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X) {
				return p.netease.MustMain(), p.netease.RerenderCmd(true)
			}
			if row, ok := p.likeRowAt(mouse.X, mouse.Y); ok {
				if comment, ok := p.commentAt(row); ok {
					p.selected = row
					if page := p.likeComment(comment, !comment.Liked); page != nil {
						return page, nil
					}
					return p, nil
				}
			}
			if row := p.rowAt(mouse.Y); row >= 0 {
				now := time.Now()
				again := row == p.lastClickRow && now.Sub(p.lastClickAt) < 500*time.Millisecond
				p.selected = row
				p.lastClickRow, p.lastClickAt = row, now
				if again {
					return p.activateSelected(), nil
				}
			}
		case tea.MouseRight:
			if row := p.rowAt(mouse.Y); row >= 0 {
				p.selected = row
				p.showActions(a, row)
			} else {
				p.showActions(a, -1)
			}
		}

	case tea.MouseWheelMsg:
		if !p.allowWheel() {
			return p, nil
		}
		var cmd tea.Cmd
		viewport := p.contentViewportHeight()
		switch msg.Mouse().Button {
		case tea.MouseWheelDown:
			p.scrollViewport(3, viewport)
			if p.hasMore && p.scrollOffset >= p.maxScrollOffset(viewport) {
				cmd = p.requestMoreComments()
			}
		case tea.MouseWheelUp:
			p.scrollViewport(-3, viewport)
		}
		// 以处理结束时间计时，排队中的连续滚轮事件统一丢弃。
		p.lastWheelAt = time.Now()
		return p, cmd

	case tea.MouseReleaseMsg:
		p.scrollbarDragging = false
		return p, nil

	case tea.KeyPressMsg:
		return p.handleKey(a, msg.String())
	}

	return p, nil
}

func (p *CommentListPage) handleKey(a *model.App, key string) (model.Page, tea.Cmd) {
	switch key {
	case "esc", "b":
		return p.netease.MustMain(), p.netease.RerenderCmd(true)
	case "j", "down":
		return p, p.moveSelection(1)
	case "k", "up":
		return p, p.moveSelection(-1)
	case "pgdown", "ctrl+f":
		return p, p.moveSelection(p.pageStep())
	case "pgup", "ctrl+b":
		return p, p.moveSelection(-p.pageStep())
	case "g", "home":
		p.selected = 0
	case "G", "end":
		p.selected = max(0, len(p.rows)-1)
	case "enter":
		return p.activateSelected(), nil
	case "v":
		if c, ok := p.selectedComment(); ok {
			return NewCommentDetailPage(p.netease, c, p.resourceType, p.resourceID, p.resourceTitle, p), nil
		}
	case "r":
		if c, ok := p.selectedComment(); ok {
			return openCommentInputPage(p.netease, p.replyTarget(c), p), nil
		}
	case "l":
		if c, ok := p.selectedComment(); ok {
			if page := p.likeComment(c, !c.Liked); page != nil {
				return page, nil
			}
		}
	case "c":
		if c, ok := p.selectedComment(); ok {
			p.copyComment(c)
		}
	case "x":
		if c, ok := p.selectedComment(); ok && p.isOwnComment(c) {
			p.confirmDelete(c)
		}
	case "s":
		switch p.sort {
		case ne.CommentSortRecommend:
			p.sort = ne.CommentSortHot
		case ne.CommentSortHot:
			p.sort = ne.CommentSortNewest
		default:
			p.sort = ne.CommentSortRecommend
		}
		p.reloadWithLoading()
	case "R":
		p.reloadWithLoading()
	case "m":
		p.showActions(a, p.selected)
	}
	return p, nil
}

func (p *CommentListPage) activateSelected() model.Page {
	if p.selected < 0 || p.selected >= len(p.rows) {
		return nil
	}
	row := p.rows[p.selected]
	switch row.kind {
	case rowPost:
		return openCommentInputPage(p.netease, CommentTarget{
			ResourceType: p.resourceType,
			ResourceID:   p.resourceID,
			ResourceName: p.resourceTitle,
		}, p)
	case rowComment:
		comment := row.comment
		return openCommentInputPage(p.netease, CommentTarget{
			ResourceType: p.resourceType,
			ResourceID:   p.resourceID,
			ResourceName: p.resourceTitle,
			ReplyTo:      &comment,
		}, p)
	case rowReply:
		comment := row.comment
		return openCommentInputPage(p.netease, CommentTarget{
			ResourceType: p.resourceType,
			ResourceID:   p.resourceID,
			ResourceName: p.resourceTitle,
			ReplyTo:      &comment,
			RootID:       row.rootID,
		}, p)
	case rowMoreReplies:
		rootID := row.rootID
		if !p.expanded[rootID] {
			p.expandFloor(rootID)
			p.rebuildRows()
			if !p.selectFirstReply(rootID) {
				p.selectControlRow(rootID)
			}
		} else {
			before := len(p.replies[rootID])
			p.moreFloor(rootID)
			p.rebuildRows()
			if !p.selectReplyAt(rootID, before) {
				p.selectControlRow(rootID)
			}
		}
	case rowCollapse:
		rootID := row.rootID
		p.expanded[rootID] = false
		p.rebuildRows()
		p.selectControlRow(rootID)
	}
	return nil
}

func (p *CommentListPage) selectedComment() (structs.Comment, bool) {
	if p.selected < 0 || p.selected >= len(p.rows) {
		return structs.Comment{}, false
	}
	row := p.rows[p.selected]
	if row.kind != rowComment && row.kind != rowReply {
		return structs.Comment{}, false
	}
	return row.comment, true
}

func (p *CommentListPage) commentAt(row int) (structs.Comment, bool) {
	if row < 0 || row >= len(p.rows) {
		return structs.Comment{}, false
	}
	r := p.rows[row]
	if r.kind != rowComment && r.kind != rowReply {
		return structs.Comment{}, false
	}
	return r.comment, true
}

func (p *CommentListPage) replyTarget(c structs.Comment) CommentTarget {
	target := CommentTarget{
		ResourceType: p.resourceType,
		ResourceID:   p.resourceID,
		ResourceName: p.resourceTitle,
		ReplyTo:      &c,
	}
	for _, row := range p.rows {
		if row.kind == rowReply && row.comment.Id == c.Id {
			target.RootID = row.rootID
			break
		}
	}
	return target
}

func (p *CommentListPage) selectFirstReply(rootID int64) bool {
	return p.selectReplyAt(rootID, 0)
}

func (p *CommentListPage) selectReplyAt(rootID int64, n int) bool {
	seen := 0
	for i, row := range p.rows {
		if row.kind != rowReply || row.rootID != rootID {
			continue
		}
		if seen == n {
			p.selected = i
			return true
		}
		seen++
	}
	return false
}

func (p *CommentListPage) selectComment(id int64) bool {
	for i, row := range p.rows {
		if (row.kind == rowComment || row.kind == rowReply) && row.comment.Id == id {
			p.selected = i
			return true
		}
	}
	return false
}

func (p *CommentListPage) selectControlRow(rootID int64) {
	for i, row := range p.rows {
		if row.rootID == rootID && (row.kind == rowMoreReplies || row.kind == rowCollapse) {
			p.selected = i
			return
		}
	}
}

func (p *CommentListPage) expandFloor(rootID int64) {
	if p.expanded[rootID] {
		return
	}
	page, code := ne.FetchFloorComments(p.resourceType, p.resourceID, rootID, "", commentFloorPageSize)
	if code != _struct.Success {
		notifyCommentError(model.T(MsgCommentLoadFailed), code, "")
		return
	}
	p.replies[rootID] = page.Comments
	p.floorMore[rootID] = page.More
	p.floorCursor[rootID] = page.Cursor
	p.expanded[rootID] = true
}

func (p *CommentListPage) moreFloor(rootID int64) {
	if !p.floorMore[rootID] {
		return
	}
	page, code := ne.FetchFloorComments(p.resourceType, p.resourceID, rootID, p.floorCursor[rootID], commentFloorPageSize)
	if code != _struct.Success {
		notifyCommentError(model.T(MsgCommentLoadFailed), code, "")
		return
	}
	p.replies[rootID] = mergeComments(p.replies[rootID], page.Comments)
	p.floorMore[rootID] = page.More
	p.floorCursor[rootID] = page.Cursor
	if page.Cursor == "" {
		p.floorMore[rootID] = false
	}
}

// refreshAfterReply 在发表评论 / 回复成功后刷新列表；RootID 为 0 时重拉第一页。
func (p *CommentListPage) refreshAfterReply(target CommentTarget) {
	if target.RootID == 0 {
		p.reload()
		if target.ReplyTo != nil {
			p.selectComment(target.ReplyTo.Id)
		}
		return
	}

	p.expanded[target.RootID] = true
	for i := range p.comments {
		if p.comments[i].Id == target.RootID {
			p.comments[i].ReplyCount++
			break
		}
	}
	page, code := ne.FetchFloorComments(p.resourceType, p.resourceID, target.RootID, "", commentFloorPageSize)
	if code == _struct.Success {
		p.replies[target.RootID] = page.Comments
		p.floorMore[target.RootID] = page.More
		p.floorCursor[target.RootID] = page.Cursor
	}
	p.rebuildRows()
	if target.ReplyTo == nil || !p.selectComment(target.ReplyTo.Id) {
		p.selectControlRow(target.RootID)
	}
}

func (p *CommentListPage) likeComment(c structs.Comment, like bool) model.Page {
	if _struct.CheckUserInfo(p.netease.user) == _struct.NeedLogin {
		page, _ := p.netease.ToLoginPage(func() model.Page {
			p.likeComment(c, like)
			return p
		})
		return page
	}

	loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
	loading.DisplayNotOnlyOnMain()
	loading.Start()
	code, msg := ne.LikeComment(p.resourceType, p.resourceID, c.Id, like)
	loading.Complete()
	if code != _struct.Success {
		notifyCommentError(model.T(MsgCommentLikeFailed), code, msg)
		return nil
	}
	p.applyLike(c.Id, like)
	return nil
}

func (p *CommentListPage) applyLike(id int64, like bool) {
	update := func(c *structs.Comment) {
		if c.Id != id || c.Liked == like {
			return
		}
		c.Liked = like
		if like {
			c.LikedCount++
		} else if c.LikedCount > 0 {
			c.LikedCount--
		}
	}
	for i := range p.comments {
		update(&p.comments[i])
	}
	for rootID, replies := range p.replies {
		for i := range replies {
			update(&replies[i])
		}
		p.replies[rootID] = replies
	}
	p.rebuildRows()
	p.clampSelection()
}

func (p *CommentListPage) copyComment(c structs.Comment) {
	if err := clipboard.Write(c.Content); err != nil {
		notifyCommentToast(model.T(MsgCommentCopyFailed), err.Error(), notify.ToastError)
		return
	}
	notifyCommentToast(model.T(MsgCommentCopySuccess), "", notify.ToastSuccess)
}

func (p *CommentListPage) confirmDelete(c structs.Comment) {
	showConfirmPopup(p.netease.App, model.T(MsgCommentDeleteTitle), model.T(MsgCommentDeleteConfirm), func() {
		loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
		loading.DisplayNotOnlyOnMain()
		loading.Start()
		code, msg := ne.DeleteComment(p.resourceType, p.resourceID, c.Id)
		loading.Complete()
		if code != _struct.Success {
			notifyCommentError(model.T(MsgCommentDeleteFailed), code, msg)
		} else {
			p.removeComment(c.Id)
			notifyCommentToast(model.T(MsgCommentDeleteSuccess), "", notify.ToastSuccess)
		}
		p.netease.Rerender(false)
	})
}

func (p *CommentListPage) removeComment(id int64) {
	for i := range p.comments {
		if p.comments[i].Id == id {
			p.comments = append(p.comments[:i], p.comments[i+1:]...)
			p.rebuildRows()
			p.clampSelection()
			return
		}
	}
	for rootID, replies := range p.replies {
		for i := range replies {
			if replies[i].Id != id {
				continue
			}
			p.replies[rootID] = append(replies[:i], replies[i+1:]...)
			for j := range p.comments {
				if p.comments[j].Id == rootID && p.comments[j].ReplyCount > 0 {
					p.comments[j].ReplyCount--
					break
				}
			}
			p.rebuildRows()
			p.clampSelection()
			return
		}
	}
}

func (p *CommentListPage) isOwnComment(c structs.Comment) bool {
	return p.netease != nil && p.netease.user != nil && p.netease.user.UserId != 0 && c.User.UserId == p.netease.user.UserId
}

func (p *CommentListPage) rowAt(y int) int {
	for i := p.scrollOffset; i < len(p.rowH); i++ {
		if p.rowH[i] <= 0 {
			continue
		}
		if y >= p.rowY[i] && y < p.rowY[i]+p.rowH[i] {
			return i
		}
	}
	return -1
}

func (p *CommentListPage) setLikeHit(i, startX, width int) {
	row := p.rows[i]
	if row.kind != rowComment && row.kind != rowReply {
		return
	}
	available := max(0, width-lipgloss.Width(ansi.Truncate(pageSymbolPrefix(symbol.SelectionBar), width, "")))
	right := commentLikesPlain(row.comment)
	if row.kind == rowReply {
		available = max(0, available-lipgloss.Width(commentTreeConnector(symbol.TreeBranch)))
		if t := commentTimeText(row.comment.Time); t != "" {
			right += commentSeparator() + t
		}
	}
	rightWidth := lipgloss.Width(ansi.Truncate(right, available, ""))
	likesWidth := lipgloss.Width(ansi.Truncate(commentLikesPlain(row.comment), rightWidth, ""))
	p.likeX0[i] = startX + width - rightWidth
	p.likeX1[i] = p.likeX0[i] + likesWidth
}

func (p *CommentListPage) likeRowAt(x, y int) (int, bool) {
	row := p.rowAt(y)
	if row < 0 || row >= len(p.likeX0) || y != p.rowY[row] {
		return 0, false
	}
	if p.likeX1[row] <= p.likeX0[row] {
		return 0, false
	}
	if x >= p.likeX0[row] && x < p.likeX1[row] {
		return row, true
	}
	return 0, false
}

func (p *CommentListPage) View(a *model.App) string {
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

	if configs.AppConfig.Theme.ShowTitle {
		write(pageTitleView(a, main, &top))
	} else {
		write("\n")
		top++
	}

	startX, contentWidth := commentContentLayout(a)

	// 以实际已写行数为基准定位标题，避免 top 状态栏多行时与 lineCount 不一致。
	rowTop := lineCount
	write(pageMenuTitleViewWithBackAtRow(a, main, &rowTop, p.menuTitle, p.backHovered, startX, commentTitleTargetRow(rowTop)))
	lineCount = rowTop
	p.backBtnRowY = rowTop
	p.backBtnStartX = pageBackButtonStart(a.WindowWidth(), startX)
	write("\n\n")

	pad := ""
	if startX > 0 {
		pad = style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX))
	}
	p.listWidth = contentWidth

	write(pad)
	write(style.CurrentStyleSet().Muted.Render(truncateDisplay(p.summaryText(), p.listWidth)))
	write("\n\n")

	p.viewportHeight = max(2, a.WindowHeight()-lineCount-1)
	// 翻页请求期间为底部状态行预留一行，保证加载提示始终可见。
	contentHeight := p.viewportHeight
	if p.loadingMore && contentHeight > 1 {
		contentHeight--
	}

	// 内容超出视口时右侧留出一列绘制滚动条；沿用上一帧的布局宽度，
	// 避免在“刚好放得下”的边界上每帧反复按两种宽度重排。
	rowWidth := p.listWidth
	if p.scrollable && rowWidth > 1 {
		rowWidth--
	}
	p.ensureRowLines(rowWidth)
	total := p.rowLinesHeight()
	if total > contentHeight {
		if !p.scrollable && rowWidth == p.listWidth && rowWidth > 1 {
			rowWidth--
			p.ensureRowLines(rowWidth)
			total = p.rowLinesHeight()
		}
		p.scrollable = total > contentHeight
	} else if p.scrollable && rowWidth < p.listWidth {
		rowWidth = p.listWidth
		p.ensureRowLines(rowWidth)
		total = p.rowLinesHeight()
		p.scrollable = total > contentHeight
		if p.scrollable && rowWidth > 1 {
			rowWidth--
			p.ensureRowLines(rowWidth)
			total = p.rowLinesHeight()
			p.scrollable = total > contentHeight
		}
	}

	if p.selected != p.lastSelected {
		p.ensureVisible(contentHeight)
		p.lastSelected = p.selected
	}
	p.clampScrollOffset(contentHeight)
	p.rowY = make([]int, len(p.rows))
	p.rowH = make([]int, len(p.rows))
	p.likeX0 = make([]int, len(p.rows))
	p.likeX1 = make([]int, len(p.rows))

	var scrollbar []string
	p.scrollbarX, p.scrollbarH = -1, 0
	if p.scrollable {
		var thumbTop, thumbHeight int
		scrollbar, thumbTop, thumbHeight = commentScrollbar(total, contentHeight, p.rowLinesAbove(p.scrollOffset))
		// 滚动条放在阅读列右侧一列，留出与正文的间隔；终端过窄时贴紧窗口右缘。
		p.scrollbarX = min(startX+rowWidth+1, a.WindowWidth()-1)
		p.scrollbarTop = lineCount
		p.scrollbarH = len(scrollbar)
		p.scrollbarThumbTop = thumbTop
		p.scrollbarThumbH = thumbHeight
	}

	used := 0
	writeContentLine := func(line string) {
		write(pad)
		write(line)
		if scrollbar != nil && used < len(scrollbar) {
			write(strings.Repeat(" ", max(0, p.scrollbarX-startX-lipgloss.Width(line))))
			write(scrollbar[used])
		}
		write("\n")
		used++
	}

	for i := p.scrollOffset; i < len(p.rows); i++ {
		if used >= contentHeight {
			break
		}
		lines := p.rowLines[i]
		height := len(lines)
		if height == 0 {
			continue
		}
		if used > 0 && used+height > contentHeight {
			break
		}
		p.rowY[i] = lineCount
		p.setLikeHit(i, startX, rowWidth)
		for _, line := range lines {
			if used >= contentHeight {
				break
			}
			writeContentLine(line)
			p.rowH[i]++
		}
	}

	if p.loadingMore && used < p.viewportHeight {
		write(pad)
		write(style.CurrentStyleSet().Muted.Render(truncateDisplay("  "+model.T(model.MsgLoading), p.listWidth)))
		write("\n")
		used++
	}

	if len(p.comments) == 0 && used < p.viewportHeight {
		text := model.T(MsgCommentEmpty)
		if p.loadErr != "" {
			text = p.loadErr
		}
		write(pad)
		write(style.CurrentStyleSet().Muted.Render("    " + truncateDisplay(text, max(1, p.listWidth-4))))
		write("\n")
		used++
	}
	for used < p.viewportHeight {
		writeContentLine("")
	}

	write(pad)
	write(style.CurrentStyleSet().Muted.Render(truncateDisplay(model.T(MsgCommentListHint), p.listWidth)))

	// 输出行数必须严格等于终端高度：foxful renderer 在内容超出行数时会裁掉首行，
	// 并与上一帧的行号缓存错位，导致切页后残留旧内容、鼠标命中偏移一行。
	// Keep all list text at normal weight, including theme and Markdown styles.
	screen := uv.NewScreenBuffer(a.WindowWidth(), a.WindowHeight())
	screen.Method = ansi.GraphemeWidth
	uv.NewStyledString(finishCustomPageView(&builder, a)).Draw(screen, screen.Bounds())
	for _, line := range screen.Lines {
		for i := range line {
			line[i].Style.Attrs &^= uv.AttrBold
		}
	}
	return ansi.ResetStyle + screen.Render()
}

func (p *CommentListPage) ensureRowLines(width int) {
	width = max(1, width)
	sig := commentRowLinesSig{
		width:    width,
		selected: p.selected,
		hovered:  p.hovered,
		rowsGen:  p.rowsGen,
		styleGen: style.StyleGeneration(),
	}
	if p.rowLines == nil || sig != p.rowLinesSig {
		p.rowLines = make([][]string, len(p.rows))
		for i := range p.rows {
			p.rowLines[i] = p.buildRowLines(i, width)
		}
		p.rowLinesSig = sig
	}
}

func (p *CommentListPage) rowLinesHeight() int {
	total := 0
	for _, lines := range p.rowLines {
		total += len(lines)
	}
	return total
}

func (p *CommentListPage) rowLinesAbove(row int) int {
	total := 0
	for i := 0; i < row && i < len(p.rowLines); i++ {
		total += len(p.rowLines[i])
	}
	return total
}

// commentScrollbar 生成可视区每一行的滚动条字符及滑块位置；内容放得下时返回 nil。
func commentScrollbar(total, viewport, offset int) (lines []string, thumbTop, thumbHeight int) {
	if viewport <= 0 || total <= viewport {
		return nil, 0, 0
	}
	ss := style.CurrentStyleSet()
	track := ss.Popup.ScrollTrack.UnsetBackground().Render(symbol.Get(symbol.ScrollTrack))
	thumb := ss.Popup.ScrollThumb.UnsetBackground().Render(symbol.Get(symbol.ScrollThumb))
	thumbHeight = min(max(1, viewport*viewport/total), viewport)
	if maxTop := viewport - thumbHeight; maxTop > 0 {
		thumbTop = min(max(offset*maxTop/(total-viewport), 0), maxTop)
	}
	lines = make([]string, viewport)
	for i := range lines {
		if i >= thumbTop && i < thumbTop+thumbHeight {
			lines[i] = thumb
		} else {
			lines[i] = track
		}
	}
	return lines, thumbTop, thumbHeight
}

// commentScrollbarOffset 将滚动条上的目标行换算为内容滚动偏移。
func commentScrollbarOffset(relY, grab, height, thumbHeight, maxOffset int) int {
	if maxOffset <= 0 || height <= 0 {
		return 0
	}
	maxTop := height - thumbHeight
	if maxTop <= 0 {
		return 0
	}
	top := min(max(relY-grab, 0), maxTop)
	return (top*maxOffset + maxTop/2) / maxTop
}

// rowAtLine 返回覆盖指定内容行的行索引，用于把滚动条位置映射回行滚动偏移。
func (p *CommentListPage) rowAtLine(line int) int {
	if len(p.rowLines) == 0 {
		return 0
	}
	line = max(0, line)
	cum := 0
	for i, lines := range p.rowLines {
		if line < cum+len(lines) {
			return i
		}
		cum += len(lines)
	}
	return len(p.rowLines) - 1
}

func (p *CommentListPage) inScrollbar(x, y int) bool {
	return p.scrollbarH > 0 && p.scrollbarX >= 0 &&
		x == p.scrollbarX && y >= p.scrollbarTop && y < p.scrollbarTop+p.scrollbarH
}

func (p *CommentListPage) inScrollbarThumb(x, y int) bool {
	if !p.inScrollbar(x, y) {
		return false
	}
	top := p.scrollbarTop + p.scrollbarThumbTop
	return y >= top && y < top+p.scrollbarThumbH
}

// dragScrollbarTo 将滑块移动到屏幕行 y，并同步列表滚动位置。
func (p *CommentListPage) dragScrollbarTo(y int) {
	maxOffset := max(0, p.rowLinesHeight()-p.scrollbarH)
	line := commentScrollbarOffset(y-p.scrollbarTop, p.scrollbarGrab, p.scrollbarH, p.scrollbarThumbH, maxOffset)
	p.scrollOffset = p.rowAtLine(line)
	p.clampScrollOffset(p.contentViewportHeight())
}

func (p *CommentListPage) summaryText() string {
	text := model.Tf(MsgCommentSortSummary, commentSortName(p.sort))
	if p.total > 0 {
		text += commentSeparator() + model.Tf(MsgCommentTotal, p.total)
	}
	return text
}

func commentSeparator() string {
	if separator := symbol.Get(symbol.Separator); separator != "" {
		return " " + separator + " "
	}
	return " "
}

func commentTreeConnector(key symbol.Key) string {
	return symbol.Get(key) + strings.Repeat(symbol.Get(symbol.Horizontal), 2) + " "
}

func (p *CommentListPage) buildRowLines(i, width int) []string {
	ss := style.CurrentStyleSet()
	row := p.rows[i]
	selected := i == p.selected
	if (row.kind == rowMoreReplies || row.kind == rowCollapse) && p.rootSelected(row.rootID) {
		selected = true
	}
	hovered := i == p.hovered && !selected
	marker := ansi.Truncate(pageSymbolPrefix(symbol.SelectionBar), max(0, width), "")
	bar := strings.Repeat(" ", lipgloss.Width(marker))
	switch {
	case selected:
		bar = ss.SelectedItem.UnsetBackground().Render(marker)
	case hovered:
		bar = ss.Muted.Render(marker)
	}
	// Partial redraws must not inherit text attributes from terminal output.
	bar = ansi.ResetStyle + bar
	spacer := ""

	switch row.kind {
	case rowPost:
		return []string{
			bar + themePrimaryStyle().Render(truncateDisplay(pageSymbolPrefix(symbol.Comment)+model.T(MsgCommentPostNew), max(0, width-lipgloss.Width(bar)))),
			spacer,
		}
	case rowComment:
		lines := p.commentBlock(row.comment, bar, width, ss)
		if row.comment.ReplyCount <= 0 {
			lines = append(lines, spacer)
		}
		return lines
	case rowReply:
		return []string{p.replyLine(row.comment, bar, width, ss)}
	case rowMoreReplies, rowCollapse:
		textStyle := ss.Subtitle
		if i == p.selected {
			textStyle = ss.SelectedItem.UnsetBackground()
		}
		lines := []string{p.controlLine(row, bar, width, textStyle), spacer}
		return lines
	}
	return nil
}

func (p *CommentListPage) rootSelected(rootID int64) bool {
	if p.selected < 0 || p.selected >= len(p.rows) {
		return false
	}
	row := p.rows[p.selected]
	return row.kind == rowComment && row.comment.Id == rootID
}

func (p *CommentListPage) controlLine(row commentRow, bar string, width int, textStyle lipgloss.Style) string {
	text := model.T(MsgCommentCollapseReplies)
	switch row.kind {
	case rowMoreReplies:
		if !p.expanded[row.rootID] {
			text = model.Tf(MsgCommentViewReplies, int(p.replyCount(row.rootID)))
		} else {
			text = model.T(MsgCommentViewMoreReplies)
		}
	}
	connector := style.CurrentStyleSet().Subtitle.Render(commentTreeConnector(symbol.TreeLast))
	return ansi.Truncate(bar+connector+textStyle.Render(truncateDisplay(text, max(0, width-lipgloss.Width(bar)-lipgloss.Width(connector)))), max(0, width), "")
}

func (p *CommentListPage) commentBlock(c structs.Comment, bar string, width int, ss style.StyleSet) []string {
	lines := []string{p.headerLine(c, bar, width, ss)}
	bodyWidth := max(1, width-lipgloss.Width(bar)-2)
	body, truncated := p.commentBody(c, bodyWidth)
	for _, line := range body {
		lines = append(lines, ansi.Truncate(bar+"  "+line, max(0, width), ""))
	}
	if truncated {
		lines = append(lines, ansi.Truncate(bar+"  "+ss.Muted.Render(model.T(MsgCommentPreviewMore)), max(0, width), ""))
	}
	return lines
}

func (p *CommentListPage) headerLine(c structs.Comment, bar string, width int, ss style.StyleSet) string {
	return bar + commentHeaderText(c, max(0, width-lipgloss.Width(bar)), ss)
}

func commentLikesPlain(c structs.Comment) string {
	return pageSymbolPrefix(symbol.Favorite) + fmt.Sprintf("%d", c.LikedCount)
}

// commentLikesStyled 在已点赞时用 liked 样式渲染心形，计数仍使用 base。
func commentLikesStyled(c structs.Comment, base, liked lipgloss.Style) string {
	heartStyle := base
	if c.Liked {
		heartStyle = liked
	}
	return heartStyle.Render(pageSymbolPrefix(symbol.Favorite)) + base.Render(fmt.Sprintf("%d", c.LikedCount))
}

// commentHeaderText 渲染「作者 · 时间 · IP · 回复上下文」并按宽度把点赞数右对齐。
func commentHeaderText(c structs.Comment, width int, ss style.StyleSet) string {
	author := commentFlat(c.User.Nickname)
	if author == "" {
		author = model.T(MsgCommentUnknownUser)
	}
	metaParts := make([]string, 0, 3)
	if t := commentTimeText(c.Time); t != "" {
		metaParts = append(metaParts, t)
	}
	if c.IpLocation != "" {
		metaParts = append(metaParts, commentFlat(c.IpLocation))
	}
	if name := commentFlat(c.ReplyToName()); name != "" {
		metaParts = append(metaParts, "回复 @"+name)
	}
	metaText := ""
	if len(metaParts) > 0 {
		separator := commentSeparator()
		metaText = separator + strings.Join(metaParts, separator)
	}
	rightText := commentLikesPlain(c)

	avail := max(0, width)
	rightWidth := lipgloss.Width(ansi.Truncate(rightText, avail, ""))
	leftBudget := max(0, avail-rightWidth-1)
	if lipgloss.Width(author) > leftBudget {
		author = truncateDisplay(author, leftBudget)
		metaText = ""
	} else if metaText != "" {
		metaBudget := leftBudget - lipgloss.Width(author)
		if metaBudget <= 0 {
			metaText = ""
		} else if lipgloss.Width(metaText) > metaBudget {
			metaText = truncateDisplay(metaText, metaBudget)
		}
	}
	leftWidth := lipgloss.Width(author) + lipgloss.Width(metaText)
	spaces := max(0, avail-leftWidth-rightWidth)

	underlineColor := ss.Muted.GetForeground()
	if _, noColor := underlineColor.(lipgloss.NoColor); noColor {
		underlineColor = nil
	}
	authorStyle := themePrimaryStyle().Underline(true)
	metaStyle := ss.Subtitle.Underline(true)
	gapStyle := lipgloss.NewStyle().Underline(true)
	rightStyle := ss.Muted.Underline(true)
	heartStyle := ss.Error.Underline(true)
	if underlineColor != nil {
		authorStyle = authorStyle.UnderlineColor(underlineColor)
		metaStyle = metaStyle.UnderlineColor(underlineColor)
		gapStyle = gapStyle.UnderlineColor(underlineColor)
		rightStyle = rightStyle.UnderlineColor(underlineColor)
		heartStyle = heartStyle.UnderlineColor(underlineColor)
	}

	return authorStyle.Render(author) +
		metaStyle.Render(metaText) +
		gapStyle.Render(strings.Repeat(" ", spaces)) +
		ansi.Truncate(commentLikesStyled(c, rightStyle, heartStyle), rightWidth, "")
}

// replyLine 将楼中楼回复压成单行：作者 回复 @xxx: 内容 … 点赞/时间。
func (p *CommentListPage) replyLine(c structs.Comment, bar string, width int, ss style.StyleSet) string {
	author := commentFlat(c.User.Nickname)
	if author == "" {
		author = model.T(MsgCommentUnknownUser)
	}
	content := commentFlat(c.Content)
	ctx := ":"
	if name := commentFlat(c.ReplyToName()); name != "" {
		ctx = " 回复 @" + name + ":"
	}

	rightPlain := commentLikesPlain(c)
	if t := commentTimeText(c.Time); t != "" {
		rightPlain += commentSeparator() + t
	}
	rightStyled := commentLikesStyled(c, ss.Muted, ss.Error)
	if t := commentTimeText(c.Time); t != "" {
		rightStyled += ss.Muted.Render(commentSeparator() + t)
	}

	connector := commentTreeConnector(symbol.TreeBranch)
	avail := max(0, width-lipgloss.Width(bar)-lipgloss.Width(connector))
	rightWidth := lipgloss.Width(ansi.Truncate(rightPlain, avail, ""))
	leftBudget := max(0, avail-rightWidth-2)

	fixedPlain := author + ctx + " "
	fixedWidth := lipgloss.Width(fixedPlain)
	var (
		left      string
		leftWidth int
	)
	if fixedWidth <= leftBudget {
		// 只截断正文，保留作者与“回复 @xxx”的样式。
		if contentBudget := leftBudget - fixedWidth; contentBudget > 0 {
			content = truncateDisplay(content, contentBudget)
		} else {
			content = ""
		}
		leftWidth = fixedWidth + lipgloss.Width(content)
		left = themePrimaryStyle().Render(author) +
			ss.Subtitle.Render(ctx) +
			" " + content
	} else {
		// 极端情况下作者/回复对象本身就超长：优先保留作者样式。
		ctxWidth := lipgloss.Width(ctx)
		if ctxWidth+1 < leftBudget {
			author = truncateDisplay(author, leftBudget-ctxWidth-1)
			leftWidth = lipgloss.Width(author) + ctxWidth
			left = themePrimaryStyle().Render(author) + ss.Subtitle.Render(ctx)
		} else {
			fixed := truncateDisplay(fixedPlain, leftBudget)
			leftWidth = lipgloss.Width(fixed)
			left = ss.MenuItem.Render(fixed)
		}
	}

	spaces := max(0, avail-leftWidth-rightWidth)
	return ansi.Truncate(bar+ss.Subtitle.Render(connector)+left+strings.Repeat(" ", spaces)+ansi.Truncate(rightStyled, rightWidth, ""), max(0, width), "")
}

func (p *CommentListPage) commentBody(c structs.Comment, width int) ([]string, bool) {
	key := commentBodyKey{id: c.Id, width: width}
	if entry, ok := p.bodyCache[key]; ok {
		return entry.lines, entry.truncated
	}
	lines, truncated := renderMarkdownLines(c.Content, width, commentPreviewLines)
	if p.bodyCache == nil {
		p.bodyCache = make(map[commentBodyKey]commentBodyEntry)
	}
	p.bodyCache[key] = commentBodyEntry{lines: lines, truncated: truncated}
	return lines, truncated
}

func (p *CommentListPage) replyCount(rootID int64) int64 {
	count := int64(len(p.replies[rootID]))
	for i := range p.comments {
		if p.comments[i].Id == rootID && p.comments[i].ReplyCount > count {
			count = p.comments[i].ReplyCount
		}
	}
	return count
}

func (p *CommentListPage) showActions(a *model.App, row int) {
	var (
		actions    []model.PopupAction
		content    string
		comment    structs.Comment
		hasComment bool
	)
	if row >= 0 {
		comment, hasComment = p.commentAt(row)
	}
	if hasComment {
		content = commentOneLine(comment.Content)
		actions = append(actions,
			model.PopupAction{ID: "detail", Label: model.T(MsgCommentActionDetail), Navigate: true},
			model.PopupAction{ID: "reply", Label: model.T(MsgCommentReply), Navigate: true},
		)
		if comment.Liked {
			actions = append(actions, model.PopupAction{ID: "unlike", Label: model.T(MsgCommentUnlike), Navigate: _struct.CheckUserInfo(p.netease.user) == _struct.NeedLogin})
		} else {
			actions = append(actions, model.PopupAction{ID: "like", Label: model.T(MsgCommentLike), Navigate: _struct.CheckUserInfo(p.netease.user) == _struct.NeedLogin})
		}
		actions = append(actions, model.PopupAction{ID: "copy", Label: model.T(MsgCommentCopy)})
		if p.isOwnComment(comment) {
			actions = append(actions, model.PopupAction{ID: "delete", Label: model.T(MsgCommentDelete)})
		}
	} else {
		content = p.summaryText()
		actions = append(actions,
			model.PopupAction{ID: "sort:99", Label: model.T(MsgCommentSortRecommend)},
			model.PopupAction{ID: "sort:2", Label: model.T(MsgCommentSortHot)},
			model.PopupAction{ID: "sort:3", Label: model.T(MsgCommentSortNewest)},
			model.PopupAction{ID: "refresh", Label: model.T(MsgCommentRefresh)},
		)
	}
	actions = append(actions, model.PopupAction{ID: "cancel", Label: model.T(model.MsgCancel), IsCancel: true})

	popup, err := model.NewPopup(model.PopupSpec{
		Title:   model.T(MsgCommentActionsTitle),
		Content: content,
		Actions: actions,
		OnResult: func(result model.PopupResult) {
			if result.Cause != model.PopupDismissAction {
				return
			}
			switch result.ActionID {
			case "detail":
				p.pendingPage = NewCommentDetailPage(p.netease, comment, p.resourceType, p.resourceID, p.resourceTitle, p)
			case "reply":
				p.pendingPage = openCommentInputPage(p.netease, p.replyTarget(comment), p)
			case "like":
				p.pendingPage = p.likeComment(comment, true)
			case "unlike":
				p.pendingPage = p.likeComment(comment, false)
			case "copy":
				p.copyComment(comment)
			case "delete":
				p.confirmDelete(comment)
			case "sort:99":
				p.changeSort(ne.CommentSortRecommend)
			case "sort:2":
				p.changeSort(ne.CommentSortHot)
			case "sort:3":
				p.changeSort(ne.CommentSortNewest)
			case "refresh":
				p.reloadWithLoading()
			}
			a.Rerender(false)
		},
	})
	if err == nil {
		a.ShowPopup(popup)
	}
}

func (p *CommentListPage) changeSort(sort ne.CommentSort) {
	p.sort = sort
	p.reloadWithLoading()
}

func commentSortName(sort ne.CommentSort) string {
	switch sort {
	case ne.CommentSortHot:
		return model.T(MsgCommentSortHot)
	case ne.CommentSortNewest:
		return model.T(MsgCommentSortNewest)
	default:
		return model.T(MsgCommentSortRecommend)
	}
}

// renderMarkdownLines 使用上游 MarkdownComponent（Glamour）排版评论正文，
// 输出不含任何终端样式（前景色/背景色/粗体/斜体）。
// maxLines > 0 时截断并返回 truncated=true；渲染失败时回退到纯文本折行。
func renderMarkdownLines(content string, width, maxLines int) ([]string, bool) {
	content = strings.TrimSpace(sanitizeCommentText(content))
	if content == "" {
		return nil, false
	}
	width = max(1, width)
	md := model.NewMarkdown(content, model.WithMarkdownWordWrap(width))
	out, err := md.RenderToString(width)
	if err != nil {
		lines := wrapCommentText(content, width)
		if maxLines > 0 && len(lines) > maxLines {
			return lines[:maxLines], true
		}
		return lines, false
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	lines = normalizeMarkdownLines(lines, width)
	if maxLines > 0 && len(lines) > maxLines {
		return lines[:maxLines], true
	}
	return lines, false
}

func normalizeMarkdownLines(lines []string, width int) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		// 评论正文直接输出纯文本，去掉 Glamour 生成的颜色、背景与粗斜体。
		line = ansi.Strip(line)
		// Glamour 在正文外加两格固定左边距，去掉以便与元信息对齐。
		line = strings.TrimPrefix(line, "  ")
		// Glamour 会把行尾补成空格，去掉后再按可见宽度处理。
		line = strings.TrimRight(line, " ")
		if line == "" {
			out = append(out, "")
			continue
		}
		// 兜底：超长不可折行 token 不能撑破固定阅读列。
		if lipgloss.Width(line) > width {
			line = truncateDisplay(line, width)
		}
		out = append(out, line)
	}
	return trimBlankLines(out)
}

func trimBlankLines(lines []string) []string {
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[start:end]
}

func mergeComments(dst, incoming []structs.Comment) []structs.Comment {
	seen := make(map[int64]struct{}, len(dst))
	for _, c := range dst {
		seen[c.Id] = struct{}{}
	}
	for _, c := range incoming {
		if _, ok := seen[c.Id]; ok {
			continue
		}
		seen[c.Id] = struct{}{}
		dst = append(dst, c)
	}
	return dst
}

// sanitizeCommentText 移除评论/昵称中的 ANSI 转义与不可见控制字符，
// 防止用户内容开启下划线、改色或破坏后续行渲染。
func sanitizeCommentText(content string) string {
	content = ansi.Strip(content)
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		default:
			return r
		}
	}, content)
}

func commentFlat(content string) string {
	content = strings.TrimSpace(sanitizeCommentText(content))
	content = strings.ReplaceAll(content, "\r\n", " ")
	content = strings.ReplaceAll(content, "\n", " ")
	content = strings.ReplaceAll(content, "\r", " ")
	return content
}

func commentOneLine(content string) string {
	content = commentFlat(content)
	return truncateDisplay(content, commentOneLineLimit)
}

func commentTimeText(ms int64) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	if t.Year() == time.Now().Year() {
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02")
}

func commentLoadErrorText(code _struct.ResCode) string {
	switch code {
	case _struct.NeedLogin:
		return model.T(MsgCommentNeedLogin)
	case _struct.TooManyRequests:
		return model.T(MsgCommentTooManyRequests)
	case _struct.NetworkError:
		return model.T(MsgCommentNetworkError)
	default:
		return model.T(MsgCommentLoadFailed)
	}
}

func commentActionErrorText(code _struct.ResCode, msg string) string {
	switch code {
	case _struct.Success:
		return ""
	case _struct.NeedLogin:
		return model.T(MsgCommentNeedLogin)
	case _struct.TooManyRequests:
		return model.T(MsgCommentTooManyRequests)
	case _struct.NetworkError:
		return model.T(MsgCommentNetworkError)
	}
	if msg != "" {
		return msg
	}
	return model.T(MsgCommentOperationFailed)
}

func notifyCommentError(title string, code _struct.ResCode, msg string) {
	notifyCommentToast(title, commentActionErrorText(code, msg), notify.ToastError)
}

func notifyCommentToast(title, text string, level notify.ToastLevel) {
	notify.Notify(notify.NotifyContent{
		Title:   title,
		Text:    text,
		Url:     types.AppGithubUrl,
		GroupId: types.GroupID,
		Level:   level,
	})
}

func truncateDisplay(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(text, width, ansi.Truncate(symbol.Get(symbol.Ellipsis), width, ""))
}
