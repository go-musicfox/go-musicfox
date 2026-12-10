package lyric

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestScrollLineFollowsLineDuration(t *testing.T) {
	const text = "0123456789ABCDEFGHIJ"
	for _, tc := range []struct {
		name     string
		now, end int64
		want     string
	}{
		{"before", 500, 6000, "0123456789"},
		{"head hold", 1400, 6000, "0123456789"},
		{"middle", 3500, 6000, "56789ABCDE"},
		{"tail hold", 5600, 6000, "ABCDEFGHIJ"},
		{"after", 7000, 6000, "ABCDEFGHIJ"},
		{"longer interval", 3500, 10000, "23456789AB"},
		{"unknown end", 3500, 1000, "56789ABCDE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScrollLine(text, 10, tc.now, 1000, tc.end); got != tc.want {
				t.Fatalf("viewport = %q, want %q", got, tc.want)
			}
		})
	}
	if got := ScrollLine(text, 0, 3500, 1000, 6000); got != "" {
		t.Fatalf("zero width viewport = %q", got)
	}
	if got := ScrollLine("short", 10, 3500, 1000, 6000); got != "short" {
		t.Fatalf("short lyric changed to %q", got)
	}
	// A repeated playback position is stable, and backward seeking restores the head.
	middle := ScrollLine(text, 10, 3500, 1000, 6000)
	if got := ScrollLine(text, 10, 3500, 1000, 6000); got != middle {
		t.Fatalf("paused viewport changed: %q -> %q", middle, got)
	}
	if got := ScrollLine(text, 10, 1000, 1000, 6000); got != text[:10] {
		t.Fatalf("backward seek viewport = %q", got)
	}
}

func TestScrollLinePreservesANSIAndGraphemes(t *testing.T) {
	const text = "\x1b[1;31m中文e\u0301👩‍💻歌词开头，中间文字，结尾TAIL\x1b[0m"
	for _, width := range []int{1, 7, 12} {
		for now := range 61 {
			got := ScrollLine(text, width, int64(now*100), 1000, 6000)
			plain := ansi.Strip(got)
			if !utf8.ValidString(got) || strings.ContainsRune(plain, '\ufffd') || ansi.StringWidth(got) > width {
				t.Fatalf("invalid viewport width=%d now=%d: %q", width, now, got)
			}
			if strings.Contains(plain, "e") && !strings.Contains(plain, "e\u0301") {
				t.Fatalf("split combining cluster: %q", got)
			}
			if strings.ContainsAny(plain, "👩💻") && !strings.Contains(plain, "👩‍💻") {
				t.Fatalf("split emoji cluster: %q", got)
			}
			if strings.TrimSpace(plain) != "" && !strings.Contains(got, "\x1b[1;31m") {
				t.Fatalf("lost lyric style: %q", got)
			}
		}
	}
	if got := ansi.Strip(ScrollLine(text, 12, 5800, 1000, 6000)); !strings.HasSuffix(got, "TAIL") {
		t.Fatalf("tail never visible: %q", got)
	}
}

func TestLineTimeRange(t *testing.T) {
	s := State{
		Fragments: []LRCFragment{{StartTimeMs: 1000}, {StartTimeMs: 6000}},
		YRCLines:  []YRCLine{{StartTime: 1000, EndTime: 4000}, {StartTime: 6000, EndTime: 9000}},
	}
	for _, tc := range []struct {
		name                 string
		index                int
		yrc                  bool
		duration, start, end int64
	}{
		{"lrc next line", 0, false, 10000, 1000, 6000},
		{"lrc last line", 1, false, 10000, 6000, 10000},
		{"lrc unknown duration", 1, false, 0, 6000, 11000},
		{"yrc declared end", 0, true, 10000, 1000, 4000},
		{"yrc last line", 1, true, 10000, 6000, 9000},
		{"song ends early", 1, true, 8000, 6000, 8000},
		{"invalid index", -1, false, 10000, 0, 0},
		{"invalid yrc index", 3, true, 10000, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end := s.LineTimeRange(tc.index, tc.yrc, tc.duration)
			if start != tc.start || end != tc.end {
				t.Fatalf("range=(%d,%d), want (%d,%d)", start, end, tc.start, tc.end)
			}
		})
	}
	s.YRCLines[0].EndTime = 8000
	if _, end := s.LineTimeRange(0, true, 10000); end != 6000 {
		t.Fatalf("overlapping YRC end = %d, want next start 6000", end)
	}
	s.YRCLines[0].EndTime = 0
	if _, end := s.LineTimeRange(0, true, 10000); end != 6000 {
		t.Fatalf("missing YRC end = %d, want next start 6000", end)
	}
	s.YRCLines[1].EndTime = 0
	if _, end := s.LineTimeRange(1, true, 10000); end != 10000 {
		t.Fatalf("last YRC end = %d, want song end 10000", end)
	}
}
