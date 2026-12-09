package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const PageTypeCommentDetail model.PageType = "comment_detail"

// CommentDetailPage 以多行、可滚动的方式展示一条评论的完整内容。
type CommentDetailPage struct {
	netease   *Netease
	menuTitle *model.MenuItem
	comment   structs.Comment
	back      model.Page

	resourceType ne.CommentResourceType
	resourceID   int64
	likeX0       int
	likeX1       int
	likeRowY     int

	contentLines   []string
	bodyWidth      int
	offset         int
	maxScroll      int
	viewportHeight int

	backBtnRowY   int
	backBtnStartX int
	backHovered   bool
	mousePointer  string
	lastWheelAt   time.Time

	scrollbarX        int
	scrollbarTop      int
	scrollbarH        int
	scrollbarThumbTop int
	scrollbarThumbH   int
	scrollbarDragging bool
	scrollbarGrab     int
}

func NewCommentDetailPage(n *Netease, comment structs.Comment, resourceType ne.CommentResourceType, resourceID int64, resourceName string, back model.Page) *CommentDetailPage {
	return &CommentDetailPage{
		netease: n,
		menuTitle: &model.MenuItem{
			Title:    model.T(MsgCommentDetailTitle),
			Subtitle: resourceName,
		},
		comment:      comment,
		back:         back,
		resourceType: resourceType,
		resourceID:   resourceID,
		scrollbarX:   -1,
	}
}

func (p *CommentDetailPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return false
}

func (p *CommentDetailPage) Type() model.PageType {
	return PageTypeCommentDetail
}

func (p *CommentDetailPage) Msg() tea.Msg {
	return nil
}

func (p *CommentDetailPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// 宽度变化后重新渲染 Markdown 正文，offset 在 View 中重新钳制。
		p.bodyWidth = 0
		p.backHovered = false
		return p, nil

	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		if p.scrollbarDragging {
			p.dragScrollbarTo(mouse.Y)
			return p, nil
		}
		oldHovered, oldPointer := p.backHovered, p.mousePointer
		bcChanged, bcOver := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
		p.backHovered = mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X)
		p.mousePointer = "default"
		if p.backHovered || bcOver || p.likeHit(mouse.X, mouse.Y) || p.inScrollbar(mouse.X, mouse.Y) {
			p.mousePointer = "pointer"
		}
		if p.backHovered != oldHovered || p.mousePointer != oldPointer || bcChanged {
			return p, a.SetMousePointer(p.mousePointer)
		}
	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return p, nil
		}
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
			return p.backPage(), p.netease.RerenderCmd(true)
		}
		if p.likeHit(mouse.X, mouse.Y) {
			if page := p.toggleLike(); page != nil {
				return page, p.netease.RerenderCmd(true)
			}
			return p, p.netease.RerenderCmd(true)
		}
	case tea.MouseWheelMsg:
		if !p.lastWheelAt.IsZero() && time.Since(p.lastWheelAt) < commentWheelCooldown {
			return p, nil
		}
		mouse := msg.Mouse()
		switch mouse.Button {
		case tea.MouseWheelDown:
			p.scroll(3)
		case tea.MouseWheelUp:
			p.scroll(-3)
		}
		p.lastWheelAt = time.Now()
	case tea.MouseReleaseMsg:
		p.scrollbarDragging = false
		return p, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "b":
			return p.backPage(), p.netease.RerenderCmd(true)
		case "j", "down":
			p.scroll(1)
		case "k", "up":
			p.scroll(-1)
		case "pgdown", "ctrl+f":
			p.scroll(p.viewportHeight)
		case "pgup", "ctrl+b":
			p.scroll(-p.viewportHeight)
		case "g", "home":
			p.offset = 0
		case "G", "end":
			p.offset = p.maxScroll
		}
	}
	return p, nil
}

