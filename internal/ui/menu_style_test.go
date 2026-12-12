package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestStyleSubListMenuMapsParentAndChildren(t *testing.T) {
	base := newBaseMenu(nil)
	parent := structs.StyleTag{
		Id:   1000,
		Name: "流行",
		Children: []structs.StyleTag{
			{Id: 1020, Name: "华语流行"},
			{Id: 1009, Name: "粤语流行"},
		},
	}
	menu := NewStyleSubListMenu(base, parent)
	if got := len(menu.MenuViews()); got != 3 {
		t.Fatalf("got %d menu items, want 3 (all + 2 children)", got)
	}
	if menu.GetMenuKey() != "style_sub_list_1000" {
		t.Errorf("GetMenuKey = %q", menu.GetMenuKey())
	}

	parentDetail, ok := menu.SubMenu(nil, 0).(*StyleDetailMenu)
	if !ok {
		t.Fatalf("index 0 returned %T, want *StyleDetailMenu", menu.SubMenu(nil, 0))
	}
	if parentDetail.tagID != parent.Id {
		t.Errorf("parent detail tagID = %d, want %d", parentDetail.tagID, parent.Id)
	}

	childDetail, ok := menu.SubMenu(nil, 2).(*StyleDetailMenu)
	if !ok {
		t.Fatalf("index 2 returned %T, want *StyleDetailMenu", menu.SubMenu(nil, 2))
	}
	if childDetail.tagID != 1009 {
		t.Errorf("child detail tagID = %d, want 1009", childDetail.tagID)
	}
	if menu.SubMenu(nil, 3) != nil {
		t.Error("out-of-range index should return nil")
	}
}

func TestStyleListMenuChoosesSubListOrDetail(t *testing.T) {
	menu := NewStyleListMenu(newBaseMenu(nil))
	menu.tags = []structs.StyleTag{
		{Id: 1, Name: "流行", Children: []structs.StyleTag{{Id: 2, Name: "华语流行"}}},
		{Id: 3, Name: "摇滚"},
	}
	menu.buildMenus()

	if _, ok := menu.SubMenu(nil, 0).(*StyleSubListMenu); !ok {
		t.Errorf("tag with children returned %T, want *StyleSubListMenu", menu.SubMenu(nil, 0))
	}
	detail, ok := menu.SubMenu(nil, 1).(*StyleDetailMenu)
	if !ok {
		t.Fatalf("tag without children returned %T, want *StyleDetailMenu", menu.SubMenu(nil, 1))
	}
	if detail.tagID != 3 {
		t.Errorf("detail tagID = %d, want 3", detail.tagID)
	}
	if menu.SubMenu(nil, 2) != nil {
		t.Error("out-of-range index should return nil")
	}
}

func TestStyleDetailMenuMapsTabs(t *testing.T) {
	menu := NewStyleDetailMenu(newBaseMenu(nil), 1000)
	if got := len(menu.MenuViews()); got != 3 {
		t.Fatalf("got %d tabs, want 3", got)
	}
	if _, ok := menu.SubMenu(nil, 0).(*StyleSongMenu); !ok {
		t.Errorf("songs tab returned %T", menu.SubMenu(nil, 0))
	}
	if _, ok := menu.SubMenu(nil, 1).(*StylePlaylistMenu); !ok {
		t.Errorf("playlists tab returned %T", menu.SubMenu(nil, 1))
	}
	if _, ok := menu.SubMenu(nil, 2).(*StyleArtistMenu); !ok {
		t.Errorf("artists tab returned %T", menu.SubMenu(nil, 2))
	}
}

func TestStyleListMenusHaveStableKeys(t *testing.T) {
	tests := []struct {
		menu Menu
		want string
	}{
		{NewStyleListMenu(newBaseMenu(nil)), "style_list"},
		{NewStyleSongMenu(newBaseMenu(nil), 1000), "style_songs_1000"},
		{NewStylePlaylistMenu(newBaseMenu(nil), 1000), "style_playlists_1000"},
		{NewStyleArtistMenu(newBaseMenu(nil), 1000), "style_artists_1000"},
		{NewDailyStyleRecommendMenu(newBaseMenu(nil)), "daily_style_songs"},
	}
	for _, tc := range tests {
		if got := tc.menu.GetMenuKey(); got != tc.want {
			t.Errorf("%T GetMenuKey = %q, want %q", tc.menu, got, tc.want)
		}
	}
}

