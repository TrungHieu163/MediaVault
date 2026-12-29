package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mediavault/internal/paths"
)

// Config lưu cài đặt riêng từng máy trong data/config.json (không đưa vào sao lưu ZIP hay Git).
type Config struct {
	RawgAPIKey        string `json:"rawg_api_key"`
	Theme             string `json:"theme,omitempty"`               // "dark" | "light"
	Accent            string `json:"accent,omitempty"`              // "blue" | "orange" | "#RRGGBB"
	UIFont            string `json:"ui_font,omitempty"`             // "be_vietnam_pro" | "segoe_ui" | "custom:<FontName>"
	AutoBackupEnabled bool   `json:"auto_backup_enabled"`            // tự sao lưu ZIP mỗi lần đóng app (ghi đè file ngày hôm nay)
	AutoBackupDir     string `json:"auto_backup_dir,omitempty"`      // rỗng = mặc định data/backups/
	LastAutoBackupDay     string `json:"last_auto_backup_day,omitempty"`      // YYYY-MM-DD (tương thích bản cũ)
	LastAutoBackupAt      string `json:"last_auto_backup_at,omitempty"`       // RFC3339 UTC của lần tự sao lưu gần nhất
	LastAutoBackupError   string `json:"last_auto_backup_error,omitempty"`    // thông báo lỗi của lần tự sao lưu gần nhất (nếu thất bại)
	LastAutoBackupErrorAt string `json:"last_auto_backup_error_at,omitempty"` // RFC3339 UTC của lần tự sao lưu lỗi gần nhất
	CoversOptimized       bool   `json:"covers_optimized,omitempty"`          // đã tự nén ảnh bìa cũ 1 lần khi mở app
	ShadowedCoversCleaned bool   `json:"shadowed_covers_cleaned,omitempty"`   // đã dọn 1 lần các file ảnh nguồn cũ bị ảnh riêng che (có sao lưu ZIP trước)
	ClearWebViewOnStart   bool   `json:"clear_webview_on_start,omitempty"`    // xóa sạch thư mục data/webview/ khi đóng hoặc lần mở app tiếp theo
}

// NormalizeAccent chuẩn hóa giá trị màu nhấn ("blue", "orange", hoặc mã hex "#RRGGBB").
func NormalizeAccent(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	if low == "blue" || low == "orange" {
		return low, true
	}
	if len(s) == 7 && s[0] == '#' {
		for i := 1; i < 7; i++ {
			c := s[i]
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return "", false
			}
		}
		return strings.ToUpper(s), true
	}
	return "", false
}

// DefaultUIFont là font giao diện mặc định (đóng gói cục bộ trong app).
const DefaultUIFont = "be_vietnam_pro"

// NormalizeUIFont chuẩn hóa và kiểm tra an toàn giá trị cài đặt font giao diện:
// - "" hoặc "be_vietnam_pro" -> "be_vietnam_pro"
// - "segoe_ui" -> "segoe_ui"
// - "custom:<Tên font>" -> kiểm tra không chứa ký tự gây lỗi/tiêm CSS và tối đa 80 ký tự.
func NormalizeUIFont(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultUIFont, true
	}
	low := strings.ToLower(s)
	if low == "be_vietnam_pro" || low == "segoe_ui" {
		return low, true
	}
	if strings.HasPrefix(low, "custom:") {
		name := strings.TrimSpace(s[len("custom:"):])
		if name == "" || len([]rune(name)) > 80 {
			return "", false
		}
		if strings.ContainsAny(name, "\"';{}\\\r\n\t()<>/") || strings.Contains(name, "/*") || strings.Contains(name, "*/") {
			return "", false
		}
		return "custom:" + name, true
	}
	return "", false
}

// Default trả về cấu hình mặc định khi máy chưa có file data/config.json.
func Default() Config {
	return Config{
		Theme:             "dark",
		Accent:            "blue",
		UIFont:            DefaultUIFont,
		AutoBackupEnabled: true,
	}
}

// Load đọc data/config.json; nếu file chưa tồn tại thì trả cấu hình mặc định không báo lỗi.
func Load(path string) (Config, error) {
	cfg := Default()

	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("không đọc được file cấu hình %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return cfg, nil
	}

	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Default(), fmt.Errorf("file cấu hình data/config.json không đúng định dạng JSON: %w", err)
	}
	cfg.RawgAPIKey = strings.TrimSpace(cfg.RawgAPIKey)
	cfg.AutoBackupDir = strings.TrimSpace(cfg.AutoBackupDir)
	cfg.LastAutoBackupDay = strings.TrimSpace(cfg.LastAutoBackupDay)
	cfg.LastAutoBackupAt = strings.TrimSpace(cfg.LastAutoBackupAt)
	cfg.LastAutoBackupError = strings.TrimSpace(cfg.LastAutoBackupError)
	cfg.LastAutoBackupErrorAt = strings.TrimSpace(cfg.LastAutoBackupErrorAt)
	if cfg.Theme == "" {
		cfg.Theme = "dark"
	}
	if cfg.Accent == "" {
		cfg.Accent = "blue"
	}
	if normFont, ok := NormalizeUIFont(cfg.UIFont); ok {
		cfg.UIFont = normFont
	} else {
		cfg.UIFont = DefaultUIFont
	}
	return cfg, nil
}

// Save ghi cấu hình xuống data/config.json theo kiểu ghi file tạm rồi đổi tên để tránh hỏng file.
func Save(path string, cfg Config) error {
	cfg.RawgAPIKey = strings.TrimSpace(cfg.RawgAPIKey)
	cfg.AutoBackupDir = strings.TrimSpace(cfg.AutoBackupDir)
	cfg.LastAutoBackupDay = strings.TrimSpace(cfg.LastAutoBackupDay)
	cfg.LastAutoBackupAt = strings.TrimSpace(cfg.LastAutoBackupAt)
	cfg.LastAutoBackupError = strings.TrimSpace(cfg.LastAutoBackupError)
	cfg.LastAutoBackupErrorAt = strings.TrimSpace(cfg.LastAutoBackupErrorAt)
	if cfg.Theme == "" {
		cfg.Theme = "dark"
	}
	if cfg.Accent == "" {
		cfg.Accent = "blue"
	}
	if normFont, ok := NormalizeUIFont(cfg.UIFont); ok {
		cfg.UIFont = normFont
	} else {
		cfg.UIFont = DefaultUIFont
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("không tạo được thư mục cấu hình: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("không tạo được JSON cấu hình: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("không tạo được file cấu hình tạm: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("không ghi được file cấu hình: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("không đồng bộ được file cấu hình xuống đĩa: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("không đóng được file cấu hình tạm: %w", err)
	}

	// Thay thế nguyên tử config.json bằng MoveFileExW (không bao giờ xóa đích trước khi đổi tên).
	if err := paths.ReplaceFileAtomic(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("không lưu được file cấu hình: %w", err)
	}
	return nil
}
