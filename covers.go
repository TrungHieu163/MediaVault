package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mediavault/internal/covers"
	"mediavault/internal/paths"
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

	cleanUUID, err := validateFlatSegment("workUUID", workUUID)
	if err != nil {
		return "", err
	}
	cleanSuffix, err := validateFlatSegment("suffix", suffix)
	if err != nil {
		return "", err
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

	// Kiểm tra kích thước pixel (chống decompression bomb) và xác nhận giải mã được ảnh hợp lệ.
	if _, err := covers.ValidateAndDecodeImage(raw); err != nil {
		return "", fmt.Errorf("ảnh bìa không hợp lệ: %w", err)
	}

	// Thu nhỏ cạnh dài tối đa 600px, nén JPEG chất lượng 85 (chỉ dùng nếu nhỏ hơn file gốc; GIF giữ nguyên).
	raw, ext, _ = covers.OptimizeImage(raw, ext)

	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		return "", fmt.Errorf("không thể tạo thư mục ảnh bìa: %w", err)
	}

	filename := fmt.Sprintf("%s_%s%s", cleanUUID, cleanSuffix, ext)
	if filepath.Base(filename) != filename || strings.ContainsAny(filename, `/\`) {
		return "", fmt.Errorf("tên file ảnh bìa không hợp lệ")
	}
	absCoversDir, err := filepath.Abs(coversDir)
	if err != nil {
		return "", fmt.Errorf("không xác định được thư mục ảnh bìa: %w", err)
	}
	dest, err := filepath.Abs(filepath.Join(absCoversDir, filename))
	if err != nil {
		return "", fmt.Errorf("không xác định được đường dẫn ảnh bìa: %w", err)
	}
	rel, err := filepath.Rel(absCoversDir, dest)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", fmt.Errorf("đường dẫn ảnh bìa nằm ngoài thư mục covers")
	}

	tmp, err := os.CreateTemp(absCoversDir, ".mv-usercover-*.tmp")
	if err != nil {
		return "", fmt.Errorf("không thể tạo file tạm cho ảnh bìa: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("không thể lưu file ảnh bìa: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("không thể đồng bộ file ảnh bìa: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("không thể đóng file ảnh bìa tạm: %w", err)
	}
	if err := paths.ReplaceFileAtomic(tmpPath, dest); err != nil {
		return "", fmt.Errorf("không thể lưu file ảnh bìa: %w", err)
	}
	cleanup = false
	return filename, nil
}

func validateFlatSegment(label, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || s == ".." ||
		strings.Contains(s, "..") ||
		strings.ContainsAny(s, `/\:`) ||
		strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("%s không hợp lệ cho tên file ảnh bìa", label)
	}
	return s, nil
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
