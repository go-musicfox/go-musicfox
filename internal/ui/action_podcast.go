package ui

import (
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/composer"
	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// podcastAt resolves the selected show without treating ordinary music as a podcast.
func podcastAt(menu model.Menu, index int) (structs.DjRadio, bool) {
	index = menu.RealDataIndex(index)
	if index < 0 {
		return structs.DjRadio{}, false
	}
	if search, ok := menu.(*SearchResultMenu); ok {
		if items, ok := search.result.([]structs.Voicelist); ok && index < len(items) {
			item := items[index]
			return structs.DjRadio{Id: item.ID, Name: item.Name, PicUrl: item.CoverURL}, item.ID > 0
		}
	}
	if sharer, ok := menu.(composer.Sharer); ok {
		if radio, ok := sharer.ItemToShare(index).(structs.DjRadio); ok {
			return radio, radio.Id > 0
		}
	}
	return structs.DjRadio{}, false
}

func buildPodcastSubscriptionActions(n *Netease, radio structs.DjRadio) []ActionItem {
	if radio.Id <= 0 {
		return nil
	}
	return []ActionItem{
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Favorite) + "收藏播客"},
			page:     func() model.Page { return subscribePodcast(n, radio, true) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
		{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Unfavorite) + "取消收藏播客"},
			page:     func() model.Page { return subscribePodcast(n, radio, false) },
			group:    "subscribe",
			navigate: _struct.CheckUserInfo(n.user) == _struct.NeedLogin,
		},
	}
}

func buildPodcastSongActions(n *Netease, song structs.Song, isSelected bool) []ActionItem {
	items := buildPodcastSubscriptionActions(n, song.DjRadio)
	items = append(items, ActionItem{
		title: model.MenuItem{Title: actionIconPrefix(symbol.Comment) + "节目评论"},
		page: func() model.Page {
			return openCommentListPage(n, ne.CommentResourcePodcast, song.DjRadioEpisodeId, song.Name)
		},
		group:    "nav",
		navigate: true,
	})
	if song.DjRadio.Id > 0 {
		items = append(items, ActionItem{
			title: model.MenuItem{Title: actionIconPrefix(symbol.Playlist) + "所属播客"},
			action: func() {
				n.MustMain().EnterMenu(NewDjRadioDetailMenu(newBaseMenu(n), song.DjRadio.Id), &model.MenuItem{Title: song.DjRadio.Name})
			},
			group:    "nav",
			navigate: true,
		})
	}
	return append(items,
		ActionItem{
			title:    model.MenuItem{Title: actionIconPrefix(symbol.Lyrics) + "节目章节"},
			page:     func() model.Page { return openPodcastChaptersPage(n, song) },
			group:    "nav",
			navigate: true,
		},
		ActionItem{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Download) + "下载节目"},
			action: func() { downloadSong(n, isSelected) },
			group:  "download",
		},
		ActionItem{
			title:  model.MenuItem{Title: actionIconPrefix(symbol.Lyrics) + "下载口播文本"},
			action: func() { downloadSongLrc(n, isSelected) },
			group:  "download",
		},
	)
}

func subscribePodcast(n *Netease, radio structs.DjRadio, subscribe bool) model.Page {
	return NewOperation(n, func(n *Netease) model.Page {
		code := ne.SetPodcastSubscribed(radio.Id, subscribe)
		if code == _struct.NeedLogin {
			page, _ := n.ToLoginPage(func() model.Page { return subscribePodcast(n, radio, subscribe) })
			return page
		}
		if code != _struct.Success {
			notify.Notify(notify.NotifyContent{Title: "播客收藏操作失败，请重试", Text: radio.Name, Level: notify.ToastError})
			return nil
		}
		if !subscribe {
			if menu, ok := n.MustMain().CurMenu().(*DjSubListMenu); ok {
				for i, item := range menu.radios {
					if item.Id == radio.Id {
						menu.radios = append(menu.radios[:i], menu.radios[i+1:]...)
						menu.menus = menux.GetViewFromDjRadios(menu.radios)
						menu.offset = max(0, menu.offset-1)
						if menu.total > 0 {
							menu.total--
						}
						break
					}
				}
			}
		}
		title := "已收藏播客"
		if !subscribe {
			title = "已取消收藏播客"
		}
		notify.Notify(notify.NotifyContent{Title: title, Text: radio.Name, Level: notify.ToastSuccess})
		return nil
	}).ShowLoading().NeedsAuth().Execute()
}
