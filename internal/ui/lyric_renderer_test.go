package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/anhoder/foxful-cli/model"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
)

func TestYRCWordTimings(t *testing.T) {
	line := lyric.YRCLine{Words: []lyric.YRCWord{
		{Word: "甲", StartTime: 0, EndTime: 500},
		{Word: "乙", StartTime: 500, EndTime: 1000},
		{Word: "丙", StartTime: 1000, EndTime: 1500},
	}}

	words, currentWord, playedWords := yrcWordTimings(line, 750)

	if currentWord != 1 {
		t.Errorf("current word = %d, want 1", currentWord)
	}
	if playedWords != 2 {
		t.Errorf("played words = %d, want 2", playedWords)
	}
	if words[0].state != wordStatePlayed || words[0].interpolation != 1 {
		t.Errorf("first word = %+v, want completed", words[0])
	}
	if words[1].state != wordStatePlaying || words[1].interpolation != 0.5 {
		t.Errorf("second word = %+v, want halfway playing", words[1])
	}
	if words[2].state != wordStateNotPlayed {
		t.Errorf("third word state = %v, want not played", words[2].state)
	}
}

func TestBuildYRCLineStringPreservesTextAndTranslation(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	line := lyric.YRCLine{
		Words:           []lyric.YRCWord{{Word: "甲", StartTime: 0, EndTime: 500}, {Word: "乙", StartTime: 500, EndTime: 1000}},
		TranslatedLyric: "translation",
	}

	rendered := (&LyricRenderer{}).buildYRCLineString(line, 100, true)
	if got, want := ansi.Strip(rendered), "甲乙 [translation]"; got != want {
		t.Errorf("visible lyric = %q, want %q", got, want)
	}
}

func TestLyricStartRowPrefersTopBlank(t *testing.T) {
	for _, tc := range []struct {
		top, endRow, lines int
	}{
		{top: 10, endRow: 16, lines: 5},
		{top: 10, endRow: 17, lines: 5},
		{top: 10, endRow: 18, lines: 5},
		{top: 4, endRow: 12, lines: 3},
	} {
		start := lyricStartRowFor(tc.top, tc.endRow, tc.lines)
		topPad := start - tc.top
		bottomPad := tc.endRow - start - tc.lines
		total := tc.endRow - tc.top - tc.lines
		if total < 0 {
			total = 0
		}
		if topPad != (total+1)/2 || bottomPad != total/2 {
			t.Fatalf("top=%d end=%d lines=%d: pads %d/%d, want %d/%d",
				tc.top, tc.endRow, tc.lines, topPad, bottomPad, (total+1)/2, total/2)
		}
	}
}

func TestMainLyricCurrentRowIsBold(t *testing.T) {
	for _, centered := range []bool{false, true} {
		for _, mode := range []string{"smooth", "wave", "glow"} {
			for _, format := range []string{"plain", "lrc", "yrc"} {
				for _, length := range []int{1, 80} {
					t.Run(fmt.Sprintf("centered=%t/%s/%s/length=%d", centered, mode, format, length), func(t *testing.T) {
						a, fixture, _ := newPlaybackPageTest(t)
						n := fixture.netease
						configs.AppConfig.Main.Lyric.RenderMode = mode
						r := &LyricRenderer{netease: n, lyricLines: 3}
						content := strings.Repeat("当前歌词", length)
						if format == "plain" {
							r.lyrics = []string{"上一句", content, "下一句"}
						} else {
							data := structs.LRCData{Original: "[00:00.00]上一句\n[00:15.00]" + content + "\n[00:20.00]下一句", Translated: "[00:15.00]translation"}
							if format == "yrc" {
								data.Yrc = "[0,15000](0,15000,0)上一句\n[15000,5000](15000,2500,0)" + content + "\n[20000,5000](20000,5000,0)下一句"
							}
							loadPlaybackLyrics(t, fixture, data)
							r.lyricService = fixture.lyrics
							r.currentTimeMs = 17000
							r.prepareLyricLines(fixture.lyrics.State())
						}
						var b strings.Builder
						if centered {
							r.buildLyricsCentered(a.MustMain(), &b)
						} else {
							r.buildLyricsTraditional(a.MustMain(), &b)
						}
						for row, line := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n") {
							plain := ansi.Strip(line)
							start := ansi.StringWidth(plain) - ansi.StringWidth(strings.TrimLeft(plain, " "))
							end := ansi.StringWidth(strings.TrimRight(plain, " "))
							screen := formStyledScreen(line)
							for col := start; col < end; col++ {
								cell := screen.CellAt(col, 0)
								if cell == nil || cell.Width == 0 {
									continue
								}
								if bold := cell.Style.Attrs&uv.AttrBold != 0; bold != (row == 1) {
									t.Fatalf("row %d column %d bold=%t, want %t", row, col, bold, row == 1)
								}
							}
						}
					})
				}
			}
		}
	}
}

