package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func newTestCommentListPage() *CommentListPage {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{
		{Id: 1, Content: "no replies", User: structs.User{Nickname: "阿明"}},
		{Id: 2, Content: "has replies", ReplyCount: 2, User: structs.User{Nickname: "小红"}},
	}
	page.rebuildRows()
	return page
}

func TestCommentListPageRebuildRows(t *testing.T) {
	page := newTestCommentListPage()
	assertListKinds(t, page.rows, []commentRowKind{rowPost, rowComment, rowComment, rowMoreReplies})

	page.expanded[2] = true
	page.replies[2] = []structs.Comment{{Id: 21}, {Id: 22}}
	page.rebuildRows()
	assertListKinds(t, page.rows, []commentRowKind{rowPost, rowComment, rowComment, rowReply, rowReply, rowCollapse})
	if page.rows[3].rootID != 2 || page.rows[4].rootID != 2 {
		t.Errorf("reply rootID = %d/%d, want 2", page.rows[3].rootID, page.rows[4].rootID)
	}

	page.floorMore[2] = true
	page.rebuildRows()
	assertListKinds(t, page.rows, []commentRowKind{rowPost, rowComment, rowComment, rowReply, rowReply, rowMoreReplies})

	page.expanded[2] = false
	page.rebuildRows()
	assertListKinds(t, page.rows, []commentRowKind{rowPost, rowComment, rowComment, rowMoreReplies})
}

func TestCommentListPageRowHeights(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{
		{Id: 1, Content: "no replies", User: structs.User{Nickname: "阿明"}},
		{Id: 2, Content: "has replies", ReplyCount: 2, User: structs.User{Nickname: "小红"}},
	}
	page.rebuildRows()
	page.View(app)

	if page.rowH[0] != 2 {
		t.Errorf("post row height = %d, want 2 (action + spacer)", page.rowH[0])
	}
	for _, i := range []int{1, 2} {
		if page.rowH[i] < 2 {
			t.Errorf("comment row %d height = %d, want >= 2", i, page.rowH[i])
		}
	}
	if page.rowH[3] != 2 {
		t.Errorf("more row height = %d, want 2 (control + spacer)", page.rowH[3])
	}
}

func TestCommentListPageSelectionClamp(t *testing.T) {
	page := newTestCommentListPage()
	page.selected = 99
	page.clampSelection()
	if page.selected != len(page.rows)-1 {
		t.Errorf("selected = %d, want %d", page.selected, len(page.rows)-1)
	}
	page.selected = -1
	page.clampSelection()
	if page.selected != 0 {
		t.Errorf("selected = %d, want 0", page.selected)
	}
}

func TestCommentListWheelScrollsViewportWithoutMovingSelection(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	for i := int64(1); i <= 8; i++ {
		page.comments = append(page.comments, structs.Comment{
			Id:      i,
			Content: strings.Repeat("很长的评论内容", 12),
			User:    structs.User{Nickname: "阿明"},
		})
	}
	page.rebuildRows()
	page.selected = 1
	_ = page.View(app)

	down := tea.MouseWheelMsg{Button: tea.MouseWheelDown}
	page.Update(down, nil)
	if page.selected != 1 {
		t.Errorf("wheel moved selection to %d, want 1", page.selected)
	}
	if page.scrollOffset == 0 {
		t.Fatal("wheel did not scroll the viewport")
	}
	first := page.scrollOffset

	page.Update(down, nil)
	if page.scrollOffset != first {
		t.Errorf("consecutive wheel not dropped: offset = %d, want %d", page.scrollOffset, first)
	}

	page.lastWheelAt = time.Now().Add(-commentWheelCooldown)
	up := tea.MouseWheelMsg{Button: tea.MouseWheelUp}
	page.Update(up, nil)
	if page.scrollOffset >= first {
		t.Errorf("offset = %d after wheel up, want < %d", page.scrollOffset, first)
	}
	if page.selected != 1 {
		t.Errorf("wheel up moved selection to %d, want 1", page.selected)
	}
}

func TestCommentListWheelAtBottomRequestsNextPage(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	for i := int64(1); i <= 8; i++ {
		page.comments = append(page.comments, structs.Comment{
			Id:      i,
			Content: strings.Repeat("很长的评论内容", 12),
			User:    structs.User{Nickname: "阿明"},
		})
	}
	page.rebuildRows()
	page.hasMore = true
	_ = page.View(app)

	viewport := page.contentViewportHeight()
	page.scrollOffset = page.maxScrollOffset(viewport)
	if page.scrollOffset == 0 {
		t.Fatal("expected scrollable content")
	}
	page.lastWheelAt = time.Time{}

	_, cmd := page.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, nil)
	if cmd == nil || !page.loadingMore {
		t.Fatalf("wheel at bottom did not request next page: cmd=%v loadingMore=%v", cmd != nil, page.loadingMore)
	}
	if page.selected != 0 {
		t.Errorf("wheel moved selection to %d, want 0", page.selected)
	}
}

