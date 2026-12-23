package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
)

func TestTogetherRoomDetailLayoutAndQueue(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.snapshot.SongID, p.snapshot.SongName, p.snapshot.Artists = 1, "月光\n曲", "演奏者"
	p.snapshot.RoomBizType, p.snapshot.CreatorID, p.snapshot.RecommenderID = 3, 1, 2
	p.snapshot.Duration, p.snapshot.Progress, p.snapshot.Playing = time.Minute, 17*time.Second, true
	p.snapshot.Members = []together.RoomUser{{UserID: 1, Nickname: "甲\x1b[31m一"}, {UserID: 2, Nickname: "乙"}}
	var entries []together.RoomQueueEntry
	for i := 1; i <= 50; i++ {
		entries = append(entries, queueTestEntry(fmt.Sprint(i), 123, fmt.Sprintf("推荐歌曲%02d", i), "歌手", "推荐者"))
	}
	p.applyQueue(together.RoomQueuePage{Entries: entries}, false)
	for _, size := range [][2]int{{0, 0}, {1, 1}, {9, 4}, {18, 8}, {38, 14}, {68, 18}, {116, 28}} {
		resize := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
		a.Update(resize)
		p.Update(resize, a)
		if p.at(0, 0) != 0 {
			t.Fatal("resize retained stale targets")
		}
		view := ansi.Strip(p.View(a))
		if size[0] == 0 {
			if view != "" {
				t.Fatal("zero viewport not empty")
			}
			continue
		}
		rows := strings.Split(view, "\n")
		if len(rows) != size[1] {
			t.Fatalf("%v height %d:\n%s", size, len(rows), view)
		}
		for _, line := range rows {
			if ansi.StringWidth(line) > size[0] {
				t.Fatalf("%v line overflow: %q", size, line)
			}
		}
	}
	view := p.View(a)
	for _, text := range []string{"匹配多人房", "2 人在线", "月光 曲", "演奏者  推荐：我", "00:17 / 01:00", "推荐歌曲01", "推荐者", "甲一 | 乙"} {
		if !strings.Contains(ansi.Strip(view), text) {
			t.Errorf("missing %q:\n%s", text, ansi.Strip(view))
		}
	}
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, a)
	if strings.Contains(ansi.Strip(p.View(a)), "推荐歌曲01") {
		t.Fatal("wheel did not scroll queue")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnd}, a)
	view = p.View(a)
	if strings.Contains(view, "\x1b[31m一") {
		t.Fatal("untrusted styling reached the terminal")
	}
	if !strings.Contains(ansi.Strip(view), "甲一 | 乙") || strings.Contains(ansi.Strip(view), "房主") {
		t.Fatalf("expected only member names:\n%s", ansi.Strip(view))
	}
	x, y := frameworkTextPosition(t, view, "推荐歌曲50")
	p.Update(tea.MouseMotionMsg{X: x, Y: y}, a)
	if p.hover != roomEntry+49 {
		t.Fatal("wrong hover after scroll")
	}
	menu := a.MustMain().CurMenu()
	next, _ := p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if next != p || !a.HasPopup() || p.focus != roomEntry+49 || a.MustMain().CurMenu() != menu {
		t.Fatal("song click did not open the selected recommendation in place")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherRoomPlaybackPresentation(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	engine.volume = 65
	activatePageTestSymbols(t, map[string]string{"playbackActive": "ACTIVE", "playbackIdle": "IDLE", "song": "S", "artist": "A", "album": "D", "dot": "/"})
	configs.AppConfig.Theme.Progress = configs.ProgressConfig{FullChar: "=", LastFullChar: "=", EmptyChar: "-", FirstEmptyChar: "-"}
	n.player.InitSongManager(0, []structs.Song{{Id: 123, Album: structs.Album{Name: "专辑"}}})
	p := n.newTogetherRoomPage(false)
	p.snapshot.SongID, p.snapshot.SongName, p.snapshot.Artists = 123, "深海", "刘森"
	p.snapshot.Duration, p.snapshot.Progress, p.snapshot.Playing = time.Minute, 30*time.Second, true
	p.snapshot.RecommenderID = p.userID
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 26})
	view := ansi.Strip(p.View(a))
	rows := strings.Split(view, "\n")
	previous := -1
	for _, hidden := range []string{"ACTIVE", "房间同步·只读", "音量", p.roomID, "Tab 选择", "Enter 执行", "Esc 返回", "方向键选择"} {
		if strings.Contains(view, hidden) {
			t.Fatalf("unexpected detail %q:\n%s", hidden, view)
		}
	}
	for _, want := range []string{"S 深海 / A 刘森 / D 专辑  推荐：我", "00:30 / 01:00"} {
		_, y := frameworkTextPosition(t, view, want)
		line := rows[y]
		left := len(line) - len(strings.TrimLeft(line, " "))
		if gap := 100 - 2*left - ansi.StringWidth(strings.TrimSpace(line)); gap < 0 || gap > 1 || (previous >= 0 && y != previous+2) {
			t.Fatalf("misaligned playback section:\n%s", view)
		}
		previous = y
	}
	if !strings.Contains(rows[previous], "====") || !strings.Contains(rows[previous], "----") {
		t.Fatal("room ignored configured progress symbols")
	}
	p.snapshot.Playing = false
	p.snapshot.Progress = 2 * time.Minute
	p.snapshot.SongID = 124
	view = ansi.Strip(p.View(a))
	if strings.Contains(view, "IDLE") || strings.Contains(view, "专辑") || !strings.Contains(view, "01:00 / 01:00") {
		t.Fatalf("stale metadata or status:\n%s", view)
	}
	p.snapshot.Duration = 0
	a.Update(tea.WindowSizeMsg{Width: 26, Height: 16})
	view = ansi.Strip(p.View(a))
	if !strings.Contains(view, "深海") || !strings.Contains(view, "02:00") || strings.Contains(view, "直播") {
		t.Fatalf("unknown duration rendered as live stream:\n%s", view)
	}
}

