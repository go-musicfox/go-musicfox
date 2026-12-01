package storage

import "github.com/go-musicfox/go-musicfox/internal/types"

// SymbolHintSeen tracks whether the one-time nerd-font glyph hint was shown.
// Stored as a JSON-serialized KV model in BoltDB.
type SymbolHintSeen struct {
	Shown bool `json:"shown"`
}

func (s SymbolHintSeen) GetDbName() string    { return types.AppDBName }
func (s SymbolHintSeen) GetTableName() string { return "default_bucket" }
func (s SymbolHintSeen) GetKey() string       { return "symbol_hint_seen" }
