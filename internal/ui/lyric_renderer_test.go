package ui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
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
