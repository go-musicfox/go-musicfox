package ui

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	mfoxapp "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
)

const (
	// nerdFontHintTimeout is only used when mouse events are disabled: the
	// notification is then undismissable, so it must not persist forever.
	nerdFontHintTimeout   = 15 * time.Second
	nerdFontHintUnicodeID = "switch-symbol-unicode"
	nerdFontHintASCIIID   = "switch-symbol-ascii"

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

	app := n.App
	time.AfterFunc(max(loading, time.Second), func() {
		spec := model.NotificationSpec{
			Level:   model.NotificationInfo,
			Title:   "符号显示自检",
			Message: nerdFontHintMessage(app.WindowWidth()),
		}
		// The close button and action buttons are mouse-only. Keep the hint
		// until the user closes it when mouse events are available; otherwise
		// fall back to a timeout so it cannot block the screen forever.
		if configs.AppConfig != nil && configs.AppConfig.Main.EnableMouseEvent {
			spec.Actions = []model.NotificationAction{
				{ID: nerdFontHintUnicodeID, Label: "切换为 unicode"},
				{ID: nerdFontHintASCIIID, Label: "切换为 ascii"},
			}
			spec.OnAction = func(result model.NotificationActionResult) {
				switch result.ActionID {
				case nerdFontHintUnicodeID:
					n.switchSymbolPreset(symbol.Unicode)
				case nerdFontHintASCIIID:
					n.switchSymbolPreset(symbol.ASCII)
				}
			}
		} else {
			spec.Timeout = nerdFontHintTimeout
		}
		app.Notify(spec)
	})
}

// switchSymbolPreset applies a preset at runtime and persists it. It mirrors the
// theme switch path so the active theme's symbol overrides are resolved for the
// new preset and both the global and app-scoped style sets are republished.
func (n *Netease) switchSymbolPreset(preset symbol.Preset) {
	symbol.SetPreset(preset)
	if configs.AppConfig != nil {
		configs.AppConfig.Theme.SymbolPreset = preset
	}

	registry := configs.CurrentThemeRegistry()
	syncActiveThemePair(n.App, registry)
	if ss := registry.CurrentStyleSet(style.HasDarkBackground()); ss != nil {
		style.SetStyleSet(*ss)
		n.App.SetStyleSet(*ss)
	}
	n.Rerender(true)

	if err := configs.SetTOMLValue(mfoxapp.ConfigFilePath(), []string{"theme", "symbolPreset"}, string(preset)); err != nil {
		slog.Warn("persist symbol preset failed", "preset", preset, slogx.Error(err))
		n.App.Notify(model.NotificationSpec{
			Level:   model.NotificationWarning,
			Title:   "符号预设保存失败",
			Message: "本次运行已切换，重启后会恢复",
			Timeout: 8 * time.Second,
		})
	}
}
