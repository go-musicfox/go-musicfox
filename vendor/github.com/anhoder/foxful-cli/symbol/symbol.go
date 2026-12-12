// Package symbol defines the semantic display vocabulary shared by the application
// and its terminal widgets. Presets affect interface chrome, never user content.
package symbol

import (
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

type Preset string

const (
	Unicode  Preset = "unicode"
	NerdFont Preset = "nerd-font"
	ASCII    Preset = "ascii"
)

const presetCount = 3

// presetIndex maps a preset to its internal storage slot. Unknown values fall
// back to NerdFont, matching Default.
func presetIndex(preset Preset) int {
	switch preset {
	case Unicode:
		return 0
	case ASCII:
		return 2
	default:
		return 1
	}
}

// Key identifies a semantic symbol. Framework-owned keys are declared below;
// applications add their own with Register.
type Key int

const (
	Back Key = iota
	Up
	Down
	Expand
	Collapse
	Success
	Warning
	Error
	Info
	Close
	Clock
	Ellipsis
	Separator
	Vertical
	Horizontal
	ProgressFull
	ProgressEmpty
	Dot
	ScrollTrack
	ScrollThumb
	Resize
	CornerTopLeft
	CornerTopRight
	CornerBottomLeft
	CornerBottomRight
	JunctionLeft
	JunctionRight
	JunctionTop
	JunctionBottom
	SpinnerFrames
	SegmentLeft
	SegmentRight
	BreadcrumbSeparator
	MatrixFrames
	GlitchFrames
	JunctionMiddle
	MenuSelection
	InputPrompt
	PathLabel
	Particle
	ScrollUp
	ScrollDown
	TabNotchLeft
	TabNotchRight
	keyCount
)

// Kind describes the intrinsic geometry required by a symbol's consumers.
type Kind uint8

const (
	KindText Kind = iota
	KindCell
	KindRuneCell
	KindSequence
	KindBraille
	KindQRModule
	KindQRHalf
)

// Unicode uses monochrome, single-cell action glyphs without emoji or PUA fonts.
var unicodeSymbols = [keyCount]string{
	Back: "←", Up: "↑", Down: "↓",
	Expand: "▸", Collapse: "▾", Success: "✓", Warning: "⚠", Error: "✗", Info: "ℹ", Close: "✕",
	Clock: "◷", Ellipsis: "…", Separator: "·", Vertical: "│", Horizontal: "─",
	ProgressFull: "#", ProgressEmpty: "·", Dot: "•",
	ScrollTrack: "│", ScrollThumb: "█", Resize: "◢",
	CornerTopLeft: "╭", CornerTopRight: "╮", CornerBottomLeft: "╰", CornerBottomRight: "╯",
	JunctionLeft: "├", JunctionRight: "┤", JunctionTop: "┬", JunctionBottom: "┴",
	SpinnerFrames: "◐◓◑◒", SegmentLeft: " ", SegmentRight: " ", BreadcrumbSeparator: "/",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ<>[]{}#%", GlitchFrames: "@#$%&*+-", JunctionMiddle: "┼",
	MenuSelection: "=>", InputPrompt: ">", PathLabel: "»", Particle: "·",
	ScrollUp: "▲", ScrollDown: "▾", TabNotchLeft: "┘", TabNotchRight: "└",
}

// Nerd Font retains the application's Material Design icons and Powerline edges.
var nerdFontSymbols = [keyCount]string{
	Back: "←", Up: "↑", Down: "↓",
	Expand: "▸", Collapse: "▾", Success: "✓", Warning: "⚠", Error: "✗", Info: "ℹ", Close: "✕",
	Clock: "\ue384", Ellipsis: "…", Separator: "·", Vertical: "│", Horizontal: "─",
	ProgressFull: "#", ProgressEmpty: "·", Dot: "•",
	ScrollTrack: "│", ScrollThumb: "█", Resize: "◢",
	CornerTopLeft: "╭", CornerTopRight: "╮", CornerBottomLeft: "╰", CornerBottomRight: "╯",
	JunctionLeft: "├", JunctionRight: "┤", JunctionTop: "┬", JunctionBottom: "┴",
	SpinnerFrames: "◐◓◑◒", SegmentLeft: "\ue0b6", SegmentRight: "\ue0b4", BreadcrumbSeparator: "/",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ<>[]{}#%", GlitchFrames: "@#$%&*+-", JunctionMiddle: "┼",
	MenuSelection: "=>", InputPrompt: ">", PathLabel: "»", Particle: "·",
	ScrollUp: "▲", ScrollDown: "▾", TabNotchLeft: "┘", TabNotchRight: "└",
}

var asciiSymbols = [keyCount]string{
	Back: "<", Up: "^", Down: "v",
	Expand: ">", Collapse: "v", Success: "+", Warning: "!", Error: "x", Info: "i", Close: "x",
	Clock: "@", Ellipsis: "...", Separator: "|", Vertical: "|", Horizontal: "-",
	ProgressFull: "=", ProgressEmpty: "-", Dot: ".",
	ScrollTrack: "|", ScrollThumb: "#", Resize: "/",
	CornerTopLeft: "+", CornerTopRight: "+", CornerBottomLeft: "+", CornerBottomRight: "+",
	JunctionLeft: "+", JunctionRight: "+", JunctionTop: "+", JunctionBottom: "+",
	SpinnerFrames: "|/-\\", SegmentLeft: "|", SegmentRight: "|", BreadcrumbSeparator: ">",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ", GlitchFrames: "#%/\\|+-=", JunctionMiddle: "+",
	MenuSelection: "=>", InputPrompt: ">", PathLabel: ">>", Particle: ".",
	ScrollUp: "^", ScrollDown: "v", TabNotchLeft: "+", TabNotchRight: "+",
}

func ParsePreset(value string) (Preset, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "unicode":
		return Unicode, nil
	case "", "nerd-font", "nerd font", "nerdfont":
		return NerdFont, nil
	case "ascii":
		return ASCII, nil
	default:
		return "", fmt.Errorf("unknown symbol preset %q (want unicode, nerd-font, or ascii)", value)
	}
}