func TestMainLyricCacheInvalidatesOnCoverWidthChange(t *testing.T) {
	r, _, f, _ := newMainLyricScrollTest(t, false)
	app, n := f.app, f.netease

	configs.AppConfig.Main.Lyric.Cover.Show = true
	previousTmux := kitty.UseTmuxPassthrough()
	kitty.SetTmuxPassthroughForTest(false)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(previousTmux) })

	n.coverRenderer = &CoverRenderer{netease: n, kittySupport: true, cols: 10, rows: 5}
	main := app.MustMain()

	first, _ := r.View(app, main)
	// The cover can be resized without a window resize; the lyric layout must
	// follow instead of serving the previous start column from the cache.
	n.coverRenderer.cols = 30
	second, _ := r.View(app, main)

	if first == second {
		t.Fatal("lyric view stayed cached after the cover width changed")
	}
}

func renderMainLyricRows(r *LyricRenderer, main *model.Main, centered bool) []string {
	var b strings.Builder
	if centered {
		r.buildLyricsCentered(main, &b)
	} else {
		r.buildLyricsTraditional(main, &b)
	}
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
}

func TestMainLyricScrollFollowsPlaybackTime(t *testing.T) {
	for _, centered := range []bool{false, true} {
		for _, format := range []string{"lrc", "yrc"} {
			for _, offset := range []time.Duration{-2500 * time.Millisecond, 2500 * time.Millisecond} {
				t.Run(fmt.Sprintf("centered=%t/%s/offset=%s", centered, format, offset), func(t *testing.T) {
					a, fixture, _ := newPlaybackPageTest(t)
					fixture.lyrics.SetOffset(offset)
					content := "HEAD" + strings.Repeat("甲e\u0301", 80) + "TAIL"
					sibling := "SIBLING" + strings.Repeat("相邻", 80) + "HIDDEN"
					data := structs.LRCData{Original: "[00:00.00]" + sibling + "\n[00:15.00]" + content + "\n[00:25.00]" + sibling}
					if format == "yrc" {
						data.Yrc = "[0,15000](0,15000,0)" + sibling + "\n[15000,10000](15000,10000,0)" + content + "\n[30000,5000](30000,5000,0)" + sibling
					}
					loadPlaybackLyrics(t, fixture, data)
					r := &LyricRenderer{netease: fixture.netease, lyricLines: 3}
					renderAt := func(lyricTimeMs int64) []string {
						r.SetCurrentTime(lyricTimeMs - offset.Milliseconds())
						fixture.lyrics.UpdatePosition(time.Duration(r.currentTimeMs) * time.Millisecond)
						r.prepareLyricLines(fixture.lyrics.State())
						return renderMainLyricRows(r, a.MustMain(), centered)
					}
					first := renderAt(15000)
					if got := strings.TrimSpace(ansi.Strip(first[1])); !strings.HasPrefix(got, "HEAD") || strings.Contains(got, "TAIL") {
						t.Fatalf("initial viewport = %q, want line beginning", got)
					}
					last := renderAt(24750)
					if got := strings.TrimSpace(ansi.Strip(last[1])); !strings.HasSuffix(got, "TAIL") || strings.Contains(got, "HEAD") {
						t.Fatalf("viewport before line end = %q, want line tail", got)
					}
					for _, row := range []int{0, 2} {
						if last[row] != first[row] {
							t.Fatalf("adjacent row %d scrolled with current line", row)
						}
						if got := ansi.Strip(last[row]); !strings.Contains(got, "SIBLING") || strings.Contains(got, "HIDDEN") {
							t.Fatalf("adjacent row %d = %q, want truncated beginning", row, got)
						}
					}
					if paused := renderAt(24750); paused[1] != last[1] {
						t.Fatal("unchanged playback time moved the current viewport")
					}
					if seeked := renderAt(15000); seeked[1] != first[1] {
						t.Fatal("seeking backward did not restore the initial viewport")
					}
				})
			}
		}
	}
}

