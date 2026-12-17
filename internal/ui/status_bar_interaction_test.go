package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func statusCellColumn(t *testing.T, bar *model.DefaultStatusBar, app *model.App, text string) int {
	t.Helper()
	plain := ansi.Strip(bar.View(app, app.MustMain()))
	i := strings.Index(plain, text)
	if i < 0 {
		t.Fatalf("status text missing %q: %q", text, plain)
	}
	return lipgloss.Width(plain[:i])
}

func TestStatusBarRoomAndQueueHoverNavigation(t *testing.T) {
	for _, top := range []bool{true, false} {
		for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
			t.Run(fmt.Sprintf("top=%t/%s", top, preset), func(t *testing.T) {
				app, n := newTogetherUITestApp(t)
				previous := symbol.Current()
				symbol.Activate(symbol.Default(preset))
				t.Cleanup(func() { symbol.Activate(previous) })
				n.player.netease = n
				songs := make([]structs.Song, 543)
				for i := range songs {
					songs[i] = structs.Song{Id: int64(i + 1), Name: fmt.Sprintf("Song %d", i+1)}
				}
				n.player.InitSongManager(42, songs)
				bar := NewQueueQualityStatusBar(n.player, n)
				app.Options().StatusBar = bar
				if top {
					app.Options().StatusBarPosition = model.StatusBarTop
				} else {
					app.Options().StatusBarPosition = model.StatusBarBottom
				}
				// The main captures the options' status bar during construction, so build it with this bar.
				nextApp, _ := newFormPageTestApp(t, func(o *model.Options) { o.StatusBar = bar; o.StatusBarPosition = app.Options().StatusBarPosition })
				n.App = nextApp
				app = nextApp
				if _, ok := n.together.Resume(2); !ok {
					t.Fatal("room fixture unavailable")
				}
				y := app.WindowHeight() - 1
				if top {
					y = 0
				}
				room := bar.Components[1].(*togetherStatusBarComponent)
				queueX := statusCellColumn(t, bar, app, "[43/543]")
				roomX := statusCellColumn(t, bar, app, room.text())
				normal := bar.View(app, app.MustMain())
				app.MustMain().Update(tea.MouseMotionMsg(tea.Mouse{X: roomX, Y: y}), app)
				roomView := bar.View(app, app.MustMain())
				if roomView == normal || !room.hovered {
					t.Fatal("room indicator did not acquire hover")
				}
				roomCell := formStyledScreen(roomView).CellAt(roomX, 0)
				app.MustMain().Update(tea.MouseMotionMsg(tea.Mouse{X: queueX, Y: y}), app)
				queueView := bar.View(app, app.MustMain())
				queueCell := formStyledScreen(queueView).CellAt(queueX, 0)
				if room.hovered || queueView == normal || queueCell.Style.Underline == ansi.UnderlineNone || !colorsEqual(roomCell.Style.Fg, queueCell.Style.Fg) || roomCell.Style.Underline != queueCell.Style.Underline {
					t.Fatal("room and queue hover styles differ")
				}
				app.MustMain().Update(tea.MouseMotionMsg(tea.Mouse{X: queueX - 1, Y: y}), app)
				if got := bar.View(app, app.MustMain()); got != normal {
					t.Fatal("separator retained hover")
				}
				app.MustMain().Update(tea.MouseClickMsg(tea.Mouse{X: queueX, Y: y, Button: tea.MouseLeft}), app)
				if _, ok := app.MustMain().CurMenu().(*CurPlaylist); !ok {
					t.Fatalf("queue click opened %T", app.MustMain().CurMenu())
				}
				if app.MustMain().SelectedIndex() != 42 {
					t.Fatal("queue click did not locate current song")
				}
				roomX = statusCellColumn(t, bar, app, room.text())
				app.MustMain().Update(tea.MouseClickMsg(tea.Mouse{X: roomX, Y: y, Button: tea.MouseLeft}), app)
				app.Update(app.MustMain().Msg())
				if _, ok := app.CurPage().(*TogetherRoomPage); !ok {
					t.Fatalf("room click opened %T", app.CurPage())
				}
				app.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
				if _, ok := app.MustMain().CurMenu().(*CurPlaylist); !ok || app.CurPage() != app.MustMain() {
					t.Fatal("return from room did not preserve the playlist menu")
				}
				// Hidden components in a narrow terminal must clear existing hover.
				room.UpdateHover(0, 0)
				app.Update(tea.WindowSizeMsg{Width: 12, Height: 24})
				bar.View(app, app.MustMain())
				app.MustMain().Update(tea.MouseMotionMsg(tea.Mouse{X: 1, Y: y}), app)
				if room.hovered {
					t.Fatal("hidden component retained hover")
				}
			})
		}
	}
}

func TestQueueStatusHitBoundsFollowCustomSeparator(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	n.player.netease = n
	n.player.InitSongManager(0, []structs.Song{{Id: 1}})
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	for _, separator := range []string{"界界", "", ":"} {
		set, err := symbol.Resolve(symbol.Unicode, map[string]string{"separator": separator}, nil)
		if err != nil {
			t.Fatal(err)
		}
		symbol.Activate(set)
		component := &queueQualityStatusBarComponent{player: n.player}
		plain := ansi.Strip(component.View(app, app.MustMain()))
		start := lipgloss.Width(plain[:strings.Index(plain, "[1/1]")])
		end := start + len("[1/1]")
		for _, x := range []int{start, end - 1} {
			if !component.IsMouseOver(x, 0) {
				t.Fatalf("queue at %d not clickable with separator %q", x, separator)
			}
		}
		for _, x := range []int{start - 1, end, end + 1} {
			if component.IsMouseOver(x, 0) {
				t.Fatalf("non-queue at %d is clickable", x)
			}
		}
		if handled, _ := component.HandleMouse(tea.Mouse{Button: tea.MouseRight}, start, 0); handled {
			t.Fatal("right-click navigates")
		}
	}
}

func TestStatusComponentsOnCustomPage(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	n.player.netease = n
	n.player.InitSongManager(0, []structs.Song{{Id: 1, Name: "Song"}})
	bar := NewQueueQualityStatusBar(n.player, n)
	app, _ = newFormPageTestApp(t, func(o *model.Options) { o.StatusBar = bar; o.StatusBarPosition = model.StatusBarTop })
	n.App = app
	x := statusCellColumn(t, bar, app, "[1/1]")
	changed, over := pageBreadcrumbMotion(app, app.MustMain(), x, 0)
	if !changed || !over {
		t.Fatal("custom page did not forward status hover")
	}
	h := &EventHandler{netease: n}
	handled, page, _ := h.MouseMsgHandle(tea.MouseClickMsg(tea.Mouse{X: x, Y: 0, Button: tea.MouseLeft}), app)
	if !handled || page != app.MustMain() {
		t.Fatal("custom status click did not navigate main")
	}
	if _, ok := app.MustMain().CurMenu().(*CurPlaylist); !ok {
		t.Fatal("custom status click missed playlist")
	}
}
