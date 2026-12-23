package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func (m *togetherHistoryMenu) showHistoryDetail(a *model.App, detail together.RoomHistoryDetail) {
	width, _ := responsivePopupSize(a.WindowWidth(), a.WindowHeight())
	r, viewer := detail.Record, m.userID
	var body strings.Builder
	fmt.Fprintf(&body, "%s\n", themePrimaryStyle().Bold(true).Render(historyRoomTitle(r)))
	actions := []model.PopupAction{{ID: "close", Label: "关闭", IsCancel: true}}
	current, active := m.netease.together.RoomInfo()
	switch {
	case active && current.RoomID == r.RoomID && current.Kind == r.Kind:
		body.WriteString("正在此房间一起听")
		actions = append(actions, model.PopupAction{ID: "current", Label: "查看当前房间", Navigate: true})
	case active:
		body.WriteString("已在其他房间，请先退出再加入或邀请")
	case detail.Check.Joinable:
		body.WriteString("原房间开放中，凭有效邀请链接加入")
		actions = append(actions, model.PopupAction{ID: "join", Label: "凭邀请加入", Navigate: true})
	case detail.Check.Status == "EXPIRED":
		body.WriteString("原房间已结束，无法重新加入")
	case detail.Check.Status == "FULL":
		body.WriteString("原房间已满，请稍后再试")
	default:
		body.WriteString("暂时无法确认房间状态，请重新打开详情")
	}
	if !active && len(r.Invitees(viewer)) > 0 {
		actions = append(actions, model.PopupAction{ID: "invite", Label: "再次邀请"})
		body.WriteString("\n再次邀请将创建新房间")
	}
	fmt.Fprintf(&body, "\n\n开始时间  %s", r.Started.Format("2006-01-02 15:04"))
	if !r.Ended.IsZero() {
		fmt.Fprintf(&body, "\n离开时间  %s", r.Ended.Format("2006-01-02 15:04"))
	}
	fmt.Fprintf(&body, "\n本次收听  %s · %d 首", podcastChapterTimeText(r.Duration), r.Songs)
	if !detail.ReportLoaded {
		body.WriteString("\n听歌报告暂不可用")
	} else if r.Kind == together.KindMulti {
		fmt.Fprintf(&body, "\n我的推荐  %d 首", detail.Recommended)
	} else {
		fmt.Fprintf(&body, "\n共同喜欢  %d 首", detail.CommonLikes)
	}
	body.WriteString("\n\n")
	writeHistorySongs(&body, detail)
	content := ansi.Hardwrap(body.String(), max(1, width-6), true)
	// Foxful fills MaxHeight even for short reports. Reserve the frame and action row.
	rows := strings.Count(content, "\n") + 1
	resize := func(w, h int) (int, int) {
		maxWidth, maxHeight := responsivePopupSize(w, h)
		return maxWidth, min(maxHeight, rows+4)
	}
	_, height := resize(a.WindowWidth(), a.WindowHeight())
	popup, err := model.NewPopup(model.PopupSpec{
		Title: "历史房间详情", Content: content,
		MaxWidth: width, MaxHeight: height, ResizeFunc: resize,
		CloseKeys: []string{"esc", "q"}, Actions: actions,
		OnResult: func(result model.PopupResult) {
			switch result.ActionID {
			case "current", "join":
				m.historyAction(a, r, viewer, result.ActionID)
			case "invite":
				var names []string
				for _, user := range r.Invitees(viewer) {
					names = append(names, roomText(user.Nickname))
				}
				showConfirmPopup(a, "再次邀请", "创建新房间并邀请以下听友？\n"+strings.Join(names, "、"), func() {
					m.historyAction(a, r, viewer, "invite")
				})
			}
		},
	})
	if err != nil {
		notifyTogether(MsgTogetherHistoryFailed, notify.ToastError)
		return
	}
	a.ShowPopup(popup)
}

func writeHistorySongs(body *strings.Builder, detail together.RoomHistoryDetail) {
	ids := detail.SongIDs
	if len(ids) == 0 {
		if detail.SongsLoaded {
			body.WriteString("暂无房间歌曲")
		} else {
			body.WriteString("房间歌曲暂不可用")
		}
		return
	}
	fmt.Fprintf(body, "%s  全时段 %d 首", themePrimaryStyle().Bold(true).Render("房间歌曲"), len(ids))
	songs, code := netease.FetchSongsByIDs(ids)
	if code != _struct.Success {
		body.WriteString("\n歌曲信息加载失败，请重新打开详情")
		return
	}
	// Preserve repeat plays and unavailable tracks in the room's original order.
	byID := make(map[int64]string, len(songs))
	for _, song := range songs {
		name := roomText(song.Name)
		if artist := roomText(song.ArtistName()); name != "" && artist != "" {
			name += " · " + artist
		}
		byID[song.Id] = name
	}
	for i, id := range ids {
		name := byID[id]
		if name == "" {
			name = fmt.Sprintf("歌曲 %d 暂不可用", id)
		}
		fmt.Fprintf(body, "\n%2d. %s", i+1, name)
	}
}

func (m *togetherHistoryMenu) historyAction(a *model.App, r together.RoomRecord, viewer int64, action string) {
	n := m.netease
	a.MustMain().DeferWithLoading(func(main *model.Main) (bool, model.Page) {
		if main.CurMenu() != m || n.userID() != viewer {
			return true, nil
		}
		current, active := n.together.RoomInfo()
		if active && action != "invite" && current.RoomID == r.RoomID && current.Kind == r.Kind {
			page, _ := n.openTogetherRoom()
			return false, page
		}
		if active {
			notify.Notify(notify.NotifyContent{Title: together.ErrMatchBusy.Error(), Level: notify.ToastWarning})
			return true, nil
		}
		switch action {
		case "current":
			notifyTogether(MsgTogetherNoRoom, notify.ToastWarning)
		case "join":
			p := NewTogetherJoinPage(n)
			p.history, p.userID = &r, viewer
			p.menuTitle.Title = "凭邀请加入原房间"
			p.input.Placeholder = "粘贴该房间的邀请链接"
			return false, p
		case "invite":
			err := n.together.Reinvite(context.Background(), r, viewer)
			if err != nil {
				notify.Notify(notify.NotifyContent{Title: historyActionError(err), Level: notify.ToastWarning})
				if !errors.Is(err, together.ErrHistoryNotify) {
					return true, nil
				}
			}
			page, _ := n.openTogetherRoom()
			return false, page
		}
		return true, nil
	})
	a.Rerender(false)
}

func historyActionError(err error) string {
	switch {
	case errors.Is(err, together.ErrMatchLogin):
		return model.T(MsgTogetherNeedLogin)
	case errors.Is(err, together.ErrCheckToken):
		return together.ErrCheckToken.Error()
	case errors.Is(err, together.ErrMatchBusy), errors.Is(err, together.ErrHistoryNotify), errors.Is(err, together.ErrHistoryInvite), errors.Is(err, together.ErrHistoryUnavailable):
		return err.Error()
	default:
		return "房间操作失败，请检查一起听状态后重试"
	}
}
