// Package symbol defines the semantic display vocabulary shared by the application
// and its terminal widgets. Presets affect interface chrome, never user content.
package symbol

import (
	"fmt"
	"strings"
)

type Preset string

const (
	Unicode  Preset = "unicode"
	NerdFont Preset = "nerd-font"
	ASCII    Preset = "ascii"
)

type Key uint8

const (
	Play Key = iota
	Pause
	Stop
	PlayPause
	Previous
	Next
	SeekBackward
	SeekForward
	Repeat
	RepeatOne
	Sequential
	Shuffle
	InfiniteShuffle
	Intelligent
	Volume
	Muted
	Song
	Album
	Artist
	Playlist
	Favorite
	Unfavorite
	Like
	Unlike
	Dislike
	Download
	Lyrics
	AddToPlaylist
	RemoveFromPlaylist
	Delete
	Search
	Similar
	Share
	ExternalLink
	Refresh
	Selected
	Playing
	Controls
	Comment
	Reply
	Copy
	Detail
	Genre
	Mood
	Scene
	Language
	Style
	Tag
	Back
	Up
	Down
	Left
	Right
	Expand
	Collapse
	Success
	Warning
	Error
	Info
	Close
	Clock
	Star
	Ellipsis
	Separator
	Vertical
	Horizontal
	SelectionBar
	TreeBranch
	TreeLast
	Password
	ProgressFull
	ProgressEmpty
	BarFull
	BarHalf
	Empty
	Dot
	Line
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
	SpectrogramLevels
	SegmentLeft
	BrailleBase
	QRDark
	QRLight
	QRUpper
	QRLower
	SegmentRight
	BreadcrumbSeparator
	MatrixFrames
	GlitchFrames
	JunctionMiddle
	MenuSelection
	Checkbox
	InputPrompt
	Target
	PlaybackActive
	PlaybackIdle
	PathLabel
	Particle
	SuccessBadge
	ErrorBadge
	ScrollUp
	ScrollDown
	TabNotchLeft
	TabNotchRight
	QRFull
	QRBlank
	TogetherDouble
	TogetherMulti
	keyCount
)

// Unicode uses monochrome, single-cell action glyphs without emoji or PUA fonts.
var unicodeSymbols = [keyCount]string{
	Play: "▷", Pause: "Ⅱ", Stop: "□", PlayPause: "▷", Previous: "◁", Next: "▷", SeekBackward: "◁◁", SeekForward: "▷▷",
	Repeat: "↻", RepeatOne: "↻1", Sequential: "→", Shuffle: "⤨", InfiniteShuffle: "⤨∞", Intelligent: "♥",
	Volume: "♪", Muted: "♪×", Song: "♫", Album: "◎", Artist: "♬", Playlist: "≡",
	Favorite: "♥", Unfavorite: "♡", Like: "+", Unlike: "−", Dislike: "⊘", Download: "↓",
	Lyrics: "♪", AddToPlaylist: "⊞", RemoveFromPlaylist: "⊟", Delete: "✕", Search: "⌕", Similar: "≈",
	Share: "↗", ExternalLink: "↗", Refresh: "↻", Selected: "✓", Playing: "♪", Controls: "≡",
	Comment: "▤", Reply: "↩", Copy: "⧉", Detail: "ⓘ", Genre: "♫", Mood: "☺", Scene: "▣",
	Language: "↔", Style: "◉", Tag: "♯", Back: "←", Up: "↑", Down: "↓", Left: "←", Right: "→",
	Expand: "▸", Collapse: "▾", Success: "✓", Warning: "⚠", Error: "✗", Info: "ℹ", Close: "✕",
	Clock: "◷", Star: "☆", Ellipsis: "…", Separator: "·", Vertical: "│", Horizontal: "─", SelectionBar: "▌",
	TreeBranch: "├", TreeLast: "└", Password: "•", ProgressFull: "#", ProgressEmpty: "·",
	BarFull: "█", BarHalf: "▌", Empty: " ", Dot: "•", Line: "•", ScrollTrack: "│", ScrollThumb: "█", Resize: "◢",
	CornerTopLeft: "╭", CornerTopRight: "╮", CornerBottomLeft: "╰", CornerBottomRight: "╯",
	JunctionLeft: "├", JunctionRight: "┤", JunctionTop: "┬", JunctionBottom: "┴",
	SpinnerFrames: "◐◓◑◒", SpectrogramLevels: " ▁▂▃▄▅▆▇█", SegmentLeft: " ", SegmentRight: " ", BreadcrumbSeparator: "/",
	BrailleBase: "⠀", QRDark: "██", QRLight: "  ", QRUpper: "▀", QRLower: "▄",
	QRFull: "█", QRBlank: " ",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ<>[]{}#%", GlitchFrames: "@#$%&*+-", JunctionMiddle: "┼",
	MenuSelection: "=>", Checkbox: "x", InputPrompt: ">", Target: "⊙",
	PlaybackActive: "♫ ♪ ♫ ♪", PlaybackIdle: "_ z Z Z", PathLabel: "»", Particle: "·",
	SuccessBadge: "✓", ErrorBadge: "✗",
	ScrollUp: "▲", ScrollDown: "▾", TabNotchLeft: "┘", TabNotchRight: "└",
	TogetherDouble: "♬♬", TogetherMulti: "♬+",
}

