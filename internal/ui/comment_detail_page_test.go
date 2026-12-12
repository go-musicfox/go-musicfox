package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestCommentDetailWheelThrottleDropsConsecutiveEvents(t *testing.T) {
	page := NewCommentDetailPage(nil, structs.Comment{Content: "c"}, ne.CommentResourceSong, 1, "晴天", nil)
	page.maxScroll = 100

	down := tea.MouseWheelMsg{Button: tea.MouseWheelDown}
	page.Update(down, nil)
	if page.offset != 3 {
		t.Fatalf("offset = %d after first wheel, want 3", page.offset)
	}

	page.Update(down, nil)
	if page.offset != 3 {
		t.Errorf("consecutive wheel not dropped: offset = %d, want 3", page.offset)
	}

	page.lastWheelAt = time.Now().Add(-commentWheelCooldown)
	up := tea.MouseWheelMsg{Button: tea.MouseWheelUp}
	page.Update(up, nil)
	if page.offset != 0 {
		t.Errorf("offset = %d after cooldown, want 0", page.offset)
	}
}

func TestWrapCommentText(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{"newlines", "ab\ncd", 10, []string{"ab", "cd"}},
		{"ascii wrap", "abcdefgh", 3, []string{"abc", "def", "gh"}},
		{"cjk wrap", "中文字", 4, []string{"中文", "字"}},
		{"combining wrap", "e\u0301e\u0301中", 2, []string{"e\u0301e\u0301", "中"}},
		{"emoji cluster", "👩‍💻x", 2, []string{"👩‍💻", "x"}},
		{"tab expand", "a\tb", 100, []string{"a    b"}},
		{"empty", "", 10, []string{""}},
		{"blank line", "a\n\nb", 10, []string{"a", "", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := wrapCommentText(tc.text, tc.width)
			if len(got) != len(tc.want) {
				t.Fatalf("lines = %#v, want %#v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("line[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestCommentDetailShowsScrollbarWhenContentOverflows(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	page := NewCommentDetailPage(n, structs.Comment{
		Content: strings.Repeat("很长的评论内容\n", app.WindowHeight()*4),
		User:    structs.User{Nickname: "阿明"},
	}, ne.CommentResourceSong, 1, "晴天", nil)

	plain := ansi.Strip(page.View(app))
	if page.maxScroll == 0 {
		t.Fatal("long comment should be scrollable")
	}
	if !strings.Contains(plain, symbol.Get(symbol.ScrollTrack)) || !strings.Contains(plain, symbol.Get(symbol.ScrollThumb)) {
		t.Errorf("scrollbar missing from long comment: %q", plain)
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

	page = NewCommentDetailPage(n, structs.Comment{Content: "短内容", User: structs.User{Nickname: "阿明"}}, ne.CommentResourceSong, 1, "晴天", nil)
	plain = ansi.Strip(page.View(app))
	if strings.Contains(plain, symbol.Get(symbol.ScrollThumb)) {
		t.Errorf("scrollbar shown for short comment: %q", plain)
	}
}

func TestCommentDetailScrollbarClickJumpsAndDragFollows(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)
	newPage := func() *CommentDetailPage {
		return NewCommentDetailPage(n, structs.Comment{
			Content: strings.Repeat("很长的评论内容\n", app.WindowHeight()*4),
			User:    structs.User{Nickname: "阿明"},
		}, ne.CommentResourceSong, 1, "晴天", nil)
	}

	page := newPage()
	_ = page.View(app)
	if page.scrollbarH == 0 {
		t.Fatal("scrollbar not laid out")
	}
	trackY := page.scrollbarTop + page.scrollbarH - 1
	page.Update(tea.MouseClickMsg{X: page.scrollbarX, Y: trackY, Button: tea.MouseLeft}, app)
	if page.offset == 0 {
		t.Error("track click did not jump the viewport")
	}

	page = newPage()
	_ = page.View(app)
	thumbY := page.scrollbarTop + page.scrollbarThumbTop
	page.Update(tea.MouseClickMsg{X: page.scrollbarX, Y: thumbY + 1, Button: tea.MouseLeft}, app)
	if !page.scrollbarDragging {
		t.Fatal("thumb click did not start dragging")
	}
	page.Update(tea.MouseMotionMsg{X: page.scrollbarX, Y: page.scrollbarTop + page.scrollbarH - 1}, app)
	if page.offset == 0 {
		t.Error("thumb drag did not scroll the viewport")
	}
	page.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft}, app)
	if page.scrollbarDragging {
		t.Error("release did not stop dragging")
	}
}

func TestCommentDetailScrollClamp(t *testing.T) {
	page := &CommentDetailPage{maxScroll: 5, viewportHeight: 3}
	page.scroll(100)
	if page.offset != 5 {
		t.Errorf("offset after scrolling down = %d, want 5", page.offset)
	}
	page.scroll(-100)
	if page.offset != 0 {
		t.Errorf("offset after scrolling up = %d, want 0", page.offset)
	}
	page.offset = 4
	page.scroll(1)
	if page.offset != 5 {
		t.Errorf("offset = %d, want 5", page.offset)
	}
}

func TestCommentDetailPageTexts(t *testing.T) {
	setupCommentI18n(t)
	comment := structs.Comment{
		Content:    "完整内容",
		Time:       1700000000000,
		LikedCount: 12,
		IpLocation: "上海",
		User:       structs.User{Nickname: "阿明"},
		BeReplied:  []structs.Comment{{User: structs.User{Nickname: "小刚"}}},
	}
	page := NewCommentDetailPage(nil, comment, ne.CommentResourceSong, 1, "晴天", nil)
	if page.menuTitle.Title != "评论详情" || page.menuTitle.Subtitle != "晴天" {
		t.Errorf("unexpected title: %+v", page.menuTitle)
	}
	rawHeader := page.headerText(80)
	if !strings.Contains(rawHeader, "\x1b[4") {
		t.Errorf("headerText should be underlined: %q", rawHeader)
	}
	if !strings.Contains(rawHeader, "58;") {
		t.Errorf("headerText should set an explicit uniform underline color: %q", rawHeader)
	}
	header := ansi.Strip(rawHeader)
	if !strings.HasPrefix(header, "阿明") {
		t.Errorf("headerText = %q", header)
	}
	if !containsAll(header, "12", "回复 @小刚", "2023-11-15") {
		t.Errorf("headerText should merge likes/time/reply context: %q", header)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestCommentDetailPageViewRendersAndScrolls(t *testing.T) {
	setupCommentI18n(t)
	app, n := newFormPageTestApp(t)

	page := NewCommentDetailPage(n, structs.Comment{
		Content: "完整内容",
		User:    structs.User{Nickname: "阿明"},
	}, ne.CommentResourceSong, 1, "晴天", nil)
	view := ansi.Strip(page.View(app))
	if !strings.Contains(view, "评论详情") || !strings.Contains(view, "完整内容") {
		t.Fatalf("detail view missing title/content:\n%s", view)
	}

	var lines []string
	for i := 0; i < 100; i++ {
		lines = append(lines, fmt.Sprintf("第 %d 行", i))
	}
	page = NewCommentDetailPage(n, structs.Comment{
		Content: strings.Join(lines, "\n"),
		User:    structs.User{Nickname: "阿明"},
	}, ne.CommentResourceSong, 1, "晴天", nil)
	page.View(app)
	if page.maxScroll == 0 {
		t.Fatal("long comment should be scrollable")
	}
	page.offset = page.maxScroll
	view = ansi.Strip(page.View(app))
	if !strings.Contains(view, "第 99 行") {
		t.Fatalf("scrolled view missing last line:\n%s", view)
	}
}
