package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const PageTypeCommentInput model.PageType = "comment_input"

const commentContentLimit = 140

// commentWheelCooldown 是评论页处理滚轮事件的最小间隔，用于丢弃高频连续滚动。
const commentWheelCooldown = 80 * time.Millisecond

type tickCommentMsg struct{}

func tickComment(duration time.Duration) tea.Cmd {
	return tea.Tick(duration, func(time.Time) tea.Msg {
		return tickCommentMsg{}
	})
}

// CommentTarget 描述一次评论输入的目标。
// ReplyTo 为 nil 表示发表新评论；RootID 为 0 表示回复顶层评论或新评论。
type CommentTarget struct {
	ResourceType ne.CommentResourceType
	ResourceID   int64
	ResourceName string
	ReplyTo      *structs.Comment
	RootID       int64
}

type CommentInputPage struct {
	netease   *Netease
	menuTitle *model.MenuItem
	input     textinput.Model
	submit    string
	tips      string
	target    CommentTarget
	origin    *CommentListPage

	inputRowY, inputStartX, inputEndX        int
	submitRowY, submitStartX, submitEndX     int
	backBtnRowY, backBtnStartX               int
	hoveredInput, hoveredSubmit, backHovered bool
	mousePointer                             string
}

func NewCommentInputPage(n *Netease, target CommentTarget, origin *CommentListPage) *CommentInputPage {
	input := textinput.New()
	input.Placeholder = model.T(MsgCommentInputPlaceholder)
	input.CharLimit = commentContentLimit
	input.SetStyles(themeInputStyles())
	themeFocusInput(&input)

	title := fmt.Sprintf(model.T(MsgCommentPageTitle), target.ResourceName)
	if target.ReplyTo != nil {
		name := target.ReplyTo.User.Nickname
		if name == "" {
			name = model.T(MsgCommentUnknownUser)
		}
		title = fmt.Sprintf(model.T(MsgCommentReplyPageTitle), name)
	}

	return &CommentInputPage{
		netease:   n,
		menuTitle: &model.MenuItem{Title: title, Subtitle: target.ResourceName},
		input:     input,
		submit:    themeButton(pageSubmitText(), false),
		target:    target,
		origin:    origin,
	}
}

func (p *CommentInputPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return true
}

func (p *CommentInputPage) Type() model.PageType {
	return PageTypeCommentInput
}

func (p *CommentInputPage) Msg() tea.Msg {
	return tickCommentMsg{}
}

func (p *CommentInputPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		p.backHovered = false
		p.hoveredInput = false
		p.hoveredSubmit = false
		return p, nil
	}
	if _, ok := msg.(tickCommentMsg); ok {
		return p, nil
	}

	if motion, ok := msg.(tea.MouseMotionMsg); ok {
		mouse := motion.Mouse()
		oldBack, oldInput, oldSubmit, oldPointer := p.backHovered, p.hoveredInput, p.hoveredSubmit, p.mousePointer

		bcChanged, bcOver := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
		p.backHovered = mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X)
		p.hoveredInput = mouse.Y == p.inputRowY && mouse.X >= p.inputStartX && mouse.X <= p.inputEndX
		p.hoveredSubmit = mouse.Y == p.submitRowY && mouse.X >= p.submitStartX && mouse.X <= p.submitEndX

		p.mousePointer = "default"
		if p.hoveredInput {
			p.mousePointer = "text"
		} else if p.backHovered || p.hoveredSubmit || bcOver {
			p.mousePointer = "pointer"
		}
		if p.backHovered != oldBack || p.hoveredInput != oldInput || p.hoveredSubmit != oldSubmit || p.mousePointer != oldPointer || bcChanged {
			return p, tea.Sequence(tickComment(time.Nanosecond), a.SetMousePointer(p.mousePointer))
		}
		return p.updateInput(msg)
	}

	if click, ok := msg.(tea.MouseClickMsg); ok {
		mouse := click.Mouse()
		if mouse.Button != tea.MouseLeft {
			return p.updateInput(msg)
		}
		if newPage := pageBreadcrumbClick(a, p.netease.MustMain(), mouse.X, mouse.Y); newPage != nil {
			p.tips = ""
			return newPage, p.netease.RerenderCmd(true)
		}
		if mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X) {
			p.tips = ""
			return p.backPage(), p.netease.RerenderCmd(true)
		}
		if mouse.Y == p.inputRowY && mouse.X >= p.inputStartX && mouse.X <= p.inputEndX {
			themeFocusInput(&p.input)
			setPageInputCursor(&p.input, mouse.X, p.inputStartX)
			return p, tickComment(time.Nanosecond)
		}
		if mouse.Y == p.submitRowY && mouse.X >= p.submitStartX && mouse.X <= p.submitEndX {
			return p.enterHandler()
		}
		return p.updateInput(msg)
	}

	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return p.updateInput(msg)
	}
	switch key.String() {
	case "esc":
		p.tips = ""
		return p.backPage(), p.netease.RerenderCmd(true)
	case "enter":
		return p.enterHandler()
	}
	return p.updateInput(msg)
}

