package ui

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const PageTypeRSSAdd model.PageType = "rss_add"

// RSSSubscriptionMenu lists stored custom feeds and the add entry.
type RSSSubscriptionMenu struct {
	baseMenu
	subs       []configs.RSSSubscription
	version    uint64
	refreshing map[string]bool
	menuKey    string
}

func NewRSSSubscriptionMenu(base baseMenu) *RSSSubscriptionMenu {
	return newRSSSubscriptionMenu(base, "rss_subscriptions")
}

// NewRSSPodcastCollectionMenu lists subscribed feeds from the user collection.
func NewRSSPodcastCollectionMenu(base baseMenu) *RSSSubscriptionMenu {
	return newRSSSubscriptionMenu(base, "rss_podcasts")
}

func newRSSSubscriptionMenu(base baseMenu, key string) *RSSSubscriptionMenu {
	return &RSSSubscriptionMenu{baseMenu: base, menuKey: key}
}

func (m *RSSSubscriptionMenu) GetMenuKey() string {
	return m.menuKey
}

func (m *RSSSubscriptionMenu) MenuViews() []model.MenuItem {
	if version := rssSubscriptionsVersion.Load(); version != m.version {
		m.subs = loadRSSSubscriptions()
		m.version = version
	}
	menus := make([]model.MenuItem, 0, len(m.subs)+1)
	for _, sub := range m.subs {
		subtitle := sub.URL
		if sub.EpisodeCount > 0 {
			subtitle = fmt.Sprintf(model.T(MsgRSSEpisodeCount), sub.EpisodeCount) + " · " + sub.URL
		}
		if m.refreshing[sub.URL] {
			subtitle += " · " + model.T(MsgRSSRefreshing)
		}
		title := sub.Title
		if title == "" {
			title = sub.URL
		}
		menus = append(menus, model.MenuItem{
			Title:    _struct.ReplaceSpecialStr(title),
			Subtitle: _struct.ReplaceSpecialStr(subtitle),
		})
	}
	menus = append(menus, model.MenuItem{Title: model.T(MsgRSSAdd), Subtitle: "RSS / Atom"})
	return menus
}

func (m *RSSSubscriptionMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		m.subs = loadRSSSubscriptions()
		m.version = rssSubscriptionsVersion.Load()
		m.refreshing = nil
		return true, nil
	}
}

func (m *RSSSubscriptionMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	if index != len(m.subs) {
		return nil, nil
	}
	return NewRSSAddPage(m.netease), a.RerenderCmd(true)
}

func (m *RSSSubscriptionMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.subs) {
		return nil
	}
	return NewRSSFeedMenu(m.baseMenu, m.subs[index])
}

func (m *RSSSubscriptionMenu) ContextMenuItems(_ *model.App, index int) []model.ContextMenuItem {
	if index < 0 || index >= len(m.subs) {
		return nil
	}
	sub := m.subs[index]
	return []model.ContextMenuItem{
		{ID: "rss:refresh", Label: model.T(MsgRSSRefreshAction), Disabled: m.refreshing[sub.URL]},
		{ID: "rss:delete", Label: model.T(MsgRSSDeleteAction), Disabled: m.refreshing[sub.URL]},
	}
}

func (m *RSSSubscriptionMenu) ContextMenuAction(a *model.App, index int, item model.ContextMenuItem) (model.Page, tea.Cmd) {
	if index < 0 || index >= len(m.subs) {
		return nil, nil
	}
	sub := m.subs[index]
	switch item.ID {
	case "rss:refresh":
		if m.refreshing[sub.URL] {
			return nil, nil
		}
		if m.refreshing == nil {
			m.refreshing = make(map[string]bool)
		}
		m.refreshing[sub.URL] = true
		if a.MustMain().CurMenu() == m {
			a.MustMain().RefreshMenuList()
		}
		return nil, refreshRSSSubscriptionCmd(m, sub)
	case "rss:delete":
		if m.refreshing[sub.URL] {
			return nil, nil
		}
		if err := removeRSSSubscription(sub.URL); err != nil {
			notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSDeleteAction), Text: err.Error(), Level: notify.ToastError})
			return nil, nil
		}
		m.subs = loadRSSSubscriptions()
		m.version = rssSubscriptionsVersion.Load()
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSDeleteSuccess), Text: sub.Title, Level: notify.ToastSuccess})
		a.MustMain().RefreshMenuList()
		return nil, a.RerenderCmd(true)
	}
	return nil, nil
}

