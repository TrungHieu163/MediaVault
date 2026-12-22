package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCoversHandlerServesOnlyInsideCoversDir(t *testing.T) {
	root := t.TempDir()
	coversDir := filepath.Join(root, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// File hợp lệ bên trong covers/
	if err := os.WriteFile(filepath.Join(coversDir, "sample.txt"), []byte("cover-ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	// File nhạy cảm bên ngoài covers/ (ví dụ config.json ở thư mục cha)
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"secret":"no"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newCoversHandler(coversDir)

	// 1. Yêu cầu hợp lệ phải trả 200.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/covers/sample.txt", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "cover-ok" {
		t.Fatalf("valid cover: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// 2. Đường dẫn thoát ra ngoài (path traversal) phải bị chặn (404).
	blockedPaths := []string{
		"/covers/../config.json",
		"/covers/..%2Fconfig.json",
		"/covers/..\\config.json",
		"/covers/sub/file.jpg",
		"/covers/",
		"/other/sample.txt",
	}
	for _, p := range blockedPaths {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, p, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("path %q: status=%d, want 404", p, rec.Code)
		}
	}
}
