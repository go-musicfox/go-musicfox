package ui

import (
	"log/slog"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/composer"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const actionMenuKey = "action_menu"

// itemIndent 为分组标题（Header）下的操作项前导缩进，
// 与 Header 文案形成父子层级。放在图标之前（缩进 + icon + 文案）。
const itemIndent = "  "

var actionIconLayout struct {
	generation uint64
	width      int
	ready      bool
}

// actionIconPrefix aligns variable-width icons while allowing explicit hiding.
func actionIconPrefix(key symbol.Key) string {
	icon := symbol.Get(key)
	if icon == "" {
		return ""
	}
	generation := symbol.Generation()
	if !actionIconLayout.ready || actionIconLayout.generation != generation {
		width := 0
		for _, action := range []symbol.Key{symbol.Album, symbol.Artist, symbol.Comment,
			symbol.Favorite, symbol.Unfavorite, symbol.Download, symbol.Lyrics, symbol.Like,
			symbol.Unlike, symbol.Dislike, symbol.AddToPlaylist, symbol.RemoveFromPlaylist,
			symbol.Delete, symbol.Search, symbol.Similar, symbol.Share, symbol.ExternalLink,
			symbol.Refresh, symbol.PlayPause, symbol.Previous, symbol.Next, symbol.Playing,
			symbol.Controls, symbol.Song, symbol.Playlist, symbol.Target} {
			width = max(width, lipgloss.Width(symbol.Get(action)))
		}
		actionIconLayout.generation, actionIconLayout.width, actionIconLayout.ready = generation, width, true
	}
	return icon + strings.Repeat(" ", max(0, actionIconLayout.width-lipgloss.Width(icon))+1)
}

// ActionItem is one selectable operation in the action menu.
type ActionItem struct {
	title     model.MenuItem
	action    func()
	contextID string
	page      func() model.Page
	group     string
	navigate  bool
}

type ActionMenu struct {
	baseMenu
	from             string // 发起 action 的页面
	playing          bool   // 是否针对当前播放
	items            []ActionItem
	playingSong      structs.Song // 当前播放
	symbolGeneration uint64
}

// NewActionMenu 新建操作页
func NewActionMenu(base baseMenu, from string, curPlaying bool) *ActionMenu {
	return &ActionMenu{
		baseMenu: base,
		from:     from,
		playing:  curPlaying,
	}
}

func (m *ActionMenu) GetMenuKey() string {
	return actionMenuKey
}

func (m *ActionMenu) MenuViews() []model.MenuItem {
	if m.symbolGeneration != symbol.Generation() && m.netease != nil {
		m.buildActionItems()
	}
	menuItems := make([]model.MenuItem, 0, len(m.items))
	for _, item := range m.items {
		menuItems = append(menuItems, item.title)
	}
	return menuItems
}

func (m *ActionMenu) SubMenu(app *model.App, index int) model.Menu {
	// FIXME: 快速返回后执行操作，以达到直接调用的（Loading）显示效果。（异步？）
	app.MustMain().BackMenu()
	app.MustMain().RefreshMenuList()
	if m.items[index].action != nil {
		m.items[index].action()
		return nil
	}
	if m.items[index].page != nil {
		if page := m.items[index].page(); page != nil {
			return NewMenuToPage(m.baseMenu, page)
		}
	}

	return nil
}

func (m *ActionMenu) BeforeEnterMenuHook() model.Hook {
	isSelected := !m.playing
	m.buildActionItems()
	if isSelected && len(m.items) == 0 {
		slog.Debug("无针对选择项的操作，改为操作当前播放")
		m.playing = true
		m.buildActionItems()
	}
	return nil
}

func (m *ActionMenu) FormatMenuItem(item *model.MenuItem) {
	if m.playing {
		item.Title = "操作当前播放"
		if m.playingSong.Id != 0 {
			item.Subtitle = m.playingSong.Name
		} else {
			item.Subtitle = "当前无播放"
		}
	}
}

func (m *ActionMenu) buildActionItems() {
	if m.playing {
		var ok bool
		if m.playingSong, ok = getTargetSong(m.netease, false); !ok {
			slog.Debug("无法获取到当前播放歌曲")
			m.items = nil
			return
		}
	}

	main := m.netease.MustMain()
	index := main.SelectedIndex()
	if !m.playing && index >= 0 && isSongsProvider(main.CurMenu()) {
		index = main.CurMenu().RealDataIndex(index)
	}
	m.items = actionItemsForMenu(m.netease, m.from, m.playing, index)
	m.symbolGeneration = symbol.Generation()
}

func actionItemsForMenu(n *Netease, from string, playing bool, selectedIndex int) []ActionItem {
	isSelected := !playing
	var actions []ActionItem
	menu := n.MustMain().CurMenu()

	if playing {
		actions = append(actions, buildSongActions(n, false)...)
	} else if isSongsProvider(menu) {
		// Right-click builds the menu before foxful updates the selected row.
		song, _ := songAtIndex(menu, selectedIndex)
		actions = append(actions, songActionsFor(n, song, true)...)
	}
	if isSelected && !isSongsProvider(menu) {
		if radio, ok := podcastAt(menu, selectedIndex); ok {
			actions = append(actions, buildPodcastSubscriptionActions(n, radio)...)
		}
	}

	if canCollectPlaylist(menu) {
		actions = append(actions, buildPlaylistActions(n)...)
	}

	if isSelected && isAlbumsProvider(menu) {
		actions = append(actions, buildAlbumActions(n)...)
	}

	if isSelected {
		switch m := menu.(type) {
		case *AlbumDetailMenu:
			actions = append(actions, ActionItem{
				title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + model.T(MsgCommentOpenAlbum)},
				page: func() model.Page {
					return openCommentListPage(n, ne.CommentResourceAlbum, m.albumId, currentResourceName(n))
				},
				group:    "nav",
				navigate: true,
			})
		case *PlaylistDetailMenu:
			actions = append(actions, ActionItem{
				title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + model.T(MsgCommentOpenPlaylist)},
				page: func() model.Page {
					return openCommentListPage(n, ne.CommentResourcePlaylist, m.playlistId, currentResourceName(n))
				},
				group:    "nav",
				navigate: true,
			})
		}
	}

	if isSelected && from == CurPlaylistKey && !n.localPlaybackLocked() {
		actions = append(actions, ActionItem{
			title: model.MenuItem{Title: actionIconPrefix(symbol.RemoveFromPlaylist) + "从播放列表移除"},
			page:  func() model.Page { return delSongFromPlaylist(n) },
			group: "playlist",
		})
	}

	if playing || canShare(menu) {
		actions = append(actions, ActionItem{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Share) + "分享"},
			action: func() { shareItem(n, isSelected, selectedIndex) },
			group:  "share",
		})
	}

	if playing || canOpenInWeb(menu) {
		actions = append(actions, ActionItem{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.ExternalLink) + "在网页打开"},
			action:   func() { openInWeb(n, isSelected, selectedIndex) },
			group:    "share",
			navigate: true,
		})
	}

	return actions
}