func rssClientFor(n *Netease) *rss.Client {
	if n != nil && n.rssClient != nil {
		return n.rssClient
	}
	return rss.NewClient()
}

func fetchRSSSubscription(client *rss.Client, sub configs.RSSSubscription, force bool) (rss.Feed, configs.RSSSubscription, error) {
	feed, err := client.Fetch(context.Background(), sub.URL, rss.FetchOptions{
		ETag:         sub.ETag,
		LastModified: sub.LastModified,
		Force:        force,
	})
	if err != nil {
		return rss.Feed{}, sub, err
	}
	if feed.Title != "" {
		sub.Title = feed.Title
	}
	if sub.Title == "" {
		sub.Title = sub.URL
	}
	if feed.Link != "" {
		sub.Link = feed.Link
	}
	if feed.Image != "" {
		sub.Image = feed.Image
	}
	if feed.Description != "" {
		sub.Description = feed.Description
	}
	sub.ETag = feed.ETag
	sub.LastModified = feed.LastModified
	sub.EpisodeCount = len(feed.Episodes)
	sub.LastRefresh = time.Now().Format(time.RFC3339)
	if err := upsertRSSSubscription(sub); err != nil {
		slog.Warn("Failed to save RSS subscription", "url", sub.URL, "error", err)
	}
	return feed, sub, nil
}

type rssSubscriptionRefreshMsg struct {
	menu    *RSSSubscriptionMenu
	feedURL string
	updated configs.RSSSubscription
	err     error
}

func refreshRSSSubscriptionCmd(menu *RSSSubscriptionMenu, sub configs.RSSSubscription) tea.Cmd {
	client := rssClientFor(menu.netease)
	return func() tea.Msg {
		_, updated, err := fetchRSSSubscription(client, sub, true)
		return rssSubscriptionRefreshMsg{menu: menu, feedURL: sub.URL, updated: updated, err: err}
	}
}

func (m *RSSSubscriptionMenu) finishRefresh(feedURL string, updated configs.RSSSubscription, err error) {
	delete(m.refreshing, feedURL)
	if err == nil {
		for i := range m.subs {
			if m.subs[i].URL == feedURL {
				m.subs[i] = updated
				break
			}
		}
	}
	m.version = rssSubscriptionsVersion.Load()
}

type rssFeedRefreshMsg struct {
	menu    *RSSFeedMenu
	feed    rss.Feed
	updated configs.RSSSubscription
	err     error
}

func refreshRSSFeedCmd(menu *RSSFeedMenu, sub configs.RSSSubscription) tea.Cmd {
	client := rssClientFor(menu.netease)
	return func() tea.Msg {
		feed, updated, err := fetchRSSSubscription(client, sub, true)
		return rssFeedRefreshMsg{menu: menu, feed: feed, updated: updated, err: err}
	}
}

// RSSFeedMenu shows the episodes of one subscription.
type RSSFeedMenu struct {
	baseMenu
	sub        configs.RSSSubscription
	feed       rss.Feed
	songs      []structs.Song
	menus      []model.MenuItem
	loaded     bool
	refreshing bool
}

func NewRSSFeedMenu(base baseMenu, sub configs.RSSSubscription) *RSSFeedMenu {
	return &RSSFeedMenu{baseMenu: base, sub: sub}
}

func (m *RSSFeedMenu) GetMenuKey() string {
	return "rss_feed_" + strconv.FormatInt(rss.EpisodeID(m.sub.URL, "feed"), 16)
}

func (m *RSSFeedMenu) IsSearchable() bool {
	return true
}

func (m *RSSFeedMenu) IsPlayable() bool {
	return true
}

func (m *RSSFeedMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *RSSFeedMenu) Songs() []structs.Song {
	return m.songs
}

func (m *RSSFeedMenu) BeforeBackMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		main.DeferWithLoading(func(main *model.Main) (bool, model.Page) {
			main.RefreshMenuList()
			return true, nil
		})
		return true, nil
	}
}

func (m *RSSFeedMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			m.refreshing = false
			return true, nil
		}
		if !m.load(false) {
			return false, nil
		}
		return true, nil
	}
}

