package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func TestPlaybarHoverNavigationUsesThemeColor(t *testing.T) {
	app, n := newFormPageTestApp(t)
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	song := structs.Song{Id: 1, Name: "Track", Artists: []structs.Artist{{Name: "Artist"}}}
	state := songInfoTestState{song: song}
	renderer := NewSongInfoRenderer(n, state)
	for _, color := range []string{"#123456", "#8A3971"} {
		theme := style.DefaultDarkTheme()
		theme.Custom = configs.AppCustomStyles{PlaybarHover: style.Highlight{Fg: lipgloss.Color(color)}}
		style.SetStyleSet(style.NewStyleSet(theme))
		for _, tc := range []struct {
			element    PlaybarElement
			text       string
			navigation bool
		}{
			{PlaybarElementSongName, "Track", true}, {PlaybarElementArtist, "Artist", true},
			{PlaybarElementMode, "[列表循环]", false}, {PlaybarElementState, strings.TrimSpace(playbarStateText(state.State())), false},
			{PlaybarElementHeart, strings.TrimSpace(playbarFavoriteText()), false},
		} {
			n.playbarHoveredElement = tc.element
			view, _ := renderer.View(app, app.MustMain())
			plain := ansi.Strip(view)
			i := strings.Index(plain, tc.text)
			if i < 0 {
				t.Fatalf("missing %q", tc.text)
			}
			cell := formStyledScreen(view).CellAt(lipgloss.Width(plain[:i]), 0)
			if cell == nil || !colorsEqual(cell.Style.Fg, lipgloss.Color(color)) {
				t.Fatalf("%v hover did not use theme color %s: %v", tc.element, color, cell)
			}
			if got := cell.Style.Underline != ansi.UnderlineNone; got != tc.navigation {
				t.Fatalf("%v underline=%v navigation=%v", tc.element, got, tc.navigation)
			}
		}
	}
}

func TestStatusHoverUsesConfiguredThemeHighlight(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	n.player.netease = n
	n.player.InitSongManager(0, []structs.Song{{Id: 1}})
	if _, ok := n.together.Resume(2); !ok {
		t.Fatal("room unavailable")
	}
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	queue := &queueQualityStatusBarComponent{player: n.player}
	room := &togetherStatusBarComponent{netease: n}
	for _, color := range []string{"#125634", "#A32A71"} {
		theme := style.DefaultDarkTheme()
		theme.MenuItemHover = style.Highlight{Fg: lipgloss.Color(color), Underline: style.BoolPtr(false)}
		theme.StatusBarBreadcrumbHover.Fg = lipgloss.Color("#FEDCBA")
		style.SetStyleSet(style.NewStyleSet(theme))
		start, _ := queue.queueBounds()
		queue.UpdateHover(start, 0)
		room.UpdateHover(0, 0)
		for _, entry := range []struct {
			view   string
			needle string
		}{{queue.View(app, app.MustMain()), "[1/1]"}, {room.View(app, app.MustMain()), room.text()}} {
			plain := ansi.Strip(entry.view)
			i := strings.Index(plain, entry.needle)
			cell := formStyledScreen(entry.view).CellAt(lipgloss.Width(plain[:i]), 0)
			if cell == nil || !colorsEqual(cell.Style.Fg, lipgloss.Color(color)) || cell.Style.Underline == ansi.UnderlineNone {
				t.Fatalf("status navigation hover ignored theme/semantics: %v", cell)
			}
		}
	}
}

func TestContextActionsDeclareNavigationSemantics(t *testing.T) {
	app, n, _ := newMultiroomControlTestApp(t)
	menu := &multiroomSongsMenu{baseMenu: newBaseMenu(n), songs: []structs.Song{{Id: 1, Name: "Track"}}}
	app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Songs"})
	want := map[string]bool{"所属专辑": true, "所属歌手": true, "查看评论": true, "添加至歌单": true, "从歌单移除": true, "相似的歌曲": true, "搜索歌名": true, "推歌到房间": false, "下载": false, "添加到喜欢": false, "歌词摘录": false}
	for _, action := range buildSongActions(n, true) {
		for title, navigate := range want {
			if strings.HasSuffix(action.title.Title, title) {
				if action.navigate != navigate {
					t.Errorf("%s navigation=%v, want %v", title, action.navigate, navigate)
				}
				delete(want, title)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing action coverage: %v", want)
	}
	actions := []ActionItem{{title: model.MenuItem{Title: "Navigate"}, navigate: true}, {title: model.MenuItem{Title: "Action"}}}
	items := buildGroupItems("sel", "Header", actions, false)
	if !items[1].Navigate || items[2].Navigate {
		t.Fatal("context builder lost action semantics")
	}
	open := buildToastNotificationSpec(notify.NotifyContent{ActionLabel: "Open", Url: "https://example.com"}, notify.ToastInfo, func(string) error { return nil })
	copy := buildToastNotificationSpec(notify.NotifyContent{ActionLabel: "Copy", CopyText: "text"}, notify.ToastInfo, nil)
	if !open.Actions[0].Navigate || copy.Actions[0].Navigate {
		t.Fatal("URL and copy toast hover semantics not distinguished")
	}
}