func (p *CommentInputPage) View(a *model.App) string {
	refreshPageInput(&p.input, themeInputStyles())
	var (
		builder strings.Builder
		top     int
		main    = p.netease.MustMain()
	)

	lineCount := 0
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

	p.inputStartX = startX
	p.inputEndX = max(p.inputStartX, startX+contentWidth-1)
	if p.inputStartX > 0 {
		write(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", p.inputStartX)))
	}
	p.inputRowY = lineCount
	p.input.SetWidth(max(1, contentWidth-lipgloss.Width(p.input.Prompt)))
	write(themeInputView(p.input, p.hoveredInput))

	write("\n\n")
	if p.inputStartX > 0 {
		write(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", p.inputStartX)))
	}
	write(p.tips)
	write("\n\n")
	if p.inputStartX > 0 {
		write(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", p.inputStartX)))
	}

	p.submitRowY = lineCount
	p.submitStartX = p.inputStartX
	submitView := p.submit
	if p.hoveredSubmit {
		submitView = themeButtonHoverView(pageSubmitText(), true)
	}
	p.submitEndX = p.submitStartX + lipgloss.Width(submitView) - 1
	write(submitView)
	if spaceLen := contentWidth - lipgloss.Width(submitView); spaceLen > 0 {
		write(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", spaceLen)))
	}
	write("\n")

	return finishCustomPageView(&builder, a)
}

func (p *CommentInputPage) updateInput(msg tea.Msg) (model.Page, tea.Cmd) {
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return p, cmd
}

func (p *CommentInputPage) enterHandler() (model.Page, tea.Cmd) {
	content := strings.TrimSpace(p.input.Value())
	if content == "" {
		p.tips = themeErrorText(model.T(MsgCommentContentRequired))
		return p, nil
	}
	if utf8.RuneCountInString(content) > commentContentLimit {
		p.tips = themeErrorText(model.T(MsgCommentContentTooLong))
		return p, nil
	}

	loading := model.NewLoading(p.netease.MustMain(), p.menuTitle)
	loading.DisplayNotOnlyOnMain()
	loading.Start()
	defer loading.Complete()

	var (
		code _struct.ResCode
		msg  string
	)
	if p.target.ReplyTo == nil {
		code, msg = ne.PostComment(p.target.ResourceType, p.target.ResourceID, content)
	} else {
		code, msg = ne.ReplyComment(p.target.ResourceType, p.target.ResourceID, p.target.ReplyTo.Id, content)
	}
	if code != _struct.Success {
		p.tips = themeErrorText(commentActionErrorText(code, msg))
		return p, nil
	}

	if p.origin != nil {
		p.origin.refreshAfterReply(p.target)
	}

	title := model.T(MsgCommentPostSuccess)
	if p.target.ReplyTo != nil {
		title = model.T(MsgCommentReplySuccess)
	}
	notify.Notify(notify.NotifyContent{
		Title:   title,
		Url:     types.AppGithubUrl,
		GroupId: types.GroupID,
		Level:   notify.ToastSuccess,
	})
	return p.backPage(), p.netease.RerenderCmd(true)
}

func (p *CommentInputPage) backPage() model.Page {
	if p.origin != nil {
		return p.origin
	}
	return p.netease.MustMain()
}
