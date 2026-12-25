package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanWebViewCacheDeletesOnlyCacheSubdirs(t *testing.T) {
	webviewDir := filepath.Join(t.TempDir(), "webview")

	cacheFile1 := filepath.Join(webviewDir, "EBWebView", "Default", "Cache", "Cache_Data", "f_000001")
	cacheFile2 := filepath.Join(webviewDir, "EBWebView", "Default", "Code Cache", "js", "script.bin")
	shaderFile := filepath.Join(webviewDir, "EBWebView", "GrShaderCache", "data_0")
	localStorageFile := filepath.Join(webviewDir, "EBWebView", "Default", "Local Storage", "leveldb", "000003.log")

	for _, f := range []string{cacheFile1, cacheFile2, shaderFile, localStorageFile} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, make([]byte, 1024), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	before := DirSizeBytes(webviewDir)
	if before != 4096 {
		t.Fatalf("expected initial size 4096, got %d", before)
	}

	res := CleanWebViewCache(webviewDir)
	if res.FreedBytes != 3072 || res.RemainingLocked != 0 {
		t.Fatalf("expected FreedBytes=3072 RemainingLocked=0, got %+v", res)
	}

	// File cache đã bị xóa, còn Local Storage vẫn được giữ nguyên.
	for _, f := range []string{cacheFile1, cacheFile2, shaderFile} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("expected cache file %s removed", f)
		}
	}
	if _, err := os.Stat(localStorageFile); err != nil {
		t.Errorf("expected Local Storage preserved, got err=%v", err)
	}
}

func TestPurgeWebViewDirClearsAllContentsKeepsRoot(t *testing.T) {
	webviewDir := filepath.Join(t.TempDir(), "webview")
	f1 := filepath.Join(webviewDir, "EBWebView", "Default", "Cache", "a.bin")
	f2 := filepath.Join(webviewDir, "EBWebView", "Default", "Preferences")
	for _, f := range []string{f1, f2} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, make([]byte, 2048), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	res := PurgeWebViewDir(webviewDir)
	if res.FreedBytes != 4096 || res.RemainingLocked != 0 {
		t.Fatalf("expected FreedBytes=4096 RemainingLocked=0, got %+v", res)
	}
	if DirSizeBytes(webviewDir) != 0 {
		t.Fatalf("expected 0 bytes remaining in webviewDir")
	}
	if info, err := os.Stat(webviewDir); err != nil || !info.IsDir() {
		t.Fatalf("expected root webviewDir itself to remain")
	}
}
