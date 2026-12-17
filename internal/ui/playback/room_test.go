package playback

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackDoubleRoomKeepsSharedControls(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	room := together.RoomSnapshot{RoomID: "pair", Kind: together.KindDouble, OnlineCount: 2, SongID: state.song.Id, Playing: true}
	p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
	p.deps.OpenRoom = func() model.Page { return &playbackPageBackProbe{} }
	var ops []keybindings.OperateType
	p.deps.Control = func(op keybindings.OperateType) { ops = append(ops, op) }
	view := p.View(a)
	assertMutedPlaybackDots(t, view)
	plain := ansi.Strip(view)
	for _, want := range []string{"一起听 • 双人房 • 2 人在线", playbarStateText(types.Playing) + "共享播放 • 列表循环 • 音量 65%"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "只读") || p.controlButtons[controlSkip].width != 0 || !strings.Contains(strings.Split(plain, "\n")[p.buttonY], symbol.Get(symbol.TogetherDouble)) {
		t.Fatalf("double room displayed multi-room actions:\n%s", plain)
	}
	for _, index := range []int{controlPrevious, controlSeekBackward, controlToggle, controlSeekForward, controlNext} {
		b := p.controlButtons[index]
		p.Update(tea.MouseClickMsg{X: b.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	}
	if want := []keybindings.OperateType{keybindings.OpPrevious, keybindings.OpSeekBackward5s, keybindings.OpToggle, keybindings.OpSeekForward5s, keybindings.OpNext}; !reflect.DeepEqual(ops, want) {
		t.Fatalf("double room transport = %v, want %v", ops, want)
	}
	room.Playing, state.status = false, types.Paused
	room.OnlineCount = 1
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, playbarStateText(types.Paused)+"共享播放") || !strings.Contains(view, "1 人在线") || strings.Contains(view, "播放中") {
		t.Fatalf("paused room status did not update:\n%s", view)
	}
}

func TestPlaybackRoomHeadingSpacingAndStateSymbols(t *testing.T) {
	for _, withCover := range []bool{false, true} {
		a, p, state, _ := newPlaybackCoverTest(t)
		configs.AppConfig.Main.PlaybackPage.ShowCover = withCover
		activatePageTestSymbols(t, map[string]string{"playbackActive": "notes", "playbackIdle": "rest"})
		p.deps.Room = func() (together.RoomSnapshot, bool) {
			return together.RoomSnapshot{RoomID: "multi", Kind: together.KindMulti, OnlineCount: 30, SongID: state.song.Id}, true
		}
		a.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
		for status, indicator := range map[types.State]string{types.Playing: "notes", types.Paused: "rest"} {
			state.status = status
			lines := assertPlaybackPageDimensions(t, p.View(a), 110, 36)
			heading, policy := -1, -1
			for i, line := range lines {
				if strings.Contains(line, "30 人在线") {
					heading = i
				}
				if strings.Contains(line, indicator+" 房间同步•只读") {
					policy = i
				}
			}
			if heading < 0 || policy != heading+2 || strings.TrimSpace(lines[heading+1]) != "" {
				t.Fatalf("cover=%t: unexpected heading or state row:\n%s", withCover, strings.Join(lines, "\n"))
			}
		}
	}
}

func TestPlaybackMultiRoomReadOnlyControls(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]歌词仍可读"})
	room := together.RoomSnapshot{RoomID: "multi", Kind: together.KindMulti, OnlineCount: 42, SongID: state.song.Id, SongBizID: "a"}
	p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
	p.deps.OpenRoom = func() model.Page { return &playbackPageBackProbe{} }
	var liked int64
	p.deps.Liked = func(id int64) bool { return id == liked }
	p.deps.ToggleLike = func(id int64) tea.Cmd { return func() tea.Msg { liked = id; return nil } }
	var requests int
	p.deps.RequestSkip = func() tea.Cmd { return func() tea.Msg { requests++; return nil } }
	p.deps.Seek = func(int, int) bool { t.Fatal("locked timeline accepted a click"); return false }
	p.controlKeys = map[string]keybindings.OperateType{
		"x": keybindings.OpSeekBackward5s, "p": keybindings.OpSwitchPlayMode,
		"n": keybindings.OpNext, "t": keybindings.OpToggle, "v": keybindings.OpVolumeUp,
	}
	var ops []keybindings.OperateType
	p.deps.Control = func(op keybindings.OperateType) { ops = append(ops, op) }
	state.status, p.observedState = types.Paused, types.Paused
	view := p.View(a)
	assertMutedPlaybackDots(t, view)
	plain := ansi.Strip(view)
	for _, want := range []string{"一起听 • 多人房 • 42 人在线", playbarStateText(types.Paused) + "房间同步•只读 • 音量 65%", "歌词仍可读", "00:17 / 03:00"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "列表循环") || len(p.lyricRows) != 0 {
		t.Fatalf("read-only room exposed mode or lyric seek targets:\n%s", plain)
	}
	for _, index := range []int{controlPrevious, controlSeekBackward, controlToggle, controlSeekForward, controlNext} {
		if p.controlButtons[index].width != 0 {
			t.Errorf("read-only room retained control %d", index)
		}
	}
	for _, key := range "xpntv" {
		p.Update(tea.KeyPressMsg{Code: key, Text: string(key)}, a)
	}
	if len(ops) != 1 || ops[0] != keybindings.OpVolumeUp {
		t.Fatalf("locked shortcuts dispatched %v", ops)
	}
	p.Update(tea.MouseClickMsg{X: p.progressBar.x, Y: p.progressBar.y, Button: tea.MouseLeft}, a)
	for _, index := range []int{controlClose, controlLike, controlRoom, controlSkip, controlClose} {
		p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
		if p.controlFocus != index {
			t.Fatalf("focus = %d, want %d", p.controlFocus, index)
		}
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, a)
	next, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if next != p || cmd == nil {
		t.Fatal("skip did not stay on the playback page with a request")
	}
	cmd()
	for _, index := range []int{controlSkip, controlLike} {
		b := p.controlButtons[index]
		next, cmd = p.Update(tea.MouseClickMsg{X: b.x + b.width - 1, Y: p.buttonY, Button: tea.MouseLeft}, a)
		if next != p || cmd == nil {
			t.Fatalf("click on %d did not dispatch a request", index)
		}
		cmd()
	}
	if requests != 2 || liked != state.song.Id || len(ops) != 1 {
		t.Fatalf("requests=%d liked=%d local controls=%v", requests, liked, ops)
	}
}

