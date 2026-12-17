package playback

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackIconControlsAcrossPresets(t *testing.T) {
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			previous := symbol.Current()
			symbol.SetPreset(preset)
			t.Cleanup(func() { symbol.Activate(previous) })
			var calls []keybindings.OperateType
			p.deps.Control = func(op keybindings.OperateType) { calls = append(calls, op) }
			liked := false
			p.deps.Liked = func(int64) bool { return liked }
			p.deps.ToggleLike = func(int64) tea.Cmd { return func() tea.Msg { liked = !liked; return nil } }
			plain := ansi.Strip(p.View(a))
			for i, key := range [controlCount]symbol.Key{symbol.Favorite, symbol.Previous, symbol.SeekBackward, symbol.Pause, symbol.SeekForward, symbol.Next, controlClose: symbol.Close} {
				if i == controlRoom || i == controlChat || i == controlSkip {
					if p.controlButtons[i].width != 0 {
						t.Fatalf("preset %s showed a room action outside a room", preset)
					}
					continue
				}
				if i == controlLike && !p.likeVisible() {
					t.Fatalf("preset %s hid the like control", preset)
				}
				b := p.controlButtons[i]
				if b.width == 0 || !strings.Contains(plain, symbol.Get(key)) {
					t.Fatalf("preset %s missing icon %s", preset, key.Name())
				}
				if p.controlAt(b.x+b.width-1, p.buttonY) != i || p.controlAt(b.x+b.width, p.buttonY) == i {
					t.Fatal("icon hitbox does not match visible width")
				}
				if i != controlLike && i != controlClose {
					p.Update(tea.MouseClickMsg{X: b.x, Y: p.buttonY, Button: tea.MouseLeft}, a)
				}
			}
			wantCalls := []keybindings.OperateType{
				keybindings.OpPrevious, keybindings.OpSeekBackward5s, keybindings.OpToggle,
				keybindings.OpSeekForward5s, keybindings.OpNext,
			}
			if len(calls) != len(wantCalls) {
				t.Fatalf("icon actions = %v, want %v", calls, wantCalls)
			}
			for i, want := range wantCalls {
				if calls[i] != want {
					t.Fatalf("icon actions = %v, want %v", calls, wantCalls)
				}
			}
			calls = nil
			p.Update(tea.MouseMotionMsg{X: p.controlButtons[controlSeekBackward].x, Y: p.buttonY, Mod: tea.ModCtrl}, a)
			longSeek := ansi.Strip(p.View(a))
			for _, key := range []symbol.Key{symbol.SeekBackwardLong, symbol.SeekForwardLong} {
				if !strings.Contains(longSeek, symbol.Get(key)) {
					t.Fatalf("preset %s missing Ctrl icon %s", preset, key.Name())
				}
			}
			for _, mod := range []tea.KeyMod{tea.ModCtrl, tea.ModShift} {
				for _, index := range []int{controlSeekBackward, controlSeekForward} {
					p.Update(tea.MouseClickMsg{X: p.controlButtons[index].x, Y: p.buttonY, Button: tea.MouseLeft, Mod: mod}, a)
				}
			}
			wantCalls = []keybindings.OperateType{
				keybindings.OpSeekBackward10s, keybindings.OpSeekForward10s,
				keybindings.OpSeekBackward5s, keybindings.OpSeekForward5s,
			}
			if !slices.Equal(calls, wantCalls) {
				t.Fatalf("Ctrl and Shift click actions = %v, want %v", calls, wantCalls)
			}
			state.status = types.Paused
			if paused := ansi.Strip(p.View(a)); !strings.Contains(paused, symbol.Get(symbol.Play)) {
				t.Fatal("paused control did not switch to play icon")
			}
			if preset == symbol.ASCII {
				controls := ansi.Strip(p.controlsView(80))
				for _, r := range controls {
					if r < 32 || r > 126 {
						t.Fatalf("ASCII controls contain %q", r)
					}
				}
			}
		})
	}
}