func TestTogetherRoomVerticalSections(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.snapshot.Members = []together.RoomUser{{UserID: p.userID, Nickname: "成员甲"}}
	entry := queueTestEntry("1", 123, "深海", "刘森", "系统推荐")
	entry.UpCount = 2
	p.queue.Entries = []together.RoomQueueEntry{entry}
	for _, width := range []int{60, 116} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 28})
		view := p.View(a)
		_, queueY := frameworkTextPosition(t, view, "待播歌曲")
		x, songY := frameworkTextPosition(t, view, "深海 - 刘森 "+symbol.Get(symbol.RoomThumb)+" 2 系统推荐")
		membersX, membersY := frameworkTextPosition(t, view, "在线成员")
		userX, userY := frameworkTextPosition(t, view, "成员甲")
		screen := formStyledScreen(view)
		if !colorsEqual(screen.CellAt(membersX, membersY).Style.Fg, themePrimaryStyle().GetForeground()) ||
			!colorsEqual(screen.CellAt(userX, userY).Style.Fg, style.CurrentStyleSet().Muted.GetForeground()) {
			t.Fatalf("width %d: expected primary heading and muted member names", width)
		}
		_, actionsY := frameworkTextPosition(t, view, "推歌到房间")
		lines := strings.Split(ansi.Strip(view), "\n")
		if songY != queueY+2 || membersY <= songY || userY != membersY || userY != actionsY-2 ||
			strings.TrimSpace(lines[queueY+1]) != "" || strings.TrimSpace(lines[membersY]) != "在线成员: 成员甲" {
			t.Fatalf("width %d: wrong section order or spacing:\n%s", width, ansi.Strip(view))
		}
		if p.at(x, songY) != roomEntry || p.at(x, userY) != 0 || p.at(width-5, songY) != 0 {
			t.Fatalf("width %d: queue hit extends into blank space or members", width)
		}
	}
}