func (m *RSSFeedMenu) load(force bool) bool {
	feed, sub, err := fetchRSSSubscription(rssClientFor(m.netease), m.sub, force)
	if err != nil {
		m.refreshing = false
		slog.Warn("Failed to load RSS feed", "url", m.sub.URL, "error", err)
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSLoadFailed), Text: err.Error(), Level: notify.ToastError})
		return false
	}
	m.applyLoaded(feed, sub)
	if len(m.songs) == 0 {
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSEmpty), Level: notify.ToastWarning})
	}
	return true
}

func (m *RSSFeedMenu) applyLoaded(feed rss.Feed, sub configs.RSSSubscription) {
	m.feed = feed
	m.sub = sub
	m.songs = rssSongsFromFeed(m.sub.URL, feed, m.sub.Title)
	m.menus = rssEpisodeMenuItems(m.songs)
	m.loaded = true
	m.refreshing = false
}

func (m *RSSFeedMenu) ContextMenuItems(_ *model.App, index int) []model.ContextMenuItem {
	if index < 0 || index >= len(m.songs) {
		return nil
	}
	return []model.ContextMenuItem{
		{ID: "rss:refresh", Label: model.T(MsgRSSRefreshAction), Disabled: m.refreshing},
		{ID: "rss:delete", Label: model.T(MsgRSSDeleteAction), Disabled: m.refreshing},
	}
}

func (m *RSSFeedMenu) ContextMenuAction(a *model.App, index int, item model.ContextMenuItem) (model.Page, tea.Cmd) {
	switch item.ID {
	case "rss:refresh":
		if m.refreshing {
			return nil, nil
		}
		m.refreshing = true
		if a.MustMain().CurMenu() == m {
			a.MustMain().RefreshMenuList()
		}
		return nil, refreshRSSFeedCmd(m, m.sub)
	case "rss:delete":
		if m.refreshing {
			return nil, nil
		}
		if err := removeRSSSubscription(m.sub.URL); err != nil {
			notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSDeleteAction), Text: err.Error(), Level: notify.ToastError})
			return nil, nil
		}
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSDeleteSuccess), Text: m.sub.Title, Level: notify.ToastSuccess})
		a.MustMain().BackMenu()
		a.MustMain().RefreshMenuList()
		return nil, a.RerenderCmd(true)
	}
	return nil, nil
}

// RSSAddPage accepts a feed URL, validates it and stores the subscription.
type RSSAddPage struct {
	netease   *Netease
	menuTitle *model.MenuItem
	input     textinput.Model
	tips      string
	loading   bool

	inputRowY     int
	inputStartX   int
	inputEndX     int
	submitRowY    int
	submitStartX  int
	submitEndX    int
	backBtnRowY   int
	backBtnStartX int
	backBtnEndX   int

	hoveredInput   bool
	hoveredSubmit  bool
	backBtnHovered bool
	mousePointer   string
}

func NewRSSAddPage(n *Netease) *RSSAddPage {
	if n != nil && n.coverRenderer != nil {
		n.coverRenderer.ClearDisplayed()
	}
	input := textinput.New()
	input.Placeholder = model.T(MsgRSSAddPlaceholder)
	input.CharLimit = 4096
	input.SetStyles(pageInputStyles())
	focusPageInput(&input)
	return &RSSAddPage{
		netease:      n,
		menuTitle:    &model.MenuItem{Title: model.T(MsgRSSAddPageTitle)},
		input:        input,
		mousePointer: "default",
	}
}

type tickRSSAddMsg struct{}

func tickRSSAdd(duration time.Duration) tea.Cmd {
	return tea.Tick(duration, func(time.Time) tea.Msg { return tickRSSAddMsg{} })
}

type rssAddResultMsg struct {
	raw  string
	feed rss.Feed
	err  error
}

func fetchRSSAddCmd(client *rss.Client, raw string) tea.Cmd {
	return func() tea.Msg {
		feed, err := client.Fetch(context.Background(), raw, rss.FetchOptions{Force: true})
		return rssAddResultMsg{raw: raw, feed: feed, err: err}
	}
}