// Set is an immutable preset with its theme overrides. Unset keys resolve
// through the catalog, so late (init-time) registrations stay visible.
type Set struct {
	preset    Preset
	overrides map[Key]string
}

func (set *Set) Preset() Preset { return set.preset }

func (set *Set) Get(key Key) string {
	if value, ok := set.overrides[key]; ok {
		return value
	}
	return defaultSymbol(set.preset, key)
}

func (set *Set) Rune(key Key) rune {
	r, _ := utf8.DecodeRuneInString(set.Get(key))
	return r
}

type activeState struct {
	set        *Set
	generation uint64
}

var active atomic.Pointer[activeState]

// Current returns the active set. It materializes the default set lazily so
// applications can register their symbols before the catalog is frozen.
func Current() *Set {
	if state := active.Load(); state != nil {
		return state.set
	}
	set := Default(NerdFont)
	if active.CompareAndSwap(nil, &activeState{set: set}) {
		return set
	}
	return active.Load().set
}

func Generation() uint64 {
	if state := active.Load(); state != nil {
		return state.generation
	}
	return 0
}

// Activate publishes a complete set and its content generation atomically.
func Activate(set *Set) {
	if set == nil {
		return
	}
	for {
		previous := active.Load()
		if previous == nil {
			if active.CompareAndSwap(nil, &activeState{set: set}) {
				return
			}
			continue
		}
		if previous.set == set {
			return
		}
		generation := previous.generation
		if !sameContent(previous.set, set) {
			generation++
		} else if previous.set.preset == set.preset {
			return
		}
		if active.CompareAndSwap(previous, &activeState{set: set, generation: generation}) {
			return
		}
	}
}

// SetPreset selects preset defaults and discards any active theme overrides.
func SetPreset(preset Preset) { Activate(Default(preset)) }

func CurrentPreset() Preset { return Current().Preset() }

func For(preset Preset, key Key) string { return Default(preset).Get(key) }

func Get(key Key) string { return Current().Get(key) }

// Rune is for single-cell primitives only; semantic labels may span cells.
func Rune(key Key) rune { return Current().Rune(key) }

// sameContent compares effective glyphs so a preset switch only advances the
// generation when something visible changes.
func sameContent(a, b *Set) bool {
	total := int(keyCount)
	if current := extensions.Load(); current != nil {
		total += len(*current)
	}
	for key := Key(0); int(key) < total; key++ {
		if a.Get(key) != b.Get(key) {
			return false
		}
	}
	return true
}