func TestMainLyricScrollUsesLineDuration(t *testing.T) {
	var content strings.Builder
	for i := range 100 {
		fmt.Fprintf(&content, "%03d|", i)
	}
	for _, centered := range []bool{false, true} {
		for _, format := range []string{"lrc", "yrc"} {
			t.Run(fmt.Sprintf("centered=%t/%s", centered, format), func(t *testing.T) {
				a, fixture, _ := newPlaybackPageTest(t)
				r := &LyricRenderer{netease: fixture.netease, lyricLines: 3, currentTimeMs: 17500}
				positions := make([]int, 0, 2)
				for _, durationMs := range []int64{4000, 14000} {
					data := structs.LRCData{Original: fmt.Sprintf("[00:15.00]%s\n[00:%02d.00]next", content.String(), 15+durationMs/1000)}
					if format == "yrc" {
						data.Yrc = fmt.Sprintf("[15000,%d](15000,%d,0)%s\n[45000,5000](45000,5000,0)next", durationMs, durationMs, content.String())
					}
					loadPlaybackLyrics(t, fixture, data)
					r.prepareLyricLines(fixture.lyrics.State())
					rows := renderMainLyricRows(r, a.MustMain(), centered)
					visible := strings.TrimSpace(ansi.Strip(rows[1]))
					position := strings.Index(content.String(), visible)
					if visible == "" || position < 0 {
						t.Fatalf("viewport %q is not a substring of the lyric", visible)
					}
					positions = append(positions, position)
				}
				if positions[0] <= positions[1] {
					t.Fatalf("short/long line positions = %v, want shorter line to scroll faster", positions)
				}
			})
		}
	}
}