func TestCommentListLoadMoreIsSingleFlight(t *testing.T) {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "c"}}
	page.rebuildRows()
	page.hasMore = true
	page.selected = len(page.rows) - 1

	if cmd := page.moveSelection(3); cmd == nil || !page.loadingMore {
		t.Fatalf("first scroll did not start load: cmd=%v loadingMore=%v", cmd != nil, page.loadingMore)
	}
	if cmd := page.moveSelection(3); cmd != nil {
		t.Error("second scroll started another load while one is in flight")
	}

	page.applyMoreComments(commentMoreLoadedMsg{
		seq:      page.loadSeq,
		pageNo:   2,
		comments: []structs.Comment{{Id: 2, Content: "next"}},
		cursor:   "c2",
		more:     false,
		code:     _struct.Success,
	})
	if page.loadingMore {
		t.Error("loadingMore not cleared after result")
	}
	if page.pageNo != 2 || page.hasMore || len(page.comments) != 2 {
		t.Errorf("pageNo=%d hasMore=%v comments=%d", page.pageNo, page.hasMore, len(page.comments))
	}
}

func TestCommentListLoadMoreIgnoresStaleAndStopsOnError(t *testing.T) {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "c"}}
	page.rebuildRows()
	page.hasMore = true
	page.loadSeq = 7
	page.loadingMore = true

	page.applyMoreComments(commentMoreLoadedMsg{
		seq:      6,
		pageNo:   2,
		comments: []structs.Comment{{Id: 9, Content: "stale"}},
		code:     _struct.Success,
	})
	if len(page.comments) != 1 || !page.loadingMore {
		t.Errorf("stale result applied: comments=%d loadingMore=%v", len(page.comments), page.loadingMore)
	}

	page.applyMoreComments(commentMoreLoadedMsg{seq: 7, pageNo: 2, code: _struct.NetworkError})
	if page.hasMore {
		t.Error("hasMore still true after failed load")
	}
	if len(page.comments) != 1 {
		t.Errorf("comments changed after failed load: %d", len(page.comments))
	}
}

func TestCommentListPageSelectedComment(t *testing.T) {
	page := newTestCommentListPage()
	page.selected = 0
	if _, ok := page.selectedComment(); ok {
		t.Error("post row should not be a comment")
	}
	page.selected = 1
	comment, ok := page.selectedComment()
	if !ok || comment.Id != 1 {
		t.Errorf("selectedComment = %+v/%v, want comment 1", comment, ok)
	}
}

func TestRenderMarkdownLines(t *testing.T) {
	lines, truncated := renderMarkdownLines("**加粗** 与 [链接](https://example.com)", 40, 0)
	if truncated || len(lines) == 0 {
		t.Fatalf("unexpected markdown result: %#v truncated=%v", lines, truncated)
	}
	for _, line := range lines {
		if strings.Contains(line, "\x1b") {
			t.Errorf("comment body retains terminal styling: %q", line)
		}
	}
	plain := strings.Join(lines, "\n")
	if !strings.Contains(plain, "加粗") || !strings.Contains(plain, "链接") {
		t.Errorf("markdown output = %q", plain)
	}

	long := strings.Join([]string{"一", "二", "三", "四", "五", "六", "七"}, "\n")
	lines, truncated = renderMarkdownLines(long, 40, 3)
	if !truncated || len(lines) != 3 {
		t.Errorf("truncation = %#v truncated=%v, want 3/true", lines, truncated)
	}

	if lines, truncated := renderMarkdownLines("   ", 40, 0); lines != nil || truncated {
		t.Errorf("blank content = %#v/%v, want nil/false", lines, truncated)
	}
}

func TestRenderMarkdownLinesTruncatesOverlongTokens(t *testing.T) {
	lines, _ := renderMarkdownLines(strings.Repeat("A", 500), 40, 0)
	if len(lines) == 0 {
		t.Fatal("markdown produced no lines")
	}
	for i, line := range lines {
		if w := runewidth.StringWidth(ansi.Strip(line)); w > 40 {
			t.Errorf("line %d width = %d, want <= 40: %q", i, w, ansi.Strip(line))
		}
	}
}

func TestMergeCommentsDedupes(t *testing.T) {
	dst := []structs.Comment{{Id: 1}, {Id: 2}}
	merged := mergeComments(dst, []structs.Comment{{Id: 2}, {Id: 3}, {Id: 3}})
	if len(merged) != 3 {
		t.Fatalf("merged length = %d, want 3", len(merged))
	}
	for i, id := range []int64{1, 2, 3} {
		if merged[i].Id != id {
			t.Errorf("merged[%d].Id = %d, want %d", i, merged[i].Id, id)
		}
	}
}

func TestCommentListPageViewRendersTwoLineRows(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{
		Id:         1,
		Content:    "从前从前有个人爱你很久",
		LikedCount: 128,
		Time:       1700000000000,
		IpLocation: "上海",
		User:       structs.User{Nickname: "阿明"},
	}}
	page.total = 1
	page.rebuildRows()
	page.selected = 1

	view := ansi.Strip(page.View(app))
	for _, want := range []string{"评论", "晴天", "排序：推荐", "共 1 条", symbol.Get(symbol.SelectionBar), "从前从前有个人爱你很久", "阿明", "上海", "Enter 回复/展开"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if page.rowH[1] < 2 {
		t.Errorf("comment row height = %d, want >= 2", page.rowH[1])
	}
	if page.rowY[1] <= page.rowY[0] {
		t.Errorf("comment rowY = %d, want after post row %d", page.rowY[1], page.rowY[0])
	}
}

