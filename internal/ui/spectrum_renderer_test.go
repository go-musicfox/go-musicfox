package ui

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	foxfulStyle "github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestSpectrumLineCountRespondsToAvailableSpace(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	defer func() { configs.AppConfig = previousConfig }()

	renderer := &SpectrumRenderer{provider: spectrumTestProvider{}}

	if got := renderer.LineCount(40, 20); got != 10 {
		t.Fatalf("line count = %d, want 10", got)
	}
	if got := renderer.LineCount(30, 20); got != 0 {
		t.Fatalf("line count = %d, want 0", got)
	}
	if got := renderer.LineCount(28, 20); got != 0 {
		t.Fatalf("line count = %d, want 0", got)
	}
}

func TestSpectrumLayoutFillsAvailableSpaceAndSeparatesSongInfo(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	renderer := &SpectrumRenderer{provider: spectrumTestProvider{}}
	layout := renderer.layout(40, 20)
	if layout.barLines != 9 || layout.topPadding != 1 || layout.bottomPadding != 0 {
		t.Fatalf("layout = %+v, want 1 top, 9 bars, and 0 bottom", layout)
	}
	if layout.lines() != 10 {
		t.Fatalf("layout lines = %d, want 10", layout.lines())
	}
}

func TestSpectrumLayoutRespectsConfiguredMaxHeight(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	configs.AppConfig.Main.Visualizer.MaxHeight = 3
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	renderer := &SpectrumRenderer{provider: spectrumTestProvider{}}
	if got := renderer.layout(40, 20).barLines; got != 3 {
		t.Fatalf("bar lines = %d, want 3", got)
	}
}

func TestSpectrumRenderWithLayoutAddsPaddingAndSongInfoSeparator(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1
	plain := stripAnsiCodes(renderer.renderWithLayout(frame, 4, spectrumLayout{
		topPadding:    1,
		barLines:      1,
		bottomPadding: 1,
	}))
	lines := strings.Split(plain, "\n")
	if lines[0] != "" || lines[2] != "" {
		t.Fatalf("layout output = %q, want blank lines above spectrum and before song info", plain)
	}
}

func TestSpectrumRenderUsesRequestedHeight(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })
	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1

	view := renderer.render(frame, 8, 3)
	plain := stripAnsiCodes(view)
	lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("line count = %d, want 3", len(lines))
	}
	for _, line := range lines {
		if len([]rune(line)) != 8 {
			t.Fatalf("line width = %d, want 8", len([]rune(line)))
		}
	}
	if lines[0] != strings.Repeat(" ", 8) || lines[1] != strings.Repeat(" ", 8) {
		t.Fatalf("empty spectrum rows = %q, %q, want blank cells", lines[0], lines[1])
	}
	if lines[2] != strings.Repeat(symbol.Get(symbol.BarFull), 8) {
		t.Fatalf("full spectrum row = %q, want full block", lines[2])
	}
}

func TestSpectrumRenderUsesConfiguredCharacters(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.BarHalfBlock = "~"
	configs.AppConfig.Main.Visualizer.BarFullBlock = "@"
	configs.AppConfig.Main.Visualizer.BarEmptyBlock = "."
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1.0 / 8
	partial := strings.TrimSuffix(stripAnsiCodes(renderer.render(frame, 4, 1)), "\n")
	if partial != "~..." {
		t.Fatalf("partial spectrum row = %q, want %q", partial, "~...")
	}
	frame.Levels[0] = 1
	full := strings.TrimSuffix(stripAnsiCodes(renderer.render(frame, 4, 1)), "\n")
	if full != "@@@@" {
		t.Fatalf("full spectrum row = %q, want %q", full, "@@@@")
	}
}

func TestSpectrumFillUnitsPreserveHalfCharacterResolution(t *testing.T) {
	if got := spectrumFillUnits(0.125, 80); got != 20 {
		t.Fatalf("fill units = %d, want 20", got)
	}
}

func TestSpectrumRenderUsesHalfBlockForPartialCell(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1.0 / 16
	plain := strings.TrimSuffix(stripAnsiCodes(renderer.render(frame, 8, 1)), "\n")
	want := symbol.Get(symbol.BarHalf) + strings.Repeat(" ", 7)
	if plain != want {
		t.Fatalf("partial spectrum row = %q, want %q", plain, want)
	}
}

func TestSpectrumHalfBlockStyleUsesForegroundAndBackground(t *testing.T) {
	foreground := color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}
	background := color.RGBA{R: 0x65, G: 0x43, B: 0x21, A: 0xff}
	style := spectrumHalfBlockStyle(foreground, background)

	if gotR, gotG, gotB, gotA := style.GetForeground().RGBA(); gotR != 0x1212 || gotG != 0x3434 || gotB != 0x5656 || gotA != 0xffff {
		t.Fatalf("half-block foreground = %#x %#x %#x %#x", gotR, gotG, gotB, gotA)
	}
	if gotR, gotG, gotB, gotA := style.GetBackground().RGBA(); gotR != 0x6565 || gotG != 0x4343 || gotB != 0x2121 || gotA != 0xffff {
		t.Fatalf("half-block background = %#x %#x %#x %#x", gotR, gotG, gotB, gotA)
	}
}

