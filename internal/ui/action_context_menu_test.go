package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestBuildGroupItems(t *testing.T) {
	actions := []ActionItem{
		{title: model.MenuItem{Title: "下载"}, group: "download"},
		{title: model.MenuItem{Title: "分享", Subtitle: "当前歌曲"}, group: "share"},
	}

	items := buildGroupItems("sel", "当前选中：「歌曲」", actions, false)
	// 移除段内分隔符后：Header + 2个操作项 = 3项（不再有 group 分隔线）
	if len(items) != 3 {
		t.Fatalf("context item count = %d, want 3", len(items))
	}
	if !items[0].Header || items[0].Label != "当前选中：「歌曲」" {
		t.Errorf("header = %#v, want current selection header", items[0])
	}
	if got, want := items[1].ID, "sel:0"; got != want {
		t.Errorf("first context ID = %q, want %q", got, want)
	}
	if got, want := items[2].Label, itemIndent+"分享 当前歌曲"; got != want {
		t.Errorf("second context label = %q, want %q", got, want)
	}
}

func TestGenericContextMenuItemsExcludePlaybackControls(t *testing.T) {
	items := appendContextMenuGlobalItems(nil, false)
	if len(items) != 3 {
		t.Fatalf("empty-playlist generic item count = %d, want refresh + switchTheme + symbolCheck", len(items))
	}
	if got, want := items[0].ID, "generic:refresh"; got != want {
		t.Fatalf("first generic item ID = %q, want %q", got, want)
	}
	if got, want := items[1].ID, "generic:switchTheme"; got != want {
		t.Fatalf("second generic item ID = %q, want %q", got, want)
	}
	if got := items[len(items)-1]; got.ID != "generic:symbolCheck" || got.Navigate {
		t.Fatalf("last utility should open symbol popup without page navigation: %+v", got)
	}

	withPlaylist := appendContextMenuGlobalItems(nil, true)
	if len(withPlaylist) == 0 || !withPlaylist[0].Header || withPlaylist[0].Label != actionIconPrefix(symbol.Controls)+"播放控制" {
		t.Fatalf("non-empty playlist is missing playback controls: %#v", withPlaylist)
	}
}

func TestSongTitleBriefUsesCornerBrackets(t *testing.T) {
	if got, want := songTitleBrief("歌曲"), "「歌曲」"; got != want {
		t.Fatalf("songTitleBrief = %q, want %q", got, want)
	}
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		got := songTitleBrief(strings.Repeat("中🙂e\u0301", 20))
		if !strings.HasPrefix(got, "「") || !strings.HasSuffix(got, symbol.Get(symbol.Ellipsis)+"」") {
			t.Errorf("%s title lost brackets or truncation: %q", preset, got)
		}
		if lipgloss.Width(got) > 40+lipgloss.Width("「」") {
			t.Errorf("%s title exceeds display budget: %q", preset, got)
		}
	}
}

func TestUnicodeContextActionsUseAlignedTextSymbols(t *testing.T) {
	previous, locale := symbol.CurrentPreset(), model.DefaultCatalog().Locale()
	symbol.SetPreset(symbol.Unicode)
	t.Cleanup(func() { symbol.SetPreset(previous); model.SetLocale(locale) })
	SetupI18n("zh")
	actions := buildSongActions(&Netease{}, true)
	actions = append(actions, ActionItem{title: model.MenuItem{Title: actionIconPrefix(symbol.Share) + "分享"}},
		ActionItem{title: model.MenuItem{Title: actionIconPrefix(symbol.ExternalLink) + "在网页打开"}})
	items := buildGroupItems("song", "当前播放", actions, false)
	items = append(items, buildGenericGroupItems(true)...)
	items = append(items, genericContextMenuItems()...)
	for _, item := range items {
		if item.Header || item.Separator {
			continue
		}
		label := strings.TrimPrefix(item.Label, itemIndent)
		icon, text, ok := strings.Cut(label, " ")
		if !ok || text == "" {
			t.Fatalf("action is missing icon or text: %q", item.Label)
		}
		if got := lipgloss.Width(icon); got != 1 {
			t.Errorf("action %q has %d-column icon, want one column", item.Label, got)
		}
		if got := lipgloss.Width(strings.TrimSuffix(label, text)); got != 2 {
			t.Errorf("action text starts at column %d, want 2: %q", got, item.Label)
		}
	}
}

type actionSymbolTestMenu struct {
	model.DefaultMenu
	items []model.ContextMenuItem
}

func (*actionSymbolTestMenu) GetMenuKey() string { return "action-symbol-test" }

func (m *actionSymbolTestMenu) MenuViews() []model.MenuItem {
	return []model.MenuItem{{Title: "歌曲"}}
}