// buildGroupItems 构建一个带标题行的操作分组。
// prefix 用于 ID 前缀（"sel"/"play"），headerTitle 为标题文案，
// leadSeparator 为 true 时在标题前插入分隔线（用于非首组）。
func buildGroupItems(prefix, headerTitle string, actions []ActionItem, leadSeparator bool) []model.ContextMenuItem {
	items := make([]model.ContextMenuItem, 0, len(actions)+2)
	if leadSeparator {
		items = append(items, model.ContextMenuItem{Separator: true})
	}
	items = append(items, model.ContextMenuItem{Header: true, Label: headerTitle})
	for i, action := range actions {
		id := action.contextID
		if id == "" {
			id = strconv.Itoa(i)
		}
		items = append(items, model.ContextMenuItem{
			ID:       prefix + ":" + id,
			Label:    itemIndent + action.title.OriginString(),
			Navigate: action.navigate,
		})
	}
	return items
}

// buildGenericGroupItems 构建“播放控制”分组。
func buildGenericGroupItems(leadSeparator bool) []model.ContextMenuItem {
	var items []model.ContextMenuItem
	if leadSeparator {
		items = append(items, model.ContextMenuItem{Separator: true})
	}
	items = append(items, model.ContextMenuItem{Header: true, Label: actionIconPrefix(symbol.Controls) + "播放控制"})
	items = append(items,
		model.ContextMenuItem{ID: "generic:toggle", Label: itemIndent + actionIconPrefix(symbol.PlayPause) + "播放/暂停"},
		model.ContextMenuItem{ID: "generic:prev", Label: itemIndent + actionIconPrefix(symbol.Previous) + "上一首"},
		model.ContextMenuItem{ID: "generic:next", Label: itemIndent + actionIconPrefix(symbol.Next) + "下一首"},
	)
	return items
}

// songTitleBrief bounds the title by terminal cells without splitting graphemes.
func songTitleBrief(name string) string {
	return "「" + truncateDisplay(name, 40) + "」"
}

