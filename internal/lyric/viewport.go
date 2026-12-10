package lyric

import "github.com/charmbracelet/x/ansi"

// LineTimeRange returns the active line's interval in the offset lyric timeline.
// LRC ends at the next timestamp; YRC retains its declared end before any gap.
func (s State) LineTimeRange(index int, yrc bool, durationMs int64) (startMs, endMs int64) {
	if yrc {
		if index < 0 || index >= len(s.YRCLines) {
			return 0, 0
		}
		line := s.YRCLines[index]
		startMs, endMs = line.StartTime, line.EndTime
		if index+1 < len(s.YRCLines) {
			next := s.YRCLines[index+1].StartTime
			if next > startMs && (endMs <= startMs || next < endMs) {
				endMs = next
			}
		}
	} else {
		if index < 0 || index >= len(s.Fragments) {
			return 0, 0
		}
		startMs = s.Fragments[index].StartTimeMs
		if index+1 < len(s.Fragments) {
			endMs = s.Fragments[index+1].StartTimeMs
		}
	}
	if durationMs > startMs && (endMs <= startMs || endMs > durationMs) {
		endMs = durationMs
	}
	if endMs <= startMs {
		endMs = startMs + 5000
	}
	return startMs, endMs
}

// ScrollLine reveals an overlong ANSI-styled lyric once over its time interval.
// Playback time, rather than render count or wall time, controls the viewport so
// pausing and seeking need no additional animation state.
func ScrollLine(text string, width int, nowMs, startMs, endMs int64) string {
	if width <= 0 {
		return ""
	}
	overflow := ansi.StringWidth(text) - width
	if overflow <= 0 {
		return text
	}
	duration := endMs - startMs
	if duration <= 0 {
		duration = 5000
	}
	hold := duration / 5
	if hold > 500 {
		hold = 500
	}
	elapsed := max(nowMs-startMs-hold, 0)
	if elapsed > duration-2*hold {
		elapsed = duration - 2*hold
	}
	left := int(int64(overflow) * elapsed / (duration - 2*hold))
	// Align after any wide glyph intersecting the left edge. Keeping that
	// glyph would push the line's tail outside the viewport.
	if left > 0 {
		plain := ansi.Strip(text)
		column := 0
		for column < left && plain != "" {
			cluster, cells := ansi.FirstGraphemeCluster(plain, ansi.GraphemeWidth)
			column += cells
			plain = plain[len(cluster):]
		}
		left = column
	}
	return ansi.Cut(text, left, left+width)
}