func TestCommentListShowsScrollbarWhenContentOverflows(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	for i := int64(1); i <= 12; i++ {
		page.comments = append(page.comments, structs.Comment{
			Id:      i,
			Content: strings.Repeat("很长的评论内容", 12),
			User:    structs.User{Nickname: "阿明"},
		})
	}
	page.rebuildRows()

	plain := ansi.Strip(page.View(app))
	if !page.scrollable {
		t.Fatal("overflowing list should be scrollable")
	}
	if !strings.Contains(plain, symbol.Get(symbol.ScrollTrack)) || !strings.Contains(plain, symbol.Get(symbol.ScrollThumb)) {
		t.Errorf("scrollbar missing from overflowing list: %q", plain)
	}
	if lines := strings.Count(plain, "\n") + 1; lines != app.WindowHeight() {
		t.Errorf("lines = %d, want %d", lines, app.WindowHeight())
	}

	resize := tea.WindowSizeMsg{Width: 140, Height: 30}
	_, _ = app.Update(resize)
	page.Update(resize, app)
	_ = page.View(app)
	startX, width := commentContentLayout(app)
	if page.scrollbarX != startX+width {
		t.Errorf("scrollbar column = %d, want %d (one column right of content)", page.scrollbarX, startX+width)
	}

	page.comments = page.comments[:1]
	page.rebuildRows()
	plain = ansi.Strip(page.View(app))
	if page.scrollable || strings.Contains(plain, symbol.Get(symbol.ScrollThumb)) {
		t.Errorf("scrollbar shown for short list: scrollable=%v", page.scrollable)
	}
}

func TestCommentListScrollbarClickJumpsAndDragFollows(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	newPage := func() *CommentListPage {
		page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
		for i := int64(1); i <= 8; i++ {
			page.comments = append(page.comments, structs.Comment{
				Id:      i,
				Content: strings.Repeat("很长的评论内容", 12),
				User:    structs.User{Nickname: "阿明"},
			})
		}
		page.rebuildRows()
		return page
	}

	page := newPage()
	_ = page.View(app)
	if page.scrollbarH == 0 {
		t.Fatal("scrollbar not laid out")
	}
	selected := page.selected
	trackY := page.scrollbarTop + page.scrollbarH - 1
	page.Update(tea.MouseClickMsg{X: page.scrollbarX, Y: trackY, Button: tea.MouseLeft}, app)
	if page.scrollOffset == 0 {
		t.Error("track click did not jump the viewport")
	}
	if page.selected != selected {
		t.Errorf("track click moved selection to %d, want %d", page.selected, selected)
	}

	page = newPage()
	_ = page.View(app)
	thumbY := page.scrollbarTop + page.scrollbarThumbTop
	page.Update(tea.MouseClickMsg{X: page.scrollbarX, Y: thumbY + 1, Button: tea.MouseLeft}, app)
	if !page.scrollbarDragging {
		t.Fatal("thumb click did not start dragging")
	}
	page.Update(tea.MouseMotionMsg{X: page.scrollbarX, Y: page.scrollbarTop + page.scrollbarH - 1}, app)
	if page.scrollOffset == 0 {
		t.Error("thumb drag did not scroll the viewport")
	}
	page.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft}, app)
	if page.scrollbarDragging {
		t.Error("release did not stop dragging")
	}
	if page.selected != selected {
		t.Errorf("thumb drag moved selection to %d, want %d", page.selected, selected)
	}
}

func TestCommentListShowsLoadingStatusWhilePaging(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "content", User: structs.User{Nickname: "阿明"}}}
	page.rebuildRows()
	_ = page.View(app)

	page.loadingMore = true
	plain := ansi.Strip(page.View(app))
	if !strings.Contains(plain, model.T(model.MsgLoading)) {
		t.Errorf("loading status missing while paging: %q", plain)
	}
	if lines := strings.Count(plain, "\n") + 1; lines != app.WindowHeight() {
		t.Errorf("loading view lines = %d, want %d", lines, app.WindowHeight())
	}

	page.loadingMore = false
	if plain := ansi.Strip(page.View(app)); strings.Contains(plain, model.T(model.MsgLoading)) {
		t.Errorf("loading status shown after paging finished: %q", plain)
	}
}

func TestCommentListPageViewRendersEmptyState(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.rebuildRows()

	view := ansi.Strip(page.View(app))
	if !strings.Contains(view, "暂无评论") {
		t.Errorf("view missing empty state:\n%s", view)
	}
}

func assertListKinds(t *testing.T, rows []commentRow, want []commentRowKind) {
	t.Helper()
	if len(rows) != len(want) {
		t.Fatalf("row count = %d, want %d: %+v", len(rows), len(want), rows)
	}
	for i := range want {
		if rows[i].kind != want[i] {
			t.Fatalf("row[%d].kind = %d, want %d", i, rows[i].kind, want[i])
		}
	}
}