func TestPlaybackRoomNavigationCleansUpAndWakesDetails(t *testing.T) {
	for _, input := range []string{"mouse", "keyboard"} {
		t.Run(input, func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			a.Update(tea.WindowSizeMsg{Width: 121, Height: 24})
			state.song.PicUrl = "cover"
			cover := &playbackTestCover{available: true}
			p.cover = cover
			room := together.RoomSnapshot{RoomID: "room", Kind: together.KindDouble, OnlineCount: 2}
			p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
			details := &playbackPageBackProbe{}
			p.deps.OpenRoom = func() model.Page { return details }
			p.deps.OnCollapse = func() { t.Fatal("navigation collapsed to the menu") }
			p.Init(a)
			tick := playbackTickMsg{page: p, generation: p.generation}
			lines := assertPlaybackPageDimensions(t, p.View(a), 121, 24)
			if !cover.visible || !p.tickPending {
				t.Fatal("expected an active cover and animation before navigation")
			}
			var msg tea.Msg
			if input == "mouse" {
				line := lines[p.buttonY]
				icon := symbol.Get(symbol.TogetherDouble)
				pos := strings.Index(line, icon)
				if pos < 0 {
					t.Fatal("missing room entry")
				}
				x := ansi.StringWidth(line[:pos]) + ansi.StringWidth(icon) - 1
				p.Update(tea.MouseMotionMsg{X: x, Y: p.buttonY}, a)
				if view := p.View(a); !strings.Contains(view, themeButtonHoverView(icon, true)) || !strings.Contains(view, "房间详情") {
					t.Fatal("room entry did not show navigation hover")
				}
				msg = tea.MouseClickMsg{X: x, Y: p.buttonY, Button: tea.MouseLeft}
			} else {
				p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
				p.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, a)
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			}
			next, cmd := p.Update(msg, a)
			if next != details || cmd == nil || cover.visible || p.tickPending || details.messages != 0 {
				t.Fatalf("unexpected navigation: next=%T cover=%v pending=%v messages=%d", next, cover.visible, p.tickPending, details.messages)
			}
			sequence := reflect.ValueOf(cmd())
			for i := range sequence.Len() {
				sequence.Index(i).Interface().(tea.Cmd)()
			}
			if details.messages != 1 || details.updates != 0 {
				t.Fatalf("room activation messages=%d, forwarded inputs=%d", details.messages, details.updates)
			}
			if _, cmd := p.Update(tick, a); cmd != nil || p.tickPending {
				t.Fatal("stale playback frame restarted animation")
			}
		})
	}
}

