package config

import (
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsDefault(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("Load missing failed: %v", err)
	}
	if cfg.RawgAPIKey != "" || cfg.Theme != "dark" || cfg.Accent != "blue" {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data", "config.json")
	in := Config{
		RawgAPIKey: "  demo-key-123  ",
		Theme:      "light",
		Accent:     "orange",
	}
	if err := Save(p, in); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.RawgAPIKey != "demo-key-123" || got.Theme != "light" || got.Accent != "orange" {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
}