func TestCommentLikesStyledRedWhenLiked(t *testing.T) {
	ss := style.CurrentStyleSet()
	c := structs.Comment{LikedCount: 12}
	unliked := commentLikesStyled(c, ss.Muted, ss.Error)
	c.Liked = true
	liked := commentLikesStyled(c, ss.Muted, ss.Error)
	if unliked == liked {
		t.Error("liked heart style did not change")
	}
	if got, want := ansi.Strip(unliked), symbol.Get(symbol.Favorite)+" 12"; got != want {
		t.Errorf("unliked text = %q, want %q", got, want)
	}
	if got, want := ansi.Strip(liked), symbol.Get(symbol.Favorite)+" 12"; got != want {
		t.Errorf("liked text = %q, want %q", got, want)
	}
}

func TestCommentContentLayoutCentersFixedWidth(t *testing.T) {
	app, _ := newFormPageTestApp(t)
	if startX, width := commentContentLayout(app); startX != 0 || width != 80 {
		t.Errorf("80-col layout = (%d,%d), want (0,80)", startX, width)
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if startX, width := commentContentLayout(app); startX != 20 || width != 100 {
		t.Errorf("140-col layout = (%d,%d), want (20,100)", startX, width)
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	if startX, width := commentContentLayout(app); startX != 50 || width != 100 {
		t.Errorf("200-col layout = (%d,%d), want (50,100)", startX, width)
	}
}

func TestCommentListSelectionDoesNotCoverSpacer(t *testing.T) {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "content", User: structs.User{Nickname: "阿明"}}}
	page.rebuildRows()
	page.selected = 1

	lines := page.buildRowLines(1, 80)
	if len(lines) < 2 {
		t.Fatalf("row lines = %#v", lines)
	}
	if ansi.Strip(lines[len(lines)-1]) != "" {
		t.Errorf("selected row spacer = %q, want empty", ansi.Strip(lines[len(lines)-1]))
	}
	if !strings.Contains(ansi.Strip(lines[0]), symbol.Get(symbol.SelectionBar)) {
		t.Errorf("selected header missing bar: %q", ansi.Strip(lines[0]))
	}
}

func TestCommentListSelectionDoesNotPaintBackground(t *testing.T) {
	setupCommentI18n(t)
	for _, opaque := range []bool{false, true} {
		t.Run(fmt.Sprintf("opaque=%t", opaque), func(t *testing.T) {
			app, n := newFormPageTestApp(t)
			theme := style.DefaultDarkTheme()
			theme.SelectedItem = style.Highlight{Fg: lipgloss.Color("#FF0000"), Bg: lipgloss.Color("#665544")}
			var wantBackground lipgloss.Style
			if opaque {
				wantBackground = lipgloss.NewStyle().Background(lipgloss.Color("#123456"))
				theme.AppBackground = style.Highlight{Bg: wantBackground.GetBackground()}
			}
			style.SetStyleSet(style.NewStyleSet(theme))
			t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })
			page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
			page.comments = []structs.Comment{{Id: 1, Content: "正文", ReplyCount: 1, User: structs.User{Nickname: "作者"}}}
			for _, expanded := range []bool{false, true} {
				page.expanded[1] = expanded
				page.replies[1] = []structs.Comment{{Id: 2, Content: "回复", User: structs.User{Nickname: "回复者"}}}
				page.rebuildRows()
				for selected := range page.rows {
					page.selected = selected
					screen := formStyledScreen(page.View(app))
					startX, _ := commentContentLayout(app)
					for i := range page.rows {
						if page.rowH[i] == 0 {
							continue
						}
						for dy := range page.rowH[i] {
							for x := range page.listWidth {
								cell := screen.CellAt(startX+x, page.rowY[i]+dy)
								if cell == nil || cell.IsZero() {
									continue
								}
								if opaque {
									if !colorsEqual(cell.Style.Bg, wantBackground.GetBackground()) {
										t.Fatalf("expanded=%t selected=%d row=%d: cell %q has selection background", expanded, selected, i, cell.Content)
									}
								} else if cell.Style.Bg != nil {
									t.Fatalf("expanded=%t selected=%d row=%d: cell %q has background %v", expanded, selected, i, cell.Content, cell.Style.Bg)
								}
							}
						}
					}
				}
			}
		})
	}
}

func TestCommentPagesMatchWindowHeight(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	height := app.WindowHeight()

	listPage := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	listPage.comments = []structs.Comment{{Id: 1, Content: "content", User: structs.User{Nickname: "阿明"}, ReplyCount: 2}}
	listPage.rebuildRows()
	views := map[string]string{
		"list":   listPage.View(app),
		"detail": NewCommentDetailPage(n, structs.Comment{Content: "content", User: structs.User{Nickname: "阿明"}}, ne.CommentResourceSong, 1, "晴天", listPage).View(app),
		"input":  NewCommentInputPage(n, CommentTarget{ResourceType: ne.CommentResourceSong, ResourceID: 1, ResourceName: "晴天"}, listPage).View(app),
	}
	for name, view := range views {
		if lines := strings.Count(view, "\n") + 1; lines != height {
			t.Errorf("%s page lines = %d, want window height %d", name, lines, height)
		}
	}
}

