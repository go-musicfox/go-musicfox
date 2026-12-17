package chapterbar

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestChapterMarkersAndTargets(t *testing.T) {
	old := symbol.Current()
	t.Cleanup(func() { symbol.Activate(old) })
	cues := []structs.PodcastChapter{{Title: "invalid", Start: -time.Second}, {Title: "intro", Start: 0}, {Title: "topic", Start: 30 * time.Second}, {Title: "later", Start: 31 * time.Second}, {Title: "end", Start: 100 * time.Second}}
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		symbol.Activate(symbol.Default(preset))
		for _, width := range []int{1, 2, 10, 100} {
			bar := strings.Repeat("-", width)
			if got := Markers(bar, width, 100*time.Second, cues, -1, false); got != bar {
				t.Fatalf("unhovered width=%d bar=%q", width, got)
			}
			got := Markers(bar, width, 100*time.Second, cues, 0, false)
			if ansi.StringWidth(got) != width {
				t.Fatalf("width=%d bar=%q", width, got)
			}
			markerCol := column(31*time.Second, 100*time.Second, width)
			target, ok := Target(markerCol, width, 100*time.Second, cues)
			if !ok || target != 31*time.Second {
				t.Fatalf("collision target=%v/%t", target, ok)
			}
			if plain := ansi.Strip(got); !strings.Contains(plain, symbol.Get(symbol.Vertical)) {
				t.Fatalf("missing marker: %q", plain)
			}
		}
	}
	for _, offset := range []int{-1, 2, 10} {
		if _, ok := Target(offset, 10, 100*time.Second, cues); ok {
			t.Fatalf("non-marker offset %d accepted", offset)
		}
	}
	if got := Markers("----", 4, 0, cues, 0, false); got != "----" {
		t.Fatalf("unknown duration altered bar=%q", got)
	}
	if _, ok := Target(0, 10, 0, cues); ok {
		t.Fatal("unknown duration target accepted")
	}
}

func TestChapterPreviewTracksRangeAndPointer(t *testing.T) {
	cues := []structs.PodcastChapter{{Title: "\x1b[31m开场\x1b[0m\n\x07", Start: 10 * time.Second}, {Title: "主题", Start: 40 * time.Second}}
	for _, tc := range []struct {
		offset int
		want   []string
	}{
		{0, []string{"00:00", "00:00–00:10", "未分章节"}},
		{10, []string{"00:10", "00:10–00:40", "开场"}},
		{25, []string{"00:25", "00:10–00:40", "开场"}},
		{40, []string{"00:40", "00:40–01:40", "主题"}},
	} {
		text := ansi.Strip(Preview(100, 100*time.Second, cues, tc.offset, false, "·"))
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Fatalf("offset=%d preview=%q missing=%q", tc.offset, text, want)
			}
		}
		if strings.ContainsAny(text, "\x1b\n\a") {
			t.Fatalf("unsafe title=%q", text)
		}
	}
	if text := ansi.Strip(Preview(100, 100*time.Second, cues, 25, true, "•")); !strings.Contains(text, "只读 • 00:25 • 开场 • 00:10–00:40") {
		t.Fatalf("missing lock status=%q", text)
	}
	for _, width := range []int{0, 1, 2, 8} {
		text := Preview(width, 100*time.Second, cues, 0, false, "·")
		if ansi.StringWidth(text) > width {
			t.Fatalf("preview width=%d text=%q", width, text)
		}
	}
	if text := Preview(100, 100*time.Second, nil, 0, false, "·"); text != "" {
		t.Fatalf("empty chapters preview=%q", text)
	}
}

func TestChapterPreviewHiddenForInsufficientCue(t *testing.T) {
	cues := []structs.PodcastChapter{{Title: "副歌", Start: 10 * time.Second, HidePreview: true}}
	for _, offset := range []int{0, 5, 10, 20} {
		if text := Preview(100, 100*time.Second, cues, offset, false, "·"); text != "" {
			t.Fatalf("offset=%d preview=%q", offset, text)
		}
	}
}

func TestChapterPreviewOverlayKeepsFrame(t *testing.T) {
	frame := strings.Repeat(".negative..\n", 3) + ".negative."
	for _, width := range []int{1, 8, 10} {
		base := strings.Join([]string{strings.Repeat(".", width), strings.Repeat(".", width), strings.Repeat(".", width)}, "\n")
		got := Overlay(base, "long chapter 标题", width, 1, width, 3)
		lines := strings.Split(ansi.Strip(got), "\n")
		if len(lines) != 3 {
			t.Fatalf("height changed: %q", got)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) != width {
				t.Fatalf("overlay overflow=%q", line)
			}
		}
	}
	if got := Overlay(frame, "preview", 0, -1, 10, 4); got != frame {
		t.Fatal("negative-y overlay should be hidden")
	}
}