func (p *RSSAddPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool { return true }

func (p *RSSAddPage) Type() model.PageType { return PageTypeRSSAdd }

func (p *RSSAddPage) Msg() tea.Msg { return tickRSSAddMsg{} }

func (p *RSSAddPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	if _, ok := msg.(tickRSSAddMsg); ok {
		return p, nil
	}
	if result, ok := msg.(rssAddResultMsg); ok {
		return p.finishAdd(result)
	}
	if p.loading {
		if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "esc" {
			p.loading = false
			return p.netease.MustMain(), p.netease.RerenderCmd(true)
		}
		return p, nil
	}
	if page, cmd := p.netease.PlaybackPageMsgHandle(msg, a); page != nil || cmd != nil {
		return page, cmd
	}
	if motion, ok := msg.(tea.MouseMotionMsg); ok {
		return p.updateMouseMotion(motion, a)
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		return p.updateMouseClick(click, a)
	}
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

func (p *RSSAddPage) updateMouseMotion(msg tea.MouseMotionMsg, a *model.App) (model.Page, tea.Cmd) {
	mouse := msg.Mouse()
	x, y := mouse.X, mouse.Y+1
	oldBack, oldInput, oldSubmit, oldPointer := p.backBtnHovered, p.hoveredInput, p.hoveredSubmit, p.mousePointer

	breadcrumbChanged, breadcrumbHovered := pageBreadcrumbMotion(a, p.netease.MustMain(), mouse.X, mouse.Y)
	p.backBtnHovered = y == p.backBtnRowY && x >= p.backBtnStartX && x < p.backBtnEndX
	p.hoveredInput = y == p.inputRowY && x >= p.inputStartX && x <= p.inputEndX
	p.hoveredSubmit = y == p.submitRowY && x >= p.submitStartX && x <= p.submitEndX

	p.mousePointer = "default"
	if p.hoveredInput {
		p.mousePointer = "text"
	} else if p.backBtnHovered || p.hoveredSubmit || breadcrumbHovered {
		p.mousePointer = "pointer"
	}
	if p.backBtnHovered != oldBack || p.hoveredInput != oldInput || p.hoveredSubmit != oldSubmit || p.mousePointer != oldPointer || breadcrumbChanged {
		return p, tea.Sequence(tickRSSAdd(time.Nanosecond), a.SetMousePointer(p.mousePointer))
	}
	return p, nil
}

func (p *RSSAddPage) updateMouseClick(msg tea.MouseClickMsg, a *model.App) (model.Page, tea.Cmd) {
	mouse := msg.Mouse()
	if mouse.Button != tea.MouseLeft {
		return p, nil
	}
	main := p.netease.MustMain()
	if newPage := pageBreadcrumbClick(a, main, mouse.X, mouse.Y); newPage != nil {
		p.tips = ""
		return newPage, p.netease.RerenderCmd(true)
	}
	x, y := mouse.X, mouse.Y+1
	if y == p.backBtnRowY && x >= p.backBtnStartX && x < p.backBtnEndX {
		p.tips = ""
		return main, p.netease.RerenderCmd(true)
	}
	if y == p.inputRowY && x >= p.inputStartX && x <= p.inputEndX {
		focusPageInput(&p.input)
		setPageInputCursor(&p.input, x, p.inputStartX)
		return p, tickRSSAdd(time.Nanosecond)
	}
	if y == p.submitRowY && x >= p.submitStartX && x <= p.submitEndX {
		return p.submit()
	}
	return p, nil
}

func (p *RSSAddPage) submit() (model.Page, tea.Cmd) {
	if p.loading {
		return p, nil
	}
	raw := strings.TrimSpace(p.input.Value())
	parsed, err := url.Parse(raw)
	if err != nil {
		p.tips = style.FG(model.T(MsgRSSURLRequired), lipgloss.BrightRed)
		return p, nil
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		p.tips = style.FG(model.T(MsgRSSURLRequired), lipgloss.BrightRed)
		return p, nil
	}

	p.loading = true
	p.tips = ""
	blurPageInput(&p.input)
	return p, fetchRSSAddCmd(rssClientFor(p.netease), raw)
}

func (p *RSSAddPage) finishAdd(result rssAddResultMsg) (model.Page, tea.Cmd) {
	p.loading = false
	if result.err != nil {
		p.tips = style.FG(model.T(MsgRSSAddFailed)+": "+result.err.Error(), lipgloss.BrightRed)
		focusPageInput(&p.input)
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSAddFailed), Text: result.err.Error(), Level: notify.ToastError})
		return p, nil
	}
	parsed, err := url.Parse(result.raw)
	if err != nil {
		p.tips = style.FG(model.T(MsgRSSURLRequired), lipgloss.BrightRed)
		focusPageInput(&p.input)
		return p, nil
	}
	feed := result.feed
	sub := configs.RSSSubscription{
		URL:          result.raw,
		Title:        feed.Title,
		Description:  feed.Description,
		Link:         feed.Link,
		Image:        feed.Image,
		ETag:         feed.ETag,
		LastModified: feed.LastModified,
		EpisodeCount: len(feed.Episodes),
		LastRefresh:  time.Now().Format(time.RFC3339),
	}
	if sub.Title == "" {
		sub.Title = parsed.Host
	}
	if err := upsertRSSSubscription(sub); err != nil {
		p.tips = style.FG(model.T(MsgRSSAddFailed)+": "+err.Error(), lipgloss.BrightRed)
		focusPageInput(&p.input)
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSAddFailed), Text: err.Error(), Level: notify.ToastError})
		return p, nil
	}

	notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSAddSuccess), Text: sub.Title, Level: notify.ToastSuccess})
	p.input.SetValue("")
	p.netease.MustMain().EnterMenu(NewRSSFeedMenu(newBaseMenu(p.netease), sub), &model.MenuItem{Title: _struct.ReplaceSpecialStr(sub.Title)})
	return p.netease.MustMain(), p.netease.Tick(time.Nanosecond)
}

