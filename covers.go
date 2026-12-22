package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const coversURLPrefix = "/covers/"

// newCoversHandler tạo HTTP handler chỉ phục vụ ảnh bìa nằm bên trong data/covers/.
// Chặn tuyệt đối các đường dẫn thoát ra ngoài thư mục này (path traversal).
func newCoversHandler(coversDir string) http.Handler {
	absCoversDir, _ := filepath.Abs(coversDir)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, coversURLPrefix) {
			http.NotFound(w, r)
			return
		}

		// Chỉ cho phép tên file phẳng ngay trong data/covers/, không chứa dấu ngăn thư mục.
		name := strings.TrimPrefix(r.URL.Path, coversURLPrefix)
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			http.NotFound(w, r)
			return
		}

		target, err := filepath.Abs(filepath.Join(absCoversDir, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}

		// Kiểm tra lại lần hai để chắc chắn file đích vẫn nằm gọn trong data/covers/.
		rel, err := filepath.Rel(absCoversDir, target)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			http.NotFound(w, r)
			return
		}

		info, err := os.Stat(target)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, target)
	})
}