func TestStylePreferencePageSelectsInitialCategory(t *testing.T) {
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "流行"},
				{CategoryID: 1000, TagID: 10008, Name: "摇滚"},
			}},
			{ID: 2000, Name: "语种", Tags: []ne.StyleRecommendTag{
				{CategoryID: 2000, TagID: 20001, Name: "华语"},
			}},
		},
		CategoryID:     2000,
		SelectedTagIDs: []int64{10001, 20001},
	}
	page := NewStylePreferencePage(nil, nil, cfg)
	if page.active != 1 || page.categoryID != 2000 {
		t.Fatalf("active=%d categoryID=%d, want 1/2000", page.active, page.categoryID)
	}
	if len(page.selected) != 1 || page.selected[0] != 20001 {
		t.Errorf("selected = %v, want [20001]", page.selected)
	}
	if page.multi == nil {
		t.Fatal("multi-select was not initialized")
	}
}

func TestStylePreferencePageCategorySelection(t *testing.T) {
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "流行"},
			}},
			{ID: 2000, Name: "语种", Tags: []ne.StyleRecommendTag{
				{CategoryID: 2000, TagID: 20001, Name: "华语"},
			}},
		},
		CategoryID:     1000,
		SelectedTagIDs: []int64{10001},
	}
	page := NewStylePreferencePage(nil, nil, cfg)

	// Switching tabs without selecting preserves the first category locally.
	page.tabs.SetActive(1)
	page.categoryChanged()
	if page.categoryID != 2000 || len(page.selected) != 0 {
		t.Errorf("categoryID=%d selected=%v, want 2000/empty", page.categoryID, page.selected)
	}
	page.tabs.SetActive(0)
	page.categoryChanged()
	if page.categoryID != 1000 || len(page.selected) != 1 || page.selected[0] != 10001 {
		t.Errorf("categoryID=%d selected=%v, want 1000/[10001]", page.categoryID, page.selected)
	}

	// Selecting in another tab replaces the local selection because only one
	// category can be saved.
	page.tabs.SetActive(1)
	page.categoryChanged()
	_, _ = page.multi.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	page.syncSelections()
	page.tabs.SetActive(0)
	page.categoryChanged()
	if page.categoryID != 1000 || len(page.selected) != 0 {
		t.Errorf("categoryID=%d selected=%v, want 1000/empty", page.categoryID, page.selected)
	}
	page.tabs.SetActive(1)
	page.categoryChanged()
	if page.categoryID != 2000 || len(page.selected) != 1 || page.selected[0] != 20001 {
		t.Errorf("categoryID=%d selected=%v, want 2000/[20001]", page.categoryID, page.selected)
	}
}

func TestStylePreferencePageHuhToggle(t *testing.T) {
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "流行"},
				{CategoryID: 1000, TagID: 10008, Name: "摇滚"},
			}},
		},
		CategoryID: 1000,
	}
	page := NewStylePreferencePage(nil, nil, cfg)
	if _, _ = page.multi.Update(tea.KeyPressMsg{Code: tea.KeySpace}); len(page.selected) != 1 || page.selected[0] != 10001 {
		t.Fatalf("selected = %v, want [10001]", page.selected)
	}
}

func TestStylePreferencePageMouse(t *testing.T) {
	app, n := newFormPageTestApp(t)
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "流行"},
				{CategoryID: 1000, TagID: 10008, Name: "摇滚"},
			}},
			{ID: 2000, Name: "情绪", Tags: []ne.StyleRecommendTag{
				{CategoryID: 2000, TagID: 20001, Name: "开心"},
			}},
		},
		CategoryID: 1000,
	}
	page := NewStylePreferencePage(n, nil, cfg)
	_ = page.View(app)

	// Click the first visible tag row.
	_, _ = page.Update(tea.MouseClickMsg{
		X:      page.tabStarts[0],
		Y:      page.multiRowY,
		Button: tea.MouseLeft,
	}, app)
	if len(page.selected) != 1 || page.selected[0] != 10001 {
		t.Fatalf("tag click selected = %v, want [10001]", page.selected)
	}

	// Click the second category tab.
	_, _ = page.Update(tea.MouseClickMsg{
		X:      page.tabStarts[1],
		Y:      page.tabRowY,
		Button: tea.MouseLeft,
	}, app)
	if page.active != 1 || page.categoryID != 2000 {
		t.Fatalf("tab click active=%d categoryID=%d, want 1/2000", page.active, page.categoryID)
	}
	if len(page.selected) != 0 {
		t.Errorf("new category should start empty, got %v", page.selected)
	}

	// Switching back restores the previous category's selection.
	_, _ = page.Update(tea.MouseClickMsg{
		X:      page.tabStarts[0],
		Y:      page.tabRowY,
		Button: tea.MouseLeft,
	}, app)
	if page.active != 0 || len(page.selected) != 1 || page.selected[0] != 10001 {
		t.Errorf("restored active=%d selected=%v, want 0/[10001]", page.active, page.selected)
	}
}