func (m *actionSymbolTestMenu) ContextMenuItems(*model.App, int) []model.ContextMenuItem {
	return m.items
}

func TestContextSymbolRowsFitPresetWidths(t *testing.T) {
	previous, locale := symbol.CurrentPreset(), model.DefaultCatalog().Locale()
	t.Cleanup(func() {
		symbol.SetPreset(previous)
		model.SetLocale(locale)
		style.SetStyleSet(style.DefaultStyleSet())
	})
	SetupI18n("zh")
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			symbol.SetPreset(preset)
			style.SetStyleSet(style.DefaultStyleSet())
			items := buildGroupItems("song", "当前播放", buildSongActions(&Netease{}, true), false)
			items = appendContextMenuGlobalItems(items, true)
			for _, width := range []int{18, 40, 100} {
				menu := &actionSymbolTestMenu{items: items}
				app, _ := newFormPageTestApp(t, func(opts *model.Options) { opts.MainMenu = menu })
				app.Update(tea.WindowSizeMsg{Width: width, Height: 40})
				app.Update(tea.MouseClickMsg(tea.Mouse{X: 1, Y: 1, Button: tea.MouseRight}))
				view := ansi.Strip(app.View().Content)
				if !strings.Contains(view, "当前播放") || !strings.Contains(view, "下载") ||
					width >= 40 && (!strings.Contains(view, "所属专辑") || !strings.Contains(view, "添加至歌单")) {
					t.Fatalf("context actions missing at width %d: %q", width, view)
				}
				for _, line := range strings.Split(view, "\n") {
					if got := lipgloss.Width(line); got > width {
						t.Fatalf("context row width=%d, terminal=%d: %q", got, width, line)
					}
				}
				if preset == symbol.Unicode && strings.ContainsAny(view, "💿🎤💬👍👎▏▕") {
					t.Fatalf("Unicode popup contains emoji or decorative edges: %q", view)
				}
			}
		})
	}
}

func TestASCIIContextActionsUseBasicAlignedSymbols(t *testing.T) {
	previous, locale := symbol.CurrentPreset(), model.DefaultCatalog().Locale()
	symbol.SetPreset(symbol.ASCII)
	SetupI18n("zh")
	t.Cleanup(func() { symbol.SetPreset(previous); model.SetLocale(locale) })
	want := []string{"所属专辑", "所属歌手", "查看评论", "收藏专辑", "取消收藏专辑",
		"收藏歌手", "取消收藏歌手", "下载", "下载歌词", "添加到喜欢", "从喜欢移除",
		"标记为不喜欢", "添加至歌单", "从歌单移除", "相似的歌曲", "搜索歌名"}
	keys := []symbol.Key{symbol.Album, symbol.Artist, symbol.Comment, symbol.Favorite, symbol.Unfavorite,
		symbol.Favorite, symbol.Unfavorite, symbol.Download, symbol.Lyrics, symbol.Like, symbol.Unlike,
		symbol.Dislike, symbol.AddToPlaylist, symbol.RemoveFromPlaylist, symbol.Similar, symbol.Search}
	actions := buildSongActions(&Netease{}, true)
	if len(actions) != len(want) {
		t.Fatalf("song action count = %d, want %d", len(actions), len(want))
	}
	items := buildGroupItems("song", "当前播放：「artist album」", actions, false)
	if items[0].Label != "当前播放：「artist album」" {
		t.Fatalf("user content changed: %q", items[0].Label)
	}
	for i, text := range want {
		label := symbol.Get(keys[i]) + " " + text
		if got := actions[i].title.Title; got != label {
			t.Errorf("action title = %q, want %q", got, label)
		}
		if got := items[i+1].Label; got != itemIndent+label {
			t.Errorf("group label = %q, want aligned %q", got, itemIndent+label)
		}
	}
	controls := buildGenericGroupItems(false)
	for i, text := range []string{"= 播放控制", itemIndent + "> 播放/暂停", itemIndent + "< 上一首", itemIndent + "> 下一首"} {
		if controls[i].Label != text {
			t.Errorf("playback label = %q, want %q", controls[i].Label, text)
		}
	}
	global := genericContextMenuItems()
	if global[0].Label != "@ 刷新当前列表" || global[1].Label != "= 切换主题" {
		t.Errorf("global labels do not use basic symbols: %+v", global)
	}
	if got := selectedContextTitle(&actionSymbolTestMenu{}, 0); got != "+ 当前选中：「歌曲」" {
		t.Errorf("selection header = %q", got)
	}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont} {
		symbol.SetPreset(preset)
		if got := buildSongActions(&Netease{}, true)[0].title.Title; got != symbol.Get(symbol.Album)+" 所属专辑" {
			t.Errorf("%s action lost its icon: %q", preset, got)
		}
	}
}
