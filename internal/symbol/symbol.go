// Package symbol is musicfox's semantic display vocabulary. It re-exports the
// framework-owned symbols and helper API from foxful-cli, and registers every
// musicfox-owned symbol so themes, validation, and the symbol self-check share
// one catalog.
package symbol

import fcsymbol "github.com/anhoder/foxful-cli/symbol"

type (
	Key        = fcsymbol.Key
	Kind       = fcsymbol.Kind
	Preset     = fcsymbol.Preset
	Definition = fcsymbol.Definition
	Set        = fcsymbol.Set
	Defaults   = fcsymbol.Defaults
)

const (
	Unicode  = fcsymbol.Unicode
	NerdFont = fcsymbol.NerdFont
	ASCII    = fcsymbol.ASCII
)

const (
	KindText     = fcsymbol.KindText
	KindCell     = fcsymbol.KindCell
	KindRuneCell = fcsymbol.KindRuneCell
	KindSequence = fcsymbol.KindSequence
	KindBraille  = fcsymbol.KindBraille
	KindQRModule = fcsymbol.KindQRModule
	KindQRHalf   = fcsymbol.KindQRHalf
)

// Framework-owned symbols, shared with foxful-cli widgets.
const (
	Back                = fcsymbol.Back
	Up                  = fcsymbol.Up
	Down                = fcsymbol.Down
	Expand              = fcsymbol.Expand
	Collapse            = fcsymbol.Collapse
	Success             = fcsymbol.Success
	Warning             = fcsymbol.Warning
	Error               = fcsymbol.Error
	Info                = fcsymbol.Info
	Close               = fcsymbol.Close
	Clock               = fcsymbol.Clock
	Ellipsis            = fcsymbol.Ellipsis
	Separator           = fcsymbol.Separator
	Vertical            = fcsymbol.Vertical
	Horizontal          = fcsymbol.Horizontal
	ProgressFull        = fcsymbol.ProgressFull
	ProgressEmpty       = fcsymbol.ProgressEmpty
	Dot                 = fcsymbol.Dot
	ScrollTrack         = fcsymbol.ScrollTrack
	ScrollThumb         = fcsymbol.ScrollThumb
	Resize              = fcsymbol.Resize
	CornerTopLeft       = fcsymbol.CornerTopLeft
	CornerTopRight      = fcsymbol.CornerTopRight
	CornerBottomLeft    = fcsymbol.CornerBottomLeft
	CornerBottomRight   = fcsymbol.CornerBottomRight
	JunctionLeft        = fcsymbol.JunctionLeft
	JunctionRight       = fcsymbol.JunctionRight
	JunctionTop         = fcsymbol.JunctionTop
	JunctionBottom      = fcsymbol.JunctionBottom
	SpinnerFrames       = fcsymbol.SpinnerFrames
	SegmentLeft         = fcsymbol.SegmentLeft
	SegmentRight        = fcsymbol.SegmentRight
	BreadcrumbSeparator = fcsymbol.BreadcrumbSeparator
	MatrixFrames        = fcsymbol.MatrixFrames
	GlitchFrames        = fcsymbol.GlitchFrames
	JunctionMiddle      = fcsymbol.JunctionMiddle
	MenuSelection       = fcsymbol.MenuSelection
	InputPrompt         = fcsymbol.InputPrompt
	PathLabel           = fcsymbol.PathLabel
	Particle            = fcsymbol.Particle
	ScrollUp            = fcsymbol.ScrollUp
	ScrollDown          = fcsymbol.ScrollDown
	TabNotchLeft        = fcsymbol.TabNotchLeft
	TabNotchRight       = fcsymbol.TabNotchRight
)

func register(name string, kind Kind, defaults Defaults) Key {
	return fcsymbol.Register(name, kind, defaults)
}

func Activate(set *Set)                 { fcsymbol.Activate(set) }
func Current() *Set                     { return fcsymbol.Current() }
func CurrentPreset() Preset             { return fcsymbol.CurrentPreset() }
func Default(preset Preset) *Set        { return fcsymbol.Default(preset) }
func Definitions() []Definition         { return fcsymbol.Definitions() }
func For(preset Preset, key Key) string { return fcsymbol.For(preset, key) }
func Generation() uint64                { return fcsymbol.Generation() }
func Get(key Key) string                { return fcsymbol.Get(key) }
func Lookup(name string) (Key, bool)    { return fcsymbol.Lookup(name) }
func Rune(key Key) rune                 { return fcsymbol.Rune(key) }
func SetPreset(preset Preset)           { fcsymbol.SetPreset(preset) }

func ParsePreset(value string) (Preset, error) { return fcsymbol.ParsePreset(value) }

func Resolve(preset Preset, common, specific map[string]string) (*Set, error) {
	return fcsymbol.Resolve(preset, common, specific)
}

func Validate(name, value string) error { return fcsymbol.Validate(name, value) }
