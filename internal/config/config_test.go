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

func TestNormalizeAccent(t *testing.T) {
	valid := map[string]string{
		"blue":      "blue",
		"ORANGE":    "orange",
		"#4c82f7":   "#4C82F7",
		" #2EA89C ": "#2EA89C",
	}
	for in, want := range valid {
		got, ok := NormalizeAccent(in)
		if !ok || got != want {
			t.Errorf("NormalizeAccent(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "red", "#fff", "#GGGGGG", "4C82F7", "#1234567"} {
		if _, ok := NormalizeAccent(bad); ok {
			t.Errorf("NormalizeAccent(%q) expected invalid", bad)
		}
	}
}

func TestNormalizeUIFontAndPersistence(t *testing.T) {
	valid := map[string]string{
		"":                         DefaultUIFont,
		"  ":                       DefaultUIFont,
		"be_vietnam_pro":           "be_vietnam_pro",
		"SEGOE_UI":                 "segoe_ui",
		"custom:  Inter  ":         "custom:Inter",
		"CUSTOM:Noto Sans JP":      "custom:Noto Sans JP",
	}
	for in, want := range valid {
		got, ok := NormalizeUIFont(in)
		if !ok || got != want {
			t.Errorf("NormalizeUIFont(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	for _, bad := range []string{
		"unknown",
		"custom:",
		"custom:   ",
		`custom:Arial";color:red`,
		"custom:Font{bad}",
		"custom:Font\nLine2",
	} {
		if _, ok := NormalizeUIFont(bad); ok {
			t.Errorf("NormalizeUIFont(%q) expected invalid", bad)
		}
	}

	p := filepath.Join(t.TempDir(), "config.json")
	cfg := Default()
	cfg.UIFont = "custom:Inter"
	if err := Save(p, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.UIFont != "custom:Inter" {
		t.Fatalf("expected UIFont='custom:Inter', got %q", got.UIFont)
	}
}