func TestStylePreferencePageOverflowArrows(t *testing.T) {
	app, n := newFormPageTestApp(t)
	tags := make([]ne.StyleRecommendTag, 0, 21)
	for i := range 21 {
		tags = append(tags, ne.StyleRecommendTag{
			CategoryID: 1000,
			TagID:      int64(10000 + i),
			Name:       fmt.Sprintf("标签%02d", i),
		})
	}
	page := NewStylePreferencePage(n, nil, ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{{ID: 1000, Name: "曲风", Tags: tags}},
		CategoryID: 1000,
	})

	view := page.View(app)
	if !strings.Contains(view, symbol.Get(symbol.Down)) {
		t.Fatal("bottom overflow arrow missing")
	}
	if strings.Contains(view, symbol.Get(symbol.Up)) {
		t.Fatal("top overflow arrow should be hidden at the list start")
	}

	_, _ = page.multi.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	view = page.View(app)
	if !strings.Contains(view, symbol.Get(symbol.Up)) {
		t.Fatal("top overflow arrow missing after scrolling to the end")
	}
}

func TestStylePreferencePageView(t *testing.T) {
	app, n := newFormPageTestApp(t)
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "流行"},
				{CategoryID: 1000, TagID: 10008, Name: "摇滚"},
			}},
		},
		CategoryID:     1000,
		SelectedTagIDs: []int64{10001},
	}
	page := NewStylePreferencePage(n, nil, cfg)
	view := page.View(app)
	if !strings.Contains(view, "流行") || !strings.Contains(view, "摇滚") {
		t.Fatalf("view missing tag rows:\n%s", view)
	}
	if !strings.Contains(view, stylePreferenceCategoryIcon("曲风")+" 曲风") {
		t.Fatal("view missing semantic tab icon")
	}
	if zhMessages[MsgStylePreferenceSave] != "使用当前分类" {
		t.Fatalf("save label = %q, want %q", zhMessages[MsgStylePreferenceSave], "使用当前分类")
	}
	if page.saveEndX <= page.saveStartX {
		t.Errorf("save hitbox = [%d,%d], want non-empty", page.saveStartX, page.saveEndX)
	}
}

func TestStylePreferencePageFitsWindow(t *testing.T) {
	app, n := newFormPageTestApp(t)
	cfg := ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: []ne.StyleRecommendTag{
				{CategoryID: 1000, TagID: 10001, Name: "华语流行"},
				{CategoryID: 1000, TagID: 10002, Name: "欧美流行"},
				{CategoryID: 1000, TagID: 10003, Name: "日语流行"},
				{CategoryID: 1000, TagID: 10004, Name: "电音"},
				{CategoryID: 1000, TagID: 10005, Name: "嘻哈/说唱"},
			}},
			{ID: 2000, Name: "语种", Tags: []ne.StyleRecommendTag{
				{CategoryID: 2000, TagID: 20001, Name: "华语"},
			}},
		},
		CategoryID:     1000,
		SelectedTagIDs: []int64{10001},
	}
	page := NewStylePreferencePage(n, nil, cfg)

	for _, size := range []struct{ width, height int }{
		{120, 40},
		{50, 16},
		{40, 12},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			_, _ = app.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
			_, _ = page.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height}, app)
			view := ansi.Strip(page.View(app))
			lines := strings.Split(view, "\n")
			if len(lines) > size.height {
				t.Fatalf("page has %d lines, want <= %d:\n%s", len(lines), size.height, view)
			}
			for i, line := range lines {
				if width := runewidth.StringWidth(line); width > size.width {
					t.Fatalf("line %d width = %d, want <= %d: %q", i, width, size.width, line)
				}
			}
			if got := page.visibleMultiHeight(); got < 1 || got > 10 {
				t.Fatalf("multi height = %d, want 1..10", got)
			}
		})
	}
}

