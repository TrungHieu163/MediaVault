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
	// AutoBackupMaxKeep là số bản tự sao lưu hằng ngày tối đa được giữ lại (5 ngày gần nhất).
	AutoBackupMaxKeep = 5
	autoBackupPrefix  = "MediaVault-auto-"
)

// AutoBackupResult mô tả kết quả một lần kiểm tra/thực hiện tự sao lưu khi đóng app.
type AutoBackupResult struct {
	Created       bool
	FilePath      string
	DayKey        string // YYYY-MM-DD (giờ cục bộ)
	SavedAt       string // RFC3339 UTC
	SkippedReason string // "" | "empty_library"
}

// RunDailyAutoBackup thực hiện sao lưu ZIP mỗi lần đóng app vào targetDir, ghi đè an toàn file của ngày hôm nay
// (MediaVault-auto-YYYYMMDD.zip) và chỉ giữ tối đa maxKeep file (5 ngày gần nhất).
// Nếu ghi file mới thất bại, file cũ của ngày hôm nay vẫn còn nguyên vì ExportZIP ghi file tạm rồi thay thế nguyên tử.
// Chỉ dọn các file MediaVault-auto-*.zip, không bao giờ xóa file khác trong thư mục.
func RunDailyAutoBackup(
	store *db.Store,
	coversDir string,
	targetDir string,
	appVersion string,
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

	exp, err := ExportZIP(store, coversDir, destPath, appVersion)
	if err != nil {
		return AutoBackupResult{}, err
	}

	if err := PruneAutoBackups(targetDir, maxKeep); err != nil {
		return AutoBackupResult{
			Created:  true,
			FilePath: destPath,
			DayKey:   dayKey,
			SavedAt:  exp.CreatedAt,
		}, err
	}

	return AutoBackupResult{
		Created:  true,
		FilePath: destPath,
		DayKey:   dayKey,
		SavedAt:  exp.CreatedAt,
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

	// Sắp xếp mới nhất lên đầu (so sánh tên không phân biệt hoa/thường theo YYYYMMDD giảm dần, sau đó theo thời gian sửa file).
	sort.Slice(files, func(i, j int) bool {
		li := strings.ToLower(files[i].name)
		lj := strings.ToLower(files[j].name)
		if li != lj {
			return li > lj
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
