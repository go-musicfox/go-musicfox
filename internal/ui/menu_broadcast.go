package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func notifyBroadcastLoadFailed() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgBroadcastLoadFailed),
		Level: notify.ToastError,
	})
}

func notifyBroadcastEmpty() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgBroadcastEmpty),
		Level: notify.ToastWarning,
	})
}

func notifyDifmLoadFailed() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgDifmLoadFailed),
		Level: notify.ToastError,
	})
}

func notifyDifmEmpty() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgDifmEmpty),
		Level: notify.ToastWarning,
	})
}

func broadcastLoginPage(n *Netease, main *model.Main) model.Page {
	page, _ := n.ToLoginPage(EnterMenuCallback(main))
	return page
}

func broadcastChannelMenuItem(channel structs.BroadcastChannel) model.MenuItem {
	subtitle := channel.RegionName
	state := model.T(MsgBroadcastNotSubscribed)
	if channel.Subed {
		state = model.T(MsgBroadcastSubscribed)
	}
	if subtitle == "" {
		subtitle = state
	} else {
		subtitle = subtitle + " · " + state
	}
	return model.MenuItem{
		Title:    _struct.ReplaceSpecialStr(channel.Name),
		Subtitle: _struct.ReplaceSpecialStr(subtitle),
	}
}

func broadcastChannelMenuItems(channels []structs.BroadcastChannel) []model.MenuItem {
	menus := make([]model.MenuItem, 0, len(channels))
	for _, channel := range channels {
		menus = append(menus, broadcastChannelMenuItem(channel))
	}
	return menus
}

// BroadcastMenu is the top-level podcast/broadcast entry.
type BroadcastMenu struct {
	baseMenu
	menus    []model.MenuItem
	menuList []Menu
}

func NewBroadcastMenu(base baseMenu) *BroadcastMenu {
	return &BroadcastMenu{
		baseMenu: base,
		menus: []model.MenuItem{
			{Title: "推荐播客"},
			{Title: "播客分类"},
			{Title: "播客搜索"},
			{Title: "我的播客收藏"},
			{Title: model.T(MsgRSSMenuTitle)},
			{Title: "广播电台"},
			{Title: "广播分类"},
			{Title: "广播地区"},
			{Title: "我的广播收藏"},
			{Title: "音乐电台"},
		},
		menuList: []Menu{
			NewPodcastRecommendMenu(base),
			NewPodcastCategoryMenu(base),
			NewSearchResultMenu(base, StVoicelist),
			NewDjSubListMenu(base),
			NewRSSSubscriptionMenu(base),
			NewBroadcastChannelListMenu(base, 0, 0),
			NewBroadcastCategoryMenu(base),
			NewBroadcastRegionMenu(base),
			NewBroadcastCollectedMenu(base),
			NewDifmChannelMenu(base),
		},
	}
}

func (m *BroadcastMenu) GetMenuKey() string {
	return "broadcast_menu"
}

func (m *BroadcastMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *BroadcastMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.menuList) {
		return nil
	}
	return m.menuList[index]
}

// BroadcastChannelListMenu pages live broadcast channels with the API cursor.
type BroadcastChannelListMenu struct {
	baseMenu
	categoryID int64
	regionID   int64
	channels   []structs.BroadcastChannel
	menus      []model.MenuItem
	seen       map[int64]struct{}
	lastID     int64
	lastScore  int64
	total      int64
	hasMore    bool
	loaded     bool
	fetch      func(categoryID, regionID, cursorID, cursorScore int64) (ne.BroadcastChannelPage, _struct.ResCode)
}

func NewBroadcastChannelListMenu(base baseMenu, categoryID, regionID int64) *BroadcastChannelListMenu {
	return &BroadcastChannelListMenu{
		baseMenu:   base,
		categoryID: categoryID,
		regionID:   regionID,
		lastScore:  -1,
		hasMore:    true,
	}
}

func (m *BroadcastChannelListMenu) IsSearchable() bool {
	return true
}

