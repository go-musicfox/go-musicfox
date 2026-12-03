package ui

import (
	"strings"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/lyric"
	neteaseutil "github.com/go-musicfox/go-musicfox/utils/netease"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// currentLyricMarkLine returns the lyric line at the current playback position.
func currentLyricMarkLine(state lyric.State) (text string, startMs int64, translated string, ok bool) {
	if state.YRCEnabled && state.YRCLineIndex >= 0 && state.YRCLineIndex < len(state.YRCLines) {
		line := state.YRCLines[state.YRCLineIndex]
		var builder strings.Builder
		for _, word := range line.Words {
			builder.WriteString(word.Word)
		}
		if builder.Len() > 0 {
			return builder.String(), line.StartTime, line.TranslatedLyric, true
		}
	}
	if state.CurrentIndex >= 0 && state.CurrentIndex < len(state.Fragments) {
		fragment := state.Fragments[state.CurrentIndex]
		if fragment.Content != "" {
			return fragment.Content, fragment.StartTimeMs, state.TranslatedFragments[fragment.StartTimeMs], true
		}
	}
	return "", 0, "", false
}

// markCurrentLyric adds the currently playing lyric line to the lyric book.
func markCurrentLyric(n *Netease) model.Page {
	main := n.MustMain()
	if _struct.CheckUserInfo(n.user) == _struct.NeedLogin {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkNeedLogin),
			Level: notify.ToastWarning,
		})
		page, _ := n.ToLoginPage(EnterMenuCallback(main))
		return page
	}

	song := n.player.CurSong()
	if song.Id <= 0 {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkUnsupported),
			Level: notify.ToastWarning,
		})
		return nil
	}

	text, startMs, translated, ok := currentLyricMarkLine(n.lyricService.State())
	if !ok {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkNoLyric),
			Level: notify.ToastWarning,
		})
		return nil
	}

	switch code := neteaseutil.MarkLyricExcerpt(song.Id, text, startMs, translated); code {
	case _struct.Success:
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkSuccess),
			Level: notify.ToastSuccess,
		})
	case _struct.NeedLogin:
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkNeedLogin),
			Level: notify.ToastWarning,
		})
		page, _ := n.ToLoginPage(EnterMenuCallback(main))
		return page
	default:
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgLyricMarkFailed),
			Level: notify.ToastError,
		})
	}
	return nil
}
