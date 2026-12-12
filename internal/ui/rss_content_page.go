package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

const PageTypeRSSContent model.PageType = "rss_content"

type rssContentStartMsg struct{}

type rssContentResultMsg struct {
	content string
	err     error
}

// RSSContentPage loads an episode transcript or chapter list before showing it
// in a scrollable Markdown popup.
type RSSContentPage struct {
	netease   *Netease
	menuTitle *model.MenuItem

	transcript     *structs.RSSTranscript
	chaptersURL    string
	simpleChapters []structs.RSSChapter

	loading bool
	tips    string

	backBtnRowY    int
	backBtnStartX  int
	backBtnHovered bool
	mousePointer   string
}

func NewRSSTranscriptPage(n *Netease, song structs.Song, transcript structs.RSSTranscript) *RSSContentPage {
	return &RSSContentPage{
		netease:      n,
		menuTitle:    &model.MenuItem{Title: model.T(MsgRSSTranscriptTitle), Subtitle: song.Name},
		transcript:   &transcript,
		mousePointer: "default",
	}
}

func NewRSSChaptersPage(n *Netease, song structs.Song, chaptersURL string, simple []structs.RSSChapter) *RSSContentPage {
	return &RSSContentPage{
		netease:        n,
		menuTitle:      &model.MenuItem{Title: model.T(MsgRSSChaptersTitle), Subtitle: song.Name},
		chaptersURL:    chaptersURL,
		simpleChapters: simple,
		mousePointer:   "default",
	}
}

func (p *RSSContentPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool { return false }

func (p *RSSContentPage) Type() model.PageType { return PageTypeRSSContent }

func (p *RSSContentPage) Msg() tea.Msg { return rssContentStartMsg{} }

func (p *RSSContentPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	switch msg := msg.(type) {
	case rssContentStartMsg:
		p.loading = true
		return p, p.loadCmd()
	case rssContentResultMsg:
		p.loading = false
		if msg.err != nil {
			p.tips = style.FG(model.T(MsgRSSContentFailed)+": "+msg.err.Error(), lipgloss.BrightRed)
			return p, nil
		}
		return p.showContent(a, msg.content)
	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		oldHover, oldPointer := p.backBtnHovered, p.mousePointer
		_, breadcrumbHovered := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
		p.backBtnHovered = mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X)
		p.mousePointer = "default"
		if p.backBtnHovered || breadcrumbHovered {
			p.mousePointer = "pointer"
		}
		if p.backBtnHovered != oldHover || p.mousePointer != oldPointer {
			return p, a.SetMousePointer(p.mousePointer)
		}
	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return p, nil
		}
		if newPage := pageBreadcrumbClick(a, p.netease.MustMain(), mouse.X, mouse.Y); newPage != nil {
			return newPage, p.netease.RerenderCmd(true)
		}
		if mouse.Y == p.backBtnRowY && pageBackButtonHit(a.WindowWidth(), p.backBtnStartX, mouse.X) {
			return p.netease.MustMain(), p.netease.RerenderCmd(true)
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "b":
			return p.netease.MustMain(), p.netease.RerenderCmd(true)
		}
	}
	return p, nil
}

func (p *RSSContentPage) loadCmd() tea.Cmd {
	client := rssClientFor(p.netease)
	transcript := p.transcript
	chaptersURL := p.chaptersURL
	simple := append([]structs.RSSChapter(nil), p.simpleChapters...)
	return func() tea.Msg {
		if transcript != nil {
			data, contentType, err := client.FetchResource(context.Background(), transcript.URL)
			if err != nil {
				return rssContentResultMsg{err: err}
			}
			content := rss.FormatTranscript(data, contentType, transcript.URL)
			if strings.TrimSpace(content) == "" {
				content = model.T(MsgRSSContentEmpty)
			}
			return rssContentResultMsg{content: content}
		}
		chapters := make([]rss.Chapter, 0, len(simple))
		for _, chapter := range simple {
			chapters = append(chapters, rss.Chapter{
				StartTime: chapter.StartTime,
				Title:     chapter.Title,
				URL:       chapter.URL,
				Image:     chapter.Image,
			})
		}
		if chaptersURL != "" {
			data, _, err := client.FetchResource(context.Background(), chaptersURL)
			if err == nil {
				parsed, parseErr := rss.ParseChapters(data)
				if parseErr == nil {
					chapters = parsed
				} else if len(chapters) == 0 {
					return rssContentResultMsg{err: parseErr}
				}
			} else if len(chapters) == 0 {
				return rssContentResultMsg{err: err}
			}
		}
		content := rss.FormatChaptersMarkdown(chapters)
		return rssContentResultMsg{content: content}
	}
}

func (p *RSSContentPage) showContent(a *model.App, content string) (model.Page, tea.Cmd) {
	maxWidth := max(30, a.WindowWidth()-4)
	maxHeight := max(8, a.WindowHeight()-2)
	popup, err := model.NewMarkdownPopup(model.MarkdownPopupSpec{
		Title:           p.menuTitle.String(),
		MarkdownContent: content,
		MaxWidth:        maxWidth,
		MaxHeight:       maxHeight,
	})
	if err != nil {
		p.tips = style.FG(model.T(MsgRSSContentFailed)+": "+err.Error(), lipgloss.BrightRed)
		return p, nil
	}
	a.ShowPopup(popup)
	return p.netease.MustMain(), p.netease.RerenderCmd(true)
}

func (p *RSSContentPage) View(a *model.App) string {
	var (
		builder strings.Builder
		top     int
		main    = p.netease.MustMain()
	)
	if configs.AppConfig != nil && configs.AppConfig.Theme.ShowTitle {
		builder.WriteString(pageTitleView(a, main, &top))
	} else {
		builder.WriteString("\n")
		top++
	}
	topBefore := top
	builder.WriteString(pageMenuTitleViewWithBack(a, main, &top, p.menuTitle, p.backBtnHovered))
	p.backBtnRowY = pageMenuTitleRow(a, main, topBefore) + 1
	p.backBtnStartX = pageBackButtonStart(a.WindowWidth(), main.MenuStartColumn())
	builder.WriteString("\n\n")
	if p.loading {
		builder.WriteString(style.CurrentStyleSet().Muted.Render(model.T(MsgRSSContentLoading)))
	} else {
		builder.WriteString(p.tips)
	}
	builder.WriteString("\n")
	return finishCustomPageView(&builder, a)
}