func TestSpectrumEmptyCellsHaveNoStyle(t *testing.T) {
	ramp := make([]color.Color, 16)
	for index := range ramp {
		ramp[index] = color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}
	}
	// Strip ANSI first: empty cells carry the app background (a bg-only SGR)
	// on real terminals, while lipgloss degrades to plain text in the test
	// environment — the assertion must be independent of that.
	bar := stripAnsiCodes(renderSpectrumBar(1.0/16, 8, ramp, '▌', '█', ' '))
	if !strings.HasSuffix(bar, strings.Repeat(" ", 7)) {
		t.Fatalf("empty spectrum cells are styled: %q", bar)
	}
}

func TestSpectrumRowLevelMapsLowFrequenciesToBottom(t *testing.T) {
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1
	frame.Levels[player.SpectrumBandCount-1] = 0.5

	if got := spectrumRowLevel(frame, 0, 2); got != 0.5 {
		t.Fatalf("top row level = %f, want 0.5", got)
	}
	if got := spectrumRowLevel(frame, 1, 2); got != 1 {
		t.Fatalf("bottom row level = %f, want 1", got)
	}
}

// --- Style dispatch tests ---

func TestSpectrumRenderStyleDispatch(t *testing.T) {
	setConfig := func(style string) {
		configs.AppConfig = &configs.Config{}
		configs.AppConfig.Main.Visualizer.Style = style
	}
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1
	frame.LevelsL[0] = 1

	// Unknown/empty style defaults to bar.
	setConfig("")
	plain := stripAnsiCodes(renderer.render(frame, 4, 1))
	if !strings.Contains(plain, symbol.Get(symbol.BarFull)) {
		t.Fatalf("default style should render bar: %q", plain)
	}

	// Explicit bar style.
	setConfig("bar")
	plain = stripAnsiCodes(renderer.render(frame, 4, 1))
	if !strings.Contains(plain, symbol.Get(symbol.BarFull)) {
		t.Fatalf("bar style output: %q", plain)
	}

	// Line style produces braille characters.
	setConfig("line")
	plain = stripAnsiCodes(renderer.render(frame, 4, 2))
	if len(strings.TrimSpace(plain)) == 0 {
		t.Fatalf("line style produced empty output")
	}

	// Dot style produces non-empty output.
	setConfig("dot")
	plain = stripAnsiCodes(renderer.render(frame, 4, 2))
	if len(strings.TrimSpace(plain)) == 0 {
		t.Fatalf("dot style produced empty output")
	}

	// Mirror bar style.
	setConfig("mirror_bar")
	plain = stripAnsiCodes(renderer.render(frame, 8, 2))
	if !strings.Contains(plain, symbol.Get(symbol.BarFull)) {
		t.Fatalf("mirror_bar style output: %q", plain)
	}
}

func TestSpectrumRenderEmptySignalIsBlank(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{} // all zeros

	// bar/mirror_bar should be blank when no signal.
	for _, style := range []string{"bar", "mirror_bar"} {
		configs.AppConfig.Main.Visualizer.Style = style
		view := renderer.render(frame, 8, 3)
		plain := stripAnsiCodes(view)
		lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
		if len(lines) != 3 {
			t.Fatalf("%s: got %d lines, want 3", style, len(lines))
		}
		for i, line := range lines {
			if strings.TrimSpace(line) != "" {
				t.Fatalf("%s: line %d non-empty for zero signal: %q", style, i, line)
			}
		}
	}

	// line/dot should show baseline even with zero signal.
	for _, style := range []string{"line", "dot"} {
		configs.AppConfig.Main.Visualizer.Style = style
		view := renderer.render(frame, 8, 3)
		plain := stripAnsiCodes(view)
		lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
		if len(lines) != 3 {
			t.Fatalf("%s: got %d lines, want 3", style, len(lines))
		}
		// All rows except bottom should be empty.
		for i := 0; i < 2; i++ {
			if strings.TrimSpace(lines[i]) != "" {
				t.Fatalf("%s: non-bottom row %d non-empty: %q", style, i, lines[i])
			}
		}
	}
}

// --- Mirror bar tests ---

func TestMirrorBarSymmetry(t *testing.T) {
	ramp := make([]color.Color, 32)
	for i := range ramp {
		ramp[i] = color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	}

	// Full level: should be symmetric after stripping ANSI.
	full := stripAnsiCodes(renderMirrorBarLine(1.0, 8, ramp, '▌', '█', ' '))
	fullRunes := []rune(full)
	if len(fullRunes) != 8 {
		t.Fatalf("full mirror bar length = %d, want 8: %q", len(fullRunes), full)
	}
	for i := 0; i < len(fullRunes)/2; i++ {
		if fullRunes[i] != fullRunes[len(fullRunes)-1-i] {
			t.Fatalf("mirror bar not symmetric at full level: %q", full)
		}
	}

	// Half level.
	half := stripAnsiCodes(renderMirrorBarLine(0.5, 8, ramp, '▌', '█', ' '))
	halfRunes := []rune(half)
	if len(halfRunes) != 8 {
		t.Fatalf("half mirror bar length = %d, want 8: %q", len(halfRunes), half)
	}
	for i := 0; i < len(halfRunes)/2; i++ {
		if halfRunes[i] != halfRunes[len(halfRunes)-1-i] {
			t.Fatalf("mirror bar not symmetric at half level: %q", half)
		}
	}

	// Odd width (7): no center gap, halves are adjacent.
	odd := stripAnsiCodes(renderMirrorBarLine(1.0, 7, ramp, '▌', '█', ' '))
	oddRunes := []rune(odd)
	if len(oddRunes) != 7 {
		t.Fatalf("odd width bar length = %d, want 7: %q", len(oddRunes), odd)
	}
}