func (m *BroadcastChannelListMenu) GetMenuKey() string {
	return fmt.Sprintf("broadcast_channels_%d_%d", m.categoryID, m.regionID)
}

func (m *BroadcastChannelListMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *BroadcastChannelListMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.channels) {
		return nil
	}
	detail := NewBroadcastChannelDetailMenu(m.baseMenu, &m.channels[index])
	detail.onSubChanged = func() {
		if index < len(m.menus) {
			m.menus[index] = broadcastChannelMenuItem(m.channels[index])
		}
	}
	return detail
}

func (m *BroadcastChannelListMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		if code := m.loadNext(); code != _struct.Success {
			notifyBroadcastLoadFailed()
			return false, nil
		}
		m.loaded = true
		if len(m.channels) == 0 {
			notifyBroadcastEmpty()
		}
		return true, nil
	}
}

func (m *BroadcastChannelListMenu) BottomOutHook() model.Hook {
	if !m.hasMore {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		if code := m.loadNext(); code != _struct.Success {
			notifyBroadcastLoadFailed()
			return false, nil
		}
		return true, nil
	}
}

func (m *BroadcastChannelListMenu) loadNext() _struct.ResCode {
	oldID, oldScore := m.lastID, m.lastScore
	fetch := m.fetch
	if fetch == nil {
		fetch = ne.FetchBroadcastChannels
	}
	page, code := fetch(m.categoryID, m.regionID, m.lastID, m.lastScore)
	if code != _struct.Success {
		return code
	}

	added := m.appendChannels(page.Channels)
	m.total = page.Total
	m.lastID = page.LastID
	m.lastScore = page.LastScore
	// Stop when the server reports no more data, returns only duplicates, or
	// hands back the same cursor. This keeps a malformed page from looping.
	sameCursor := m.lastID == oldID && m.lastScore == oldScore
	m.hasMore = page.HasMore && added > 0 && !sameCursor
	return _struct.Success
}

func (m *BroadcastChannelListMenu) appendChannels(channels []structs.BroadcastChannel) int {
	if m.seen == nil {
		m.seen = make(map[int64]struct{}, len(channels))
	}
	added := 0
	for _, channel := range channels {
		if _, ok := m.seen[channel.ID]; ok {
			continue
		}
		m.seen[channel.ID] = struct{}{}
		m.channels = append(m.channels, channel)
		added++
	}
	m.menus = broadcastChannelMenuItems(m.channels)
	return added
}

// BroadcastChannelDetailMenu shows the current program and subscription state
// for one live channel; the first row plays the live stream.
type BroadcastChannelDetailMenu struct {
	baseMenu
	channel      *structs.BroadcastChannel
	info         structs.BroadcastChannelInfo
	infoErr      string
	menus        []model.MenuItem
	onSubChanged func()
}

func NewBroadcastChannelDetailMenu(base baseMenu, channel *structs.BroadcastChannel) *BroadcastChannelDetailMenu {
	return &BroadcastChannelDetailMenu{
		baseMenu: base,
		channel:  channel,
	}
}

func (m *BroadcastChannelDetailMenu) GetMenuKey() string {
	return fmt.Sprintf("broadcast_channel_%d", m.channel.ID)
}

func (m *BroadcastChannelDetailMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *BroadcastChannelDetailMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		info, message, code := ne.FetchBroadcastCurrent(m.channel.ID)
		if code != _struct.Success {
			// Some channels (for example delisted RADIO_GPT entries) reject
			// currentinfo. Keep the page usable for subscribing and show the
			// server message instead of blocking entry entirely.
			m.infoErr = message
			info = structs.BroadcastChannelInfo{
				ID:          m.channel.ID,
				ChannelName: m.channel.Name,
				CoverURL:    m.channel.CoverURL,
				RegionName:  m.channel.RegionName,
			}
		}
		m.info = info
		m.buildMenus()
		return true, nil
	}
}