func TestPlaybackControlHoverHints(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	liked := false
	p.deps.Liked = func(int64) bool { return liked }
	p.deps.ToggleLike = func(int64) tea.Cmd { return nil }
	base := p.View(a)
	controls, row, progress := p.controlButtons, p.buttonY, p.progressBar
	check := func(index int, want string, mod tea.KeyMod) {
		t.Helper()
		b := p.controlButtons[index]
		p.Update(tea.MouseMotionMsg{X: b.x, Y: row, Mod: mod}, a)
		lines := assertPlaybackPageDimensions(t, p.View(a), 80, 24)
		if got := strings.TrimSpace(lines[row-1]); got != want {
			t.Fatalf("button %d hint = %q, want %q", index, got, want)
		}
		if p.buttonY != row || p.progressBar != progress || p.controlAt(p.controlButtons[index].x, row) != index {
			t.Fatal("tooltip moved the footer or blocked the hit area")
		}
	}
	for i, want := range map[int]string{controlLike: "喜欢", controlPrevious: "上一曲", controlSeekBackward: "快退 5 秒", controlToggle: "暂停", controlSeekForward: "快进 5 秒", controlNext: "下一曲", controlClose: "收起播放页"} {
		check(i, want, 0)
		if p.controlButtons != controls {
			t.Fatal("hover changed icon positions")
		}
	}
	p.Update(tea.MouseMotionMsg{X: 0, Y: row}, a)
	if p.View(a) != base {
		t.Fatal("hint did not clear on leaving the icon")
	}
	check(controlLike, "喜欢", 0)
	liked = true
	if !strings.Contains(p.View(a), "取消喜欢") {
		t.Fatal("favorite change left a stale hint")
	}
	check(controlToggle, "暂停", 0)
	state.status = types.Paused
	if !strings.Contains(p.View(a), "继续播放") {
		t.Fatal("pause left a stale hint")
	}
	check(controlSeekForward, "快进 10 秒", tea.ModCtrl)
	check(controlSeekBackward, "快退 10 秒", tea.ModCtrl)
	check(controlSeekBackward, "快退 5 秒", tea.ModShift)
	for _, code := range []rune{tea.KeyLeftCtrl, tea.KeyRightCtrl} {
		p.Update(tea.KeyPressMsg{Code: code}, a)
		if !strings.Contains(p.View(a), "快退 10 秒") {
			t.Fatal("Ctrl press did not update the hint")
		}
		p.Update(tea.KeyReleaseMsg{Code: code}, a)
		if !strings.Contains(p.View(a), "快退 5 秒") {
			t.Fatal("Ctrl release left a stale hint")
		}
	}
	p.Update(tea.BlurMsg{}, a)
	if strings.Contains(p.View(a), "快退 5 秒") {
		t.Fatal("focus loss retained the tooltip")
	}
}

