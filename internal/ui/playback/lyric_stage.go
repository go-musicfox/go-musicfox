package playback

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/lucasb-eyer/go-colorful"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

// stageLyricLines keeps timing in the lyric timeline, including its user offset.
// It derives the active index from playback time so backward seeks cannot retain
// a stale service index. The caller clips each ANSI line to its visible width.
func (p *Page) stageLyricLines(count int) []string {
	if p.lyrics.lyricService == nil {
		return p.stageLyricLinesWithState(count, lyric.State{})
	}
	return p.stageLyricLinesWithState(count, p.lyrics.lyricService.State())
}

func (p *Page) stageLyricLinesWithState(count int, state lyric.State) []string {
	p.lyrics.countdown = ""
	p.lyrics.scrollRows = [2]int{-1, -1}
	if count <= 0 {
		p.lyricTargets = p.lyricTargets[:0]
		return nil
	}
	p.resizeLyricTargets(count)
	r := p.lyrics
	if cap(r.lyrics) < count {
		r.lyrics = make([]string, count)
	} else {
		r.lyrics = r.lyrics[:count]
		clear(r.lyrics)
	}
	r.lyricLines = count
	center := (count - 1) / 2
	stage := configs.AppConfig.Main.PlaybackPage.LyricStage
	if r.lyricService == nil {
		if !stage {
			r.lyrics[center] = style.CurrentStyleSet().Muted.Render("暂无歌词")
		}
		return r.lyrics
	}
	yrc := state.YRCEnabled && len(state.YRCLines) > 0
	size := len(state.Fragments)
	if yrc {
		size = len(state.YRCLines)
	}
	if !state.IsRunning || size == 0 {
		if !stage {
			r.lyrics[center] = style.CurrentStyleSet().Muted.Render("暂无歌词")
		}
		return r.lyrics
	}
	r.currentTimeMs = p.passedTime().Milliseconds()
	now := r.currentTimeMs + state.OffsetMs
	start := func(i int) int64 {
		if yrc {
			return state.YRCLines[i].StartTime
		}
		return state.Fragments[i].StartTimeMs
	}
	text := func(i int) string {
		if yrc {
			return playbackStageYRCText(state.YRCLines[i])
		}
		return playbackText(state.Fragments[i].Content)
	}
	index, _ := playbackLyricIndex(state, r.currentTimeMs)
	if index >= 0 {
		p.setLyricScrollTiming(state, index, yrc)
	}
	anchor := max(0, index)
	countdown := int64(0)
	browsing := !p.lyricScroll.until.IsZero() && p.lyricScroll.songID == p.state.CurSong().Id
	if browsing {
		anchor = min(p.lyricScroll.anchor, size-1)
	}
	if stage && !browsing {
		// LRC has no end timestamps. Only an explicit blank timeline segment
		// (or the prelude) permits a countdown; a long line is not an interlude.
		blank := index < 0 || text(index) == ""
		ended := yrc && index >= 0 && now >= state.YRCLines[index].EndTime
		if blank || ended {
			next := index + 1
			for next < size && text(next) == "" {
				next++
			}
			if next < size && start(next) > now {
				longGap := ended && start(next)-state.YRCLines[index].EndTime >= 3000
				if blank || longGap {
					countdown = (start(next) - now + 999) / 1000
					anchor = next
				}
			}
		}
	}
	translation := func(i int) string {
		if !state.ShowTranslation || i < 0 || i >= size || text(i) == "" {
			return ""
		}
		if yrc {
			return playbackText(state.YRCLines[i].TranslatedLyric)
		}
		return playbackText(state.TranslatedFragments[start(i)])
	}
	anchorRow := center
	if translation(anchor) != "" && count > 1 {
		anchorRow = (count - 2) / 2
	}
	first, firstRow := anchor, anchorRow
	for first > 0 && firstRow > 0 {
		rows := 1
		if translation(first-1) != "" {
			rows = 2
		}
		if rows > firstRow {
			break
		}
		first--
		firstRow -= rows
	}
	accent := p.accentColor()
	pending := p.lyricReadingColor(0)
	translationColor := p.lyricReadingColor(1)
	farColor := p.lyricReadingColor(2)
	for i, row := first, firstRow; row < count && i < size; i++ {
		originalRow := row
		row++
		if i == index {
			r.scrollRows[0] = originalRow
		}
		if text(i) != "" {
			p.setLyricTarget(originalRow, start(i), state.OffsetMs)
		}
		translated := translation(i)
		if translated != "" && row < count {
			p.setLyricTarget(row, start(i), state.OffsetMs)
			r.lyrics[row] = lipgloss.NewStyle().Foreground(translationColor).Render("[" + translated + "]")
			if i == index {
				r.scrollRows[1] = row
			}
			row++
		}
		if i == anchor && countdown > 0 {
			cue := strings.Repeat(symbol.Get(symbol.Dot), int(min(countdown, 5)))
			r.countdown = style.CurrentStyleSet().Muted.Bold(false).Render(cue)
			r.countdownRow = originalRow
			r.lyrics[originalRow] = lipgloss.NewStyle().Foreground(pending).Render(text(i))
			continue
		}
		if i < 0 || i >= size {
			continue
		}
		content := text(i)
		if content == "" {
			continue
		}
		current := i == index || !browsing && i == anchor
		base := lipgloss.NewStyle().Bold(stage && current)
		if !current {
			distance := 1
			if stage {
				distance = absInt(i - index)
			}
			muted := translationColor
			if distance > 1 {
				muted = farColor
			}
			base = base.Foreground(muted)
			r.lyrics[originalRow] = base.Render(content)
			continue
		}
		if yrc {
			line := state.YRCLines[i]
			var b strings.Builder
			for _, word := range line.Words {
				wordColor := pending
				if now >= word.EndTime {
					wordColor = accent
				} else if now >= word.StartTime && word.EndTime > word.StartTime {
					progress := float64(now-word.StartTime) / float64(word.EndTime-word.StartTime)
					wordColor = playback.Blend(pending, accent, progress)
				}
				b.WriteString(base.Foreground(wordColor).Render(playbackStageWord(word.Word)))
			}
			r.lyrics[originalRow] = b.String()
		} else {
			// LRC only supplies line timing; keep the current line's reading color stable.
			r.lyrics[originalRow] = base.Foreground(accent).Render(content)
		}
	}
	return r.lyrics
}