func TestCommentListMouseHoverAndClick(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "content", User: structs.User{Nickname: "阿明"}}}
	page.rebuildRows()
	page.View(app)

	if page.rowH[1] == 0 {
		t.Fatalf("comment row was not rendered: rowY=%v rowH=%v", page.rowY, page.rowH)
	}
	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: 10, Y: page.rowY[1]}), app)
	if page.hovered != 1 {
		t.Errorf("hovered = %d, want 1", page.hovered)
	}
	_, _ = page.Update(tea.MouseClickMsg(tea.Mouse{X: 10, Y: page.rowY[1], Button: tea.MouseLeft}), app)
	if page.selected != 1 {
		t.Errorf("selected = %d, want 1", page.selected)
	}
	_, _ = page.Update(tea.MouseMotionMsg(tea.Mouse{X: 10, Y: page.rowY[0] - 1}), app)
	if page.hovered != -1 {
		t.Errorf("hovered outside list = %d, want -1", page.hovered)
	}
}

func TestCommentListHoverUsesNormalTextWeight(t *testing.T) {
	setupCommentI18n(t)
	for _, opaque := range []bool{false, true} {
		t.Run(fmt.Sprintf("opaque=%t", opaque), func(t *testing.T) {
			app, n := newFormPageTestApp(t)
			theme := style.DefaultDarkTheme()
			theme.Title.Bold = style.BoolPtr(true)
			theme.BackButtonHover.Bold = style.BoolPtr(true)
			if opaque {
				theme.AppBackground = style.Highlight{Bg: lipgloss.Color("#123456")}
			}
			style.SetStyleSet(style.NewStyleSet(theme))
			t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })
			page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
			page.comments = []structs.Comment{{
				Id: 1, Content: "# heading\n**bold** *italic* [link](https://example.com)", User: structs.User{Nickname: "author"}, ReplyCount: 1,
			}}
			page.expanded[1] = true
			page.replies[1] = []structs.Comment{{Id: 2, Content: "reply", User: structs.User{Nickname: "reply author"}}}
			page.rebuildRows()
			page.View(app)
			for _, row := range []int{1, 2, -1, 1, 3, -2} {
				y := 0
				if row >= 0 {
					y = page.rowY[row]
				}
				x := 10
				if row == -2 {
					x, y = page.backBtnStartX, page.backBtnRowY
				}
				page.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: y}), app)
				page.View(app)
				for selected := range page.rows {
					page.selected = selected
					view := page.View(app)
					screen := formStyledScreen("\x1b[1m" + view)
					for y := range app.WindowHeight() {
						for x := range app.WindowWidth() {
							cell := screen.CellAt(x, y)
							if cell != nil && cell.Style.Attrs&uv.AttrBold != 0 {
								t.Fatalf("hover=%d selected=%d: cell (%d,%d) %q is bold", row, selected, x, y, cell.Content)
							}
						}
					}
					if !strings.Contains(ansi.Strip(view), "heading") || !strings.Contains(ansi.Strip(view), "bold") {
						t.Fatal("removing bold lost Markdown text")
					}
				}
			}
		})
	}
}

func TestCommentReplyControlHighlightsOnlyOwnSelection(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "正文", ReplyCount: 2, User: structs.User{Nickname: "作者"}}}
	page.replies[1] = []structs.Comment{{Id: 2, Content: "回复"}}
	page.floorMore[1] = true
	for _, expanded := range []bool{false, true} {
		page.expanded[1] = expanded
		page.rebuildRows()
		for i, row := range page.rows {
			if row.kind != rowMoreReplies && row.kind != rowCollapse {
				continue
			}
			for _, selected := range []int{1, i} {
				page.selected = selected
				for _, hovered := range []int{-1, i} {
					page.hovered = hovered
					view := page.View(app)
					screen := formStyledScreen(view)
					startX, _ := commentContentLayout(app)
					want := style.CurrentStyleSet().Subtitle.GetForeground()
					if selected == i {
						want = style.CurrentStyleSet().SelectedItem.GetForeground()
					}
					assertCellForeground(t, screen.CellAt(startX+6, page.rowY[i]), want)
				}
			}
		}
	}
}

func TestCommentListPageReplyLineCompact(t *testing.T) {
	setupCommentI18n(t)
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 2, User: structs.User{Nickname: "阿明"}}}
	page.expanded[1] = true
	page.replies[1] = []structs.Comment{
		{Id: 11, Content: "第一条回复", LikedCount: 6, Time: 1625443200000, User: structs.User{Nickname: "小刚"}, BeReplied: []structs.Comment{{User: structs.User{Nickname: "阿明"}}}},
		{Id: 12, Content: "没有回复对象", User: structs.User{Nickname: "小美"}},
	}
	page.rebuildRows()

	lines := page.buildRowLines(2, 100) // rowPost, root, reply 11
	if len(lines) != 1 {
		t.Fatalf("reply row lines = %d, want 1", len(lines))
	}
	plain := ansi.Strip(lines[0])
	for _, want := range []string{"小刚", "回复 @阿明", "第一条回复", "6", "2021-07-05"} {
		if !strings.Contains(plain, want) {
			t.Errorf("reply line missing %q: %q", want, plain)
		}
	}

	lines = page.buildRowLines(3, 100)
	plain = ansi.Strip(lines[0])
	if !strings.Contains(plain, "小美: 没有回复对象") {
		t.Errorf("reply without target = %q", plain)
	}
}