func (p *RSSAddPage) View(a *model.App) string {
	refreshPageInput(&p.input, pageInputStyles())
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
	p.backBtnEndX = p.backBtnStartX + pageBackButtonVisibleWidth(a.WindowWidth(), p.backBtnStartX)
	builder.WriteString("\n\n")

	startX := max(0, main.MenuStartColumn())
	p.inputStartX = startX
	p.inputEndX = max(startX, a.WindowWidth()-1)
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	p.inputRowY = strings.Count(builder.String(), "\n") + 1
	p.input.SetWidth(max(1, a.WindowWidth()-startX-lipgloss.Width(p.input.Prompt)))
	builder.WriteString(pageInputView(p.input, p.hoveredInput))
	builder.WriteString("\n\n")
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	if p.loading {
		builder.WriteString(style.CurrentStyleSet().Muted.Render(model.T(MsgRSSLoading)))
	} else {
		builder.WriteString(p.tips)
	}
	builder.WriteString("\n\n")
	if startX > 0 {
		builder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", startX)))
	}
	p.submitRowY = strings.Count(builder.String(), "\n") + 1
	p.submitStartX = startX
	submitView := pageSubmitButton(true)
	if p.hoveredSubmit {
		submitView = pageButtonHoverView(pageSubmitText(), true)
	}
	p.submitEndX = p.submitStartX + lipgloss.Width(submitView) - 1
	builder.WriteString(submitView)
	builder.WriteString("\n")
	return finishCustomPageView(&builder, a)
}

var rssSubscriptionsMu sync.Mutex

func loadRSSSubscriptions() []configs.RSSSubscription {
	rssSubscriptionsMu.Lock()
	defer rssSubscriptionsMu.Unlock()
	return loadRSSSubscriptionsLocked()
}

func loadRSSSubscriptionsLocked() []configs.RSSSubscription {
	if configs.AppConfig == nil {
		return nil
	}
	return append([]configs.RSSSubscription(nil), configs.AppConfig.RSS.Subscriptions...)
}

var rssSubscriptionsVersion atomic.Uint64

func saveRSSSubscriptions(items []configs.RSSSubscription) error {
	rssSubscriptionsMu.Lock()
	defer rssSubscriptionsMu.Unlock()
	return saveRSSSubscriptionsLocked(items)
}

func saveRSSSubscriptionsLocked(items []configs.RSSSubscription) error {
	if configs.AppConfig == nil {
		return fmt.Errorf("configuration is not initialized")
	}
	if err := configs.SetTOMLValue(apputils.ConfigFilePath(), []string{"rss", "subscriptions"}, items); err != nil {
		return err
	}
	configs.AppConfig.RSS.Subscriptions = append([]configs.RSSSubscription(nil), items...)
	rssSubscriptionsVersion.Add(1)
	return nil
}

func upsertRSSSubscription(sub configs.RSSSubscription) error {
	rssSubscriptionsMu.Lock()
	defer rssSubscriptionsMu.Unlock()
	items := loadRSSSubscriptionsLocked()
	for i := range items {
		if items[i].URL == sub.URL {
			items[i] = sub
			return saveRSSSubscriptionsLocked(items)
		}
	}
	items = append(items, sub)
	return saveRSSSubscriptionsLocked(items)
}