// --- Braille helper tests ---

func TestBrailleCell(t *testing.T) {
	base := []rune(symbol.For(symbol.Unicode, symbol.BrailleBase))[0]
	// Empty braille.
	if brailleCell(0, base, "") != '\u2800' {
		t.Fatalf("empty braille = %U", brailleCell(0, base, ""))
	}
	// All dots.
	if brailleCell(0xFF, base, "") != '\u28FF' {
		t.Fatalf("full braille = %U", brailleCell(0xFF, base, ""))
	}
	// Single dot: dot 1 = bit 0.
	if brailleCell(0x01, base, "") != '\u2801' {
		t.Fatalf("dot-1 braille = %U", brailleCell(0x01, base, ""))
	}
}

func TestSetBrailleDot(t *testing.T) {
	grid := [][]byte{
		make([]byte, 2),
		make([]byte, 2),
	}

	// Set dot at subCol=0, subRow=0 (left column, top of cell) → dot 1.
	setBrailleDot(grid, 0, 0)
	if grid[0][0] != 0x01 {
		t.Fatalf("grid[0][0] = %#x, want 0x01", grid[0][0])
	}

	// Set dot at subCol=1, subRow=0 (right column, top of cell) → dot 4.
	setBrailleDot(grid, 1, 0)
	if grid[0][0] != 0x09 { // 0x01 | 0x08
		t.Fatalf("grid[0][0] = %#x, want 0x09", grid[0][0])
	}

	// Set dot at subCol=3, subRow=7 → col=1, row=1, x=1, y=3 → dot 8.
	setBrailleDot(grid, 3, 7)
	if grid[1][1] != 0x80 {
		t.Fatalf("grid[1][1] = %#x, want 0x80", grid[1][1])
	}

	// Out of bounds should not panic.
	setBrailleDot(grid, -1, 0)
	setBrailleDot(grid, 0, -1)
	setBrailleDot(grid, 100, 0)
	setBrailleDot(grid, 0, 100)
}

func TestHasSignal(t *testing.T) {
	if hasSignal(player.SpectrumFrame{}) {
		t.Fatal("empty frame should have no signal")
	}
	frame := player.SpectrumFrame{}
	frame.Levels[player.SpectrumBandCount/2] = 0.5
	if !hasSignal(frame) {
		t.Fatal("frame with data should have signal")
	}
}

// TestBrailleGridCacheRebuildsPerGridOnResize guards against the dual-renderer
// resize panic (index out of range): the L and R caches must be judged by
// their own dimensions, not a shared size key, so a width change between the
// two getBrailleGrid calls can never hand back a stale grid of the old width.
func TestBrailleGridCacheRebuildsPerGridOnResize(t *testing.T) {
	r := &SpectrumRenderer{}

	// Prime both L and R at the old width (e.g. before tmux zoom).
	l0 := r.getBrailleGrid(&r.brailleGridLCache, 79, 8)
	r0 := r.getBrailleGrid(&r.brailleGridRCache, 79, 8)
	if len(l0) != 8 || len(l0[0]) != 79 || len(r0[0]) != 79 {
		t.Fatalf("initial grids have wrong sizes: %d x %d and %d x %d", len(l0), len(l0[0]), len(r0), len(r0[0]))
	}

	// Resize: request L then R at the new width, exactly like the dual
	// renderers do. Both must be rebuilt; R must not reuse the 79-wide grid.
	l1 := r.getBrailleGrid(&r.brailleGridLCache, 176, 8)
	r1 := r.getBrailleGrid(&r.brailleGridRCache, 176, 8)
	if len(l1[0]) != 176 || len(r1[0]) != 176 {
		t.Fatalf("after resize grid widths = %d and %d, want both 176", len(l1[0]), len(r1[0]))
	}
}

// TestSpectrumLineDualSurvivesResize renders through the same L/R dual path
// as oscilloscope/vectorscope braille across a width change without panicking.
func TestSpectrumLineDualSurvivesResize(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })
	renderer := &SpectrumRenderer{}

	frame := player.SpectrumFrame{}
	frame.Levels[0] = 1
	if got := renderer.renderLineDual(frame, 79, 8, true); got == "" {
		t.Fatal("dual render at old width produced empty output")
	}
	// Reuse the same renderer at the new width (tmux zoom). This panicked
	// with "index out of range [79] with length 79" before the fix.
	if got := renderer.renderLineDual(frame, 176, 8, true); got == "" {
		t.Fatal("dual render after resize produced empty output")
	}
}

// --- Render mirror bar (full integration) ---