// Nerd Font retains the application's Material Design icons and Powerline edges.
var nerdFontSymbols = [keyCount]string{
	Play: "\U000f040a", Pause: "\U000f03e4", Stop: "\U000f04db", PlayPause: "\U000f03e6", Previous: "\U000f04ae", Next: "\U000f04ad", SeekBackward: "\U000f045f", SeekForward: "\U000f0211",
	Repeat: "\U000f0456", RepeatOne: "\U000f0458", Sequential: "\U000f0279", Shuffle: "\U000f049f", InfiniteShuffle: "\U000f049f∞", Intelligent: "\U000f02d1",
	Volume: "\U000f057e", Muted: "\U000f0581", Song: "\U000f0388", Album: "\U000f0025", Artist: "\U000f0803", Playlist: "\U000f0cb9",
	Favorite: "\U000f02d1", Unfavorite: "\U000f02d5", Like: "\U000f02cd", Unlike: "\U000f02d3", Dislike: "\U000f02d9", Download: "\U000f01da",
	Lyrics: "\U000f0219", AddToPlaylist: "\U000f0415", RemoveFromPlaylist: "\U000f075a", Delete: "\U000f01b4", Search: "\U000f0349", Similar: "\U000f049f",
	Share: "\U000f0496", ExternalLink: "\U000f059f", Refresh: "\U000f0450", Selected: "✓", Playing: "\U000f075a", Controls: "\U000f0633",
	Comment: "\U000f017a", Reply: "\U000f048a", Copy: "\U000f018f", Detail: "\U000f0208", Genre: "\U000f0388", Mood: "\U000f0c68", Scene: "\U000f0fce",
	Language: "\U000f05ca", Style: "\U000f03d8", Tag: "\U000f04f9", Back: "←", Up: "↑", Down: "↓", Left: "←", Right: "→",
	Expand: "▸", Collapse: "▾", Success: "✓", Warning: "⚠", Error: "✗", Info: "ℹ", Close: "✕",
	Clock: "\ue384", Star: "⭐", Ellipsis: "…", Separator: "·", Vertical: "│", Horizontal: "─", SelectionBar: "▌",
	TreeBranch: "├", TreeLast: "└", Password: "•", ProgressFull: "#", ProgressEmpty: "·",
	BarFull: "█", BarHalf: "▌", Empty: " ", Dot: "•", Line: "•", ScrollTrack: "│", ScrollThumb: "█", Resize: "◢",
	CornerTopLeft: "╭", CornerTopRight: "╮", CornerBottomLeft: "╰", CornerBottomRight: "╯",
	JunctionLeft: "├", JunctionRight: "┤", JunctionTop: "┬", JunctionBottom: "┴",
	SpinnerFrames: "◐◓◑◒", SpectrogramLevels: " ▁▂▃▄▅▆▇█", SegmentLeft: "\ue0b6", SegmentRight: "\ue0b4", BreadcrumbSeparator: "/",
	BrailleBase: "⠀", QRDark: "██", QRLight: "  ", QRUpper: "▀", QRLower: "▄",
	QRFull: "█", QRBlank: " ",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ<>[]{}#%", GlitchFrames: "@#$%&*+-", JunctionMiddle: "┼",
	MenuSelection: "=>", Checkbox: "x", InputPrompt: ">", Target: "\U000f02c7",
	PlaybackActive: "♫ ♪ ♫ ♪", PlaybackIdle: "_ z Z Z", PathLabel: "»", Particle: "·",
	SuccessBadge: "✅", ErrorBadge: "❌",
	ScrollUp: "▲", ScrollDown: "▾", TabNotchLeft: "┘", TabNotchRight: "└",
	TogetherDouble: "\U000f000e", TogetherMulti: "\uf0c0",
}