func TestTogetherRoomMembersStayPinned(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	p.snapshot.Members = nil
	for i := range 36 {
		p.snapshot.Members = append(p.snapshot.Members, together.RoomUser{Nickname: fmt.Sprintf("在线听友%02d", i)})
	}
	for _, width := range []int{42, 100} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 22})
		p.applyQueue(together.RoomQueuePage{}, false)
		_, pinned := frameworkTextPosition(t, p.View(a), "在线成员")
		for _, count := range []int{1, 80, 0} {
			entries := make([]together.RoomQueueEntry, count)
			for i := range entries {
				entries[i] = queueTestEntry(fmt.Sprint(i+1), int64(i+1), fmt.Sprintf("歌曲%02d", i), "歌手", "甲")
			}
			p.applyQueue(together.RoomQueuePage{Entries: entries}, false)
			for _, key := range []rune{tea.KeyHome, tea.KeyEnd} {
				p.View(a)
				p.Update(tea.KeyPressMsg{Code: key}, a)
				view := p.View(a)
				_, y := frameworkTextPosition(t, view, "在线成员")
				if y != pinned || !strings.Contains(ansi.Strip(view), "在线听友00") {
					t.Fatalf("queue moved members: %d songs at width %d:\n%s", count, width, ansi.Strip(view))
				}
			}
			if count == 80 {
				queueOffset := p.offset
				p.Update(tea.MouseWheelMsg{Y: pinned, Button: tea.MouseWheelUp}, a)
				if view := ansi.Strip(p.View(a)); p.offset >= queueOffset || !strings.Contains(view, "在线听友00") {
					t.Fatalf("wheel should scroll only the queue:\n%s", view)
				}
			}
		}
	}
}

func TestTogetherRoomMemberLine(t *testing.T) {
	p := &TogetherRoomPage{}
	p.snapshot.Members = []together.RoomUser{{Nickname: "山川"}, {Nickname: "小树"}, {Nickname: "AAA"}}
	const full = "在线成员: 山川 | 小树 | AAA"
	if got := ansi.Strip(p.memberLine(ansi.StringWidth(full))); got != full {
		t.Fatalf("exact fit: %q", got)
	}
	for _, width := range []int{1, 10, 18, 24} {
		got := ansi.Strip(p.memberLine(width))
		if ansi.StringWidth(got) > width || strings.Contains(got, "\n") || (width > 10 && !strings.HasSuffix(got, symbol.Get(symbol.Ellipsis))) {
			t.Fatalf("width %d: %q", width, got)
		}
	}
}