func removeRSSSubscription(feedURL string) error {
	rssSubscriptionsMu.Lock()
	defer rssSubscriptionsMu.Unlock()
	items := loadRSSSubscriptionsLocked()
	filtered := items[:0]
	for _, item := range items {
		if item.URL != feedURL {
			filtered = append(filtered, item)
		}
	}
	return saveRSSSubscriptionsLocked(filtered)
}

func rssSongsFromFeed(feedURL string, feed rss.Feed, fallbackTitle string) []structs.Song {
	title := feed.Title
	if title == "" {
		title = fallbackTitle
	}
	songs := make([]structs.Song, 0, len(feed.Episodes))
	for _, ep := range feed.Episodes {
		name := ep.Title
		if name == "" {
			name = ep.GUID
		}
		image := ep.Image
		if image == "" {
			image = feed.Image
		}
		transcripts := make([]structs.RSSTranscript, 0, len(ep.Transcripts))
		for _, transcript := range ep.Transcripts {
			transcripts = append(transcripts, structs.RSSTranscript{
				URL:      transcript.URL,
				Type:     transcript.Type,
				Language: transcript.Language,
				Rel:      transcript.Rel,
			})
		}
		chapters := make([]structs.RSSChapter, 0, len(ep.SimpleChapters))
		for _, chapter := range ep.SimpleChapters {
			chapters = append(chapters, structs.RSSChapter{
				StartTime: chapter.StartTime,
				Title:     chapter.Title,
				URL:       chapter.URL,
				Image:     chapter.Image,
			})
		}
		song := structs.Song{
			Id:       rss.EpisodeID(feedURL, ep.GUID),
			Name:     name,
			Duration: ep.Duration,
			Album: structs.Album{
				Name:   title,
				PicUrl: image,
			},
			RSS: &structs.RSSRef{
				FeedURL:        feedURL,
				GUID:           ep.GUID,
				PageURL:        ep.Link,
				Format:         ep.Format(),
				Transcripts:    transcripts,
				ChaptersURL:    ep.ChaptersURL,
				ChaptersType:   ep.ChaptersType,
				SimpleChapters: chapters,
			},
		}
		if title != "" {
			song.Artists = []structs.Artist{{Name: title}}
		}
		if !ep.PublishedAt.IsZero() {
			song.PublishTime = ep.PublishedAt.UnixMilli()
		}
		songs = append(songs, song)
	}
	return songs
}

func rssEpisodeMenuItems(songs []structs.Song) []model.MenuItem {
	menus := make([]model.MenuItem, 0, len(songs))
	for _, song := range songs {
		parts := make([]string, 0, 3)
		if song.PublishTime > 0 {
			parts = append(parts, time.UnixMilli(song.PublishTime).In(time.Local).Format("2006-01-02"))
		}
		if song.RSS != nil {
			format := audioformat.Normalize(song.RSS.Format)
			if format != "" && format != audioformat.Unknown {
				parts = append(parts, format)
			}
			if rssFormatUnsupported(format) {
				parts = append(parts, model.T(MsgRSSUnsupportedTag))
			}
		}
		menus = append(menus, model.MenuItem{
			Title:    _struct.ReplaceSpecialStr(song.Name),
			Subtitle: _struct.ReplaceSpecialStr(strings.Join(parts, " · ")),
		})
	}
	return menus
}

func rssFormatUnsupported(format string) bool {
	if configs.AppConfig == nil {
		return false
	}
	format = audioformat.Normalize(format)
	if !audioformat.IsKnown(format) {
		return false
	}
	return !audioformat.Supports(configs.AppConfig.Player.Engine, format)
}

func notifyRSSUnsupported(name, format string) {
	go notify.Notify(notify.NotifyContent{
		Title: model.T(MsgRSSUnsupportedTitle),
		Text:  fmt.Sprintf(model.T(MsgRSSUnsupportedFormat), name, format),
		Level: notify.ToastWarning,
	})
}

func findRSSSubscription(feedURL string) (configs.RSSSubscription, bool) {
	for _, sub := range loadRSSSubscriptions() {
		if sub.URL == feedURL {
			return sub, true
		}
	}
	return configs.RSSSubscription{}, false
}

