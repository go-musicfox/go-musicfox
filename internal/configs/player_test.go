package configs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlayerConfigGaplessHelpers(t *testing.T) {
	var nilCfg *PlayerConfig
	if nilCfg.GaplessEnabled() {
		t.Fatal("nil config should disable gapless")
	}
	if got := nilCfg.EffectiveGaplessPreloadSeconds(); got != 15 {
		t.Fatalf("nil preload = %d, want 15", got)
	}

	// Legacy beep.gapless still enables gapless and provides preload fallback.
	legacy := &PlayerConfig{
		Beep: BeepConfig{Gapless: true, GaplessPreloadSeconds: 12},
	}
	if !legacy.GaplessEnabled() {
		t.Fatal("legacy beep.gapless should enable gapless")
	}
	if got := legacy.EffectiveGaplessPreloadSeconds(); got != 12 {
		t.Fatalf("legacy preload = %d, want 12", got)
	}

	// Shared [player].gapless and gaplessPreloadSeconds take precedence.
	shared := &PlayerConfig{
		Gapless:               true,
		GaplessPreloadSeconds: 20,
		Beep:                  BeepConfig{Gapless: false, GaplessPreloadSeconds: 10},
	}
	if !shared.GaplessEnabled() {
		t.Fatal("shared player.gapless should enable gapless")
	}
	if got := shared.EffectiveGaplessPreloadSeconds(); got != 20 {
		t.Fatalf("shared preload = %d, want 20", got)
	}
}

func TestEmbeddedConfigLoadsGstreamerDefaults(t *testing.T) {
	cfg, err := NewConfigFromTomlFile(filepath.Join(t.TempDir(), "nonexistent.toml"))
	if err != nil {
		t.Fatalf("NewConfigFromTomlFile() error = %v", err)
	}
	if cfg.Player.Gstreamer.AudioSink != "auto" {
		t.Fatalf("Gstreamer.AudioSink = %q, want %q", cfg.Player.Gstreamer.AudioSink, "auto")
	}
	if cfg.Player.Gstreamer.SourceMode != "auto" {
		t.Fatalf("Gstreamer.SourceMode = %q, want %q", cfg.Player.Gstreamer.SourceMode, "auto")
	}
	if cfg.Player.Gstreamer.BufferDurationMs != 0 {
		t.Fatalf("Gstreamer.BufferDurationMs = %d, want 0", cfg.Player.Gstreamer.BufferDurationMs)
	}
	if cfg.Player.Gapless {
		t.Fatal("Player.Gapless default = true, want false")
	}
	if cfg.Player.EffectiveGaplessPreloadSeconds() != 15 {
		t.Fatalf("EffectiveGaplessPreloadSeconds() = %d, want 15", cfg.Player.EffectiveGaplessPreloadSeconds())
	}
}

func TestLegacyAndSharedGaplessPreloadFromToml(t *testing.T) {
	dir := t.TempDir()

	// Legacy user who only configured [player.beep].gaplessPreloadSeconds must
	// not be overridden by embedded defaults.
	legacyPath := filepath.Join(dir, "legacy.toml")
	legacyToml := `
[player.beep]
gapless = true
gaplessPreloadSeconds = 8
`
	if err := os.WriteFile(legacyPath, []byte(legacyToml), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyCfg, err := NewConfigFromTomlFile(legacyPath)
	if err != nil {
		t.Fatalf("NewConfigFromTomlFile(legacy) error = %v", err)
	}
	if !legacyCfg.Player.GaplessEnabled() {
		t.Fatal("legacy beep.gapless should enable gapless")
	}
	if got := legacyCfg.Player.EffectiveGaplessPreloadSeconds(); got != 8 {
		t.Fatalf("legacy EffectiveGaplessPreloadSeconds() = %d, want 8", got)
	}

	// Explicit [player].gaplessPreloadSeconds takes precedence over legacy beep setting.
	sharedPath := filepath.Join(dir, "shared.toml")
	sharedToml := `
[player]
gapless = true
gaplessPreloadSeconds = 22

[player.beep]
gaplessPreloadSeconds = 8
`
	if err := os.WriteFile(sharedPath, []byte(sharedToml), 0o600); err != nil {
		t.Fatal(err)
	}
	sharedCfg, err := NewConfigFromTomlFile(sharedPath)
	if err != nil {
		t.Fatalf("NewConfigFromTomlFile(shared) error = %v", err)
	}
	if got := sharedCfg.Player.EffectiveGaplessPreloadSeconds(); got != 22 {
		t.Fatalf("shared EffectiveGaplessPreloadSeconds() = %d, want 22", got)
	}
}
