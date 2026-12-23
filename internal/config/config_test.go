package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsDefault(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("Load missing failed: %v", err)
	}
	if cfg.RawgAPIKey != "" || cfg.Theme != "dark" || cfg.Accent != "blue" || !cfg.AutoBackupEnabled {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
}

func TestLoadLegacyConfigDefaultsAutoBackupTrue(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"rawg_api_key":"k1","theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load legacy failed: %v", err)
	}
	if !got.AutoBackupEnabled {
		t.Fatalf("expected AutoBackupEnabled=true for legacy config without the key")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data", "config.json")
	in := Config{
		RawgAPIKey:        "  demo-key-123  ",
		Theme:             "light",
		Accent:            "orange",
		AutoBackupEnabled: false,
		AutoBackupDir:     `  D:\Backups\MediaVault  `,
		LastAutoBackupDay: "2026-12-23",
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
	if got.AutoBackupEnabled || got.AutoBackupDir != `D:\Backups\MediaVault` || got.LastAutoBackupDay != "2026-12-23" {
		t.Fatalf("auto-backup fields roundtrip mismatch: %+v", got)
	}
}