func TestSelectFirstReplyAfterExpand(t *testing.T) {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 2, User: structs.User{Nickname: "阿明"}}}
	page.expanded[1] = true
	page.replies[1] = []structs.Comment{
		{Id: 11, Content: "first", User: structs.User{Nickname: "小刚"}},
		{Id: 12, Content: "second", User: structs.User{Nickname: "小美"}},
	}
	page.rebuildRows()

	if !page.selectFirstReply(1) {
		t.Fatal("selectFirstReply returned false")
	}
	if row := page.rows[page.selected]; row.kind != rowReply || row.comment.Id != 11 {
		t.Errorf("selected = %+v, want first reply", row)
	}
	if !page.selectReplyAt(1, 1) {
		t.Fatal("selectReplyAt returned false")
	}
	if row := page.rows[page.selected]; row.kind != rowReply || row.comment.Id != 12 {
		t.Errorf("selected = %+v, want second reply", row)
	}
}

func TestCommentPagesRespondToResize(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)

	listPage := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	listPage.comments = []structs.Comment{{Id: 1, Content: "content", User: structs.User{Nickname: "阿明"}}}
	listPage.rebuildRows()
	_ = listPage.View(app)
	listPage.hovered = 1
	listPage.bodyCache[commentBodyKey{id: 1, width: 78}] = commentBodyEntry{}

	resize := tea.WindowSizeMsg{Width: 140, Height: 40}
	_, _ = app.Update(resize)
	_, _ = listPage.Update(resize, app)

	if len(listPage.bodyCache) != 0 {
		t.Errorf("bodyCache not cleared on resize: %v", listPage.bodyCache)
	}
	if listPage.hovered != -1 {
		t.Errorf("hovered = %d after resize, want -1", listPage.hovered)
	}
	listView := listPage.View(app)
	if lines := strings.Count(listView, "\n") + 1; lines != 40 {
		t.Errorf("list lines = %d, want 40", lines)
	}
	startX, width := commentContentLayout(app)
	if startX != 20 || width != 100 {
		t.Errorf("layout = (%d,%d), want (20,100)", startX, width)
	}
	if listPage.listWidth != 100 {
		t.Errorf("listWidth = %d, want 100", listPage.listWidth)
	}
	if want := commentTitleTargetRow(1); listPage.backBtnRowY != want {
		t.Errorf("back button row = %d, want %d", listPage.backBtnRowY, want)
	}

	detail := NewCommentDetailPage(n, structs.Comment{Content: "长内容", User: structs.User{Nickname: "阿明"}}, ne.CommentResourceSong, 1, "晴天", listPage)
	_ = detail.View(app)
	oldWidth := detail.bodyWidth
	_, _ = detail.Update(resize, app)
	if detail.bodyWidth != 0 {
		t.Errorf("detail bodyWidth not reset: %d (was %d)", detail.bodyWidth, oldWidth)
	}
	if lines := strings.Count(detail.View(app), "\n") + 1; lines != 40 {
		t.Errorf("detail lines = %d, want 40", lines)
	}

	input := NewCommentInputPage(n, CommentTarget{ResourceType: ne.CommentResourceSong, ResourceID: 1, ResourceName: "晴天"}, listPage)
	_ = input.View(app)
	_, _ = input.Update(resize, app)
	_ = input.View(app)
	if input.inputStartX != 20 || input.inputEndX != 119 {
		t.Errorf("input bounds = (%d,%d), want (20,119)", input.inputStartX, input.inputEndX)
	}
	if lines := strings.Count(input.View(app), "\n") + 1; lines != 40 {
		t.Errorf("input lines = %d, want 40", lines)
	}
}

func TestSanitizeCommentText(t *testing.T) {
	got := sanitizeCommentText("a\x1b[4mb\x1b[0m\x00\x07c\nd")
	if strings.ContainsRune(got, '\x1b') {
		t.Errorf("sanitized text still contains ESC: %q", got)
	}
	if strings.ContainsRune(got, 0) || strings.ContainsRune(got, 7) {
		t.Errorf("sanitized text still contains control chars: %q", got)
	}
	if got != "abc\nd" {
		t.Errorf("sanitizeCommentText = %q, want %q", got, "abc\nd")
	}
}

func TestReplyLineLongTextKeepsAuthorStyle(t *testing.T) {
	setupCommentI18n(t)
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 1, User: structs.User{Nickname: "Ssstephanie__"}}}
	page.expanded[1] = true
	page.replies[1] = []structs.Comment{{
		Id:         11,
		Content:    strings.Repeat("有人不爱你，糟蹋你的爱意，", 20),
		LikedCount: 52,
		Time:       1625443200000,
		User:       structs.User{Nickname: "吴原尔"},
		BeReplied:  []structs.Comment{{User: structs.User{Nickname: "Ssstephanie__"}}},
	}}
	page.rebuildRows()

	raw := page.buildRowLines(2, 100)[0]
	if !strings.Contains(raw, themePrimaryStyle().Render("吴原尔")) {
		t.Errorf("long reply lost author style: %q", raw)
	}
	plain := ansi.Strip(raw)
	for _, want := range []string{symbol.Get(symbol.Ellipsis), "回复 @Ssstephanie__", "52"} {
		if !strings.Contains(plain, want) {
			t.Errorf("long reply missing %q: %q", want, plain)
		}
	}
}