func TestSpectrumMirrorBarRender(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "mirror_bar"
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.LevelsL[0] = 1
	frame.Levels[0] = 1

	view := renderer.render(frame, 8, 3)
	plain := stripAnsiCodes(view)
	lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("line count = %d, want 3", len(lines))
	}
	// Bottom row (low freq) should have bars on both sides.
	bottom := lines[2]
	if !strings.Contains(bottom, symbol.Get(symbol.BarFull)) {
		t.Fatalf("mirror bar bottom row empty: %q", bottom)
	}
}

// --- Render line/dot style produces braille ---

func TestSpectrumLineRenderProducesBraille(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "line"
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	for i := range frame.LevelsL {
		frame.LevelsL[i] = 0.5
	}

	view := renderer.render(frame, 16, 4)
	plain := stripAnsiCodes(view)
	// Should contain braille characters (U+2800+).
	hasBraille := false
	for _, r := range plain {
		if r >= '\u2800' && r <= '\u28FF' {
			hasBraille = true
			break
		}
	}
	if !hasBraille {
		t.Fatalf("line style produced no braille chars: %q", plain)
	}
}

func TestSpectrumDotRenderProducesBraille(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "dot"
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.LevelsL[0] = 1

	view := renderer.render(frame, 16, 4)
	plain := stripAnsiCodes(view)
	hasBraille := false
	for _, r := range plain {
		if r >= '\u2800' && r <= '\u28FF' {
			hasBraille = true
			break
		}
	}
	if !hasBraille {
		t.Fatalf("dot style produced no braille chars: %q", plain)
	}
}

// --- Block character rendering (dotChar configured) ---

func TestSpectrumLineBlockRender(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "line"
	configs.AppConfig.Main.Visualizer.LineMode = "block"
	configs.AppConfig.Main.Visualizer.LineFullBlock = "█"
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	for i := range frame.LevelsL {
		frame.LevelsL[i] = 0.5
	}

	view := renderer.render(frame, 16, 4)
	plain := stripAnsiCodes(view)
	lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("line block: got %d lines, want 4", len(lines))
	}

	// At level=0.5, height=4: targetRow = 3 - round(1.5) = 1.
	// Line at row 1, fill-below fills rows 2 and 3.
	if strings.TrimSpace(lines[0]) != "" {
		t.Fatalf("line block top row should be empty: %q", lines[0])
	}
	if strings.TrimSpace(lines[3]) == "" {
		t.Fatalf("line block bottom row should be filled: %q", lines[3])
	}

	// Must contain block chars, not braille.
	for _, r := range plain {
		if r >= '\u2800' && r <= '\u28FF' {
			t.Fatalf("line block produced braille despite dotChar set: %q", plain)
		}
	}
	if !strings.Contains(plain, "█") {
		t.Fatalf("line block missing block char: %q", plain)
	}
}

func TestSpectrumDotBlockRender(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "dot"
	configs.AppConfig.Main.Visualizer.DotMode = "block"
	configs.AppConfig.Main.Visualizer.DotFullBlock = "█"
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.LevelsL[0] = 1

	view := renderer.render(frame, 16, 4)
	plain := stripAnsiCodes(view)

	// Must contain block chars, not braille.
	for _, r := range plain {
		if r >= '\u2800' && r <= '\u28FF' {
			t.Fatalf("dot block produced braille despite dotChar set: %q", plain)
		}
	}
	if !strings.Contains(plain, "█") {
		t.Fatalf("dot block missing block char: %q", plain)
	}
}

func TestSpectrumDotCharEmptyUsesBraille(t *testing.T) {
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Style = "dot"
	configs.AppConfig.Main.Visualizer.DotMode = "" // default braille
	t.Cleanup(func() { configs.AppConfig = &configs.Config{} })

	renderer := &SpectrumRenderer{}
	frame := player.SpectrumFrame{}
	frame.LevelsL[0] = 1

	view := renderer.render(frame, 16, 4)
	plain := stripAnsiCodes(view)
	hasBraille := false
	for _, r := range plain {
		if r >= '\u2800' && r <= '\u28FF' {
			hasBraille = true
			break
		}
	}
	if !hasBraille {
		t.Fatalf("dot style with empty dotChar should use braille: %q", plain)
	}
}

