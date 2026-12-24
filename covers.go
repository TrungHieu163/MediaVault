package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mediavault/internal/covers"
)

const (
	coversURLPrefix = "/covers/"
	maxCoverBytes   = 10 * 1024 * 1024 // Giới hạn ảnh bìa tối đa 10 MB
)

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

// saveBase64Cover giải mã ảnh data URL (dán từ clipboard hoặc chọn file), kiểm tra đúng định dạng ảnh
// rồi lưu vào data/covers/<workUUID>_<suffix>.<ext>, trả về tên file để lưu vào DB.
func saveBase64Cover(coversDir, workUUID, suffix, dataURL string) (string, error) {
	dataURL = strings.TrimSpace(dataURL)
	if dataURL == "" {
		return "", nil
	}

	// Tách phần header "data:image/...;base64," nếu có.
	payload := dataURL
	if idx := strings.Index(dataURL, ","); idx >= 0 {
		header := strings.ToLower(dataURL[:idx])
		if !strings.Contains(header, ";base64") {
			return "", fmt.Errorf("dữ liệu ảnh bìa không đúng định dạng base64")
		}
		payload = dataURL[idx+1:]
	}

	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("không thể giải mã ảnh bìa: %w", err)
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("ảnh bìa bị rỗng")
	}
	if len(raw) > maxCoverBytes {
		return "", fmt.Errorf("ảnh bìa vượt quá giới hạn 10 MB")
	}

	// Xác thực định dạng thật từ nội dung byte thay vì tin phần mở rộng do client gửi.
	mime := http.DetectContentType(raw)
	ext, ok := extensionForImageMIME(mime)
	if !ok {
		return "", fmt.Errorf("chỉ hỗ trợ ảnh PNG, JPEG, WebP hoặc GIF (nhận được: %s)", mime)
	}

	// Thu nhỏ cạnh dài tối đa 600px, nén JPEG chất lượng 85 (chỉ dùng nếu nhỏ hơn file gốc; GIF giữ nguyên).
	raw, ext, _ = covers.OptimizeImage(raw, ext)

	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		return "", fmt.Errorf("không thể tạo thư mục ảnh bìa: %w", err)
	}

	filename := fmt.Sprintf("%s_%s%s", workUUID, suffix, ext)
	dest := filepath.Join(coversDir, filename)
	if err := os.WriteFile(dest, raw, 0o644); err != nil {
		return "", fmt.Errorf("không thể lưu file ảnh bìa: %w", err)
	}
	return filename, nil
}

func extensionForImageMIME(mime string) (string, bool) {
	switch mime {
	case "image/png":
		return ".png", true
	case "image/jpeg":
		return ".jpg", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	default:
		return "", false
	}
}

// removeCoverFiles xóa an toàn các file ảnh bìa nằm ngay trong data/covers/ (bỏ qua nếu không tồn tại).
func removeCoverFiles(coversDir string, filenames []string) {
	for _, raw := range filenames {
		name := strings.TrimSpace(raw)
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			continue
		}
		_ = os.Remove(filepath.Join(coversDir, name))
	}
}