func (p *CommentDetailPage) View(a *model.App) string {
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
	width := contentWidth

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

	write(pad)
	p.likeRowY = lineCount
	write(p.headerText(width))
	write("\n\n")
	likesWidth := lipgloss.Width(ansi.Truncate(commentLikesPlain(p.comment), width, ""))
	p.likeX0 = startX + width - likesWidth
	p.likeX1 = p.likeX0 + likesWidth

	// 预留一行给 finishCustomPageView 的收尾，避免长内容把标题顶出屏幕。
	p.viewportHeight = max(1, a.WindowHeight()-lineCount-1)

	// 内容滚动时在阅读列右侧留出一列绘制滚动条；沿用上一帧的正文宽度，
	// 避免在“刚好放得下”的边界上每帧反复按两种宽度重排。
	bodyWidth := width
	if width > 1 && p.bodyWidth == width-1 {
		bodyWidth = width - 1
	}
	p.ensureBody(bodyWidth)
	scrollable := len(p.contentLines) > p.viewportHeight && width > 1
	if scrollable && bodyWidth == width {
		bodyWidth = width - 1
		p.ensureBody(bodyWidth)
	} else if !scrollable && bodyWidth == width-1 {
		bodyWidth = width
		p.ensureBody(bodyWidth)
		scrollable = len(p.contentLines) > p.viewportHeight && width > 1
		if scrollable {
			bodyWidth = width - 1
			p.ensureBody(bodyWidth)
		}
	}

	p.maxScroll = max(0, len(p.contentLines)-p.viewportHeight)
	if p.offset > p.maxScroll {
		p.offset = p.maxScroll
	}
	if p.offset < 0 {
		p.offset = 0
	}

	var scrollbar []string
	p.scrollbarX, p.scrollbarH = -1, 0
	if scrollable {
		var thumbTop, thumbHeight int
		scrollbar, thumbTop, thumbHeight = commentScrollbar(len(p.contentLines), p.viewportHeight, p.offset)
		// 滚动条放在阅读列右侧一列，留出与正文的间隔；终端过窄时贴紧窗口右缘。
		p.scrollbarX = min(startX+bodyWidth+1, a.WindowWidth()-1)
		p.scrollbarTop = lineCount
		p.scrollbarH = len(scrollbar)
		p.scrollbarThumbTop = thumbTop
		p.scrollbarThumbH = thumbHeight
	}

	end := min(len(p.contentLines), p.offset+p.viewportHeight)
	for i, line := range p.contentLines[p.offset:end] {
		write(pad)
		write(line)
		if scrollbar != nil {
			write(strings.Repeat(" ", max(0, p.scrollbarX-startX-lipgloss.Width(line))))
			write(scrollbar[i])
		}
		write("\n")
	}

	return finishCustomPageView(&builder, a)
}

func (p *CommentDetailPage) likeHit(x, y int) bool {
	return y == p.likeRowY && p.likeX1 > p.likeX0 && x >= p.likeX0 && x < p.likeX1
}

func (p *CommentDetailPage) toggleLike() model.Page {
	like := !p.comment.Liked
	if _struct.CheckUserInfo(p.netease.user) == _struct.NeedLogin {
		page, _ := p.netease.ToLoginPage(func() model.Page {
			p.toggleLike()
			return p
		})
		return page
	}

	loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
	loading.DisplayNotOnlyOnMain()
	loading.Start()
	code, msg := ne.LikeComment(p.resourceType, p.resourceID, p.comment.Id, like)
	loading.Complete()
	if code != _struct.Success {
		notifyCommentError(model.T(MsgCommentLikeFailed), code, msg)
		return nil
	}
	p.comment.Liked = like
	if like {
		p.comment.LikedCount++
	} else if p.comment.LikedCount > 0 {
		p.comment.LikedCount--
	}
	return nil
}

func (p *CommentDetailPage) backPage() model.Page {
	if p.back != nil {
		return p.back
	}
	return p.netease.MustMain()
}

func (p *CommentDetailPage) headerText(width int) string {
	return commentHeaderText(p.comment, width, style.CurrentStyleSet())
}

func (p *CommentDetailPage) ensureBody(width int) {
	if p.bodyWidth == width && p.contentLines != nil {
		return
	}
	p.contentLines, _ = renderMarkdownLines(p.comment.Content, width, 0)
	if len(p.contentLines) == 0 {
		p.contentLines = []string{model.T(MsgCommentDetailEmpty)}
	}
	p.bodyWidth = width
}

func (p *CommentDetailPage) inScrollbar(x, y int) bool {
	return p.scrollbarH > 0 && p.scrollbarX >= 0 &&
		x == p.scrollbarX && y >= p.scrollbarTop && y < p.scrollbarTop+p.scrollbarH
}

func (p *CommentDetailPage) inScrollbarThumb(x, y int) bool {
	if !p.inScrollbar(x, y) {
		return false
	}
	top := p.scrollbarTop + p.scrollbarThumbTop
	return y >= top && y < top+p.scrollbarThumbH
}

// dragScrollbarTo 将滑块移动到屏幕行 y，并同步正文滚动位置。
func (p *CommentDetailPage) dragScrollbarTo(y int) {
	offset := commentScrollbarOffset(y-p.scrollbarTop, p.scrollbarGrab, p.scrollbarH, p.scrollbarThumbH, p.maxScroll)
	p.offset = min(max(offset, 0), p.maxScroll)
}

func (p *CommentDetailPage) scroll(delta int) {
	p.offset = min(max(p.offset+delta, 0), p.maxScroll)
}

// wrapCommentText 按终端显示宽度折行，保留原有换行；CJK 字符按双宽计算。
func wrapCommentText(text string, width int) []string {
	if width <= 0 {
		width = 1
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\t", "    ")

	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		if raw == "" {
			lines = append(lines, "")
			continue
		}
		var (
			builder strings.Builder
			lineW   int
		)
		graphemes := uniseg.NewGraphemes(raw)
		for graphemes.Next() {
			cluster := graphemes.Str()
			clusterWidth := lipgloss.Width(cluster)
			if lineW > 0 && lineW+clusterWidth > width {
				lines = append(lines, builder.String())
				builder.Reset()
				lineW = 0
			}
			builder.WriteString(cluster)
			lineW += clusterWidth
		}
		lines = append(lines, builder.String())
	}
	return lines
}