var asciiSymbols = [keyCount]string{
	Play: ">", Pause: "||", Stop: "[]", PlayPause: ">", Previous: "<", Next: ">", SeekBackward: "<<", SeekForward: ">>",
	Repeat: "@", RepeatOne: "@1", Sequential: ">", Shuffle: "%", InfiniteShuffle: "%+", Intelligent: "*",
	BrailleBase: " ", QRDark: "##", QRLight: "  ", QRUpper: "#", QRLower: "#",
	QRFull: "#", QRBlank: " ",
	Volume: ")", Muted: "x", Song: "~", Album: "@", Artist: "&", Playlist: "=",
	Favorite: "*", Unfavorite: "-", Like: "+", Unlike: "-", Dislike: "!", Download: "v",
	Lyrics: "~", AddToPlaylist: "+", RemoveFromPlaylist: "-", Delete: "x", Search: "?", Similar: "~",
	Share: ">", ExternalLink: "/", Refresh: "@", Selected: "*", Playing: ">", Controls: "=",
	Comment: "#", Reply: "<", Copy: "=", Detail: "i", Genre: "~", Mood: ":", Scene: "#",
	Language: "~", Style: "*", Tag: "#", Back: "<", Up: "^", Down: "v", Left: "<", Right: ">",
	Expand: ">", Collapse: "v", Success: "+", Warning: "!", Error: "x", Info: "i", Close: "x",
	Clock: "@", Star: "*", Ellipsis: "...", Separator: "|", Vertical: "|", Horizontal: "-", SelectionBar: "|",
	TreeBranch: "+", TreeLast: "+", Password: "*", ProgressFull: "=", ProgressEmpty: "-",
	BarFull: "#", BarHalf: "+", Empty: " ", Dot: ".", Line: "-", ScrollTrack: "|", ScrollThumb: "#", Resize: "/",
	CornerTopLeft: "+", CornerTopRight: "+", CornerBottomLeft: "+", CornerBottomRight: "+",
	JunctionLeft: "+", JunctionRight: "+", JunctionTop: "+", JunctionBottom: "+",
	SpinnerFrames: "|/-\\", SpectrogramLevels: " .:-=+*#@", SegmentLeft: "|", SegmentRight: "|", BreadcrumbSeparator: ">",
	MatrixFrames: "01ABCDEFGHIJKLMNOPQRSTUVWXYZ", GlitchFrames: "#%/\\|+-=",
	JunctionMiddle: "+",
	MenuSelection:  "=>", Checkbox: "x", InputPrompt: ">", Target: "+",
	PlaybackActive: ">", PlaybackIdle: "_ z Z Z", PathLabel: ">>", Particle: ".",
	SuccessBadge: "+", ErrorBadge: "x",
	ScrollUp: "^", ScrollDown: "v", TabNotchLeft: "+", TabNotchRight: "+",
	TogetherDouble: "oo", TogetherMulti: "ooo",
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

// SetPreset selects preset defaults and discards any active theme overrides.
func SetPreset(preset Preset) { Activate(Default(preset)) }

func CurrentPreset() Preset { return Current().Preset() }

func For(preset Preset, key Key) string {
	switch preset {
	case Unicode:
		return unicodeSymbols[key]
	case ASCII:
		return asciiSymbols[key]
	default:
		return nerdFontSymbols[key]
	}
}

func Get(key Key) string { return Current().Get(key) }

// Rune is for single-cell primitives only; semantic labels may span cells.
func Rune(key Key) rune { return Current().Rune(key) }