func playbackStageYRCText(line lyric.YRCLine) string {
	var b strings.Builder
	for _, word := range line.Words {
		b.WriteString(word.Word)
	}
	return playbackText(b.String())
}

// Preserve word-boundary spaces while cleaning every timed word separately.
func playbackStageWord(word string) string {
	clean := playbackText(word)
	first, _ := utf8.DecodeRuneInString(word)
	last, _ := utf8.DecodeLastRuneInString(word)
	if clean == "" {
		if unicode.IsSpace(first) || unicode.IsSpace(last) {
			return " "
		}
		return ""
	}
	if unicode.IsSpace(first) {
		clean = " " + clean
	}
	if unicode.IsSpace(last) {
		clean += " "
	}
	return clean
}

// lyricReadingColor reserves hue variation for visualizers, using quiet tinted
// neutrals for unread words, context and translations instead of a second accent.
func (p *Page) lyricReadingColor(depth int) color.Color {
	accent, _ := colorful.MakeColor(p.accentColor())
	hue, _, _ := accent.Hsl()
	bg := playbackPaletteBackground()
	lightness := 0.68 - float64(depth)*0.08
	pole := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if playback.Luminance(bg) > 0.3 {
		lightness = 0.32 + float64(depth)*0.06
		pole = color.RGBA{A: 255}
	}
	neutral := playback.RGBA(colorful.Hsl(hue, 0.06, lightness))
	if playback.Contrast(neutral, bg) >= 4.5 {
		return neutral
	}
	if playback.Contrast(pole, bg) < 4.5 {
		if pole.R == 0 {
			pole = color.RGBA{R: 255, G: 255, B: 255, A: 255}
		} else {
			pole = color.RGBA{A: 255}
		}
	}
	for i := 1; i <= 20; i++ {
		candidate := playback.RGBA(playback.Blend(neutral, pole, float64(i)/20))
		if playback.Contrast(candidate, bg) >= 4.5 {
			return candidate
		}
	}
	return pole
}
