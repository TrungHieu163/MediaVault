package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFromBaseDir(t *testing.T) {
	base := t.TempDir()
	p := FromBaseDir(base)

	wantData := filepath.Join(base, "data")
	if p.DataDir != wantData {
		t.Fatalf("DataDir = %q, want %q", p.DataDir, wantData)
	}
	if p.DBPath != filepath.Join(wantData, "library.db") {
		t.Fatalf("DBPath = %q, want library.db inside data/", p.DBPath)
	}
	if p.ConfigPath != filepath.Join(wantData, "config.json") {
		t.Fatalf("ConfigPath = %q, want config.json inside data/", p.ConfigPath)
	}
	if p.CoversDir != filepath.Join(wantData, "covers") {
		t.Fatalf("CoversDir = %q, want covers inside data/", p.CoversDir)
	}
	if p.WebviewDir != filepath.Join(wantData, "webview") {
		t.Fatalf("WebviewDir = %q, want webview inside data/", p.WebviewDir)
	}
	if p.BackupsDir != filepath.Join(wantData, "backups") {
		t.Fatalf("BackupsDir = %q, want backups inside data/", p.BackupsDir)
	}
}

func TestEnsureAndCheckWritable(t *testing.T) {
	base := t.TempDir()
	p := FromBaseDir(base)

	if err := p.EnsureAndCheckWritable(); err != nil {
		t.Fatalf("EnsureAndCheckWritable failed: %v", err)
	}

	for _, dir := range []string{p.DataDir, p.CoversDir, p.WebviewDir, p.BackupsDir} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %s to exist: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %s to be a directory", dir)
		}
	}
}

func TestResolveWithEnvOverride(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "portable-data")
	t.Setenv("MEDIAVAULT_DATA_DIR", custom)

	p, err := Resolve()
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if p.DataDir != custom {
		t.Fatalf("DataDir = %q, want %q", p.DataDir, custom)
	}
}

func TestIsInsideDirCaseInsensitiveOnWindows(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "sub", "bin")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if !isInsideDir(child, parent) {
		t.Fatalf("expected %q inside %q", child, parent)
	}
	if isInsideDir(parent, child) {
		t.Fatalf("expected %q NOT inside %q", parent, child)
	}
}
