package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const pageTypePodcastChapters model.PageType = "podcast_chapters"

type podcastChaptersTickMsg struct{}

type podcastChaptersLoadedMsg struct {
	page     *podcastChaptersPage
	chapters []structs.PodcastChapter
	code     _struct.ResCode
}

type podcastChaptersPage struct {
	netease *Netease
	song    structs.Song

	chapters            []structs.PodcastChapter
	loading, started    bool
	loadErr, tips       string
	selected, offset    int
	hovered             int
	backHovered         bool
	backRow, backX      int
	listTop, listHeight int
	listX, listWidth    int
	layoutValid         bool
}

// Defer entry so the loading frame precedes network work and cover cleanup.
func openPodcastChaptersPage(n *Netease, song structs.Song) model.Page {
	return NewOperation(n, func(n *Netease) model.Page {
		if n.coverRenderer != nil {
			n.coverRenderer.ClearDisplayed()
		}
		return newPodcastChaptersPage(n, song)
	}).ShowLoading().Execute()
}

func newPodcastChaptersPage(n *Netease, song structs.Song) *podcastChaptersPage {
	return &podcastChaptersPage{netease: n, song: song, loading: true, hovered: -1}
}

func (*podcastChaptersPage) Type() model.PageType               { return pageTypePodcastChapters }
func (*podcastChaptersPage) Msg() tea.Msg                       { return podcastChaptersTickMsg{} }
func (*podcastChaptersPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool { return false }

func (p *podcastChaptersPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	switch msg := msg.(type) {
	case podcastChaptersTickMsg:
		if p.started {
			return p, nil
		}
		p.started = true
		programID := p.song.DjRadioEpisodeId
		return p, func() tea.Msg {
			chapters, code := ne.FetchPodcastChapters(programID)
			return podcastChaptersLoadedMsg{page: p, chapters: chapters, code: code}
		}
	case podcastChaptersLoadedMsg:
		if msg.page != p {
			return p, nil
		}
		p.loading = false
		p.chapters = msg.chapters
		if msg.code != _struct.Success {
			p.chapters = nil
			p.loadErr = "章节加载失败，请返回后重试"
			if msg.code == _struct.NeedLogin {
				p.loadErr = "需要登录后查看章节，请返回并登录"
			} else if msg.code == _struct.NetworkError {
				p.loadErr = "网络异常，无法加载章节，请返回后重试"
			}
		}
	case tea.WindowSizeMsg:
		p.layoutValid = false
		p.backHovered, p.hovered = false, -1
		return p, a.SetMousePointer("default")
	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		_, breadcrumb := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
		p.backHovered = p.backHit(a, mouse.X, mouse.Y)
		p.hovered = p.chapterAt(mouse.X, mouse.Y)
		pointer := "default"
		if p.backHovered || breadcrumb || p.hovered >= 0 {
			pointer = "pointer"
		}
		return p, a.SetMousePointer(pointer)
	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return p, nil
		}
		if page := pageBreadcrumbClick(a, p.netease.MustMain(), mouse.X, mouse.Y); page != nil {
			return page, tea.Batch(a.SetMousePointer("default"), p.netease.RerenderCmd(true))
		}
		if p.backHit(a, mouse.X, mouse.Y) {
			return p.back(a)
		}
		if index := p.chapterAt(mouse.X, mouse.Y); index >= 0 {
			p.selected = index
			p.seekSelected()
		}
	case tea.MouseWheelMsg:
		switch msg.Mouse().Button {
		case tea.MouseWheelDown:
			p.offset += 3
		case tea.MouseWheelUp:
			p.offset -= 3
		}
		p.clampOffset()
		p.hovered = -1
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "b":
			return p.back(a)
		case "up", "k":
			p.move(-1)
		case "down", "j":
			p.move(1)
		case "pgup":
			p.move(-max(1, p.listHeight))
		case "pgdown":
			p.move(max(1, p.listHeight))
		case "home", "g":
			p.move(-len(p.chapters))
		case "end", "G":
			p.move(len(p.chapters))
		case "enter":
			p.seekSelected()
		}
	}
	return p, nil
}

func (p *podcastChaptersPage) back(a *model.App) (model.Page, tea.Cmd) {
	return p.netease.MustMain(), tea.Batch(a.SetMousePointer("default"), p.netease.RerenderCmd(true))
}

func (p *podcastChaptersPage) backHit(a *model.App, x, y int) bool {
	return p.layoutValid && y == p.backRow && pageBackButtonHit(a.WindowWidth(), p.backX, x)
}

func (p *podcastChaptersPage) chapterAt(x, y int) int {
	if !p.layoutValid || x < p.listX || x >= p.listX+p.listWidth || y < p.listTop || y >= p.listTop+p.listHeight {
		return -1
	}
	index := p.offset + y - p.listTop
	if index >= len(p.chapters) {
		return -1
	}
	return index
}

