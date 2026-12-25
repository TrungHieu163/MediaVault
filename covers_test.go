package main

import (
	"encoding/base64"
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

func TestSaveBase64CoverValidAndRejected(t *testing.T) {
	coversDir := filepath.Join(t.TempDir(), "covers")

	// Ảnh PNG 1x1 hợp lệ.
	png1x1 := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	name, err := saveBase64Cover(coversDir, "work-123", "user", png1x1)
	if err != nil {
		t.Fatalf("saveBase64Cover valid PNG failed: %v", err)
	}
	if name != "work-123_user.png" {
		t.Fatalf("filename = %q, want work-123_user.png", name)
	}
	if _, err := os.Stat(filepath.Join(coversDir, name)); err != nil {
		t.Fatalf("saved cover file missing: %v", err)
	}

	// Dữ liệu văn bản giả danh ảnh phải bị từ chối.
	fake := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<html>not an image</html>"))
	if _, err := saveBase64Cover(coversDir, "work-456", "user", fake); err == nil {
		t.Fatalf("expected non-image payload to be rejected")
	}

	// Ảnh PNG bị cắt cụt (header PNG nhưng thân hỏng / polyglot) phải bị từ chối.
	corruptPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00})
	if _, err := saveBase64Cover(coversDir, "work-456", "user", corruptPNG); err == nil {
		t.Fatalf("expected corrupt PNG payload to be rejected")
	}

	// Path traversal trong workUUID hoặc suffix phải bị chặn tuyệt đối.
	for _, bad := range []string{"", ".", "..", "../evil", `..\evil`, "a/b", `a\b`, "c:evil"} {
		if _, err := saveBase64Cover(coversDir, bad, "user", png1x1); err == nil {
			t.Errorf("expected invalid workUUID %q rejected", bad)
		}
		if _, err := saveBase64Cover(coversDir, "work-123", bad, png1x1); err == nil {
			t.Errorf("expected invalid suffix %q rejected", bad)
		}
	}
}