// TestSpectrumPaintsAppBackgroundOnEveryCell verifies that, when a theme sets an
// app background, every rendered visualizer cell (filled glyphs AND empty cells)
// carries a non-transparent background across the block-based render styles.
// Transparent cells would let content drawn beneath the TUI (e.g. the cover
// image) bleed through the spectrum area.
func TestSpectrumPaintsAppBackgroundOnEveryCell(t *testing.T) {
	previousConfig := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	appBg := lipgloss.Color("#1E1E2E")
	th := foxfulStyle.DefaultDarkTheme()
	th.AppBackground = foxfulStyle.Highlight{Bg: appBg}
	foxfulStyle.SetStyleSet(foxfulStyle.NewStyleSet(th))
	t.Cleanup(func() { foxfulStyle.SetStyleSet(foxfulStyle.DefaultStyleSet()) })

	styles := []string{"bar", "mirror_bar", "line", "dot"}
	for _, spectrumStyle := range styles {
		t.Run(spectrumStyle, func(t *testing.T) {
			configs.AppConfig = &configs.Config{}
			configs.AppConfig.Main.Visualizer.Style = spectrumStyle
			// block mode drives the character-grid render paths; the block
			// glyphs must be set explicitly (default config leaves them empty).
			configs.AppConfig.Main.Visualizer.LineMode = "block"
			configs.AppConfig.Main.Visualizer.LineFullBlock = "█"
			configs.AppConfig.Main.Visualizer.LineHalfBlock = "▄"
			configs.AppConfig.Main.Visualizer.DotMode = "block"
			configs.AppConfig.Main.Visualizer.DotFullBlock = "█"
			configs.AppConfig.Main.Visualizer.DotHalfBlock = "▄"

			renderer := &SpectrumRenderer{}
			frame := player.SpectrumFrame{}
			for i := range frame.Levels {
				frame.Levels[i] = 0.5
				frame.LevelsL[i] = 0.5
				frame.LevelsR[i] = 0.5
			}

			const w, h = 16, 4
			view := renderer.render(frame, w, h)
			screen := formStyledScreen(strings.TrimSuffix(view, "\n"))
			for y := range screen.Lines {
				for x := range screen.Lines[y] {
					cell := screen.CellAt(x, y)
					if cell == nil || cell.Width == 0 {
						continue
					}
					if cell.Style.Bg == nil {
						t.Fatalf("cell (%d,%d) content=%q has transparent background; "+
							"cover image would bleed through the spectrum", x, y, cell.Content)
					}
				}
			}
		})
	}
}

type spectrumTestProvider struct{}

func (spectrumTestProvider) Spectrum() player.SpectrumFrame {
	return player.SpectrumFrame{}
}

func (spectrumTestProvider) RawSamples(player.RawSampleFrame) player.RawSampleFrame {
	return player.RawSampleFrame{}
}

// TestAppendSGRFgBgMatchesLipgloss verifies the manual SGR builder produces
// byte-identical escape sequences to lipgloss's truecolor rendering, so the
// per-cell renderer rewrite changes no terminal output.
func TestAppendSGRFgBgMatchesLipgloss(t *testing.T) {
	fg := color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}
	bg := color.RGBA{R: 0x65, G: 0x43, B: 0x21, A: 0xff}

	cases := []struct {
		name   string
		fg, bg color.Color
	}{
		{"fg only", fg, nil},
		{"bg only", nil, bg},
		{"fg and bg", fg, bg},
		{"neither", nil, nil},
		// NoColor ("absence of color") must be skipped like lipgloss does;
		// its RGBA() is (0,0,0,65535) — indistinguishable from black, so the
		// SGR builder must detect it by type. Otherwise transparent themes
		// (Default, Transparent) paint the whole visualizer opaque black.
		{"fg NoColor", lipgloss.NoColor{}, nil},
		{"bg NoColor", nil, lipgloss.NoColor{}},
		{"both NoColor", lipgloss.NoColor{}, lipgloss.NoColor{}},
		{"fg NoColor over bg", lipgloss.NoColor{}, bg},
		{"fg over bg NoColor", fg, lipgloss.NoColor{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manual := spectrumFgGlyph("X", tc.fg, tc.bg)
			var lipglossOut string
			switch {
			case tc.fg != nil && tc.bg != nil:
				lipglossOut = util.SetFgBgStyle("X", tc.fg, tc.bg)
			case tc.fg != nil:
				lipglossOut = util.SetFgStyle("X", tc.fg)
			case tc.bg != nil:
				lipglossOut = lipgloss.NewStyle().Background(tc.bg).Render("X")
			default:
				lipglossOut = "X"
			}
			if manual != lipglossOut {
				t.Fatalf("manual SGR %q != lipgloss %q", manual, lipglossOut)
			}
			// A NoColor background must never degrade to an opaque black
			// "48;2;0;0;0" escape — that's the regression this test guards.
			if strings.Contains(manual, "48;2;0;0;0") {
				t.Fatalf("NoColor background rendered as opaque black: %q", manual)
			}
		})
	}
}

// TestSpectrumVertRampsCachedPerDimensions verifies the vertical gradient
// ramps are computed once per (width, height) and reused across calls, so the
// per-frame BlendLuv storm is gone.
func TestSpectrumVertRampsCachedPerDimensions(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	r := &SpectrumRenderer{}
	a := r.vertBrailleRamps(20, 5)
	b := r.vertBrailleRamps(20, 5)
	if len(a) != 5 || len(b) != 5 {
		t.Fatalf("unexpected ramp dimensions: %d / %d", len(a), len(b))
	}
	if &a[0][0] != &b[0][0] {
		t.Fatal("vertBrailleRamps recomputed for identical dimensions")
	}
	if got := r.vertBrailleRampsDim(20, 5, nil); len(got) != 5 {
		t.Fatalf("dim ramp not computed: %d rows", len(got))
	}
}

