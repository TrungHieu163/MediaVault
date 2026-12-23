package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mediavault/internal/db"
)

const (
	// AutoBackupMaxKeep là số bản tự sao lưu hằng ngày tối đa được giữ lại.
	AutoBackupMaxKeep = 10
	autoBackupPrefix  = "MediaVault-auto-"
)

// AutoBackupResult mô tả kết quả một lần kiểm tra/thực hiện tự sao lưu khi đóng app.
type AutoBackupResult struct {
	Created       bool
	FilePath      string
	DayKey        string // YYYY-MM-DD (giờ cục bộ)
	SkippedReason string // "" | "empty_library" | "already_backed_up_today"
}

// RunDailyAutoBackup thực hiện sao lưu ZIP tối đa 1 lần/ngày vào targetDir và chỉ giữ tối đa maxKeep bản mới nhất.
// Chỉ dọn các file do chính tính năng tự sao lưu tạo (MediaVault-auto-*.zip), không bao giờ xóa file khác trong thư mục.
func RunDailyAutoBackup(
	store *db.Store,
	coversDir string,
	targetDir string,
	appVersion string,
	lastBackupDay string,
	now time.Time,
	maxKeep int,
) (AutoBackupResult, error) {
	if store == nil {
		return AutoBackupResult{}, fmt.Errorf("database chưa sẵn sàng")
	}
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return AutoBackupResult{}, fmt.Errorf("chưa có thư mục tự sao lưu")
	}
	if maxKeep <= 0 {
		maxKeep = AutoBackupMaxKeep
	}

	dayKey := now.Format("2006-01-02")
	fileName := fmt.Sprintf("%s%s.zip", autoBackupPrefix, now.Format("20060102"))
	destPath := filepath.Join(targetDir, fileName)

	// Bỏ qua nếu hôm nay đã tự sao lưu rồi (theo config hoặc file ngày hôm nay đã có sẵn trong thư mục đích).
	if strings.TrimSpace(lastBackupDay) == dayKey {
		return AutoBackupResult{
			Created:       false,
			FilePath:      destPath,
			DayKey:        dayKey,
			SkippedReason: "already_backed_up_today",
		}, nil
	}
	if fileExists(destPath) {
		return AutoBackupResult{
			Created:       false,
			FilePath:      destPath,
			DayKey:        dayKey,
			SkippedReason: "already_backed_up_today",
		}, nil
	}

	// Không tạo bản tự sao lưu trống khi thư viện chưa có tác phẩm nào.
	workCount, err := store.WorkCount()
	if err != nil {
		return AutoBackupResult{}, err
	}
	if workCount == 0 {
		return AutoBackupResult{
			Created:       false,
			DayKey:        dayKey,
			SkippedReason: "empty_library",
		}, nil
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return AutoBackupResult{}, fmt.Errorf("không tạo được thư mục tự sao lưu %s: %w", targetDir, err)
	}

	if _, err := ExportZIP(store, coversDir, destPath, appVersion); err != nil {
		return AutoBackupResult{}, err
	}

	if err := PruneAutoBackups(targetDir, maxKeep); err != nil {
		return AutoBackupResult{
			Created:  true,
			FilePath: destPath,
			DayKey:   dayKey,
		}, err
	}

	return AutoBackupResult{
		Created:  true,
		FilePath: destPath,
		DayKey:   dayKey,
	}, nil
}

// PruneAutoBackups chỉ giữ lại tối đa maxKeep file MediaVault-auto-*.zip mới nhất trong dir,
// không đụng tới bất kỳ file sao lưu tay hay file khác nào trong cùng thư mục.
func PruneAutoBackups(dir string, maxKeep int) error {
	if maxKeep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	type autoFile struct {
		name    string
		path    string
		modTime time.Time
	}

	prefixLower := strings.ToLower(autoBackupPrefix)
	var files []autoFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if !strings.HasPrefix(lower, prefixLower) || !strings.HasSuffix(lower, ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, autoFile{
			name:    e.Name(),
			path:    filepath.Join(dir, e.Name()),
			modTime: info.ModTime(),
		})
	}

	if len(files) <= maxKeep {
		return nil
	}

	// Sắp xếp mới nhất lên đầu (theo tên YYYYMMDD giảm dần, sau đó theo thời gian sửa file).
	sort.Slice(files, func(i, j int) bool {
		if files[i].name != files[j].name {
			return files[i].name > files[j].name
		}
		return files[i].modTime.After(files[j].modTime)
	})

	for _, old := range files[maxKeep:] {
		if err := os.Remove(old.path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("không thể dọn bản tự sao lưu cũ %s: %w", old.name, err)
		}
	}
	return nil
}

// CheckDirWritable kiểm tra thư mục tự sao lưu có thể tạo và ghi file được hay không.
func CheckDirWritable(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("không thể truy cập hoặc tạo thư mục %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".mv-write-test-*")
	if err != nil {
		return fmt.Errorf("không có quyền ghi vào thư mục %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(tmpPath)
	return nil
}
