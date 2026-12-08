package ui

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	appui "github.com/go-musicfox/go-musicfox/utils/app"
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
						r := &LyricRenderer{netease: n, lyricLines: 3, lyricNowScrollBar: appui.NewXScrollBar()}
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
							r.prepareLyricLines()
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
