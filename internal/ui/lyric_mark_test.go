package ui

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/lyric"
)

func TestCurrentLyricMarkLinePrefersYRC(t *testing.T) {
	state := lyric.State{
		YRCEnabled:   true,
		YRCLineIndex: 0,
		YRCLines: []lyric.YRCLine{{
			StartTime:       1000,
			Words:           []lyric.YRCWord{{Word: "你"}, {Word: "好"}},
			TranslatedLyric: "hello",
		}},
		CurrentIndex: 0,
		Fragments:    []lyric.LRCFragment{{StartTimeMs: 900, Content: "fallback"}},
	}
	text, start, translated, ok := currentLyricMarkLine(state)
	if !ok || text != "你好" || start != 1000 || translated != "hello" {
		t.Fatalf("unexpected YRC line: %q %d %q %v", text, start, translated, ok)
	}
}

func TestCurrentLyricMarkLineFallsBackToLRC(t *testing.T) {
	state := lyric.State{
		YRCEnabled:   true,
		YRCLineIndex: 2, // out of range
		YRCLines:     []lyric.YRCLine{{StartTime: 1000}},
		CurrentIndex: 1,
		Fragments: []lyric.LRCFragment{
			{StartTimeMs: 500, Content: "first"},
			{StartTimeMs: 2000, Content: "second"},
		},
		TranslatedFragments: map[int64]string{2000: "第二"},
	}
	text, start, translated, ok := currentLyricMarkLine(state)
	if !ok || text != "second" || start != 2000 || translated != "第二" {
		t.Fatalf("unexpected LRC line: %q %d %q %v", text, start, translated, ok)
	}
}

func TestCurrentLyricMarkLineEmpty(t *testing.T) {
	if _, _, _, ok := currentLyricMarkLine(lyric.State{}); ok {
		t.Fatal("empty state must not yield a lyric line")
	}
}
