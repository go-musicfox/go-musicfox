package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// DifmChannelMenu lists the music radio channels (DIFM) returned by the API.
type DifmChannelMenu struct {
	baseMenu
	channels []structs.DifmChannel
	menus    []model.MenuItem
	loaded   bool
}

func NewDifmChannelMenu(base baseMenu) *DifmChannelMenu {
	return &DifmChannelMenu{baseMenu: base}
}

func (m *DifmChannelMenu) IsSearchable() bool {
	return true
}

func (m *DifmChannelMenu) GetMenuKey() string {
	return "difm_channels"
}

func (m *DifmChannelMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *DifmChannelMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.channels) {
		return nil
	}
	return NewDifmTrackMenu(m.baseMenu, &m.channels[index])
}

func (m *DifmChannelMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		channels, code := ne.FetchDifmChannels()
		if code != _struct.Success {
			notifyDifmLoadFailed()
			return false, nil
		}
		m.channels = channels
		m.menus = menux.GetViewFromDifmChannels(channels)
		if len(channels) == 0 {
			notifyDifmEmpty()
		}
		m.loaded = true
		return true, nil
	}
}

// DifmTrackMenu plays the current track list of one music radio channel.
// Tracks carry direct audio URLs, so the regular song URL API is skipped.
type DifmTrackMenu struct {
	baseMenu
	channel *structs.DifmChannel
	songs   []structs.Song
	menus   []model.MenuItem
}

func NewDifmTrackMenu(base baseMenu, channel *structs.DifmChannel) *DifmTrackMenu {
	return &DifmTrackMenu{
		baseMenu: base,
		channel:  channel,
	}
}

func (m *DifmTrackMenu) IsSearchable() bool {
	return true
}

func (m *DifmTrackMenu) IsPlayable() bool {
	return true
}

func (m *DifmTrackMenu) GetMenuKey() string {
	return fmt.Sprintf("difm_tracks_%d", m.channel.ID)
}

func (m *DifmTrackMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *DifmTrackMenu) Songs() []structs.Song {
	return m.songs
}

func (m *DifmTrackMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		// Audio URLs are short-lived; fetch a fresh list on every entry so
		// resumed playback does not hit an expired link.
		tracks, code := ne.FetchDifmTracks(m.channel.ID, m.channel.Source)
		if code != _struct.Success {
			notifyDifmLoadFailed()
			return false, nil
		}
		m.songs = make([]structs.Song, 0, len(tracks))
		for _, track := range tracks {
			m.songs = append(m.songs, track.Song(m.channel.Name))
		}
		m.menus = menux.GetViewFromSongs(m.songs)
		if len(m.songs) == 0 {
			notifyDifmEmpty()
		}
		return true, nil
	}
}

func notifyPodcastLoadFailed() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgPodcastLoadFailed),
		Level: notify.ToastError,
	})
}

func notifyPodcastEmpty() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgPodcastEmpty),
		Level: notify.ToastWarning,
	})
}

// PodcastRecommendMenu lists personalized podcast recommendations.
type PodcastRecommendMenu struct {
	baseMenu
	radios []structs.DjRadio
	menus  []model.MenuItem
	loaded bool
	fetch  func(limit int) ([]structs.DjRadio, _struct.ResCode)
}

func NewPodcastRecommendMenu(base baseMenu) *PodcastRecommendMenu {
	return &PodcastRecommendMenu{baseMenu: base}
}

func (m *PodcastRecommendMenu) IsSearchable() bool {
	return true
}

func (m *PodcastRecommendMenu) GetMenuKey() string {
	return "podcast_recommend"
}

func (m *PodcastRecommendMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *PodcastRecommendMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.radios) {
		return nil
	}
	return NewDjRadioDetailMenu(m.baseMenu, m.radios[index].Id)
}

func (m *PodcastRecommendMenu) ItemToShare(index int) any {
	if index >= 0 && index < len(m.radios) {
		return m.radios[index]
	}
	return nil
}

func (m *PodcastRecommendMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		if code := m.load(); code != _struct.Success {
			notifyPodcastLoadFailed()
			return false, nil
		}
		if len(m.radios) == 0 {
			notifyPodcastEmpty()
		}
		m.loaded = true
		return true, nil
	}
}

func (m *PodcastRecommendMenu) load() _struct.ResCode {
	fetch := m.fetch
	if fetch == nil {
		fetch = ne.FetchRecommendedPodcasts
	}
	radios, code := fetch(podcastRecommendLimit)
	if code != _struct.Success {
		return code
	}
	m.radios = radios
	m.menus = menux.GetViewFromDjRadios(radios)
	return _struct.Success
}

