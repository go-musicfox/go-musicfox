package ui

import (
	"fmt"
	"strings"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

var symbolCheckPresets = [...]symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII}

func resolveSymbolCheckPreset(preset symbol.Preset) (*symbol.Set, error) {
	registry := configs.CurrentThemeRegistry()
	if theme, ok := registry.Get(registry.CurrentName(style.HasDarkBackground())); ok {
		return theme.Symbols.ResolveSymbols(preset)
	}
	return (configs.ThemeSymbols{}).ResolveSymbols(preset)
}

// symbolCheckCode keeps custom symbols literal even when they contain Markdown
// delimiters, backticks, or table separators.
func symbolCheckCode(value string) string {
	longest, run := 0, 0
	for _, r := range value {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	return fence + " " + strings.ReplaceAll(value, "|", "\\|") + " " + fence
}

func buildSymbolCheckMarkdown() string {
	set := symbol.Current()
	definitions := symbol.Definitions()
	failed, custom := 0, 0
	for _, def := range definitions {
		if symbol.Validate(def.Name, set.Get(def.Key)) != nil {
			failed++
		}
		if set.Get(def.Key) != configs.DefaultSymbolValue(set.Preset(), def.Key) {
			custom++
		}
	}
	var md strings.Builder
	fmt.Fprintf(&md, "# %s\n\n%s\n\n**%s**\n\n%s\n\n%s\n\n## %s\n\n", model.T(MsgSymbolCheckTitle), model.T(MsgSymbolCheckIntro), model.Tf(MsgSymbolCheckPreset, set.Preset()), model.T(MsgSymbolCheckGuide), model.Tf(MsgSymbolCheckSummary, len(definitions)-failed, failed, custom), model.T(MsgSymbolCheckSample))
	md.WriteString("~~~text\n")
	md.WriteString(strings.Join([]string{set.Get(symbol.Previous), set.Get(symbol.Play), set.Get(symbol.Pause), set.Get(symbol.Next), set.Get(symbol.Favorite)}, "  ") + "\n")
	for _, key := range []symbol.Key{symbol.ProgressFull, symbol.Horizontal, symbol.Vertical} {
		md.WriteString("|" + strings.Repeat(set.Get(key), 8) + "|\n")
	}
	md.WriteString("~~~\n\n" + model.T(MsgSymbolCheckColumn) + "\n| --- | --- | ---: | --- |\n")
	for _, def := range definitions {
		value := set.Get(def.Key)
		display := value
		if display == "" {
			display = model.T(MsgSymbolCheckHidden)
		} else if strings.TrimSpace(display) == "" {
			display = model.T(MsgSymbolCheckSpace)
		}
		source := model.T(MsgSymbolCheckDefault)
		if value != configs.DefaultSymbolValue(set.Preset(), def.Key) {
			source = model.T(MsgSymbolCheckCustom)
		}
		fmt.Fprintf(&md, "| %s | %s | %d | %s |\n", def.Name, symbolCheckCode(display), ansi.StringWidth(value), source)
	}
	return md.String()
}

func (n *Netease) symbolCheckPopupSpec(message string) model.MarkdownPopupSpec {
	width, height := responsivePopupSize(n.WindowWidth(), n.WindowHeight())
	content := buildSymbolCheckMarkdown()
	if message != "" {
		content = symbolCheckCode(message) + "\n\n" + content
	}
	spec := model.MarkdownPopupSpec{
		Title: model.T(MsgSymbolCheckTitle), MarkdownContent: content,
		MarkdownDarkStyle: configs.GetCurrentMarkdownTheme(true), MarkdownLightStyle: configs.GetCurrentMarkdownTheme(false),
		MaxWidth: width, MaxHeight: height, ResizeFunc: responsivePopupSize,
		Anchor: model.AnchorCenter, CloseKeys: []string{"esc", "q"},
	}
	activePreset := symbol.Current().Preset()
	for _, preset := range symbolCheckPresets {
		label := model.Tf(MsgSymbolCheckUse, preset)
		if preset == activePreset {
			label = symbol.Get(symbol.Selected) + " " + label
		}
		spec.Actions = append(spec.Actions, model.PopupAction{ID: string(preset), Label: label, Selected: preset == activePreset})
	}
	spec.Actions = append(spec.Actions, model.PopupAction{ID: "close", Label: model.T(MsgSymbolCheckClose), IsCancel: true})
	spec.OnResult = func(result model.PopupResult) {
		for _, preset := range symbolCheckPresets {
			if result.ActionID != string(preset) {
				continue
			}
			var feedback string
			if err := n.switchSymbolPreset(preset); err != nil {
				feedback = model.T(MsgSymbolCheckSaveFailed) + ": " + err.Error()
			} else {
				feedback = model.Tf(MsgSymbolCheckSaved, preset)
			}
			n.showSymbolCheckPopup(feedback)
			return
		}
	}
	return spec
}

func (n *Netease) showSymbolCheckPopup(message string) {
	popup, err := model.NewMarkdownPopup(n.symbolCheckPopupSpec(message))
	if err != nil {
		n.Notify(model.NotificationSpec{Level: model.NotificationError, Title: model.T(MsgSymbolCheckTitle), Message: err.Error()})
		return
	}
	n.ShowPopup(popup)
}

func showSymbolCheckPopup(n *Netease) { n.showSymbolCheckPopup("") }
