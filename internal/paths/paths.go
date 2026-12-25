package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AppPaths chứa toàn bộ đường dẫn portable tính theo vị trí file .exe.
type AppPaths struct {
	BaseDir    string `json:"baseDir"`
	DataDir    string `json:"dataDir"`
	DBPath     string `json:"dbPath"`
	ConfigPath string `json:"configPath"`
	CoversDir  string `json:"coversDir"`
	WebviewDir string `json:"webviewDir"`
	BackupsDir string `json:"backupsDir"`
}

// Resolve tính đường dẫn thư mục data/ nằm cạnh file chạy .exe.
// Khi chạy phát triển từ thư mục tạm (go run / go test), tự rơi về thư mục làm việc hiện tại.
func Resolve() (AppPaths, error) {
	if customData := strings.TrimSpace(os.Getenv("MEDIAVAULT_DATA_DIR")); customData != "" {
		absData, err := filepath.Abs(customData)
		if err != nil {
			return AppPaths{}, fmt.Errorf("không xác định được đường dẫn data tùy chọn: %w", err)
		}
		return fromDataDir(filepath.Dir(absData), absData), nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return AppPaths{}, fmt.Errorf("không xác định được vị trí file chạy: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	baseDir := filepath.Dir(exePath)

	// Nếu file chạy nằm trong thư mục tạm của Windows (thường gặp khi go run / go test),
	// dùng thư mục làm việc hiện tại để dữ liệu thử nằm gọn trong dự án.
	if isInsideDir(baseDir, os.TempDir()) {
		cwd, err := os.Getwd()
		if err != nil {
			return AppPaths{}, fmt.Errorf("không xác định được thư mục làm việc: %w", err)
		}
		baseDir = cwd
	}

	return FromBaseDir(baseDir), nil
}

// FromBaseDir dựng toàn bộ cấu trúc data/ từ thư mục gốc cho trước (tiện cho unit test).
func FromBaseDir(baseDir string) AppPaths {
	cleanBase := filepath.Clean(baseDir)
	dataDir := filepath.Join(cleanBase, "data")
	return fromDataDir(cleanBase, dataDir)
}

func fromDataDir(baseDir, dataDir string) AppPaths {
	cleanData := filepath.Clean(dataDir)
	return AppPaths{
		BaseDir:    filepath.Clean(baseDir),
		DataDir:    cleanData,
		DBPath:     filepath.Join(cleanData, "library.db"),
		ConfigPath: filepath.Join(cleanData, "config.json"),
		CoversDir:  filepath.Join(cleanData, "covers"),
		WebviewDir: filepath.Join(cleanData, "webview"),
		BackupsDir: filepath.Join(cleanData, "backups"),
	}
}

// EnsureAndCheckWritable tạo đủ các thư mục con trong data/ và thử ghi file nhỏ
// để báo lỗi rõ ràng nếu app đang nằm ở nơi bị khóa quyền ghi (vd: C:\Program Files).
func (p AppPaths) EnsureAndCheckWritable() error {
	dirs := []string{
		p.DataDir,
		p.CoversDir,
		p.WebviewDir,
		p.BackupsDir,
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("không thể tạo thư mục %s (hãy chuyển MediaVault sang thư mục có quyền ghi, không đặt trong Program Files): %w", dir, err)
		}
	}

	// Thử tạo và xóa một file tạm trong data/ để kiểm tra chắc chắn quyền ghi.
	probe, err := os.CreateTemp(p.DataDir, ".write-check-*")
	if err != nil {
		return fmt.Errorf("không có quyền ghi vào thư mục %s (hãy chuyển MediaVault sang thư mục khác có quyền ghi): %w", p.DataDir, err)
	}
	probeName := probe.Name()
	_ = probe.Close()
	if err := os.Remove(probeName); err != nil {
		return fmt.Errorf("không thể dọn file kiểm tra quyền ghi trong %s: %w", p.DataDir, err)
	}
	return nil
}

func isInsideDir(path, parent string) bool {
	if parent == "" {
		return false
	}
	absPath, err1 := filepath.Abs(path)
	absParent, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absParent); err == nil {
		absParent = resolved
	}
	if runtime.GOOS == "windows" {
		absPath = strings.ToLower(absPath)
		absParent = strings.ToLower(absParent)
	}
	rel, err := filepath.Rel(absParent, absPath)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}