func TestReplyLineStripsANSIStyles(t *testing.T) {
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 1, User: structs.User{Nickname: "阿明"}}}
	page.expanded[1] = true
	page.replies[1] = []structs.Comment{{
		Id:      11,
		Content: "x\x1b[4mUNDER\x1b[0m",
		User:    structs.User{Nickname: "bad\x1b[4mname"},
		BeReplied: []structs.Comment{{
			User: structs.User{Nickname: "qwq\x1b[4m"},
		}},
	}}
	page.rebuildRows()

	raw := page.buildRowLines(2, 100)[0]
	if strings.Contains(raw, "\x1b[4m") {
		t.Errorf("reply line contains injected underline: %q", raw)
	}
	plain := ansi.Strip(raw)
	for _, want := range []string{"badname", "回复 @qwq", "xUNDER"} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain reply missing %q: %q", want, plain)
		}
	}
}

func TestCommentListLikeHitArea(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentListPage(n, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "content", LikedCount: 12, User: structs.User{Nickname: "阿明"}}}
	page.rebuildRows()
	_ = page.View(app)

	if page.rowH[1] == 0 || page.likeX1[1] <= page.likeX0[1] {
		t.Fatalf("like area not laid out: rowX=%v rowH=%v likeX=%v-%v", page.rowY, page.rowH, page.likeX0, page.likeX1)
	}
	x, y := page.likeX0[1]+1, page.rowY[1]
	if row, ok := page.likeRowAt(x, y); !ok || row != 1 {
		t.Errorf("likeRowAt = (%d,%v), want row 1", row, ok)
	}
	if _, ok := page.likeRowAt(page.likeX0[1]-1, y); ok {
		t.Error("likeRowAt matched outside the heart")
	}
	if _, ok := page.likeRowAt(x, y+1); ok {
		t.Error("likeRowAt matched the body line instead of the header")
	}
}

func TestCommentDetailLikeHitArea(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentDetailPage(n, structs.Comment{
		Id:         1,
		Content:    "content",
		LikedCount: 12,
		User:       structs.User{Nickname: "阿明"},
	}, ne.CommentResourceSong, 1, "晴天", nil)
	_ = page.View(app)

	if page.likeX1 <= page.likeX0 {
		t.Fatalf("like area not laid out: %d-%d", page.likeX0, page.likeX1)
	}
	if !page.likeHit(page.likeX0+1, page.likeRowY) {
		t.Error("heart click not detected")
	}
	if page.likeHit(page.likeX0-1, page.likeRowY) {
		t.Error("like hit outside heart")
	}
}

func TestCommentListTreeConnectors(t *testing.T) {
	setupCommentI18n(t)
	page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	page.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 2, User: structs.User{Nickname: "阿明"}}}
	page.expanded[1] = true
	page.replies[1] = []structs.Comment{
		{Id: 11, Content: "first", User: structs.User{Nickname: "小刚"}},
		{Id: 12, Content: "second", User: structs.User{Nickname: "小美"}},
	}
	page.rebuildRows()

	for _, i := range []int{2, 3} {
		plain := ansi.Strip(page.buildRowLines(i, 100)[0])
		if !strings.Contains(plain, commentTreeConnector(symbol.TreeBranch)) {
			t.Errorf("reply row %d = %q, missing branch connector", i, plain)
		}
	}
	plain := ansi.Strip(page.buildRowLines(4, 100)[0])
	if !strings.Contains(plain, commentTreeConnector(symbol.TreeLast)) {
		t.Errorf("control row = %q, missing last connector", plain)
	}

	collapsed := NewCommentListPage(nil, ne.CommentResourceSong, 1, "晴天")
	collapsed.comments = []structs.Comment{{Id: 1, Content: "root", ReplyCount: 2, User: structs.User{Nickname: "阿明"}}}
	collapsed.rebuildRows()
	plain = ansi.Strip(collapsed.buildRowLines(2, 100)[0])
	if !strings.Contains(plain, commentTreeConnector(symbol.TreeLast)) {
		t.Errorf("collapsed control row = %q, missing last connector", plain)
	}
}