func TestTogetherRoomQueueGrid(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	p := n.newTogetherRoomPage(false)
	page := together.RoomQueuePage{HasMore: true, Cursor: "older"}
	for i := 1; i <= 5; i++ {
		page.Entries = append(page.Entries, queueTestEntry(fmt.Sprint(i), 7, fmt.Sprintf("曲目%d", i), "歌手", "听友"))
	}
	p.applyQueue(page, false)
	for _, tc := range []struct{ width, columns int }{{56, 1}, {80, 2}, {110, 3}} {
		a.Update(tea.WindowSizeMsg{Width: tc.width, Height: 26})
		view := p.View(a)
		left, first := frameworkTextPosition(t, view, "曲目1")
		for i := range page.Entries {
			x, y := frameworkTextPosition(t, view, fmt.Sprintf("曲目%d", i+1))
			if y != first+i/tc.columns || (x == left) != (i%tc.columns == 0) || p.at(x, y) != roomEntry+roomAction(i) {
				t.Fatalf("width %d: wrong position or hit for song %d:\n%s", tc.width, i+1, ansi.Strip(view))
			}
			if i%tc.columns != 0 && p.at(x-5, y) != 0 {
				t.Fatal("column gutter was clickable")
			}
		}
		if strings.Contains(ansi.Strip(view), "加载更多") || p.at(left, first+(5+tc.columns-1)/tc.columns) != 0 {
			t.Fatal("pending page exposed a manual load action")
		}
	}
	for _, step := range []struct {
		key   rune
		index int
	}{{tea.KeyDown, 0}, {tea.KeyRight, 1}, {tea.KeyDown, 4}, {tea.KeyLeft, 3}, {tea.KeyUp, 0}, {'l', 1}, {'l', 2}, {'j', 4}, {'j', 4}} {
		key := tea.KeyPressMsg{Code: step.key}
		if step.key == 'l' || step.key == 'j' {
			key.Text = string(step.key)
		}
		p.Update(key, a)
		if p.focus != roomEntry+roomAction(step.index) {
			t.Fatalf("%s focused %d instead of %d", key.String(), p.focus-roomEntry, step.index)
		}
	}
	a.Update(tea.WindowSizeMsg{Width: 42, Height: 14})
	view := p.View(a)
	x, y := frameworkTextPosition(t, view, "曲目5")
	if p.at(x, y) != p.focus {
		t.Fatal("resize lost the last focused song")
	}
}

func TestTogetherRoomButtonSpacingAndHits(t *testing.T) {
	a, n, _ := newMultiroomControlTestApp(t)
	configs.AppConfig.Main.PlaybackPage.Enable = true
	p := n.newTogetherRoomPage(false)
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		symbol.SetPreset(preset)
		for _, width := range []int{116, 80, 46} {
			a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			lines := strings.Split(ansi.Strip(p.View(a)), "\n")
			icons := []symbol.Key{symbol.AddToPlaylist, symbol.TogetherSkip, symbol.Playing, symbol.Copy, symbol.Refresh, symbol.Close}
			content := min(width-4, 96)
			left := (width - content) / 2
			var buttons []roomHit
			for _, hit := range p.hits {
				if hit.action >= roomPlayer && hit.action <= roomLeave {
					buttons = append(buttons, hit)
				}
			}
			if len(buttons) != len(icons) {
				t.Fatalf("unexpected footer actions: %+v", buttons)
			}
			for i, key := range icons {
				hit := buttons[i]
				text := ansi.Cut(lines[hit.y], hit.x, hit.x+hit.width)
				if !strings.HasPrefix(text, "[ "+symbol.Get(key)+" ") || !strings.HasSuffix(text, " ]") {
					t.Fatalf("%s width %d: wrong icon or bounds: %q", preset, width, text)
				}
				if p.at(hit.x, hit.y) != hit.action || p.at(hit.x+hit.width-1, hit.y) != hit.action || p.at(hit.x+hit.width, hit.y) != 0 {
					t.Fatalf("incorrect button hit area: %+v", hit)
				}
			}
			if width == 46 {
				if buttons[3].y == buttons[5].y {
					t.Fatal("narrow management controls did not wrap")
				}
				continue
			}
			for _, row := range [][]roomHit{buttons[:3], buttons[3:6]} {
				last := row[len(row)-1]
				if row[0].x != left || last.x+last.width != left+content || row[0].y != last.y {
					t.Fatalf("buttons do not span the content: %+v", row)
				}
				minGap, maxGap := width, 0
				for i, hit := range row[1:] {
					gap := hit.x - row[i].x - row[i].width
					minGap, maxGap = min(minGap, gap), max(maxGap, gap)
				}
				if minGap < 1 || maxGap-minGap > 1 {
					t.Fatalf("uneven gaps: %+v", row)
				}
			}
		}
	}
}