func TestMainLyricScrollPreservesGraphemesAndStyles(t *testing.T) {
	for _, centered := range []bool{false, true} {
		t.Run(fmt.Sprintf("centered=%t", centered), func(t *testing.T) {
			a, fixture, _ := newPlaybackPageTest(t)
			content := strings.Repeat("\x1b[31m中\x1b[0m\x1b[32me\u0301\x1b[0m", 80) + "\x1b[34m終\x1b[0m"
			r := &LyricRenderer{
				netease: fixture.netease, lyricLines: 3,
				lyrics:             []string{content, content, content},
				currentLineStartMs: 15000, currentLineEndMs: 25000,
			}
			for _, nowMs := range []int64{15000, 17501, 20234, 24750} {
				r.currentLineNowMs = nowMs
				rows := renderMainLyricRows(r, a.MustMain(), centered)
				for row, line := range rows {
					if got := ansi.StringWidth(line); got != fixture.netease.WindowWidth() {
						t.Fatalf("row %d width = %d, want %d", row, got, fixture.netease.WindowWidth())
					}
					plain := strings.TrimSpace(ansi.Strip(line))
					for len(plain) > 0 {
						cluster, _ := ansi.FirstGraphemeCluster(plain, ansi.GraphemeWidth)
						switch cluster {
						case "中", "e\u0301", "終":
						default:
							t.Fatalf("row %d contains broken grapheme %q in %q", row, cluster, ansi.Strip(line))
						}
						plain = plain[len(cluster):]
					}
					// StyledString's decoder emits ASCII separately from combining marks.
					// Check graphemes above on the output, and use cells only for styling.
					screen := formStyledScreen(line)
					for col := range fixture.netease.WindowWidth() {
						cell := screen.CellAt(col, 0)
						if cell == nil || cell.Width == 0 || cell.Content == " " {
							continue
						}
						var sgr string
						switch cell.Content {
						case "中":
							sgr = "\x1b[31m"
						case "e", "e\u0301":
							sgr = "\x1b[32m"
						case "終":
							sgr = "\x1b[34m"
						default:
							t.Fatalf("row %d column %d contains unexpected glyph %q", row, col, cell.Content)
						}
						wantFg := formStyledScreen(sgr+cell.Content).CellAt(0, 0).Style.Fg
						if cell.Style.Fg == nil || !colorsEqual(cell.Style.Fg, wantFg) {
							t.Fatalf("row %d column %d lost glyph color: got %v, want %v", row, col, cell.Style.Fg, wantFg)
						}
						if bold := cell.Style.Attrs&uv.AttrBold != 0; bold != (row == 1) {
							t.Fatalf("row %d column %d bold=%t, want %t", row, col, bold, row == 1)
						}
					}
				}
			}
		})
	}
}

func TestMainLyricLastLineUsesSongDuration(t *testing.T) {
	for _, centered := range []bool{false, true} {
		t.Run(fmt.Sprintf("centered=%t", centered), func(t *testing.T) {
			a, fixture, state := newPlaybackPageTest(t)
			state.song.Duration = 30 * time.Second
			fixture.netease.player = &Player{playlistManager: playlist.NewPlaylistManager()}
			if err := fixture.netease.player.playlistManager.Initialize(0, []structs.Song{state.song}); err != nil {
				t.Fatal(err)
			}
			fixture.lyrics.SetOffset(2500 * time.Millisecond)
			content := "HEAD" + strings.Repeat("长句", 80) + "TAIL"
			loadPlaybackLyrics(t, fixture, structs.LRCData{Original: "[00:15.00]" + content})
			r := &LyricRenderer{netease: fixture.netease, lyricLines: 3}
			for _, nowMs := range []int64{20000, 29750} {
				r.currentTimeMs = nowMs
				r.prepareLyricLines(fixture.lyrics.State())
				rows := renderMainLyricRows(r, a.MustMain(), centered)
				visible := strings.TrimSpace(ansi.Strip(rows[1]))
				if tail := strings.HasSuffix(visible, "TAIL"); tail != (nowMs == 29750) {
					t.Fatalf("playback %d viewport = %q, tail=%t", nowMs, visible, tail)
				}
			}
		})
	}
}

func TestMainLyricUntimedLineStartsAtBeginning(t *testing.T) {
	for _, centered := range []bool{false, true} {
		t.Run(fmt.Sprintf("centered=%t", centered), func(t *testing.T) {
			a, fixture, _ := newPlaybackPageTest(t)
			r := &LyricRenderer{
				netease: fixture.netease, lyricLines: 3,
				lyrics: []string{"", "HEAD" + strings.Repeat("长句", 80) + "TAIL", ""},
			}
			rows := renderMainLyricRows(r, a.MustMain(), centered)
			if got := strings.TrimSpace(ansi.Strip(rows[1])); !strings.HasPrefix(got, "HEAD") || strings.Contains(got, "TAIL") {
				t.Fatalf("untimed viewport = %q, want line beginning", got)
			}
		})
	}
}