func TestPlaybackChatNavigation(t *testing.T) {
	for _, input := range []string{"mouse", "keyboard"} {
		t.Run(input, func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			room := together.RoomSnapshot{RoomID: "multi", Kind: together.KindMulti, SongID: state.song.Id, ChatAvailable: true, ChatUnread: 123}
			p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
			chat := &playbackPageBackProbe{}
			p.deps.OpenRoom = func() model.Page { t.Fatal("opened details instead of chat"); return nil }
			p.deps.OpenChat = func() model.Page { return chat }
			p.deps.RequestSkip = func() tea.Cmd { t.Fatal("requested a skip instead of opening chat"); return nil }
			p.deps.OnCollapse = func() { t.Fatal("navigation collapsed to the menu") }
			p.Init(a)
			p.View(a)
			var msg tea.Msg
			if input == "mouse" {
				b := p.controlButtons[controlChat]
				msg = tea.MouseClickMsg{X: b.x + b.width - 1, Y: p.buttonY, Button: tea.MouseLeft}
			} else {
				for _, index := range []int{controlClose, controlRoom, controlChat} {
					p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
					if p.controlFocus != index {
						t.Fatalf("focus = %d, want %d", p.controlFocus, index)
					}
				}
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			}
			if next, cmd := p.Update(msg, a); next != chat || cmd == nil || p.tickPending || p.controlButtons[controlChat].width != 0 {
				t.Fatal("chat navigation did not leave playback cleanly")
			}
			room.ChatUnread = 0
			p.Update(p.Msg(), a)
			lines := assertPlaybackPageDimensions(t, p.View(a), 80, 24)
			if !p.tickPending || !strings.Contains(lines[p.buttonY], symbol.Get(symbol.RoomChat)) || strings.Contains(lines[p.buttonY], "99+") {
				t.Fatal("returning from chat did not resume playback with the read count cleared")
			}
		})
	}
}

func TestPlaybackChatRequiresCurrentSupportedRoom(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	room := together.RoomSnapshot{RoomID: "multi", Kind: together.KindMulti, ChatAvailable: true}
	active := true
	p.deps.Room = func() (together.RoomSnapshot, bool) { return room, active }
	p.View(a)
	if p.controlButtons[controlChat].width != 0 {
		t.Fatal("chat shown with no navigation callback")
	}
	p.deps.OpenChat = func() model.Page { t.Fatal("opened a stale chat"); return nil }
	p.View(a)
	click := tea.MouseClickMsg{X: p.controlButtons[controlChat].x, Y: p.buttonY, Button: tea.MouseLeft}
	room.RoomID = "other"
	p.Update(click, a)
	room.RoomID, room.ChatAvailable = "multi", false
	p.Update(click, a)
	p.View(a)
	if p.controlButtons[controlChat].width != 0 {
		t.Fatal("chat shown in an unsupported multi room")
	}
	room.Kind, room.ChatAvailable = together.KindDouble, true
	p.View(a)
	if p.controlButtons[controlChat].width != 0 {
		t.Fatal("chat shown in a double room")
	}
	room.Kind = together.KindMulti
	p.View(a)
	active = false
	p.Update(click, a)
	p.View(a)
	if p.controlButtons[controlChat].width != 0 {
		t.Fatal("chat shown outside a room")
	}
}

func TestPlaybackRoomNarrowLayoutAndStaleTargets(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.ShowProgress = false
	room := together.RoomSnapshot{RoomID: "multi", Kind: together.KindMulti, OnlineCount: 8, SongID: state.song.Id, SongBizID: "a", ChatAvailable: true, ChatUnread: 123}
	p.deps.OpenChat = func() model.Page { return &playbackPageBackProbe{} }
	active := true
	p.deps.Room = func() (together.RoomSnapshot, bool) { return room, active }
	p.deps.OpenRoom = func() model.Page { t.Fatal("opened an expired room"); return nil }
	p.deps.RequestSkip = func() tea.Cmd { t.Fatal("requested a skip for a stale recommendation"); return nil }
	for _, size := range [][2]int{{1, 1}, {8, 3}, {18, 6}, {32, 8}, {44, 12}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
		if p.buttonWidth == 0 || p.progressBar.width != 0 {
			t.Fatalf("size %v lost close or rendered disabled progress", size)
		}
		if size[0] >= 18 {
			if !strings.Contains(lines[p.buttonY], symbol.Get(symbol.TogetherMulti)) || !strings.Contains(lines[p.buttonY], symbol.Get(symbol.TogetherSkip)) ||
				!strings.Contains(lines[p.buttonY], symbol.Get(symbol.RoomChat)+" 99+") || !strings.Contains(strings.Join(lines, "\n"), "只读") {
				t.Fatalf("size %v lost room context or actions:\n%s", size, strings.Join(lines, "\n"))
			}
		}
	}
	room.SongBizID = "b"
	p.Update(tea.MouseClickMsg{X: p.controlButtons[controlSkip].x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	room.SongID++
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "切歌中") || p.controlButtons[controlSkip].width != 0 {
		t.Fatalf("mismatched tracks exposed a skip action:\n%s", view)
	}
	state.song.Id, state.song.Name = room.SongID, "新歌"
	if view := ansi.Strip(p.View(a)); !strings.Contains(view, "新歌") || p.controlButtons[controlSkip].width == 0 || strings.Contains(view, "此刻的歌") {
		t.Fatalf("new song did not restore room actions:\n%s", view)
	}
	active = false
	p.Update(tea.MouseClickMsg{X: p.controlButtons[controlRoom].x, Y: p.buttonY, Button: tea.MouseLeft}, a)
	if view := ansi.Strip(p.View(a)); p.controlButtons[controlRoom].width != 0 || strings.Contains(view, "只读") || !strings.Contains(view, "列表循环") || p.controlButtons[controlToggle].width == 0 {
		t.Fatalf("leaving the room did not restore local playback:\n%s", view)
	}
}