// selectedContextTitle 返回选中项的标题文案，并按当前菜单类型选择区分图标。
func selectedContextTitle(menu model.Menu, index int) string {
	icon := selectedTypeIcon(menu)
	views := menu.MenuViews()
	realIdx := menu.RealDataIndex(index)
	if realIdx >= 0 && realIdx < len(views) {
		return icon + "当前选中：" + songTitleBrief(views[realIdx].Title)
	}
	return icon + "当前选中"
}

// selectedTypeIcon identifies the selected resource, falling back to selection.
func selectedTypeIcon(menu model.Menu) string {
	switch {
	case isSongsProvider(menu):
		return actionIconPrefix(symbol.Song)
	case canCollectPlaylist(menu):
		return actionIconPrefix(symbol.Playlist)
	case isAlbumsProvider(menu):
		return actionIconPrefix(symbol.Album)
	case isArtistsProvider(menu):
		return actionIconPrefix(symbol.Artist)
	default:
		return actionIconPrefix(symbol.Target)
	}
}

func genericContextMenuItems() []model.ContextMenuItem {
	return []model.ContextMenuItem{
		{ID: "generic:refresh", Label: actionIconPrefix(symbol.Refresh) + "刷新当前列表"},
		{ID: "generic:switchTheme", Label: actionIconPrefix(symbol.Controls) + "切换主题"},
		{ID: "generic:symbolCheck", Label: actionIconPrefix(symbol.Info) + model.T(MsgSymbolCheckTitle)},
	}
}

func appendContextMenuGlobalItems(items []model.ContextMenuItem, hasPlaylist bool) []model.ContextMenuItem {
	if hasPlaylist {
		items = append(items, buildGenericGroupItems(len(items) > 0)...)
	}
	// Global utilities stay at the bottom, after resource and playback actions.
	if len(items) > 0 {
		items = append(items, model.ContextMenuItem{Separator: true})
	}
	return append(items, genericContextMenuItems()...)
}

func buildPlaylistActions(n *Netease) []ActionItem {
	items := []ActionItem{
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Favorite) + "收藏"},
			page:     func() model.Page { return collectSelectedPlaylist(n, true) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		}, {
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Unfavorite) + "取消收藏"},
			page:     func() model.Page { return collectSelectedPlaylist(n, false) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		}, {
			title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + model.T(MsgCommentOpenPlaylist)},
			page: func() model.Page {
				playlist, ok := getSelectedPlaylist(n)
				if !ok {
					return nil
				}
				return openCommentListPage(n, ne.CommentResourcePlaylist, playlist.Id, playlist.Name)
			},
			group:    "nav",
			navigate: true,
		},
	}
	return items
}

func buildAlbumActions(n *Netease) []ActionItem {
	return []ActionItem{
		{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + model.T(MsgCommentOpenAlbum)},
			page: func() model.Page {
				album, ok := getSelectedAlbum(n)
				if !ok {
					return nil
				}
				return openCommentListPage(n, ne.CommentResourceAlbum, album.Id, album.Name)
			},
			group:    "nav",
			navigate: true,
		},
	}
}

func buildSongActions(n *Netease, isSelected bool) []ActionItem {
	song, _ := getTargetSong(n, isSelected)
	return songActionsFor(n, song, isSelected)
}