func TestCommentRowsFitPresetWidths(t *testing.T) {
	setupCommentI18n(t)
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	comment := structs.Comment{Id: 1, Content: strings.Repeat("中🙂e\u0301", 10), ReplyCount: 1,
		LikedCount: 123, Time: 1700000000000, User: structs.User{Nickname: "中🙂e\u0301 author"}}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			symbol.SetPreset(preset)
			page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "title")
			page.comments = []structs.Comment{comment}
			page.expanded[1] = true
			page.replies[1] = []structs.Comment{comment}
			page.rebuildRows()
			for _, width := range []int{8, 16, 40, 80} {
				for row := range page.rows {
					for _, line := range page.buildRowLines(row, width) {
						if got := lipgloss.Width(line); got > width {
							t.Errorf("width=%d row=%d rendered width=%d: %q", width, row, got, ansi.Strip(line))
						}
					}
				}
			}
			for _, liked := range []bool{false, true} {
				comment.Liked = liked
				page.rows[1].comment = comment
				page.listWidth = 40
				page.likeX0, page.likeX1 = make([]int, len(page.rows)), make([]int, len(page.rows))
				page.setLikeHit(1, 5, page.listWidth)
				header := ansi.Strip(page.buildRowLines(1, 40)[0])
				likes := commentLikesPlain(comment)
				if !strings.HasSuffix(header, likes) {
					t.Fatalf("header lost likes: %q", header)
				}
				if got, want := page.likeX0[1], 5+lipgloss.Width(strings.TrimSuffix(header, likes)); got != want {
					t.Errorf("like start=%d, rendered start=%d", got, want)
				}
				if got, want := page.likeX1[1]-page.likeX0[1], lipgloss.Width(likes); got != want {
					t.Errorf("like hit width=%d, rendered width=%d", got, want)
				}
			}
		})
	}
}

func TestLocalizedSymbolsFollowPresetAfterRegistration(t *testing.T) {
	setupCommentI18n(t)
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		if got, want := model.T(MsgCommentInputPlaceholder), " 说点什么"+symbol.Get(symbol.Ellipsis); got != want {
			t.Errorf("%s placeholder=%q, want %q", preset, got, want)
		}
		if got, want := model.T(MsgCommentListHint), strings.Join([]string{"Enter 回复/展开", "v 详情", "l 点赞", "c 复制", "x 删除", "s 排序", "R 刷新", "b 返回"}, " "+symbol.Get(symbol.Separator)+" "); got != want {
			t.Errorf("%s hint=%q, want %q", preset, got, want)
		}
		if got := commentOneLine("用户内容 ♥ …"); got != "用户内容 ♥ …" {
			t.Errorf("%s changed user content: %q", preset, got)
		}
	}
}

func TestCommentOverridesKeepRowsAndLikesAligned(t *testing.T) {
	setupCommentI18n(t)
	for _, glyph := range []string{"中e\u0301>>", ""} {
		activatePageTestSymbols(t, map[string]string{"favorite": glyph, "selectionBar": glyph, "separator": glyph, "comment": glyph})
		page := NewCommentListPage(nil, ne.CommentResourceSong, 1, "title")
		c := structs.Comment{Id: 1, Content: "user ♥ → stays", LikedCount: 12, ReplyCount: 1, User: structs.User{Nickname: "author"}}
		page.comments = []structs.Comment{c}
		page.expanded[1] = true
		page.replies[1] = []structs.Comment{{Id: 2, Content: "reply", LikedCount: 12, User: structs.User{Nickname: "reply author"}}}
		page.rebuildRows()
		wantLikes := "12"
		if glyph != "" {
			wantLikes = glyph + " 12"
		}
		if got := ansi.Strip(commentLikesStyled(c, style.CurrentStyleSet().Muted, style.CurrentStyleSet().Error)); got != wantLikes {
			t.Fatalf("likes=%q, want %q", got, wantLikes)
		}
		for _, width := range []int{1, 3, 8, 40} {
			page.listWidth = width
			page.likeX0, page.likeX1 = make([]int, len(page.rows)), make([]int, len(page.rows))
			for row := range page.rows {
				lines := page.buildRowLines(row, width)
				for _, line := range lines {
					if got := lipgloss.Width(line); got > width {
						t.Errorf("glyph=%q width=%d row=%d rendered %d cells", glyph, width, row, got)
					}
				}
				if row != 1 && row != 2 {
					continue
				}
				page.setLikeHit(row, 0, width)
				if width == 40 {
					prefix, found := strings.CutSuffix(ansi.Strip(lines[0]), wantLikes)
					if !found {
						t.Fatalf("likes missing from row %q", ansi.Strip(lines[0]))
					}
					if page.likeX0[row] != lipgloss.Width(prefix) || page.likeX1[row]-page.likeX0[row] != lipgloss.Width(wantLikes) {
						t.Errorf("glyph=%q row=%d hitbox=%d-%d does not match rendered likes", glyph, row, page.likeX0[row], page.likeX1[row])
					}
				}
			}
		}
	}
}

func TestCommentMarkdownKeepsDependencyMarkersAcrossSymbolChanges(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	list := NewCommentListPage(n, ne.CommentResourceSong, 1, "title")
	c := structs.Comment{Id: 1, Content: "Term\n: definition\n\nuser ♥ → stays", User: structs.User{Nickname: "author"}}
	list.comments = []structs.Comment{c}
	list.rebuildRows()
	detail := NewCommentDetailPage(n, c, ne.CommentResourceSong, 1, "title", list)
	for _, right := range []string{"CUSTOM_RIGHT", "OTHER_RIGHT"} {
		activatePageTestSymbols(t, map[string]string{"right": right})
		for name, view := range map[string]string{"list": list.View(app), "detail": detail.View(app)} {
			plain := ansi.Strip(view)
			if strings.Contains(plain, right) || !strings.Contains(plain, "user ♥ → stays") {
				t.Errorf("%s changed dependency markers or user text: %q", name, plain)
			}
		}
	}
}
