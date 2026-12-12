package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type presetSongInfoState struct {
	songInfoTestState
	state types.State
}

func (s presetSongInfoState) State() types.State { return s.state }

func TestSymbolPresetPlaybarWidthsAndHitRegions(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous); style.SetStyleSet(style.DefaultStyleSet()) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		for _, width := range []int{1, 3, 8, 19, 40, 80} {
			for _, centered := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/width%d/centered%t", preset, width, centered), func(t *testing.T) {
					symbol.SetPreset(preset)
					app, n := newFormPageTestApp(t, func(opts *model.Options) { opts.CenterEverything = centered })
					_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: 24})
					main := app.MustMain()
					for _, state := range []types.State{types.Playing, types.Paused, types.Stopped} {
						s := presetSongInfoState{songInfoTestState: songInfoTestState{song: structs.Song{Id: 1, Name: "界A界B界C", Artists: []structs.Artist{{Name: "Artist"}}}}, state: state}
						renderer := NewSongInfoRenderer(n, s)
						view, _ := renderer.View(app, main)
						line := strings.Split(ansi.Strip(view), "\n")[0]
						if got := runewidth.StringWidth(line); got != width {
							t.Fatalf("rendered width = %d, want %d: %q", got, width, line)
						}
						regions := playbarRegions(s, main.MenuStartColumn(), width, centered, false)
						for _, region := range regions {
							if region.end <= region.start {
								continue
							}
							if region.start < 0 || region.end > width {
								t.Fatalf("out of bounds region %+v", region)
							}
							for x := region.start; x < region.end; x++ {
								if got := playbarElementAt(regions, x); got != region.element {
									t.Fatalf("hit %d = %v, want %v", x, got, region.element)
								}
							}
						}
						for _, tc := range []struct {
							element PlaybarElement
							text    string
						}{{PlaybarElementState, playbarStateText(state)}, {PlaybarElementHeart, playbarFavoriteText()}, {PlaybarElementSongName, s.song.Name}, {PlaybarElementArtist, "Artist"}} {
							index := strings.Index(line, tc.text)
							if index >= 0 {
								x := runewidth.StringWidth(line[:index])
								if got := playbarElementAt(regions, x); got != tc.element {
									t.Fatalf("visible %q at %d hits %v, want %v: %q regions=%+v", tc.text, x, got, tc.element, line, regions)
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestSymbolPresetChangeInvalidatesPlaybackCaches(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	app, n := newFormPageTestApp(t)
	s := songInfoTestState{song: structs.Song{Id: 1, Name: "Song"}}
	r := NewSongInfoRenderer(n, s)
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		view, _ := r.View(app, app.MustMain())
		if !strings.Contains(ansi.Strip(view), playbarFavoriteText()) {
			t.Fatalf("stale %s playback symbols: %q", preset, view)
		}
	}
}

func TestPodcastPlaybarHidesSongHeartAndHitRegion(t *testing.T) {
	for _, centered := range []bool{false, true} {
		t.Run(fmt.Sprintf("centered=%t", centered), func(t *testing.T) {
			a, n := newFormPageTestApp(t, func(opts *model.Options) { opts.CenterEverything = centered })
			s := &songInfoTestState{song: structs.Song{Id: 42, Name: "节目", Artists: []structs.Artist{{Name: "主播"}}}}
			r := NewSongInfoRenderer(n, s)
			view, _ := r.View(a, a.MustMain())
			if !strings.Contains(ansi.Strip(view), playbarFavoriteText()) {
				t.Fatal("song heart missing")
			}
			s.song.DjRadioEpisodeId = 99
			view, _ = r.View(a, a.MustMain())
			if strings.Contains(ansi.Strip(view), playbarFavoriteText()) {
				t.Fatal("podcast retained cached song heart")
			}
			regions := playbarRegions(s, a.MustMain().MenuStartColumn(), a.WindowWidth(), centered, false)
			for _, region := range regions {
				if region.element == PlaybarElementHeart && region.end > region.start {
					t.Fatal("hidden podcast heart retained a clickable region")
				}
			}
			s.song.DjRadioEpisodeId = 0
			view, _ = r.View(a, a.MustMain())
			if !strings.Contains(ansi.Strip(view), playbarFavoriteText()) {
				t.Fatal("song heart not restored after podcast")
			}
		})
	}
}