func TestTogetherRoomPreviewAndSearch(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	withTogetherOperationFixture(t, n)
	p := n.newTogetherRoomPage(false)
	_, cmd := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a)
	if cmd == nil {
		t.Fatal("manual refresh did not schedule work")
	}
	if _, duplicate := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}, a); duplicate != nil {
		t.Fatal("duplicate refresh started")
	}
	p.Update(cmd(), a)
	if !strings.Contains(ansi.Strip(p.View(a)), "Waiting song") {
		t.Fatalf("no waiting preview:\n%s", ansi.Strip(p.View(a)))
	}
	page, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	search, ok := page.(*SearchPage)
	if !ok {
		t.Fatalf("got %T instead of song search", page)
	}
	back, _ := search.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, a)
	if _, ok := back.(*TogetherRoomPage); !ok {
		t.Fatalf("canceled search returned %T", back)
	}
	search.wordsInput.SetValue("推荐歌曲")
	rankMenuNetwork(t, func(string) string { return `{"code":200,"result":{"songs":[{"id":77,"name":"来自房间搜索"}]}}` })
	next, _ := search.enterHandler()
	main := a.MustMain()
	result, ok := main.CurMenu().(*SearchResultMenu)
	if next != main || !ok || len(result.Songs()) != 1 || result.Songs()[0].Id != 77 {
		t.Fatalf("room search opened wrong target: %T", main.CurMenu())
	}
	if _, ok := main.BackMenu().(*TogetherRoomPage); !ok {
		t.Fatal("results did not return to room")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherRoomPlaybackRoundTripAndLeave(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowSongInfo: true}
	activatePageTestSymbols(t, map[string]string{"togetherMulti": "[room]"})
	player := n.playbackPage(a.MustMain())
	x, y := frameworkTextPosition(t, player.View(a), "[room]")
	next, _ := player.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	p, ok := next.(*TogetherRoomPage)
	if !ok {
		t.Fatalf("playback opened %T", next)
	}
	back, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, a)
	if _, ok := back.(*playbackpage.Page); !ok || !n.localPlaybackLocked() {
		t.Fatalf("expected original room playback, got %T", back)
	}
	x, y = frameworkTextPosition(t, p.View(a), "退出房间")
	click := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
	p.Update(click, a)
	if !a.HasPopup() {
		t.Fatal("leave has no confirmation")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if p.leaveConfirmed || !n.together.Active() {
		t.Fatal("default action left the room")
	}
	p.Update(click, a)
	a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_, leave := p.Update(p.Msg(), a)
	if !p.leaving || leave == nil {
		t.Fatal("confirmed leave did not start")
	}
	next, _ = p.Update(leave(), a)
	if next != a.MustMain() || n.localPlaybackLocked() || n.together.Active() {
		t.Fatal("leave did not return control to main")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestTogetherRoomDoubleControlsAndNavigation(t *testing.T) {
	a, n := newTogetherUITestApp(t)
	engine := &multiroomControlAudio{}
	n.player.netease = n
	n.player.Player = engine
	n.player.InitSongManager(0, []structs.Song{{Id: 1, Name: "第一首", Duration: time.Minute}, {Id: 2, Name: "第二首"}})
	if _, ok := n.together.Resume(n.userID()); !ok {
		t.Fatal("no double room")
	}
	p := n.newTogetherRoomPage(false)
	view := p.View(a)
	if !strings.Contains(ansi.Strip(view), "第二首") || strings.Contains(ansi.Strip(view), "共享播放") || strings.Contains(ansi.Strip(view), "我听过") {
		t.Fatalf("missing shared queue:\n%s", ansi.Strip(view))
	}
	x, y := frameworkTextPosition(t, view, symbol.Get(symbol.Pause)+" 暂停")
	p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if len(engine.calls) != 1 || engine.calls[0] != "toggle" {
		t.Fatalf("double room toggle: %v", engine.calls)
	}
	n.user = nil
	next, _ := p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if next != a.MustMain() || len(engine.calls) != 1 {
		t.Fatal("stale session accepted a command")
	}
}