func TestStylePreferencePageResizeKeepsCursorVisible(t *testing.T) {
	previousLocale := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(previousLocale) })
	app, n := newFormPageTestApp(t)
	tags := make([]ne.StyleRecommendTag, 21)
	for i := range tags {
		tags[i] = ne.StyleRecommendTag{
			CategoryID: 1000,
			TagID:      int64(10000 + i),
			Name:       fmt.Sprintf("标签%02d", i),
		}
	}
	page := NewStylePreferencePage(n, nil, ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{
			{ID: 1000, Name: "曲风", Tags: tags},
			{ID: 2000, Name: "情绪", Tags: []ne.StyleRecommendTag{
				{CategoryID: 2000, TagID: 20001, Name: "欢快"},
			}},
			{ID: 3000, Name: "场景"},
			{ID: 4000, Name: "语种"},
			{ID: 5000, Name: "主题"},
		},
		CategoryID: 1000,
	})
	_ = page.View(app)
	for range 8 {
		_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyDown}, app)
	}
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeySpace}, app)

	for _, size := range []struct{ width, height int }{
		{140, 40}, {40, 12}, {80, 16}, {60, 32}, {200, 40},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			msg := tea.WindowSizeMsg{Width: size.width, Height: size.height}
			_, _ = app.Update(msg)
			_, _ = page.Update(msg, app)
			view := ansi.Strip(page.View(app))
			lines := strings.Split(view, "\n")
			if len(lines) > size.height {
				t.Fatalf("page has %d lines, want <= %d:\n%s", len(lines), size.height, view)
			}
			for i, line := range lines {
				if width := runewidth.StringWidth(line); width > size.width {
					t.Fatalf("line %d width = %d, want <= %d: %q", i, width, size.width, line)
				}
			}
			if !strings.Contains(view, stylePreferenceSelector()+stylePreferencePrefix(true)+tags[8].Name) {
				t.Fatalf("selected cursor is no longer visible after resize:\n%s", view)
			}
			if len(page.selected) != 1 || page.selected[0] != tags[8].TagID {
				t.Fatalf("resize changed selection: %v", page.selected)
			}
			visibleRowContaining(t, view, model.T(MsgStylePreferenceSave), size.height)
			visibleRowContaining(t, view, truncateDisplay(model.T(MsgStylePreferenceHint), min(size.width, stylePreferenceContentMaxWidth)), size.height)
			// Measure the rendered body, not a nominal container: its left and
			// right margins must balance even in terminals narrower than 100 cols.
			bodyWidth := 0
			for _, line := range lines[page.tabRowY:] {
				bodyWidth = max(bodyWidth, runewidth.StringWidth(strings.TrimSpace(line)))
			}
			wantStart := (size.width - bodyWidth) / 2
			if page.tabStarts[0] != wantStart || page.saveStartX != wantStart {
				t.Fatalf("body width %d: tabs/save start = %d/%d, want %d:\n%s", bodyWidth, page.tabStarts[0], page.saveStartX, wantStart, view)
			}

			// The first visible row must toggle the tag actually drawn there.
			first := page.tagIndexAt(page.multiRowY)
			if first < 0 || !strings.Contains(lines[page.multiRowY], tags[first].Name) {
				t.Fatalf("tag hitbox does not match the resized row:\n%s", view)
			}
			_, _ = page.Update(tea.MouseClickMsg{X: wantStart, Y: page.multiRowY, Button: tea.MouseLeft}, app)
			selected := strings.Contains(lines[page.multiRowY], stylePreferencePrefix(true))
			found := false
			for _, id := range page.selected {
				found = found || id == tags[first].TagID
			}
			if found == selected {
				t.Fatalf("click did not toggle visible tag %d: %v", first, page.selected)
			}
			_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeySpace}, app)
			// Restore the cursor before the next resize without resetting selection.
			_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyHome}, app)
			for range 8 {
				_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyDown}, app)
			}
		})
	}

	_, _ = page.Update(tea.MouseClickMsg{X: page.tabStarts[1], Y: page.tabRowY, Button: tea.MouseLeft}, app)
	if page.active != 1 {
		t.Fatalf("resized tab click selected category %d, want 1", page.active)
	}
	if view := ansi.Strip(page.View(app)); !strings.Contains(view, "欢快") || strings.Contains(view, tags[8].Name) {
		t.Fatalf("resized category view has stale tag rows:\n%s", view)
	}
}

func TestStyleDailyRecommendMenuReset(t *testing.T) {
	menu := NewDailyStyleRecommendMenu(newBaseMenu(nil))
	menu.songs = []structs.Song{{Id: 1}}
	menu.menus = []model.MenuItem{{Title: "song"}}
	menu.reset()
	if len(menu.songs) != 0 || len(menu.menus) != 0 || !menu.fetchTime.IsZero() {
		t.Errorf("reset left state: %+v", menu)
	}
}