func songActionsFor(n *Netease, song structs.Song, isSelected bool) []ActionItem {
	if song.RSS != nil {
		return buildRSSSongActions(n, song, isSelected)
	}
	if song.DjRadioEpisodeId != 0 {
		return buildPodcastSongActions(n, song, isSelected)
	}
	items := []ActionItem{
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Album) + "所属专辑"},
			action:   func() { goToAlbumOfSong(n, isSelected) },
			group:    "nav",
			navigate: true,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Artist) + "所属歌手"},
			action:   func() { goToArtistOfSong(n, isSelected) },
			group:    "nav",
			navigate: true,
		},
		{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + model.T(MsgCommentOpenSong)},
			page: func() model.Page {
				song, ok := getTargetSong(n, isSelected)
				if !ok {
					return nil
				}
				return openCommentListPage(n, ne.CommentResourceSong, song.Id, song.Name)
			},
			group:    "nav",
			navigate: true,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Favorite) + "收藏专辑"},
			page:     func() model.Page { return subscribeAlbum(n, true, isSelected) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Unfavorite) + "取消收藏专辑"},
			page:     func() model.Page { return subscribeAlbum(n, false, isSelected) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Favorite) + "收藏歌手"},
			page:     func() model.Page { return subscribeArtist(n, true, isSelected) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Unfavorite) + "取消收藏歌手"},
			page:     func() model.Page { return subscribeArtist(n, false, isSelected) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Download) + "下载"},
			action: func() { downloadSong(n, isSelected) },
			group:  "download",
		},
		{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Lyrics) + "下载歌词"},
			action: func() { downloadSongLrc(n, isSelected) },
			group:  "download",
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Like) + "添加到喜欢"},
			page:     func() model.Page { return likeSong(n, true, isSelected) },
			group:    "like",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Unlike) + "从喜欢移除"},
			page:     func() model.Page { return likeSong(n, false, isSelected) },
			group:    "like",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Dislike) + "标记为不喜欢"},
			action: func() { confirmTrashSong(n, isSelected) },
			group:  "like",
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.AddToPlaylist) + "添加至歌单"},
			page:     func() model.Page { return openAddSongToUserPlaylistMenu(n, isSelected, true) },
			group:    "playlist",
			navigate: true,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.RemoveFromPlaylist) + "从歌单移除"},
			page:     func() model.Page { return openAddSongToUserPlaylistMenu(n, isSelected, false) },
			group:    "playlist",
			navigate: true,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Similar) + "相似的歌曲"},
			action:   func() { findSimilarSongs(n, isSelected) },
			group:    "discover",
			navigate: true,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Search) + "搜索歌名"},
			action:   func() { searchSong(n, isSelected) },
			group:    "discover",
			navigate: true,
		},
	}
	if n.localPlaybackLocked() && song.Id > 0 && song.DirectURL == "" {
		items = append(items, ActionItem{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.AddToPlaylist) + model.T(MsgTogetherRecommend)},
			action: func() { n.recommendTogetherSong(song.Id) },
			group:  "together",
		})
	} else if canMatchSong(song) && n.together != nil && !n.together.Active() {
		for _, kind := range []together.RoomKind{together.KindDouble, together.KindMulti} {
			items = append(items, ActionItem{
				title:     model.MenuItem{Title: actionIconPrefix(symbol.Target) + model.Tf(MsgTogetherMatchSong, matchTitle(kind))},
				contextID: "match:" + strconv.Itoa(int(kind)) + ":" + strconv.FormatInt(song.Id, 10),
				page:      func() model.Page { return n.startTogetherMatch(song, kind) },
				group:     "together",
				navigate:  n.userID() == 0,
			})
		}
	}
	if !isSelected || (song.Id > 0 && n.player != nil && song.Id == n.player.CurSong().Id) {
		items = append(items, ActionItem{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Lyrics) + model.T(MsgLyricMarkTitle)},
			page:     func() model.Page { return markCurrentLyric(n) },
			group:    "lyric",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		})
	}
	return items
}

func canShare(menu model.Menu) bool {
	if _, ok := menu.(composer.Sharer); ok {
		return true
	}
	switch menu.(type) {
	case SongsMenu, AlbumsMenu, ArtistsMenu, PlaylistsMenu:
		return true
	default:
		return false
	}
}

func canOpenInWeb(menu model.Menu) bool {
	// 判断逻辑一致
	return canShare(menu)
}

// searchResultIs reports whether menu is a search result holding []T.
// SearchResultMenu implements every collection getter regardless of the
// current result type, so provider checks must inspect result instead of the
// method set.
func searchResultIs[T any](menu model.Menu) (matched, isSearch bool) {
	search, ok := menu.(*SearchResultMenu)
	if !ok {
		return false, false
	}
	_, matched = search.result.([]T)
	return matched, true
}

func canCollectPlaylist(menu model.Menu) bool {
	if matched, isSearch := searchResultIs[structs.Playlist](menu); isSearch {
		return matched
	}
	_, ok := menu.(PlaylistsMenu)
	return ok
}

func isSongsProvider(menu model.Menu) bool {
	if matched, isSearch := searchResultIs[structs.Song](menu); isSearch {
		return matched
	}
	_, ok := menu.(SongsMenu)
	return ok
}

func isAlbumsProvider(menu model.Menu) bool {
	if matched, isSearch := searchResultIs[structs.Album](menu); isSearch {
		return matched
	}
	_, ok := menu.(AlbumsMenu)
	return ok
}

func isArtistsProvider(menu model.Menu) bool {
	if matched, isSearch := searchResultIs[structs.Artist](menu); isSearch {
		return matched
	}
	_, ok := menu.(ArtistsMenu)
	return ok
}

// currentResourceName 返回当前菜单标题，用作资源评论页的副标题。
func currentResourceName(n *Netease) string {
	if title := n.MustMain().MenuTitle(); title != nil {
		return title.Title
	}
	return ""
}
