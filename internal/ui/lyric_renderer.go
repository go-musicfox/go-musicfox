package ui

import (
	"image/color"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

var lyricBoldReplacer = strings.NewReplacer(
	"\x1b[m", "\x1b[m\x1b[1m",
	"\x1b[0m", "\x1b[0m\x1b[1m",
	"\x1b[22m", "\x1b[22m\x1b[1m",
)

var ansiEscapeRegex = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// lyricCacheKey holds the state that determines whether the rendered
// output has changed. Used to skip expensive recomputation in View().
type lyricCacheKey struct {
	currentIndex         int
	yrcLineIdx           int
	isRunning            bool
	yrcEnabled           bool
	showTranslation      bool
	offsetMs             int64
	currentTimeHundredMs int64 // currentTimeMs / 100, ~100ms granularity
	windowWidth          int
	windowHeight         int
	menuBottomRow        int
	specLines            int
	isCentered           bool
	coverWidth           int
	scrollAnchor         int
	scrollActive         bool
	hoverRow             int
	playButtonHovered    bool
	seekable             bool
	styleGen             uint64 // style.StyleGeneration(): invalidates on theme switch
}

const mainLyricResumeDelay = 3 * time.Second

type lyricScrollState struct {
	anchor int
	songID int64
	until  time.Time
}

type lyricScrollResumeMsg struct {
	renderer *LyricRenderer
	deadline time.Time
}

// lyricPlayButton is the seek affordance drawn after the hovered lyric row.
type lyricPlayButton struct {
	visible bool
	x       int
	y       int
	width   int
	target  time.Duration
}

// lyricTextSpan is the pointer hit area of one rendered lyric line.
type lyricTextSpan struct {
	y     int
	x     int
	width int
}

// LyricRenderer is a dedicated UI component for rendering lyrics.
type LyricRenderer struct {
	netease      *Netease
	lyricService *lyric.Service

	isVisible          bool
	lyricLines         int // 3 or 5
	lyricStartRow      int
	lyrics             []string // Dynamic-size slice to hold lines for rendering
	currentTimeMs      int64    // Current playback time in milliseconds
	currentLineNowMs   int64
	currentLineStartMs int64
	currentLineEndMs   int64
	highlightRow       int // row of the playing line inside the viewport; -1 when scrolled away
	scroll             lyricScrollState
	hoverRow           int // hovered lyric row inside the viewport; -1 when none
	textSpans          []lyricTextSpan
	lineTargets        []time.Duration
	playButton         lyricPlayButton
	playButtonHovered  bool
	lastViewTime       time.Time // For debug logging

	// output caching to avoid recomputation when nothing changed
	cachedView  string
	cachedLines int
	cachedKey   lyricCacheKey
}

// NewLyricRenderer creates a new lyric renderer component.
func NewLyricRenderer(netease *Netease, lyricService *lyric.Service, initialVisibility bool) *LyricRenderer {
	return &LyricRenderer{
		netease:      netease,
		lyricService: lyricService,
		isVisible:    initialVisibility,
		hoverRow:     -1,
	}
}

// SetVisibility allows dynamic control over the renderer's visibility.
func (r *LyricRenderer) SetVisibility(visible bool) {
	r.isVisible = visible
}

// SetCurrentTime sets the playback time for lyric scrolling and word highlighting.
func (r *LyricRenderer) SetCurrentTime(timeMs int64) {
	r.currentTimeMs = timeMs
}

// prepareYRCLines builds YRC word-by-word lyric lines for rendering.
func (r *LyricRenderer) prepareYRCLines(state lyric.State, centerIndex int) {
	index := state.YRCLineIndex
	anchor := r.lyricAnchor(index, len(state.YRCLines))

	for row := range r.lyrics {
		lineIndex := anchor - centerIndex + row
		if lineIndex < 0 || lineIndex >= len(state.YRCLines) {
			continue
		}
		line := state.YRCLines[lineIndex]
		r.setLineTarget(row, line.StartTime, state.OffsetMs)
		if lineIndex == index {
			// Fill the current line with the same offset used by lyric service indexing.
			r.lyrics[row] = r.buildYRCLineString(line, r.currentTimeMs+state.OffsetMs, state.ShowTranslation)
			continue
		}
		r.lyrics[row] = r.buildYRCLineString(line, -1, state.ShowTranslation)
	}
}

// buildYRCLineString constructs a displayable string from YRC line with word progress highlighting.
// If currentTimeMs >= 0, highlights words based on their timing with ANSI colors.
func (r *LyricRenderer) buildYRCLineString(line lyric.YRCLine, currentTimeMs int64, showTranslation bool) string {
	renderMode := "smooth"
	if configs.AppConfig.Main.Lyric.RenderMode != "" {
		renderMode = configs.AppConfig.Main.Lyric.RenderMode
	}

	if currentTimeMs < 0 {
		var text strings.Builder
		for _, word := range line.Words {
			text.WriteString(word.Word)
		}
		if showTranslation && line.TranslatedLyric != "" {
			text.WriteString(" [")
			text.WriteString(line.TranslatedLyric)
			text.WriteString("]")
		}
		return styleLyricText(text.String(), lyricInactiveColor())
	}

	adjustedTimeMs := currentTimeMs + int64(configs.AppConfig.Main.FrameRate.DurationMs()/2)
	words, currentWordIndex, playedWords := yrcWordTimings(line, adjustedTimeMs)
	progress := 0.0
	if len(words) > 0 {
		progress = float64(playedWords) / float64(len(words))
	}

	animationTime := float64(currentTimeMs) * 0.001
	var result string
	switch renderMode {
	case "smooth":
		result = renderSmooth(words, progress)
	case "wave":
		result = renderWave(words, progress, animationTime)
	case "glow":
		if currentWordIndex < 0 {
			currentWordIndex = playedWords - 1
		}
		result = renderGlow(words, currentWordIndex, animationTime)
	default:
		result = renderSmooth(words, progress)
	}

	if showTranslation && line.TranslatedLyric != "" {
		result += styleLyricText(" ["+line.TranslatedLyric+"]", lyricInactiveColor())
	}
	return result
}

func yrcWordTimings(line lyric.YRCLine, timeMs int64) ([]wordWithTiming, int, int) {
	progress := lyric.ProgressYRCLineAtTimeMs(line, timeMs)
	words := make([]wordWithTiming, len(line.Words))
	for i, word := range line.Words {
		words[i] = wordWithTiming{text: word.Word, state: wordStateNotPlayed}
		switch {
		case i < progress.CompletedWords:
			words[i].state = wordStatePlayed
			words[i].interpolation = 1
		case i == progress.CurrentWord:
			words[i].state = wordStatePlaying
			words[i].interpolation = progress.CurrentProgress
		}
	}

	playedWords := progress.CompletedWords
	if progress.CurrentWord >= 0 {
		playedWords++
	}
	return words, progress.CurrentWord, playedWords
}

// stripAnsiCodes removes ANSI escape sequences from a string to get visible content
func stripAnsiCodes(s string) string {
	return ansiEscapeRegex.ReplaceAllString(s, "")
}

// Update handles UI messages, primarily for resizing and configuration updates.
func (r *LyricRenderer) Update(msg tea.Msg, a *model.App) {
	if resume, ok := msg.(lyricScrollResumeMsg); ok && resume.renderer == r && resume.deadline.Equal(r.scroll.until) {
		r.scroll = lyricScrollState{}
	}

	main := r.netease.MustMain()
	specLines := r.netease.SpectrumLines(main)
	spaceHeight := r.netease.EffectiveWindowHeight() - FixedTopBottomRows - main.MenuBottomRow() - specLines

	if !r.isVisible || spaceHeight < MinSpaceHeight {
		r.lyricLines = 0
		r.scroll = lyricScrollState{}
		r.hoverRow = -1
		r.playButton = lyricPlayButton{}
		r.playButtonHovered = false
		return
	}

	endRow := r.netease.EffectiveWindowHeight() - EndRowMargin
	if spaceHeight >= FullLyricLines {
		r.lyricLines = FullLyricLines
	} else {
		r.lyricLines = CompactLyricLines
	}
	r.lyricStartRow = lyricStartRowFor(main.MenuBottomRow()+specLines, endRow, r.lyricLines)
}

// lyricStartRowFor centers the lyric block between top and endRow, preferring
// the top side when the padding is odd. The lyric section renders with a
// trailing newline (one extra blank row below), so rounding up keeps the
// visible space above and below the text balanced.
func lyricStartRowFor(top, endRow, lyricLines int) int {
	totalPad := endRow - top - lyricLines
	if totalPad < 0 {
		totalPad = 0
	}
	return top + (totalPad+1)/2
}

// View renders the lyric component.
func (r *LyricRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
	specLines := r.netease.SpectrumLines(main)
	endRow := r.netease.EffectiveWindowHeight() - EndRowMargin

	if r.lyricLines == 0 {
		fillingLines := endRow - main.MenuBottomRow() - specLines
		if fillingLines > 1 {
			// When spectrum/spectrogram is enabled, foxful-cli JoinVertical adds
			// an extra section + separator row. Compensate by filling one fewer
			// line so the total body stays within the window height and the
			// progress bar is not truncated.
			// Fixes: https://github.com/go-musicfox/go-musicfox/issues/608
			if specLines > 0 {
				fillingLines--
			}
			// JoinVertical inserts a separator before this component. The lyric
			// placeholder still needs fillingLines+1 visual rows so the progress
			// bar reaches the final content row.
			if fillingLines > 0 {
				return strings.Repeat("\n", fillingLines), fillingLines + 1
			}
			return "", 0
		} else if fillingLines == 1 {
			if main.StatusBar() != nil && main.StatusBarPosition() == model.StatusBarBottom {
				return "", 1
			}
			// A one-row gap still needs fillingLines+1 visual rows (the blank
			// section and JoinVertical's separator), otherwise the progress bar
			// stops one row above the terminal bottom.
			return "\n", 2
		} else if fillingLines == 0 && specLines == 0 {
			if main.StatusBar() != nil && main.StatusBarPosition() == model.StatusBarBottom {
				return "", 0
			}
			// No lyric gap left, but the progress bar still needs the last row.
			return " ", 1
		}
		return "", 0
	}

	if !r.scroll.until.IsZero() && !time.Now().Before(r.scroll.until) {
		r.scroll = lyricScrollState{}
	}

	// Use playback time for both line scrolling and word-level progress.
	var currentTimeMs int64
	if player := r.netease.Player(); player != nil {
		currentTimeMs = player.PassedTime().Milliseconds()
		r.SetCurrentTime(currentTimeMs)
		if !r.scroll.until.IsZero() && r.scroll.songID != player.CurSong().Id {
			r.scroll = lyricScrollState{}
		}
	}

	// Build cache key and skip recomputation if nothing changed.
	// Time is rounded to ~100ms granularity since lyrics don't need
	// pixel-perfect timing — per-frame precision is wasteful.
	r.lyricService.UpdatePosition(time.Duration(currentTimeMs) * time.Millisecond)
	state := r.lyricService.State()
	// The cover width drives the lyric block's start column and centered block
	// width. It can change without a window resize (cover toggled or resized by
	// a page sharing the cover renderer), so it is part of the layout key.
	coverWidth := r.netease.GetCoverWidth()
	key := lyricCacheKey{
		currentIndex:         state.CurrentIndex,
		yrcLineIdx:           state.YRCLineIndex,
		isRunning:            state.IsRunning,
		yrcEnabled:           state.YRCEnabled,
		showTranslation:      state.ShowTranslation,
		offsetMs:             state.OffsetMs,
		currentTimeHundredMs: currentTimeMs / 100,
		windowWidth:          r.netease.WindowWidth(),
		windowHeight:         r.netease.EffectiveWindowHeight(),
		menuBottomRow:        main.MenuBottomRow(),
		specLines:            specLines,
		isCentered:           main.CenterEverything(),
		coverWidth:           coverWidth,
		scrollAnchor:         r.scroll.anchor,
		scrollActive:         r.browsing(),
		hoverRow:             r.hoverRow,
		playButtonHovered:    r.playButtonHovered,
		seekable:             r.seekVisible(),
		styleGen:             style.StyleGeneration(),
	}
	if key == r.cachedKey {
		return r.cachedView, r.cachedLines
	}

	r.playButton = lyricPlayButton{}
	r.prepareLyricLines(state)

	var lyricBuilder strings.Builder
	topPadding := r.lyricStartRow - main.MenuBottomRow() - specLines
	if topPadding > 0 {
		lyricBuilder.WriteString(strings.Repeat("\n", topPadding))
	}

	if main.CenterEverything() {
		r.buildLyricsCentered(main, &lyricBuilder)
	} else {
		r.buildLyricsTraditional(main, &lyricBuilder)
	}

	bottomPad := endRow - r.lyricStartRow - r.lyricLines
	// When spectrum/spectrogram is enabled, foxful-cli JoinVertical adds an
	// extra section + separator row between spectrum and lyric. Compensate by
	// reducing the bottom padding by one line so the total body stays within
	// the window height and the progress bar is not truncated.
	// Fixes: https://github.com/go-musicfox/go-musicfox/issues/608
	if specLines > 0 && bottomPad > 0 {
		bottomPad--
	}
	if bottomPad > 0 {
		lyricBuilder.WriteString(strings.Repeat("\n", bottomPad))
	}

	// Return the view with the actual number of newlines in the output.
	// Using the actual newline count ensures that Main.View()'s 'top' tracker
	// reflects exactly how many rows were consumed, preventing both underfill
	// and overfill. Previously, the returned lines value was based on
	// r.lyricStartRow - MenuBottomRow + r.lyricLines, which could differ
	// significantly from the actual output when lyrics are centered or when
	// no lyrics are displayed.
	viewResult := lyricBuilder.String()
	linesResult := strings.Count(viewResult, "\n")

	// store in cache
	r.cachedKey = key
	r.cachedView = viewResult
	r.cachedLines = linesResult

	return viewResult, linesResult
}

// prepareLyricLines prepares lyrics and their viewport timing from one state snapshot.
func (r *LyricRenderer) prepareLyricLines(state lyric.State) {
	r.lyrics = make([]string, r.lyricLines) // Allocate based on current lyric line count
	if cap(r.textSpans) < r.lyricLines {
		r.textSpans = make([]lyricTextSpan, r.lyricLines)
	}
	r.textSpans = r.textSpans[:r.lyricLines]
	clear(r.textSpans)
	r.lineTargets = make([]time.Duration, r.lyricLines)
	for i := range r.lineTargets {
		r.lineTargets[i] = -1
	}
	r.currentLineNowMs = r.currentTimeMs + state.OffsetMs
	r.currentLineStartMs, r.currentLineEndMs = 0, 0
	centerIndex := (r.lyricLines - 1) / 2
	r.highlightRow = centerIndex

	if !state.IsRunning {
		return
	}

	var durationMs int64
	if r.netease != nil {
		if player := r.netease.Player(); player != nil {
			durationMs = player.CurSong().Duration.Milliseconds()
		}
	}
	durationMs += state.OffsetMs

	// If YRC is enabled, render word-by-word lyrics
	if state.YRCEnabled && len(state.YRCLines) > 0 && state.YRCLineIndex >= 0 {
		r.highlightRow = r.viewportHighlightRow(state.YRCLineIndex, len(state.YRCLines), centerIndex)
		r.currentLineStartMs, r.currentLineEndMs = state.LineTimeRange(state.YRCLineIndex, true, durationMs)
		r.prepareYRCLines(state, centerIndex)
		return
	}

	// Otherwise, render traditional LRC with render mode support
	if state.CurrentIndex < 0 {
		return
	}
	r.highlightRow = r.viewportHighlightRow(state.CurrentIndex, len(state.Fragments), centerIndex)
	r.currentLineStartMs, r.currentLineEndMs = state.LineTimeRange(state.CurrentIndex, false, durationMs)

	r.renderLRCWithMode(state, centerIndex, r.currentTimeMs)
}

// lyricAnchor returns the lyric line shown at the viewport center. While the
// user is browsing with the wheel the anchor stays put; otherwise it follows
// the playing line.
func (r *LyricRenderer) lyricAnchor(current, size int) int {
	anchor := max(0, current)
	if !r.browsing() || r.scroll.anchor < 0 || r.scroll.anchor >= size {
		return anchor
	}
	return r.scroll.anchor
}

// viewportHighlightRow maps the playing line to a viewport row, or -1 when
// wheel browsing moved it out of view.
func (r *LyricRenderer) viewportHighlightRow(current, size, centerIndex int) int {
	if current < 0 {
		return -1
	}
	row := centerIndex + current - r.lyricAnchor(current, size)
	if row < 0 || row >= r.lyricLines {
		return -1
	}
	return row
}

func (r *LyricRenderer) browsing() bool {
	return !r.scroll.until.IsZero() && time.Now().Before(r.scroll.until)
}

// seekVisible mirrors the playback page's forward/backward button visibility:
// live streams and songs without a known duration have no seekable timeline.
func (r *LyricRenderer) seekVisible() bool {
	if r.netease == nil || r.netease.player == nil || r.netease.player.Player == nil {
		return false
	}
	song := r.netease.player.CurSong()
	return song.Id != 0 && song.Duration >= time.Second
}

func (r *LyricRenderer) setLineTarget(row int, startMs, offsetMs int64) {
	if row < 0 || row >= len(r.lineTargets) {
		return
	}
	target := startMs - offsetMs
	if target < 0 {
		target = 0
	}
	r.lineTargets[row] = time.Duration(target) * time.Millisecond
}

func (r *LyricRenderer) lineTarget(row int) (time.Duration, bool) {
	if row < 0 || row >= len(r.lineTargets) || r.lineTargets[row] < 0 || !r.seekVisible() {
		return 0, false
	}
	return r.lineTargets[row], true
}

// hoverLyricRow records the lyric row under the pointer and reports whether it changed.
func (r *LyricRenderer) hoverLyricRow(row int) bool {
	if row < 0 || row >= r.lyricLines {
		row = -1
	}
	if row == r.hoverRow {
		return false
	}
	r.hoverRow = row
	return true
}

func (r *LyricRenderer) hoverPointer() string {
	if _, ok := r.lineTarget(r.hoverRow); ok && symbol.Get(symbol.Play) != "" {
		return "pointer"
	}
	return "default"
}

// playButtonTarget reports the seek target when a click lands on the hover button.
func (r *LyricRenderer) playButtonTarget(x, y int) (time.Duration, bool) {
	b := r.playButton
	if !b.visible || r.hoverRow < 0 || b.y != r.lyricStartRow+r.hoverRow || y != b.y || x < b.x || x >= b.x+b.width {
		return 0, false
	}
	return b.target, true
}

// lyricTextHovered reports whether the pointer rests on the text of a lyric row.
func (r *LyricRenderer) lyricTextHovered(row, x, y int) bool {
	if row < 0 || row >= len(r.textSpans) {
		return false
	}
	span := r.textSpans[row]
	return span.width > 0 && y == span.y && x >= span.x && x < span.x+span.width
}

// recordTextSpan stores a lyric line's pointer hit area for the next motion.
func (r *LyricRenderer) recordTextSpan(row, x, width int) {
	if row < 0 || row >= len(r.textSpans) {
		return
	}
	r.textSpans[row] = lyricTextSpan{y: r.lyricStartRow + row, x: x, width: width}
}

// playButtonHoveredAt reports whether the pointer rests on the seek button
// recorded by the last rendered frame.
func (r *LyricRenderer) playButtonHoveredAt(x, y int) bool {
	b := r.playButton
	return b.visible && b.width > 0 && y == b.y && x >= b.x && x < b.x+b.width
}

// setPlayButtonHovered records the pointer state and reports whether it changed.
func (r *LyricRenderer) setPlayButtonHovered(hovered bool) bool {
	if r.playButtonHovered == hovered {
		return false
	}
	r.playButtonHovered = hovered
	return true
}

// lyricPlayButtonText builds the seek affordance for a hovered row.
func (r *LyricRenderer) lyricPlayButtonText(row int) (text string, width int, target time.Duration) {
	target, ok := r.lineTarget(row)
	if !ok || row != r.hoverRow {
		return "", 0, 0
	}
	icon := symbol.Get(symbol.Play)
	if icon == "" {
		return "", 0, 0
	}
	ss := style.CurrentStyleSet()
	buttonStyle := ss.ButtonBlurred
	switch {
	case r.netease.localPlaybackLocked():
		buttonStyle = ss.Muted
	case r.playButtonHovered:
		buttonStyle = ss.Button
	}
	return " " + buttonStyle.Render(icon), 1 + ansi.StringWidth(icon), target
}

func (r *LyricRenderer) recordPlayButton(row, x int, target time.Duration, width int) {
	r.playButton = lyricPlayButton{
		visible: true,
		x:       x,
		y:       r.lyricStartRow + row,
		width:   width,
		target:  target,
	}
}

func (r *LyricRenderer) highlightedRow() int {
	if r.browsing() {
		return r.highlightRow
	}
	return (r.lyricLines - 1) / 2
}

// ScrollLyrics browses the lyric context with the mouse wheel, keeping the
// current playback position untouched. Following the playing line resumes
// three seconds after the latest wheel event.
func (r *LyricRenderer) ScrollLyrics(delta int, now time.Time) tea.Cmd {
	if !r.isVisible || r.lyricLines <= 0 || r.lyricService == nil || r.netease == nil {
		return nil
	}
	player := r.netease.Player()
	if player == nil {
		return nil
	}
	r.lyricService.UpdatePosition(player.PassedTime())
	state := r.lyricService.State()
	yrc := state.YRCEnabled && len(state.YRCLines) > 0
	size := len(state.Fragments)
	current := state.CurrentIndex
	if yrc {
		size = len(state.YRCLines)
		current = state.YRCLineIndex
	}
	if !state.IsRunning || size == 0 || current < 0 {
		return nil
	}
	songID := player.CurSong().Id
	anchor := current
	if r.scroll.songID == songID && r.browsing() {
		anchor = r.scroll.anchor
	}
	deadline := now.Add(mainLyricResumeDelay)
	r.scroll = lyricScrollState{
		anchor: max(0, min(size-1, anchor+delta)),
		songID: songID,
		until:  deadline,
	}
	return tea.Tick(mainLyricResumeDelay, func(time.Time) tea.Msg {
		return lyricScrollResumeMsg{renderer: r, deadline: deadline}
	})
}

// renderLRCWithMode renders LRC lyrics with render mode support.
// LRC uses line-level color gradient based on playback progress.
func (r *LyricRenderer) renderLRCWithMode(state lyric.State, centerIndex int, currentTimeMs int64) {
	// Get render mode from config
	renderMode := "smooth"
	if configs.AppConfig.Main.Lyric.RenderMode != "" {
		renderMode = configs.AppConfig.Main.Lyric.RenderMode
	}

	// Animation time for wave/glow effects
	animationTime := float64(currentTimeMs) * 0.001 // Convert to seconds

	// Helper function to calculate line progress
	calculateLineProgress := func(startTimeMs, endTimeMs int64) float64 {
		if currentTimeMs <= startTimeMs {
			return 0.4
		}
		if currentTimeMs >= endTimeMs {
			return 1.0
		}
		lineDuration := endTimeMs - startTimeMs
		elapsedTime := currentTimeMs - startTimeMs
		return 0.4 + min(float64(elapsedTime)/float64(lineDuration), 0.6)
	}

	// Helper function to render line with mode
	renderLineWithMode := func(content string, progress float64) string {
		switch renderMode {
		case "smooth":
			return renderLRCLineSmooth(content, progress)
		case "wave":
			return renderLRCWave(content, progress, animationTime)
		case "glow":
			return renderLRCGlow(content, progress, animationTime)
		default:
			return renderLRCLineSmooth(content, progress)
		}
	}

	// Helper function to get fragment content with translation
	getFragmentContent := func(frag lyric.LRCFragment) string {
		content := frag.Content
		if state.ShowTranslation {
			if trans, ok := state.TranslatedFragments[frag.StartTimeMs]; ok && trans != "" {
				content += " [" + trans + "]"
			}
		}
		return content
	}

	// Helper function to render plain gray text (for non-current lines)
	renderPlainGray := func(content string) string {
		return styleLyricText(content, lyricInactiveColor())
	}

	anchor := r.lyricAnchor(state.CurrentIndex, len(state.Fragments))
	for row := range r.lyrics {
		index := anchor - centerIndex + row
		if index < 0 || index >= len(state.Fragments) {
			continue
		}
		frag := state.Fragments[index]
		r.setLineTarget(row, frag.StartTimeMs, state.OffsetMs)
		content := getFragmentContent(frag)
		if index != state.CurrentIndex {
			r.lyrics[row] = renderPlainGray(content)
			continue
		}

		// Calculate current line progress
		var currentProgress float64
		if index+1 < len(state.Fragments) {
			nextFrag := state.Fragments[index+1]
			currentProgress = calculateLineProgress(frag.StartTimeMs, nextFrag.StartTimeMs)
		} else {
			// Last line - assume 5 seconds duration
			currentProgress = calculateLineProgress(frag.StartTimeMs, frag.StartTimeMs+5000)
		}

		r.lyrics[row] = renderLineWithMode(content, currentProgress)
	}
}

// buildLyricsCentered contains the rendering logic for the centered layout.
func (r *LyricRenderer) buildLyricsCentered(_ *model.Main, lyricBuilder *strings.Builder) {
	windowWidth := r.netease.WindowWidth()
	coverWidth := r.netease.GetCoverWidth()

	// Center the cover + lyric block as a single group. availableWidth is the
	// lyric block width used to center each line; lyricStartCol is the block's
	// left offset (leading spaces). This keeps the cover and lyrics visually
	// grouped and centered together instead of drifting to opposite sides.
	_, lyricStartCol, availableWidth := centeredCoverLyricLayout(windowWidth, coverWidth)

	// 以 lyrics 数组的中心为高亮行（3 行模式索引 1，5 行模式索引 2），
	// 滚轮浏览时将高亮行切到实际播放行（可能不可见）。
	highlightLine := r.highlightedRow()
	startLine := 0
	endLine := r.lyricLines - 1
	extraPadding := MinLyricExtraPadding + max(0, (availableWidth-LyricBaseWidth)/LyricPaddingDivisor)
	lyricsMaxLength := availableWidth - extraPadding
	if lyricsMaxLength < MinLyricWidth {
		lyricsMaxLength = MinLyricWidth
	}

	for i := startLine; i <= endLine; i++ {
		buttonText, buttonWidth, buttonTarget := r.lyricPlayButtonText(i)
		lineMaxLength := lyricsMaxLength
		if buttonWidth > 0 {
			lineMaxLength = max(0, lineMaxLength-buttonWidth)
		}
		line := r.lyrics[i]
		if i == highlightLine {
			line = lyric.ScrollLine(line, lineMaxLength, r.currentLineNowMs, r.currentLineStartMs, r.currentLineEndMs)
		} else {
			line = ansi.Truncate(line, lineMaxLength, "")
		}
		hasAnsi := strings.Contains(line, "\033[")
		lineLength := ansi.StringWidth(line)

		paddingLeft := max(0, lyricStartCol+(availableWidth-lineLength)/2)
		if strings.TrimSpace(ansi.Strip(line)) != "" {
			r.recordTextSpan(i, paddingLeft, lineLength)
		}
		lyricBuilder.WriteString(strings.Repeat(" ", paddingLeft))

		if !hasAnsi {
			if i == highlightLine {
				line = styleLyricText(line, lyricActiveColor())
			} else {
				line = styleLyricText(line, lyricInactiveColor())
			}
		}
		if i == highlightLine {
			line = boldLyricText(line)
		}
		lyricBuilder.WriteString(line)
		if buttonText != "" {
			r.recordPlayButton(i, paddingLeft+lineLength, buttonTarget, buttonWidth)
			lyricBuilder.WriteString(buttonText)
		}
		lyricBuilder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", max(0, windowWidth-paddingLeft-lineLength-buttonWidth))))
		lyricBuilder.WriteString("\n")
	}
}

// boldLyricText reapplies emphasis after the resets between colored words.
func boldLyricText(text string) string {
	return "\x1b[1m" + lyricBoldReplacer.Replace(text) + "\x1b[22m"
}

// styleLyricText paints lyric glyphs with the given foreground and the app
// background (component→app→transparent chain), so the text cells are opaque
// and never reveal content drawn beneath the TUI. Falls back to a
// foreground-only style when the theme leaves the app background transparent.
func styleLyricText(text string, fg color.Color) string {
	if bg := style.CurrentStyleSet().AppBackground.GetBackground(); bg != nil {
		return util.SetFgBgStyle(text, fg, bg)
	}
	return util.SetFgStyle(text, fg)
}

// buildLyricsTraditional contains the rendering logic for the traditional layout.
func (r *LyricRenderer) buildLyricsTraditional(main *model.Main, lyricBuilder *strings.Builder) {
	coverEndCol := r.netease.GetCoverEndColumn()

	var startCol int
	if main.IsDualColumn() {
		startCol = main.MenuStartColumn() + DualColumnLyricPadding
	} else {
		startCol = main.MenuStartColumn() - LyricHorizontalMargin
	}

	// Add cover offset to start column if needed
	if coverEndCol > 0 && startCol < coverEndCol+CoverRightPadding {
		startCol = coverEndCol + CoverRightPadding // Add some padding after cover
	}

	maxLen := r.netease.WindowWidth() - startCol - LyricHorizontalMargin
	if maxLen < MinLyricWidth {
		maxLen = MinLyricWidth
	}

	renderLine := func(idx int, isHighlight bool) {
		if startCol > 0 {
			lyricBuilder.WriteString(strings.Repeat(" ", startCol))
		}

		buttonText, buttonWidth, buttonTarget := r.lyricPlayButtonText(idx)
		lineMaxLen := maxLen
		if buttonWidth > 0 {
			lineMaxLen = max(0, lineMaxLen-buttonWidth)
		}
		lyricLine := r.lyrics[idx]
		if isHighlight {
			lyricLine = lyric.ScrollLine(lyricLine, lineMaxLen, r.currentLineNowMs, r.currentLineStartMs, r.currentLineEndMs)
		} else {
			lyricLine = ansi.Truncate(lyricLine, lineMaxLen, "")
		}
		if !strings.Contains(lyricLine, "\033[") {
			if isHighlight {
				lyricLine = styleLyricText(lyricLine, lyricActiveColor())
			} else {
				lyricLine = styleLyricText(lyricLine, lyricInactiveColor())
			}
		}
		if isHighlight {
			lyricLine = boldLyricText(lyricLine)
		}

		lyricBuilder.WriteString(lyricLine)

		// Measure display cells without counting ANSI styling sequences.
		lineLen := ansi.StringWidth(lyricLine)
		if strings.TrimSpace(ansi.Strip(lyricLine)) != "" {
			r.recordTextSpan(idx, startCol, lineLen)
		}
		if buttonText != "" {
			r.recordPlayButton(idx, startCol+lineLen, buttonTarget, buttonWidth)
			lyricBuilder.WriteString(buttonText)
		}
		remainingWidth := r.netease.WindowWidth() - startCol - lineLen - buttonWidth
		if remainingWidth > 0 {
			lyricBuilder.WriteString(style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", remainingWidth)))
		}
		lyricBuilder.WriteString("\n")
	}

	highlight := r.highlightedRow()
	switch r.lyricLines {
	case 3:
		for i := range 3 {
			renderLine(i, i == highlight)
		}
	case 5:
		for i := range 5 {
			renderLine(i, i == highlight)
		}
	}
}

// GetLyricPosition returns the current lyric display position.
// Returns (startRow, lineCount). If lyrics are not visible, returns (0, 0).
func (r *LyricRenderer) GetLyricPosition() (startRow int, lineCount int) {
	if !r.isVisible || r.lyricLines == 0 {
		return 0, 0
	}
	return r.lyricStartRow, r.lyricLines
}
