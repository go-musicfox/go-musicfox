package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func useTestSymbols(t *testing.T, values map[string]string) *symbol.Set {
	t.Helper()
	set, err := symbol.Resolve(symbol.Unicode, values, nil)
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)
	return set
}

func TestCustomPlaybackSymbolsInvalidateCachesAndHitboxes(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	app, n := newFormPageTestApp(t)
	state := songInfoTestState{song: structs.Song{Id: 1, Name: "Song", Artists: []structs.Artist{{Name: "Artist"}}}}
	renderer := NewSongInfoRenderer(n, state)
	for _, favorite := range []string{"[fav]", "♥♥", "e\u0301*", ""} {
		useTestSymbols(t, map[string]string{"favorite": favorite, "playbackIdle": "[paused]"})
		view, _ := renderer.View(app, app.MustMain())
		plain := strings.Split(ansi.Strip(view), "\n")[0]
		if favorite != "" && !strings.Contains(plain, favorite+" ") {
			t.Fatalf("stale favorite %q: %q", favorite, plain)
		}
		if favorite == "" && playbarFavoriteText() != "" {
			t.Fatalf("hidden favorite retains spacing")
		}
		regions := playbarRegions(state, app.MustMain().MenuStartColumn(), app.WindowWidth(), false, false)
		textIndex := strings.Index(plain, state.song.Name)
		if textIndex < 0 {
			t.Fatalf("song missing: %q", plain)
		}
		if got := playbarElementAt(regions, lipgloss.Width(plain[:textIndex])); got != PlaybarElementSongName {
			t.Fatalf("song hitbox = %v, want song", got)
		}
		heart := regions[2]
		if got, want := heart.end-heart.start, lipgloss.Width(playbarFavoriteText()); got != want {
			t.Fatalf("favorite hit width=%d want %d", got, want)
		}
	}
	progress := NewProgressRenderer(n, progressTestState{song: structs.Song{Id: 1, Duration: time.Minute}, passed: 30 * time.Second})
	for _, full := range []string{"=", "#"} {
		useTestSymbols(t, map[string]string{"progressFull": full})
		view, _ := progress.View(app, app.MustMain())
		if !strings.Contains(ansi.Strip(view), strings.Repeat(full, 3)) {
			t.Fatalf("stale progress glyph: %q", view)
		}
	}
}

func TestCustomActionIconsAlignAndHide(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	for _, values := range []map[string]string{
		{"album": "[CD]", "artist": "歌手", "favorite": "♥♥", "comment": "e\u0301"},
		{"album": "", "artist": "", "favorite": "", "comment": ""},
	} {
		useTestSymbols(t, values)
		widths := []int{}
		for _, key := range []symbol.Key{symbol.Album, symbol.Artist, symbol.Favorite, symbol.Comment} {
			prefix := actionIconPrefix(key)
			if symbol.Get(key) == "" {
				if prefix != "" {
					t.Fatalf("hidden icon gap=%q", prefix)
				}
				continue
			}
			widths = append(widths, lipgloss.Width(prefix))
		}
		for _, width := range widths {
			if width != widths[0] {
				t.Fatalf("action columns differ: %v", widths)
			}
		}
	}
}

func TestCustomMenuPointerRendersAndResetsWithTheme(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous); style.SetStyleSet(style.DefaultStyleSet()) })
	set, err := symbol.Resolve(symbol.NerdFont, map[string]string{"menuSelection": "[selected]", "back": "[back]", "pathLabel": "PATH", "breadcrumbSeparator": " >> "}, nil)
	if err != nil {
		t.Fatal(err)
	}
	app, _ := newFormPageTestApp(t, func(opts *model.Options) {
		opts.MainMenu = &dualColumnOverflowParentMenu{}
		opts.DarkTheme = style.DefaultDarkTheme()
		opts.DarkTheme.Symbols = set
		opts.LightTheme = style.DefaultLightTheme()
		opts.LightTheme.Symbols = set
		opts.StatusBar = &model.DefaultStatusBar{}
	})
	for _, width := range []int{18, 40, 100} {
		app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		view := ansi.Strip(app.View().Content)
		if width >= 40 && !strings.Contains(view, "[selected]") {
			t.Fatalf("custom selection missing: %q", view)
		}
		for _, line := range strings.Split(view, "\n") {
			if lipgloss.Width(line) > width {
				t.Fatalf("line overflows width %d: %q", width, line)
			}
		}
	}
	theme := style.DefaultDarkTheme()
	theme.Symbols = symbol.Default(symbol.NerdFont)
	ss := style.NewStyleSet(theme)
	style.SetStyleSet(ss)
	app.SetStyleSet(ss)
	if got := symbol.Get(symbol.MenuSelection); got != "=>" {
		t.Fatalf("previous theme symbols leaked: %q", got)
	}
}