// TestSpectrumRampInvalidatesOnStyleChange verifies the cached color ramps
// are rebuilt after a theme switch (style.StyleGeneration bump), instead of
// replaying stale theme colors until the window is resized.
func TestSpectrumRampInvalidatesOnStyleChange(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	restore := foxfulStyle.CurrentStyleSet()
	t.Cleanup(func() { foxfulStyle.SetStyleSet(restore) })

	r := &SpectrumRenderer{}
	first := r.ramp(10)
	if &r.ramp(10)[0] != &first[0] {
		t.Fatal("ramp not cached for identical width")
	}
	foxfulStyle.SetStyleSet(foxfulStyle.StyleSet{})
	second := r.ramp(10)
	if &second[0] == &first[0] {
		t.Fatal("ramp not invalidated after style change")
	}
}

type visualizerFrameProvider struct {
	raw player.RawSampleFrame
}

func (p visualizerFrameProvider) Spectrum() player.SpectrumFrame { return player.SpectrumFrame{} }
func (p visualizerFrameProvider) RawSamples(player.RawSampleFrame) player.RawSampleFrame {
	return p.raw
}

func assertVisualizerDimensions(t *testing.T, view string, width, height int, preset symbol.Preset) []string {
	t.Helper()
	plain := stripAnsiCodes(view)
	lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if len(lines) != height {
		t.Fatalf("rendered %d rows, want %d: %q", len(lines), height, plain)
	}
	for row, line := range lines {
		if got := lipgloss.Width(line); got != width {
			t.Fatalf("row %d width = %d, want %d: %q", row, got, width, line)
		}
		if preset == symbol.ASCII {
			for _, char := range line {
				if char < ' ' || char > '~' {
					t.Fatalf("ASCII row %d contains %U: %q", row, char, line)
				}
			}
		}
	}
	return lines
}

func TestSpectrumPresetsPreservePlotsAndDimensions(t *testing.T) {
	previousConfig, previousPreset := configs.AppConfig, symbol.CurrentPreset()
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.SetPreset(previousPreset)
	})
	const height = 5
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		for _, plotStyle := range []string{"bar", "mirror_bar", "line", "dot", "oscilloscope", "vectorscope"} {
			for _, mode := range []string{"braille", "block"} {
				for _, channel := range []string{"mono", "dual"} {
					t.Run(string(preset)+"/"+plotStyle+"/"+mode+"/"+channel, func(t *testing.T) {
						symbol.SetPreset(preset)
						configs.AppConfig = &configs.Config{}
						cfg := &configs.AppConfig.Main.Visualizer
						cfg.Style, cfg.ChannelMode = plotStyle, channel
						cfg.LineMode, cfg.DotMode = mode, mode
						cfg.OscilloscopeMode, cfg.VectorscopeMode = mode, mode
						// Existing Unicode overrides must never leak into ASCII output.
						cfg.BarFullBlock, cfg.BarHalfBlock, cfg.BarEmptyBlock = "█", "▌", "░"
						cfg.MirrorBarFullBlock, cfg.MirrorBarHalfBlock, cfg.MirrorBarEmptyBlock = "█", "▌", "░"
						cfg.LineFullBlock, cfg.LineHalfBlock = "●", "•"
						cfg.DotFullBlock, cfg.DotHalfBlock = "●", "•"
						cfg.OscilloscopeFullBlock, cfg.OscilloscopeHalfBlock = "█", "▌"
						cfg.VectorscopeFullBlock, cfg.VectorscopeHalfBlock = "●", "•"
						if preset == symbol.ASCII {
							cfg.LineEmptyBlock, cfg.DotEmptyBlock = "░", "░"
							cfg.OscilloscopeEmptyBlock, cfg.VectorscopeEmptyBlock = "░", "░"
						}
						for _, width := range []int{1, 8, 17} {
							quietRaw := player.RawSampleFrame{SamplesL: []float64{0, 0}, SamplesR: []float64{0, 0}, Count: 2}
							renderer := &SpectrumRenderer{provider: visualizerFrameProvider{raw: quietRaw}}
							quiet := renderer.render(player.SpectrumFrame{}, width, height)
							rows := assertVisualizerDimensions(t, quiet, width, height, preset)
							if plotStyle == "bar" || plotStyle == "mirror_bar" {
								if strings.TrimSpace(stripAnsiCodes(quiet)) != "" {
									t.Fatalf("silent bars should be blank: %q", quiet)
								}
							} else {
								baseline := height / 2
								if plotStyle == "line" || plotStyle == "dot" {
									baseline = height - 1
								}
								for row, line := range rows {
									if (strings.TrimSpace(line) != "") != (row == baseline) {
										t.Fatalf("silent %s has incorrect baseline row %d: %q", plotStyle, row, rows)
									}
								}
							}
							frame := player.SpectrumFrame{}
							for band := range frame.Levels {
								frame.Levels[band], frame.LevelsL[band], frame.LevelsR[band] = 0.75, 0.75, 0.5
							}
							renderer.provider = visualizerFrameProvider{raw: player.RawSampleFrame{
								SamplesL: []float64{-1, 1}, SamplesR: []float64{1, -1}, Count: 2,
							}}
							active := renderer.render(frame, width, height)
							assertVisualizerDimensions(t, active, width, height, preset)
							if strings.TrimSpace(stripAnsiCodes(active)) == "" || stripAnsiCodes(active) == stripAnsiCodes(quiet) {
								t.Fatalf("active %s did not show a changed plot: %q", plotStyle, active)
							}
						}
					})
				}
			}
		}
	}
}

