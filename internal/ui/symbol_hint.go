package ui

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	mfoxapp "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
)

const (
	// nerdFontHintTimeout is only used when mouse events are disabled: the
	// notification is then undismissable, so it must not persist forever.
	nerdFontHintTimeout = 15 * time.Second
	nerdFontHintOpenID  = "open-symbol-check"

	nerdFontHintHead        = "图标显示异常？"
	nerdFontHintInstruction = "把 theme.symbolPreset 改为 unicode 或 ascii"
)

// nerdFontHintMessage mirrors foxful-cli's notification body width:
// maxWidth = min(termWidth/3, 60), body = max(maxWidth-4, 10).
func nerdFontHintMessage(termWidth int) string {
	contentWidth := max(min(termWidth/3, 60)-4, 10)
	// The renderer truncates overlong lines instead of wrapping them, so keep
	// the instruction on one line only when it fits; otherwise split it.
	if contentWidth >= ansi.StringWidth(nerdFontHintInstruction) {
		return nerdFontHintHead + "\n" + nerdFontHintInstruction
	}
	return nerdFontHintHead + "\n把 theme.symbolPreset\n改为 unicode\n或 ascii"
}

// kvStore is the narrow storage surface needed by the one-time hint.
type kvStore interface {
	GetByKVModel(kv storage.KVModel) ([]byte, error)
	SetByKVModel(kv storage.KVModel, data any) error
}

// maybeNotifyNerdFontHint shows a one-time visual check for nerd-font glyphs.
// Terminals expose no font coverage query, so the hint only asks the user to
// verify; "seen" is persisted so it never repeats.
func (n *Netease) maybeNotifyNerdFontHint(table kvStore, loading time.Duration) {
	if n.App == nil {
		return
	}
	var seen storage.SymbolHintSeen
	if data, err := table.GetByKVModel(storage.SymbolHintSeen{}); err == nil && len(data) > 0 {
		_ = json.Unmarshal(data, &seen)
	}
	if seen.Shown {
		return
	}
	if err := table.SetByKVModel(storage.SymbolHintSeen{}, storage.SymbolHintSeen{Shown: true}); err != nil {
		slog.Warn("persist nerd-font hint state failed", slogx.Error(err))
	}

	time.AfterFunc(max(loading, time.Second), func() {
		n.Notify(n.nerdFontHintSpec())
	})
}

func (n *Netease) nerdFontHintSpec() model.NotificationSpec {
	spec := model.NotificationSpec{
		Level:   model.NotificationInfo,
		Title:   model.T(MsgSymbolCheckTitle),
		Message: nerdFontHintMessage(n.WindowWidth()) + "\n" + model.T(MsgSymbolCheckEntryHint),
	}
	if configs.AppConfig != nil && configs.AppConfig.Main.EnableMouseEvent {
		spec.Actions = []model.NotificationAction{
			{ID: nerdFontHintOpenID, Label: model.T(MsgSymbolCheckStart)},
		}
		spec.OnAction = func(result model.NotificationActionResult) {
			if result.ActionID == nerdFontHintOpenID {
				if n.match != nil {
					n.match.afterClose = func() { showSymbolCheckPopup(n) }
					return
				}
				showSymbolCheckPopup(n)
			}
		}
	} else {
		spec.Timeout = nerdFontHintTimeout
	}
	return spec
}

// switchSymbolPreset applies a preset at runtime and persists it. It mirrors the
// theme switch path so the active theme's symbol overrides are resolved for the
// new preset and both the global and app-scoped style sets are republished.
func (n *Netease) switchSymbolPreset(preset symbol.Preset) error {
	if _, err := resolveSymbolCheckPreset(preset); err != nil {
		return err
	}
	if err := configs.SetTOMLValue(mfoxapp.ConfigFilePath(), []string{"theme", "symbolPreset"}, string(preset)); err != nil {
		n.Notify(model.NotificationSpec{
			Level: model.NotificationWarning, Title: model.T(MsgSymbolCheckSaveFailed),
			Message: err.Error(), Timeout: 8 * time.Second,
		})
		return err
	}
	symbol.SetPreset(preset)
	if configs.AppConfig != nil {
		configs.AppConfig.Theme.SymbolPreset = preset
	}
	registry := configs.CurrentThemeRegistry()
	syncActiveThemePair(n.App, registry)
	if ss := registry.CurrentStyleSet(style.HasDarkBackground()); ss != nil {
		style.SetStyleSet(*ss)
		n.SetStyleSet(*ss)
	} else {
		ss := style.CurrentStyleSet()
		ss.Symbols = symbol.Current()
		style.SetStyleSet(ss)
		n.SetStyleSet(ss)
	}
	n.Rerender(true)

	return nil
}