func (m *BroadcastChannelDetailMenu) buildMenus() {
	title := fmt.Sprintf(model.T(MsgBroadcastLive), m.channel.Name)
	subtitle := m.info.RegionName
	if m.info.ProgramName != "" {
		title = m.info.ProgramName
		if m.info.ChannelName != "" {
			subtitle = m.info.ChannelName + " · " + m.info.RegionName
		}
	}
	if m.info.PlayURL == "" {
		title = m.infoErr
		if title == "" {
			title = model.T(MsgBroadcastLiveUnavailable)
		}
		subtitle = m.channel.Name
	}

	subscribeTitle := model.T(MsgBroadcastSubscribe)
	state := model.T(MsgBroadcastNotSubscribed)
	if m.channel.Subed {
		subscribeTitle = model.T(MsgBroadcastUnsubscribe)
		state = model.T(MsgBroadcastSubscribed)
	}

	m.menus = []model.MenuItem{
		{Title: _struct.ReplaceSpecialStr(title), Subtitle: _struct.ReplaceSpecialStr(subtitle)},
		{Title: subscribeTitle, Subtitle: state},
	}
}

func (m *BroadcastChannelDetailMenu) liveSong() (structs.Song, bool) {
	if m.channel == nil || m.info.PlayURL == "" {
		return structs.Song{}, false
	}
	artist := m.info.Broadcaster
	if artist == "" {
		artist = m.info.RegionName
	}
	album := m.info.ProgramName
	if album == "" {
		album = m.channel.Name
	}
	return structs.Song{
		Id:       -m.channel.ID,
		Name:     m.channel.Name,
		Duration: 0,
		Artists:  []structs.Artist{{Name: artist}},
		Album: structs.Album{
			Name:   album,
			PicUrl: m.info.CoverURL,
		},
		DirectURL: m.info.PlayURL,
	}, true
}

func playBroadcastLive(n *Netease, song structs.Song) {
	if n.blockLocalPlayback() {
		return
	}
	p := n.player
	if p == nil {
		return
	}
	p.cancelGaplessPreload()
	if err := p.playlistManager.Initialize(0, []structs.Song{song}); err != nil {
		return
	}
	p.playingMenuKey = ""
	p.playingMenu = nil
	if p.Mode() == types.PmIntelligent {
		p.SetMode(types.PmListLoop)
	}
	p.playlistUpdateAt = time.Now()
	p.StartPlay()
}

func (m *BroadcastChannelDetailMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	switch m.RealDataIndex(index) {
	case 0:
		if m.info.PlayURL == "" {
			notify.Notify(notify.NotifyContent{
				Title: model.T(MsgBroadcastLiveUnavailable),
				Level: notify.ToastWarning,
			})
			return nil, nil
		}
		if configs.AppConfig.Player.Engine == types.BeepPlayer {
			notify.Notify(notify.NotifyContent{
				Title: model.T(MsgBroadcastLiveUnsupported),
				Level: notify.ToastWarning,
			})
			return nil, nil
		}
		song, ok := m.liveSong()
		if !ok {
			return nil, nil
		}
		playBroadcastLive(m.netease, song)
		return nil, a.RerenderCmd(true)
	case 1:
		return m.toggleSubscription(a)
	}
	return nil, nil
}

func (m *BroadcastChannelDetailMenu) toggleSubscription(a *model.App) (model.Page, tea.Cmd) {
	main := m.netease.MustMain()
	if _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgBroadcastNeedLogin),
			Level: notify.ToastWarning,
		})
		return broadcastLoginPage(m.netease, main), nil
	}

	subscribe := !m.channel.Subed
	code := ne.SetBroadcastSubscribed(m.channel.ID, subscribe)
	if code == _struct.NeedLogin {
		return broadcastLoginPage(m.netease, main), nil
	}
	if code != _struct.Success {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgBroadcastSubFailed),
			Level: notify.ToastError,
		})
		return nil, nil
	}

	m.channel.Subed = subscribe
	m.buildMenus()
	if m.onSubChanged != nil {
		m.onSubChanged()
	}
	title := model.T(MsgBroadcastSubSuccess)
	if !subscribe {
		title = model.T(MsgBroadcastUnsubSuccess)
	}
	notify.Notify(notify.NotifyContent{
		Title: title,
		Level: notify.ToastSuccess,
	})
	return nil, a.RerenderCmd(true)
}