func TestSpectrumBlockPresetsHonorValidOverrides(t *testing.T) {
	previousConfig, previousPreset := configs.AppConfig, symbol.CurrentPreset()
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.SetPreset(previousPreset)
	})
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		for _, plotStyle := range []string{"bar", "mirror_bar", "line", "dot", "oscilloscope", "vectorscope"} {
			t.Run(string(preset)+"/"+plotStyle, func(t *testing.T) {
				symbol.SetPreset(preset)
				configs.AppConfig = &configs.Config{}
				cfg := &configs.AppConfig.Main.Visualizer
				cfg.Style, cfg.ChannelMode = plotStyle, "dual"
				cfg.LineMode, cfg.DotMode, cfg.OscilloscopeMode, cfg.VectorscopeMode = "block", "block", "block", "block"
				frame := player.SpectrumFrame{}
				for band := range frame.Levels {
					frame.Levels[band], frame.LevelsL[band] = 1, 1
				}
				renderer := &SpectrumRenderer{provider: visualizerFrameProvider{raw: player.RawSampleFrame{
					SamplesL: []float64{-1, 1}, SamplesR: []float64{1, -1}, Count: 2,
				}}}
				for _, override := range []string{"@", "界", ""} {
					cfg.BarFullBlock, cfg.MirrorBarFullBlock = override, override
					cfg.LineFullBlock, cfg.DotFullBlock, cfg.OscilloscopeFullBlock, cfg.VectorscopeFullBlock = override, override, override, override
					view := renderer.render(frame, 8, 5)
					assertVisualizerDimensions(t, view, 8, 5, preset)
					plain := stripAnsiCodes(view)
					if override == "@" && !strings.Contains(plain, "@") {
						t.Fatalf("valid ASCII override lost: %q", plain)
					}
					if override != "@" && (strings.Contains(plain, "界") || strings.TrimSpace(plain) == "") {
						t.Fatalf("invalid/empty override did not fall back to a single-cell plot: %q", plain)
					}
				}
			})
		}
	}
}

func TestSpectrumASCIIMapsSparseBrailleWithoutFillingArea(t *testing.T) {
	previousConfig, previousPreset := configs.AppConfig, symbol.CurrentPreset()
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.ChannelMode = "mono"
	symbol.SetPreset(symbol.ASCII)
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.SetPreset(previousPreset)
	})
	frame := player.SpectrumFrame{}
	for band := range frame.Levels {
		frame.Levels[band] = 1
	}
	renderer := &SpectrumRenderer{}
	for _, plotStyle := range []string{"line", "dot"} {
		configs.AppConfig.Main.Visualizer.Style = plotStyle
		rows := assertVisualizerDimensions(t, renderer.render(frame, 16, 4), 16, 4, symbol.ASCII)
		if strings.TrimSpace(rows[0]) == "" {
			t.Fatalf("%s lost sparse top-row points", plotStyle)
		}
		for _, row := range rows[1:] {
			if strings.TrimSpace(row) != "" {
				t.Fatalf("%s filled below the curve: %q", plotStyle, rows)
			}
		}
	}
}

func TestSpectrumBarPresetsPreserveOrientationDimensions(t *testing.T) {
	previousConfig, previousPreset := configs.AppConfig, symbol.CurrentPreset()
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.SetPreset(previousPreset)
	})
	frame := player.SpectrumFrame{}
	for band := range frame.Levels {
		frame.Levels[band] = 0.5
	}
	renderer := &SpectrumRenderer{}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		for _, orientation := range []string{"bottom", "top", "left", "right", "horizontal", "vertical"} {
			configs.AppConfig.Main.Visualizer.BarOrientation = orientation
			for _, width := range []int{1, 8, 17} {
				view := renderer.render(frame, width, 5)
				assertVisualizerDimensions(t, view, width, 5, preset)
				if strings.TrimSpace(stripAnsiCodes(view)) == "" {
					t.Fatalf("%s/%s lost active bar", preset, orientation)
				}
			}
		}
	}
}

