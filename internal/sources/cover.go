package sources

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mediavault/internal/covers"
)

const maxRemoteCoverBytes = 10 * 1024 * 1024 // Giới hạn ảnh bìa tải về tối đa 10 MB

// DownloadCover tải ảnh bìa từ URL http/https về thư mục data/covers/ để hiển thị offline 100%.
func DownloadCover(ctx context.Context, client *http.Client, rawURL, coversDir, workUUID, suffix string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", nil
	}

	u, err := url.Parse(trimmed)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("URL ảnh bìa không hợp lệ")
	}

	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "MediaVault/0.1 (Personal Desktop App)")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("không tải được ảnh bìa: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("tải ảnh bìa thất bại (HTTP %d)", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteCoverBytes+1))
	if err != nil {
		return "", fmt.Errorf("lỗi đọc dữ liệu ảnh bìa: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("ảnh bìa tải về bị rỗng")
	}
	if len(data) > maxRemoteCoverBytes {
		return "", fmt.Errorf("ảnh bìa vượt quá giới hạn 10 MB")
	}

	ext, ok := imageExtFromMIME(http.DetectContentType(data))
	if !ok {
		return "", fmt.Errorf("định dạng ảnh bìa không được hỗ trợ")
	}

	// Thu nhỏ cạnh dài tối đa 600px, nén JPEG chất lượng 85 (chỉ dùng nếu nhỏ hơn file gốc; GIF giữ nguyên).
	data, ext, _ = covers.OptimizeImage(data, ext)

	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		return "", fmt.Errorf("không tạo được thư mục ảnh bìa: %w", err)
	}

	filename := fmt.Sprintf("%s_%s%s", workUUID, suffix, ext)
	if err := os.WriteFile(filepath.Join(coversDir, filename), data, 0o644); err != nil {
		return "", fmt.Errorf("không lưu được ảnh bìa cục bộ: %w", err)
	}
	return filename, nil
}

func imageExtFromMIME(mime string) (string, bool) {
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
