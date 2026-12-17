// Package chapterbar renders podcast cues without owning playback or network state.
package chapterbar

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func column(start, duration time.Duration, width int) int {
	return min(width-1, int(float64(start)/float64(duration)*float64(width)))
}

// Target resolves exactly the visible boundary cell, including collapsed cues.
func Target(offset, width int, duration time.Duration, chapters []structs.PodcastChapter) (time.Duration, bool) {
	if width <= 0 || offset < 0 || offset >= width || duration < time.Second {
		return 0, false
	}
	var target time.Duration
	found := false
	for _, c := range chapters {
		if c.Start >= 0 && c.Start < duration && column(c.Start, duration, width) == offset {
			target, found = c.Start, true
		}
	}
	return target, found
}

// Markers replaces boundary cells without changing the bar's geometry.
// Cue separators only appear while the pointer hovers the bar.
func Markers(bar string, width int, duration time.Duration, chapters []structs.PodcastChapter, hovered int, locked bool) string {
	if width <= 0 || hovered < 0 || duration < time.Second || len(chapters) == 0 {
		return bar
	}
	marker := symbol.Get(symbol.Vertical)
	if marker == "" {
		return bar
	}
	var result strings.Builder
	result.Grow(len(bar))
	cellColumn := 0
	cue := 0
	var state byte
	for len(bar) > 0 {
		sequence, cells, consumed, next := ansi.GraphemeWidth.DecodeSequenceInString(bar, state, nil)
		state = next
		for cue < len(chapters) && (chapters[cue].Start < 0 || chapters[cue].Start >= duration || column(chapters[cue].Start, duration, width) < cellColumn) {
			cue++
		}
		if cells == 1 && cue < len(chapters) && column(chapters[cue].Start, duration, width) == cellColumn {
			// Keep the original cell's foreground and background escape codes.
			result.WriteString(marker)
		} else {
			result.WriteString(sequence)
		}
		cellColumn += cells
		bar = bar[consumed:]
	}
	return result.String()
}

func clock(d time.Duration) string {
	seconds := int64(max(d, 0) / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func clean(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))), " ")
}

// Preview describes the cue under the pointer and its absolute playback time.
func Preview(width int, duration time.Duration, chapters []structs.PodcastChapter, offset int, locked bool, separator string) string {
	if width <= 0 || offset < 0 || offset >= width || duration < time.Second || len(chapters) == 0 {
		return ""
	}
	for _, c := range chapters {
		if c.HidePreview {
			return ""
		}
	}
	position := time.Duration(float64(offset) / float64(width) * float64(duration))
	if target, ok := Target(offset, width, duration, chapters); ok {
		position = target
	}
	title := "未分章节"
	start, end := time.Duration(0), duration
	valid := false
	for _, c := range chapters {
		if c.Start < 0 || c.Start >= duration {
			continue
		}
		valid = true
		if c.Start <= position {
			title, start = clean(c.Title), c.Start
		} else {
			end = c.Start
			break
		}
	}
	if !valid {
		return ""
	}
	gap := " " + separator + " "
	prefix := clock(position) + gap
	if locked {
		prefix = "只读" + gap + prefix
	}
	suffix := gap + clock(start) + "–" + clock(end)
	titleWidth := width - ansi.StringWidth(prefix) - ansi.StringWidth(suffix)
	text := prefix + title
	if titleWidth >= 4 {
		text = prefix + ansi.Truncate(title, titleWidth, "…") + suffix
	}
	ss := style.CurrentStyleSet()
	return ss.Muted.Render(ansi.Truncate(text, width, "…"))
}

// Overlay positions a one-row preview inside the existing terminal frame.
func Overlay(view, preview string, x, y, width, height int) string {
	if preview == "" || width <= 0 || height <= 0 || y < 0 {
		return view
	}
	preview = ansi.Truncate(preview, width, "")
	x = max(0, min(x, width-ansi.StringWidth(preview)))
	lines := strings.Split(view, "\n")
	y = min(y, height-1)
	if y >= len(lines) {
		return view
	}
	end := x + ansi.StringWidth(preview)
	lines[y] = ansi.Cut(lines[y], 0, x) + preview + ansi.Cut(lines[y], end, width)
	return strings.Join(lines, "\n")
}