func TestSpectrumResolvedPlotGlyphsUpdateWithinPreset(t *testing.T) {
	previousConfig, previousSymbols := configs.AppConfig, symbol.Current()
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.Activate(previousSymbols)
	})
	frame := player.SpectrumFrame{}
	for band := range frame.Levels {
		frame.Levels[band], frame.LevelsL[band], frame.LevelsR[band] = 0.5, 0.5, 0.5
	}
	raw := player.RawSampleFrame{
		SamplesL: []float64{-1, 0, 0, 1}, SamplesR: []float64{1, 0, 0, -1}, Count: 4,
	}
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		for _, plotStyle := range []string{"bar", "mirror_bar", "line", "dot", "oscilloscope", "vectorscope"} {
			for _, channel := range []string{"mono", "dual"} {
				t.Run(string(preset)+"/"+plotStyle+"/"+channel, func(t *testing.T) {
					configs.AppConfig = &configs.Config{}
					cfg := &configs.AppConfig.Main.Visualizer
					cfg.Style, cfg.ChannelMode = plotStyle, channel
					cfg.LineMode, cfg.DotMode, cfg.OscilloscopeMode, cfg.VectorscopeMode = "block", "block", "block", "block"
					renderer := &SpectrumRenderer{provider: visualizerFrameProvider{raw: raw}}
					for _, glyphs := range []struct{ full, half, empty, dot string }{
						{"X", "h", ".", "d"},
						{"Y", "i", "_", "e"},
					} {
						set, err := symbol.Resolve(preset, map[string]string{
							"barFull": glyphs.full, "barHalf": glyphs.half, "empty": glyphs.empty, "dot": "z",
						}, map[string]string{"dot": glyphs.dot})
						if err != nil {
							t.Fatal(err)
						}
						symbol.Activate(set)
						view := renderer.render(frame, 4, 3)
						assertVisualizerDimensions(t, view, 4, 3, preset)
						plain := stripAnsiCodes(view)
						filled := glyphs.dot
						if plotStyle == "bar" || plotStyle == "mirror_bar" || plotStyle == "oscilloscope" {
							filled = glyphs.full
						}
						if !strings.Contains(plain, filled) || !strings.Contains(plain, glyphs.empty) {
							t.Fatalf("resolved glyphs not applied: %q", plain)
						}
						if strings.Trim(plain, glyphs.full+glyphs.half+glyphs.empty+glyphs.dot+"\n") != "" {
							t.Fatalf("plot contains stale or unresolved glyphs: %q", plain)
						}

						baseConfig := *cfg
						cfg.BarFullBlock, cfg.MirrorBarFullBlock = "@", "@"
						cfg.LineFullBlock, cfg.DotFullBlock = "@", "@"
						cfg.OscilloscopeFullBlock, cfg.VectorscopeFullBlock = "@", "@"
						cfg.BarHalfBlock, cfg.MirrorBarHalfBlock = "+", "+"
						cfg.LineHalfBlock, cfg.DotHalfBlock = "+", "+"
						cfg.OscilloscopeHalfBlock, cfg.VectorscopeHalfBlock = "+", "+"
						cfg.BarEmptyBlock, cfg.MirrorBarEmptyBlock = ":", ":"
						cfg.LineEmptyBlock, cfg.DotEmptyBlock = ":", ":"
						cfg.OscilloscopeEmptyBlock, cfg.VectorscopeEmptyBlock = ":", ":"
						legacy := renderer.render(frame, 4, 3)
						assertVisualizerDimensions(t, legacy, 4, 3, preset)
						if plain := stripAnsiCodes(legacy); !strings.Contains(plain, "@") || !strings.Contains(plain, ":") || strings.Trim(plain, "@+:\n") != "" {
							t.Fatalf("explicit plot overrides lost to theme: %q", plain)
						}
						*cfg = baseConfig
					}
				})
			}
		}
	}
}

func TestSpectrumBrailleUsesResolvedASCIIDensityOnly(t *testing.T) {
	previousConfig, previousSymbols := configs.AppConfig, symbol.Current()
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() {
		configs.AppConfig = previousConfig
		symbol.Activate(previousSymbols)
	})
	renderer := &SpectrumRenderer{}
	grid := [][]byte{{0x01, 0xFF, 0}}
	for _, test := range []struct {
		preset symbol.Preset
		ramp   string
		want   string
	}{
		{symbol.ASCII, " .oO#", ".#_\n"},
		{symbol.ASCII, " -+*X", "-X_\n"},
		{symbol.Unicode, " ░▒▓█", "\u2801\u28FF_\n"},
		{symbol.NerdFont, " ░▒▓█", "\u2801\u28FF_\n"},
	} {
		set, err := symbol.Resolve(test.preset, map[string]string{
			"empty": "_", "spectrogramLevels": test.ramp,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		symbol.Activate(set)
		for mode, view := range map[string]string{
			"mono": renderer.renderBrailleGridMono(grid, 3, 1),
			"dual": renderer.renderBrailleGridDual(grid, [][]byte{{0, 0, 0}}, 3, 1),
		} {
			if got := stripAnsiCodes(view); got != test.want {
				t.Fatalf("%s/%s ramp %q rendered %q, want %q", test.preset, mode, test.ramp, got, test.want)
			}
		}
	}
}

type toggleableSpectrumProvider struct {
	spectrumTestProvider
	available bool
}

func (p *toggleableSpectrumProvider) SpectrumAvailable() bool { return p.available }

func TestSpectrumRendererRespectsAvailabilityProvider(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Visualizer.Enable = true
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	provider := &toggleableSpectrumProvider{available: false}
	renderer := &SpectrumRenderer{provider: provider}
	if renderer.IsEnabled() {
		t.Fatal("IsEnabled() = true when SpectrumAvailable() is false, want false")
	}
	if got := renderer.LineCount(40, 20); got != 0 {
		t.Fatalf("LineCount() = %d when unavailable, want 0 (no blank rows reserved)", got)
	}

	provider.available = true
	if !renderer.IsEnabled() {
		t.Fatal("IsEnabled() = false when SpectrumAvailable() is true, want true")
	}
	if got := renderer.LineCount(40, 20); got == 0 {
		t.Fatal("LineCount() = 0 when available, want > 0")
	}
}