// PodcastCategoryMenu lists selectable podcast leaf categories.
type PodcastCategoryMenu struct {
	baseMenu
	entries []structs.PodcastCategoryEntry
	menus   []model.MenuItem
	loaded  bool
}

func NewPodcastCategoryMenu(base baseMenu) *PodcastCategoryMenu {
	return &PodcastCategoryMenu{baseMenu: base}
}

func (m *PodcastCategoryMenu) IsSearchable() bool {
	return true
}

func (m *PodcastCategoryMenu) GetMenuKey() string {
	return "podcast_categories"
}

func (m *PodcastCategoryMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *PodcastCategoryMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.entries) {
		return nil
	}
	entry := m.entries[index]
	return NewPodcastListMenu(m.baseMenu, entry.Category.ID, entry.Category.Name)
}

func (m *PodcastCategoryMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		parents, code := ne.FetchPodcastCategories()
		if code != _struct.Success {
			notifyPodcastLoadFailed()
			return false, nil
		}
		m.entries = structs.FlattenPodcastCategories(parents)
		m.menus = make([]model.MenuItem, 0, len(m.entries))
		for _, entry := range m.entries {
			m.menus = append(m.menus, model.MenuItem{
				Title:    _struct.ReplaceSpecialStr(entry.Category.Name),
				Subtitle: _struct.ReplaceSpecialStr(entry.ParentName),
			})
		}
		if len(m.entries) == 0 {
			notifyPodcastEmpty()
		}
		m.loaded = true
		return true, nil
	}
}

const (
	podcastListPageSize = 30
	// The recommendation endpoint has no offset parameter, so load the maximum
	// useful batch at once (the server currently returns about 417 items).
	podcastRecommendLimit = 500
)

// PodcastListMenu pages podcasts inside one category.
type PodcastListMenu struct {
	baseMenu
	categoryID   string
	categoryName string
	radios       []structs.DjRadio
	menus        []model.MenuItem
	seen         map[int64]struct{}
	offset       int
	hasMore      bool
	loaded       bool
	fetch        func(categoryID string, offset, limit int) (ne.PodcastListPage, _struct.ResCode)
}

func NewPodcastListMenu(base baseMenu, categoryID, categoryName string) *PodcastListMenu {
	return &PodcastListMenu{
		baseMenu:     base,
		categoryID:   categoryID,
		categoryName: categoryName,
		hasMore:      true,
	}
}

func (m *PodcastListMenu) IsSearchable() bool {
	return true
}

func (m *PodcastListMenu) GetMenuKey() string {
	return fmt.Sprintf("podcast_category_%s", m.categoryID)
}

func (m *PodcastListMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *PodcastListMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.radios) {
		return nil
	}
	return NewDjRadioDetailMenu(m.baseMenu, m.radios[index].Id)
}

func (m *PodcastListMenu) ItemToShare(index int) any {
	if index >= 0 && index < len(m.radios) {
		return m.radios[index]
	}
	return nil
}

func (m *PodcastListMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		if code := m.loadNext(); code != _struct.Success {
			notifyPodcastLoadFailed()
			return false, nil
		}
		m.loaded = true
		if len(m.radios) == 0 {
			notifyPodcastEmpty()
		}
		return true, nil
	}
}

func (m *PodcastListMenu) BottomOutHook() model.Hook {
	if !m.hasMore {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		if code := m.loadNext(); code != _struct.Success {
			notifyPodcastLoadFailed()
			return false, nil
		}
		return true, nil
	}
}

func (m *PodcastListMenu) loadNext() _struct.ResCode {
	fetch := m.fetch
	if fetch == nil {
		fetch = ne.FetchPodcastsByCategory
	}
	page, code := fetch(m.categoryID, m.offset, podcastListPageSize)
	if code != _struct.Success {
		return code
	}
	added := m.appendRadios(page.Radios)
	m.offset += len(page.Radios)
	m.hasMore = page.HasMore && added > 0 && len(page.Radios) > 0
	return _struct.Success
}

func (m *PodcastListMenu) appendRadios(radios []structs.DjRadio) int {
	if m.seen == nil {
		m.seen = make(map[int64]struct{}, len(radios))
	}
	added := 0
	for _, radio := range radios {
		if _, ok := m.seen[radio.Id]; ok {
			continue
		}
		m.seen[radio.Id] = struct{}{}
		m.radios = append(m.radios, radio)
		added++
	}
	m.menus = menux.GetViewFromDjRadios(m.radios)
	return added
}
