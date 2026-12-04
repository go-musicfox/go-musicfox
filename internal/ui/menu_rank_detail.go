package ui

import (
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type rankPagination struct {
	trackIDs []int64
	offset   int
	more     bool
	loading  bool
}

// NewRankDetailMenu preserves playlist actions while paging a rank snapshot.
func NewRankDetailMenu(base baseMenu, rankID int64) *PlaylistDetailMenu {
	menu := NewPlaylistDetailMenu(base, rankID)
	menu.rank = &rankPagination{}
	return menu
}

func (m *PlaylistDetailMenu) BottomOutHook() model.Hook {
	if m.rank == nil || !m.rank.more {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		return m.loadRank(main, false)
	}
}

func (m *PlaylistDetailMenu) loadRank(main *model.Main, refresh bool) (bool, model.Page) {
	state := m.rank
	if state.loading {
		return false, nil
	}
	state.loading = true
	defer func() { state.loading = false }()

	trackIDs, offset := state.trackIDs, state.offset
	if refresh {
		detail, code := netease.FetchRankDetail(m.playlistId)
		if code != _struct.Success {
			return m.rankLoadError(main, code)
		}
		trackIDs, offset = detail.TrackIDs, 0
	}

	page, code := netease.FetchRankSongs(trackIDs, offset)
	if code != _struct.Success {
		return m.rankLoadError(main, code)
	}
	// Skip unavailable-only pages so an empty viewport never hides later songs.
	for len(page.Songs) == 0 && page.More {
		page, code = netease.FetchRankSongs(trackIDs, page.NextOffset)
		if code != _struct.Success {
			return m.rankLoadError(main, code)
		}
	}
	if refresh {
		m.songs = page.Songs
		m.menus = menux.GetViewFromSongs(page.Songs)
	} else {
		m.songs = append(m.songs, page.Songs...)
		m.menus = append(m.menus, menux.GetViewFromSongs(page.Songs)...)
	}
	state.trackIDs, state.offset, state.more = trackIDs, page.NextOffset, page.More
	if len(m.songs) == 0 {
		notify.Notify(notify.NotifyContent{Title: model.T(MsgRankEmpty), Level: notify.ToastWarning})
	}
	return true, nil
}

func (m *PlaylistDetailMenu) rankLoadError(main *model.Main, code _struct.ResCode) (bool, model.Page) {
	if code == _struct.NeedLogin {
		page, _ := m.netease.ToLoginPage(EnterMenuCallback(main))
		return false, page
	}
	notifyRankLoadFailed()
	return false, nil
}

// prepareSongsForPlayback completes rank snapshots before a queue is created.
// Commit only after every remaining page succeeds, leaving failed loads retryable.
func prepareSongsForPlayback(menu SongsMenu, main *model.Main) bool {
	if search, ok := menu.(*LocalSearchMenu); ok {
		origin, ok := search.Menu.(SongsMenu)
		return !ok || prepareSongsForPlayback(origin, main)
	}
	m, ok := menu.(*PlaylistDetailMenu)
	if !ok || m.rank == nil || !m.rank.more {
		return true
	}
	if m.rank.loading {
		return false
	}
	m.rank.loading = true
	defer func() { m.rank.loading = false }()
	loading := model.NewLoading(main)
	loading.Start()
	defer loading.Complete()

	var remaining []structs.Song
	offset := m.rank.offset
	for offset < len(m.rank.trackIDs) {
		page, code := netease.FetchRankSongs(m.rank.trackIDs, offset)
		if code != _struct.Success {
			notifyRankLoadFailed()
			return false
		}
		remaining = append(remaining, page.Songs...)
		offset = page.NextOffset
	}
	m.songs = append(m.songs, remaining...)
	m.menus = append(m.menus, menux.GetViewFromSongs(remaining)...)
	m.rank.offset, m.rank.more = offset, false
	main.RefreshMenuList()
	return true
}
