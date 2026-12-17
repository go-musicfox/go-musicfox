package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

// Only the UI loop publishes a finished match. A queued message from a
// dismissed popup must never close a later dialog or take over playback.
type togetherMatch struct {
	attempt    *togetherpkg.Match
	kind       togetherpkg.RoomKind
	title      string
	started    time.Time
	afterClose func()
}

func canMatchSong(song structs.Song) bool {
	return song.Id > 0 && !song.UnMatched && song.DirectURL == "" && song.RSS == nil && song.DjRadioEpisodeId == 0
}

func matchTitle(kind togetherpkg.RoomKind) string {
	if kind == togetherpkg.KindDouble {
		return model.T(MsgTogetherMatchDouble)
	}
	return model.T(MsgTogetherMatchMulti)
}

func (n *Netease) startTogetherMatch(song structs.Song, kind togetherpkg.RoomKind) model.Page {
	if !canMatchSong(song) {
		notifyTogether(MsgTogetherMatchNoSong, notify.ToastWarning)
		return nil
	}
	if n.userID() == 0 {
		page, _ := n.ToLoginPage(func() model.Page {
			if n.userID() != 0 {
				return n.startTogetherMatch(song, kind)
			}
			return nil
		})
		return page
	}
	attempt, err := n.together.StartMatch(n.userID(), song.Id, kind)
	if err != nil {
		n.notifyMatchError(kind, err)
		return nil
	}
	match := &togetherMatch{attempt: attempt, kind: kind, title: commentFlat(songWindowTitle(song, song.Name)), started: time.Now()}
	n.match = match
	n.showMatchPopup(match)
	// Menu and post-login callbacks cannot return a command. Bootstrap the
	// first wait through the program, even when the player ticker is paused.
	if program := n.program; program != nil {
		go func() { program.Send(match.next()) }()
	}
	return nil
}

func (m *togetherMatch) next() tea.Msg {
	select {
	case <-m.attempt.Done():
	case <-time.After(time.Second):
	}
	return m
}

func (n *Netease) showMatchPopup(match *togetherMatch) {
	waiting := model.Tf(MsgTogetherMatchWaiting, int(time.Since(match.started)/time.Second))
	popup, err := model.NewPopup(model.PopupSpec{
		Title:         matchTitle(match.kind),
		Content:       truncateDisplay(match.title, 42) + "\n\n" + waiting,
		MaxWidth:      50,
		DisableResize: true,
		CloseKeys:     []string{"esc", "q", "Q", "ctrl+c"},
		Actions:       []model.PopupAction{{ID: "cancel", Label: model.T(MsgTogetherMatchCancel), IsCancel: true}},
		OnResult: func(result model.PopupResult) {
			if n.match != match {
				return
			}
			n.match = nil
			match.attempt.Cancel()
			if result.Key == "ctrl+c" {
				go n.Quit()
			} else if match.afterClose != nil {
				match.afterClose()
			}
		},
	})
	if err != nil {
		n.match = nil
		match.attempt.Cancel()
		n.notifyMatchError(match.kind, err)
		return
	}
	n.ShowPopup(popup)
}

func (n *Netease) updateTogetherMatch(match *togetherMatch) (model.Page, tea.Cmd) {
	if n.match != match {
		return nil, nil
	}
	n.DismissPopup()
	select {
	case <-match.attempt.Done():
		n.match = nil
		if match.afterClose != nil {
			defer match.afterClose()
		}
	default:
		n.showMatchPopup(match)
		return nil, match.next
	}
	if err := n.together.FinishMatch(match.attempt, n.userID()); err != nil {
		if !errors.Is(err, context.Canceled) {
			n.notifyMatchError(match.kind, err)
		}
		return nil, n.RerenderCmd(false)
	}
	notifyTogether(MsgTogetherJoinOK, notify.ToastSuccess)
	return n.openTogetherRoom()
}

func (n *Netease) syncTogetherMenu() {
	main := n.MustMain()
	if menu, ok := main.CurMenu().(*TogetherMenu); ok {
		room, active := n.together.RoomInfo()
		menu.status = togetherpkg.Status{Room: room, InRoom: active}
		menu.buildMenus()
		main.RefreshMenuList()
		main.SetSelectedIndex(0)
	}
}

func (n *Netease) notifyMatchError(kind togetherpkg.RoomKind, err error) {
	message := strings.TrimPrefix(commentFlat(err.Error()), togetherpkg.ErrMatchRejected.Error()+"：")
	level := notify.ToastError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		message, level = model.T(MsgTogetherMatchTimeout), notify.ToastWarning
	case errors.Is(err, togetherpkg.ErrMatchLogin):
		message, level = model.T(MsgTogetherNeedLogin), notify.ToastWarning
	}
	// Foxful clips the title to one line. Keep the reason in the body.
	width := n.Options().NotificationOptions.MaxWidth
	if width == 0 {
		width = min(n.WindowWidth()/3, 60)
	}
	notify.Notify(notify.NotifyContent{Title: matchTitle(kind), Text: ansi.Hardwrap(message, max(20, width)-4, true), Level: level})
}