func preferredRSSTranscript(items []structs.RSSTranscript) (structs.RSSTranscript, bool) {
	best := -1
	bestRank := 0
	for i, item := range items {
		rank := 5
		kind := strings.ToLower(item.Type + " " + item.URL)
		switch {
		case strings.Contains(kind, "plain"):
			rank = 0
		case strings.Contains(kind, "vtt"):
			rank = 1
		case strings.Contains(kind, "subrip") || strings.Contains(kind, "srt"):
			rank = 2
		case strings.Contains(kind, "html"):
			rank = 3
		case strings.Contains(kind, "json"):
			rank = 4
		}
		if best == -1 || rank < bestRank {
			best, bestRank = i, rank
		}
	}
	if best < 0 {
		return structs.RSSTranscript{}, false
	}
	return items[best], true
}

func buildRSSSongActions(n *Netease, song structs.Song, isSelected bool) []ActionItem {
	items := []ActionItem{{
		title:  model.MenuItem{Title: actionIconPrefix(symbol.Download) + "下载单集"},
		action: func() { downloadSong(n, isSelected) },
		group:  "download",
	}}
	if transcript, ok := preferredRSSTranscript(song.RSS.Transcripts); ok {
		items = append(items, ActionItem{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Lyrics) + model.T(MsgRSSTranscriptTitle)},
			page: func() model.Page {
				return NewRSSTranscriptPage(n, song, transcript)
			},
			group:    "content",
			navigate: true,
		})
	}
	if song.RSS.ChaptersURL != "" || len(song.RSS.SimpleChapters) > 0 {
		items = append(items, ActionItem{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Playlist) + model.T(MsgRSSChaptersTitle)},
			page: func() model.Page {
				return NewRSSChaptersPage(n, song, song.RSS.ChaptersURL, song.RSS.SimpleChapters)
			},
			group:    "content",
			navigate: true,
		})
	}
	if sub, ok := findRSSSubscription(song.RSS.FeedURL); ok {
		items = append(items, ActionItem{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Playlist) + "打开 RSS 订阅"},
			action: func() {
				n.MustMain().EnterMenu(NewRSSFeedMenu(newBaseMenu(n), sub), &model.MenuItem{Title: _struct.ReplaceSpecialStr(sub.Title)})
			},
			group:    "nav",
			navigate: true,
		})
	}
	if song.RSS.PageURL != "" {
		url := song.RSS.PageURL
		items = append(items, ActionItem{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.ExternalLink) + "打开单集页面"},
			action: func() { _ = open.Start(url) },
			group:  "nav",
		})
	}
	return items
}
func (n *Netease) handleRSSSubscriptionRefresh(msg rssSubscriptionRefreshMsg, a *model.App) (model.Page, tea.Cmd) {
	if msg.menu != nil {
		msg.menu.finishRefresh(msg.feedURL, msg.updated, msg.err)
	}
	if msg.err != nil {
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSLoadFailed), Text: msg.err.Error(), Level: notify.ToastError})
	} else {
		title := msg.updated.Title
		if title == "" {
			title = msg.feedURL
		}
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSRefreshSuccess), Text: title, Level: notify.ToastSuccess})
	}
	main := a.MustMain()
	if msg.menu != nil && main.CurMenu() == msg.menu {
		main.RefreshMenuList()
	}
	return nil, a.RerenderCmd(true)
}

func (n *Netease) handleRSSFeedRefresh(msg rssFeedRefreshMsg, a *model.App) (model.Page, tea.Cmd) {
	if msg.menu != nil {
		if msg.err != nil {
			msg.menu.refreshing = false
			notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSLoadFailed), Text: msg.err.Error(), Level: notify.ToastError})
		} else {
			msg.menu.applyLoaded(msg.feed, msg.updated)
			title := msg.updated.Title
			if title == "" {
				title = msg.updated.URL
			}
			notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSRefreshSuccess), Text: title, Level: notify.ToastSuccess})
			if len(msg.menu.songs) == 0 {
				notify.Notify(notify.NotifyContent{Title: model.T(MsgRSSEmpty), Level: notify.ToastWarning})
			}
		}
	}
	if msg.menu != nil && a.MustMain().CurMenu() == msg.menu {
		a.MustMain().RefreshMenuList()
	}
	return nil, a.RerenderCmd(true)
}