// BroadcastCollectedMenu lists the account's collected broadcast channels.
type BroadcastCollectedMenu struct {
	baseMenu
	channels []structs.BroadcastChannel
}

func NewBroadcastCollectedMenu(base baseMenu) *BroadcastCollectedMenu {
	return &BroadcastCollectedMenu{baseMenu: base}
}

func (m *BroadcastCollectedMenu) IsSearchable() bool {
	return true
}

func (m *BroadcastCollectedMenu) GetMenuKey() string {
	return "broadcast_collected"
}

func (m *BroadcastCollectedMenu) MenuViews() []model.MenuItem {
	return broadcastChannelMenuItems(m.channels)
}

func (m *BroadcastCollectedMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.channels) {
		return nil
	}
	return NewBroadcastChannelDetailMenu(m.baseMenu, &m.channels[index])
}

func (m *BroadcastCollectedMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
			return false, broadcastLoginPage(m.netease, main)
		}
		channels, code := ne.FetchBroadcastCollected()
		if code == _struct.NeedLogin {
			return false, broadcastLoginPage(m.netease, main)
		}
		if code != _struct.Success {
			notifyBroadcastLoadFailed()
			return false, nil
		}
		m.channels = channels
		if len(channels) == 0 {
			notifyBroadcastEmpty()
		}
		return true, nil
	}
}

// BroadcastDirectoryMenu lists broadcast categories or regions.
type BroadcastDirectoryMenu struct {
	baseMenu
	byRegion   bool
	menus      []model.MenuItem
	categories []structs.BroadcastCategory
	regions    []structs.BroadcastRegion
	loaded     bool
}

func NewBroadcastCategoryMenu(base baseMenu) *BroadcastDirectoryMenu {
	return &BroadcastDirectoryMenu{baseMenu: base}
}

func NewBroadcastRegionMenu(base baseMenu) *BroadcastDirectoryMenu {
	return &BroadcastDirectoryMenu{baseMenu: base, byRegion: true}
}

func (m *BroadcastDirectoryMenu) IsSearchable() bool {
	return true
}

func (m *BroadcastDirectoryMenu) GetMenuKey() string {
	if m.byRegion {
		return "broadcast_regions"
	}
	return "broadcast_categories"
}

func (m *BroadcastDirectoryMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *BroadcastDirectoryMenu) SubMenu(_ *model.App, index int) model.Menu {
	if m.byRegion {
		if index < 0 || index >= len(m.regions) {
			return nil
		}
		return NewBroadcastChannelListMenu(m.baseMenu, 0, m.regions[index].ID)
	}
	if index < 0 || index >= len(m.categories) {
		return nil
	}
	return NewBroadcastChannelListMenu(m.baseMenu, m.categories[index].ID, 0)
}

func (m *BroadcastDirectoryMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		directory, code := ne.FetchBroadcastDirectory()
		if code != _struct.Success {
			notifyBroadcastLoadFailed()
			return false, nil
		}
		m.categories = directory.Categories
		m.regions = directory.Regions
		if m.byRegion {
			m.menus = make([]model.MenuItem, 0, len(m.regions))
			for _, region := range m.regions {
				m.menus = append(m.menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(region.Name)})
			}
		} else {
			m.menus = make([]model.MenuItem, 0, len(m.categories))
			for _, category := range m.categories {
				m.menus = append(m.menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(category.Name)})
			}
		}
		if len(m.menus) == 0 {
			notifyBroadcastEmpty()
		}
		m.loaded = true
		return true, nil
	}
}
