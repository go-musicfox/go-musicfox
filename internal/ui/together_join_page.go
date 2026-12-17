package ui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const PageTypeTogetherJoin model.PageType = "together_join"

type TogetherJoinPage struct {
	netease   *Netease
	menuTitle *model.MenuItem
	input     textinput.Model
	tips      string
	history   *togetherpkg.RoomRecord
	userID    int64
}

func NewTogetherJoinPage(n *Netease) *TogetherJoinPage {
	input := textinput.New()
	input.Placeholder = model.T(MsgTogetherJoinHint)
	input.CharLimit = 512
	input.SetStyles(pageInputStyles())
	focusPageInput(&input)
	return &TogetherJoinPage{
		netease:   n,
		menuTitle: &model.MenuItem{Title: model.T(MsgTogetherJoinPage)},
		input:     input,
	}
}

func (p *TogetherJoinPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool { return true }

func (p *TogetherJoinPage) Type() model.PageType { return PageTypeTogetherJoin }

func (p *TogetherJoinPage) Msg() tea.Msg { return nil }

func (p *TogetherJoinPage) Update(msg tea.Msg, _ *model.App) (model.Page, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		p.input, _ = p.input.Update(msg)
		return p, nil
	}
	switch key.String() {
	case "esc":
		return p.netease.MustMain(), p.netease.RerenderCmd(true)
	case "enter":
		return p.submit()
	default:
		p.input, _ = p.input.Update(msg)
		return p, nil
	}
}

func (p *TogetherJoinPage) submit() (model.Page, tea.Cmd) {
	invite, ok := togetherpkg.ParseInvite(p.input.Value())
	if ok && invite.Short {
		invite, ok = togetherpkg.ResolveShortInvite(invite.URL)
	}
	if !ok {
		p.tips = style.FG(model.T(MsgTogetherInvalidInput), lipgloss.BrightRed)
		return p, nil
	}
	if p.history != nil {
		if p.userID != p.netease.userID() {
			p.tips = model.T(MsgTogetherNeedLogin)
			return p, nil
		}
		if err := p.netease.together.JoinHistory(context.Background(), *p.history, invite, p.userID); err != nil {
			p.tips = style.FG(historyActionError(err), lipgloss.BrightRed)
			return p, nil
		}
	} else if code := p.netease.together.Join(invite, p.netease.userID()); code != _struct.Success {
		message := model.T(MsgTogetherJoinFailed)
		if code == togetherpkg.RoomUnavailable {
			message = model.T(MsgTogetherRoomUnavailable)
		}
		p.tips = style.FG(message, lipgloss.BrightRed)
		return p, nil
	}
	notifyTogether(MsgTogetherJoinOK, notify.ToastSuccess)
	p.input.SetValue("")
	return p.netease.openTogetherRoom()
}

func (p *TogetherJoinPage) View(a *model.App) string {
	refreshPageInput(&p.input, pageInputStyles())
	var (
		builder strings.Builder
		top     int
		main    = p.netease.MustMain()
	)
	if configs.AppConfig.Theme.ShowTitle {
		builder.WriteString(pageTitleView(a, main, &top))
	} else {
		builder.WriteString("\n")
		top++
	}
	builder.WriteString(pageMenuTitleView(a, main, &top, p.menuTitle))
	builder.WriteString("\n\n")

	startX := max(0, main.MenuStartColumn())
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	p.input.SetWidth(max(1, a.WindowWidth()-startX-lipgloss.Width(p.input.Prompt)))
	builder.WriteString(pageInputView(p.input, true))
	builder.WriteString("\n\n")
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	builder.WriteString(p.tips)
	builder.WriteString("\n\n")
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	builder.WriteString(pageSubmitButton(true))
	builder.WriteString("\n")
	return finishCustomPageView(&builder, a)
}