func (p *podcastChaptersPage) clampOffset() {
	p.offset = min(max(0, p.offset), max(0, len(p.chapters)-max(1, p.listHeight)))
}

func (p *podcastChaptersPage) move(delta int) {
	p.selected = min(max(0, p.selected+delta), max(0, len(p.chapters)-1))
	if p.selected < p.offset {
		p.offset = p.selected
	} else if p.selected >= p.offset+max(1, p.listHeight) {
		p.offset = p.selected - max(1, p.listHeight) + 1
	}
	p.clampOffset()
	p.hovered = -1
}

func (p *podcastChaptersPage) seekSelected() {
	if p.selected < 0 || p.selected >= len(p.chapters) {
		return
	}
	n := p.netease
	if n.localPlaybackLocked() {
		p.tips = "多人听歌房不支持本地章节定位"
		return
	}
	player := n.player
	if player == nil || player.Player == nil {
		p.tips = "请先播放该节目，再选择章节"
		return
	}
	// The loaded track, not merely the queue selection, must match this episode.
	music := player.CurMusic()
	if p.song.Id <= 0 || p.song.DjRadioEpisodeId <= 0 || music.Id != p.song.Id || music.DjRadioEpisodeId != p.song.DjRadioEpisodeId || (player.State() != types.Playing && player.State() != types.Paused) {
		p.tips = "请先播放该节目，再选择章节"
		return
	}
	chapter := p.chapters[p.selected]
	if music.Duration <= 0 {
		p.tips = "节目时长未知，暂不能定位章节"
		return
	}
	if chapter.Start < 0 || chapter.Start >= music.Duration {
		p.tips = "章节时间超出节目时长，无法定位"
		return
	}
	paused := player.State() == types.Paused
	player.Seek(chapter.Start)
	if paused {
		player.Resume()
		player.SyncPlayingInfo()
	}
	p.tips = "已定位到 " + podcastChapterTimeText(chapter.Start)
}

func podcastChapterTimeText(start time.Duration) string {
	seconds := int64(start / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func (p *podcastChaptersPage) View(a *model.App) string {
	width, height := a.WindowWidth(), a.WindowHeight()
	p.layoutValid = false
	if width <= 0 || height <= 0 {
		return ""
	}
	main := p.netease.MustMain()
	var builder strings.Builder
	top := 0
	if height >= 7 && configs.AppConfig.Theme.ShowTitle {
		builder.WriteString(pageTitleView(a, main, &top))
		top = strings.Count(builder.String(), "\n")
	}
	p.listX, p.listWidth = commentContentLayout(a)
	targetRow := min(top+1, max(top, height-5))
	builder.WriteString(pageMenuTitleViewWithBackAtRow(a, main, &top, &model.MenuItem{Title: "节目章节"}, p.backHovered, p.listX, targetRow))
	p.backRow, p.backX = top, pageBackButtonStart(width, p.listX)
	pad := strings.Repeat(" ", p.listX)
	writeLine := func(text string) {
		builder.WriteString("\n")
		builder.WriteString(pad)
		builder.WriteString(ansi.Truncate(text, p.listWidth, "…"))
	}
	p.listTop = top + 3
	p.listHeight = max(0, height-p.listTop-2)
	p.clampOffset()
	if top+1 < height {
		writeLine(style.CurrentStyleSet().Muted.Render(strings.Join(strings.Fields(commentFlat(p.song.Name)), " ")))
	}
	if top+2 < height {
		writeLine("")
	}
	ss := style.CurrentStyleSet()
	for row := range p.listHeight {
		index := p.offset + row
		line := ""
		if index < len(p.chapters) {
			chapter := p.chapters[index]
			line = podcastChapterTimeText(chapter.Start) + "  " + strings.Join(strings.Fields(commentFlat(chapter.Title)), " ")
			rowStyle := ss.MenuItem
			if index == p.hovered {
				rowStyle = ss.MenuItemHover
			} else if index == p.selected {
				rowStyle = ss.SelectedItem
			}
			// Seeking changes the current position; it is not navigation.
			line = rowStyle.Underline(false).Render(ansi.Truncate(line, p.listWidth, "…"))
		} else if row == 0 {
			line = "该节目暂无官方章节，按 Esc 返回"
			if p.loading {
				line = "正在加载官方章节…"
			} else if p.loadErr != "" {
				line = p.loadErr
			}
			line = ss.Muted.Render(line)
		}
		writeLine(line)
	}
	if height >= p.listTop+1 {
		writeLine(ss.Muted.Render(p.tips))
	}
	if height >= p.listTop+2 {
		hint := "↑/↓ 选择 · Enter / 单击定位 · 滚轮浏览 · Esc 返回"
		if len(p.chapters) > p.listHeight {
			hint = fmt.Sprintf("%d–%d / %d · %s", p.offset+1, min(p.offset+p.listHeight, len(p.chapters)), len(p.chapters), hint)
		}
		writeLine(ss.Muted.Render(hint))
	}
	p.layoutValid = true
	return finishCustomPageView(&builder, a)
}