func TestStyleRecommendHintOnlyAfterEntering(t *testing.T) {
	styleMenu := NewDailyStyleRecommendMenu(newBaseMenu(nil))
	menu := &MainMenu{
		menus:    []model.MenuItem{{Title: "曲风推荐"}},
		menuList: []Menu{styleMenu},
	}

	items := menu.MenuViews()
	if got := items[0].Subtitle; got != "" {
		t.Errorf("main menu subtitle = %q, want empty", got)
	}

	title := &model.MenuItem{Title: "曲风推荐"}
	styleMenu.FormatMenuItem(title)
	if got, want := title.Subtitle, model.T(MsgStyleRecommendHint); got != want {
		t.Errorf("entered menu title subtitle = %q, want %q", got, want)
	}
}

func TestMainMenuTitleKeepsAccountSubtitle(t *testing.T) {
	_, netease := newFormPageTestApp(t)
	menu := NewMainMenu(netease)

	title := &model.MenuItem{Title: "主菜单"}
	menu.FormatMenuItem(title)
	if title.Subtitle != "[未登录]" {
		t.Errorf("main menu title subtitle = %q, want [未登录]", title.Subtitle)
	}
}

func TestMainMenuHardcodedActionIndexes(t *testing.T) {
	_, netease := newFormPageTestApp(t)
	menu := NewMainMenu(netease)
	if menu.menus[mainMenuHelpIndex].Title != "帮助" {
		t.Errorf("mainMenuHelpIndex points to %q", menu.menus[mainMenuHelpIndex].Title)
	}
	if menu.menus[mainMenuCheckUpdateIndex].Title != "检查更新" {
		t.Errorf("mainMenuCheckUpdateIndex points to %q", menu.menus[mainMenuCheckUpdateIndex].Title)
	}
	if len(menu.menus) != len(menu.menuList) {
		t.Fatalf("menus=%d menuList=%d", len(menu.menus), len(menu.menuList))
	}
	for i, item := range menu.menus {
		if item.Title == "曲风推荐" {
			if i == 0 || menu.menus[i-1].Title != "曲风" {
				t.Fatalf("曲风推荐 at %d should be immediately after 曲风", i)
			}
			return
		}
	}
	t.Fatal("main menu does not contain 曲风推荐")
}

func TestStylePreferenceRuntimePrefixesKeepCursorAndSelection(t *testing.T) {
	app, n := newFormPageTestApp(t)
	tags := make([]ne.StyleRecommendTag, 15)
	for i := range tags {
		tags[i] = ne.StyleRecommendTag{TagID: int64(i + 1), Name: fmt.Sprintf("tag%02d", i)}
	}
	page := NewStylePreferencePage(n, nil, ne.StyleRecommendConfig{
		Categories: []ne.StyleRecommendCategory{{ID: 1, Name: "曲风", Tags: tags}},
		CategoryID: 1, SelectedTagIDs: []int64{15},
	})
	page.multi.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	for _, mark := range []string{"中e\u0301>>", ""} {
		activatePageTestSymbols(t, map[string]string{"inputPrompt": mark, "checkbox": mark, "genre": "", "up": "UP", "down": "DOWN"})
		for _, width := range []int{8, 40} {
			app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			view := page.View(app)
			if hovered, ok := page.multi.Hovered(); !ok || hovered != 15 {
				t.Fatalf("runtime prefix changed cursor: %d (%v)", hovered, ok)
			}
			if len(page.selected) != 1 || page.selected[0] != 15 {
				t.Fatalf("runtime prefix changed selection: %v", page.selected)
			}
			first, last, ok := page.visibleTagBounds(page.multi.View())
			if !ok || first > 14 || last != 14 {
				t.Fatalf("width=%d prefix=%q lost cursor row: %d-%d (%v)", width, mark, first, last, ok)
			}
			for _, line := range strings.Split(view, "\n") {
				if got := lipgloss.Width(line); got > width {
					t.Errorf("width=%d prefix=%q rendered %d cells", width, mark, got)
				}
			}
			if width == 40 && !strings.Contains(ansi.Strip(view), "tag14") {
				t.Fatal("selected tag disappeared after changing symbols")
			}
		}
		if mark == "" && (stylePreferenceSelector() != "" || stylePreferencePrefix(true) != "" || stylePreferencePrefix(false) != "") {
			t.Fatal("hidden selector/checkbox left a prefix gap")
		}
	}
}