func TestPlaybackRoomIconsAndHintsAcrossPresets(t *testing.T) {
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			previous := symbol.Current()
			symbol.SetPreset(preset)
			t.Cleanup(func() { symbol.Activate(previous) })
			state.status = types.Paused
			room := together.RoomSnapshot{Kind: together.KindMulti, RoomID: "multi", SongID: state.song.Id, ChatAvailable: true}
			p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
			p.deps.OpenRoom = func() model.Page { return &playbackPageBackProbe{} }
			p.deps.OpenChat = func() model.Page { return &playbackPageBackProbe{} }
			p.deps.RequestSkip = func() tea.Cmd { return nil }
			for _, width := range []int{80, 18, 8} {
				resize := tea.WindowSizeMsg{Width: width, Height: 12}
				a.Update(resize)
				p.Update(resize, a)
				plain := assertPlaybackPageDimensions(t, p.View(a), width, 12)
				for _, tc := range []struct {
					index int
					key   symbol.Key
					hint  string
				}{{controlRoom, symbol.TogetherMulti, "房间详情"}, {controlChat, symbol.RoomChat, "房间聊天"}, {controlSkip, symbol.TogetherSkip, "想切歌"}} {
					b := p.controlButtons[tc.index]
					if width == 8 && tc.index == controlChat && b.width == 0 {
						continue
					}
					if b.width == 0 || ansi.Cut(plain[p.buttonY], b.x, b.x+b.width) != symbol.Get(tc.key) || strings.Contains(plain[p.buttonY], tc.hint) {
						t.Fatalf("incorrect icon for %s: %q", tc.hint, plain[p.buttonY])
					}
					p.Update(tea.MouseMotionMsg{X: b.x + b.width - 1, Y: p.buttonY}, a)
					lines := assertPlaybackPageDimensions(t, p.View(a), width, 12)
					hintRow := p.buttonY - 1
					if strings.TrimSpace(plain[hintRow]) != "" {
						hintRow = p.buttonY + 1
					}
					if strings.TrimSpace(lines[hintRow]) != tc.hint || p.controlButtons[tc.index] != b || p.tickPending {
						t.Fatalf("bad paused tooltip for %s: %q", tc.hint, lines)
					}
				}
			}
			activatePageTestSymbols(t, map[string]string{"togetherSkip": "", "togetherMulti": "RM"})
			if view := ansi.Strip(p.View(a)); strings.Contains(view, "想切歌") || p.controlButtons[controlSkip].width != 0 || p.controlButtons[controlRoom].width != 2 {
				t.Fatal("overriding a room icon left a stale tooltip or hit area")
			}
		})
	}
}

func TestPlaybackChatUnreadAndIconOverrides(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	state.status, p.observedState = types.Paused, types.Paused
	room := together.RoomSnapshot{Kind: together.KindMulti, RoomID: "multi", ChatAvailable: true}
	p.deps.Room = func() (together.RoomSnapshot, bool) { return room, true }
	p.deps.OpenChat = func() model.Page { return &playbackPageBackProbe{} }
	activatePageTestSymbols(t, map[string]string{"roomChat": "[聊]"})
	p.View(a)
	p.Update(tea.MouseMotionMsg{X: p.controlButtons[controlChat].x, Y: p.buttonY}, a)
	for _, tc := range []struct {
		unread      int
		label, hint string
	}{
		{1, "[聊] 1", "房间聊天 未读 1"},
		{99, "[聊] 99", "房间聊天 未读 99"},
		{101, "[聊] 99+", "房间聊天 未读 101"},
		{0, "[聊]", "房间聊天"},
	} {
		room.ChatUnread = tc.unread
		p.Update(p.Msg(), a)
		lines := assertPlaybackPageDimensions(t, p.View(a), 80, 24)
		b := p.controlButtons[controlChat]
		if got := ansi.Cut(lines[p.buttonY], b.x, b.x+b.width); got != tc.label || strings.TrimSpace(lines[p.buttonY-1]) != tc.hint || p.tickPending {
			t.Fatalf("unread %d: button=%q hint=%q ticking=%v", tc.unread, got, lines[p.buttonY-1], p.tickPending)
		}
	}
	room.ChatUnread = 42
	activatePageTestSymbols(t, map[string]string{"roomChat": ""})
	lines := assertPlaybackPageDimensions(t, p.View(a), 80, 24)
	if p.controlButtons[controlChat].width != 0 || strings.Contains(lines[p.buttonY], "42") || strings.Contains(lines[p.buttonY-1], "房间聊天") {
		t.Fatal("hidden chat icon left an unread count, tooltip or hit area")
	}
}

func TestPlaybackIconOverridesUpdateLayoutAndFocus(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	activatePageTestSymbols(t, map[string]string{"previous": "<<prev", "pause": "||", "next": ">>next", "close": "x"})
	p.View(a)
	if p.controlButtons[controlPrevious].width != ansi.StringWidth("<<prev") {
		t.Fatal("multi-character icon override truncated")
	}
	activatePageTestSymbols(t, map[string]string{"previous": "", "pause": "p", "next": "n", "close": "c"})
	p.View(a)
	if p.controlButtons[controlPrevious].width != 0 {
		t.Fatal("hidden symbol retained clickable control")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	if p.controlFocus != controlToggle {
		t.Fatal("focus did not skip hidden icon")
	}
}
