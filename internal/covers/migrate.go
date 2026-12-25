package covers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/paths"
)

// orphanGracePeriod bảo vệ các ảnh mới được thêm trong lúc (hoặc ngay trước khi) chạy tối ưu
// khỏi bị dọn nhầm như file mồ côi.
const orphanGracePeriod = 2 * time.Minute

// OptimizeSummary tóm tắt kết quả một lần nén toàn bộ ảnh bìa đang có trong thư viện.
type OptimizeSummary struct {
	BackupPath     string
	TotalChecked   int
	Optimized      int
	Skipped        int
	Errors         int
	RemovedOrphans int
	BytesSaved     int64
}

// OptimizeExistingLibrary nén toàn bộ ảnh bìa hiện có trong data/covers/ một lần duy nhất:
//  1. Sao lưu ZIP an toàn trước (pre-optimize-*.zip). Nếu sao lưu lỗi -> dừng ngay, không nén ảnh nào.
//  2. Nén từng ảnh được tham chiếu trong works.cover_file và work_sources.cover_file; lỗi ảnh nào giữ nguyên ảnh đó.
//  3. Cập nhật tên file mới (.jpg) trong SQLite (không đổi updated_at).
//  4. Xóa các file ảnh trong data/covers/ không còn được bất kỳ bản ghi nào tham chiếu.
func OptimizeExistingLibrary(store *db.Store, coversDir string, createBackup func() (string, error)) (OptimizeSummary, error) {
	if store == nil {
		return OptimizeSummary{}, fmt.Errorf("database chưa sẵn sàng")
	}

	// Kiểm tra nhanh xem có ảnh nào trong DB hoặc trong thư mục covers/ không.
	refList, err := listReferencedCoverFiles(store)
	if err != nil {
		return OptimizeSummary{}, err
	}
	diskFiles := listFlatCoverFiles(coversDir)
	if len(refList) == 0 && len(diskFiles) == 0 {
		return OptimizeSummary{}, nil
	}

	// Bắt buộc tạo bản sao lưu ZIP an toàn trước khi đụng vào bất kỳ file ảnh hay bản ghi DB nào.
	if createBackup == nil {
		return OptimizeSummary{}, fmt.Errorf("thiếu hàm tạo sao lưu an toàn trước khi tối ưu ảnh bìa")
	}
	backupPath, err := createBackup()
	if err != nil {
		return OptimizeSummary{}, err
	}

	startedAt := time.Now()
	summary := OptimizeSummary{
		BackupPath:   backupPath,
		TotalChecked: len(refList),
	}
	replacedOldNames := make(map[string]bool)

	for _, oldName := range refList {
		oldPath := filepath.Join(coversDir, oldName)
		raw, readErr := os.ReadFile(oldPath)
		if readErr != nil {
			// File bị thiếu hoặc không đọc được -> giữ nguyên tham chiếu, bỏ qua lỗi riêng ảnh này.
			summary.Errors++
			continue
		}

		origExt := filepath.Ext(oldName)
		optBytes, newExt, changed := OptimizeImage(raw, origExt)
		if !changed {
			summary.Skipped++
			continue
		}

		base := strings.TrimSuffix(oldName, origExt)
		newName := base + newExt
		sameTarget := strings.EqualFold(newName, oldName)
		if sameTarget {
			// Giữ đúng tên cũ nếu chỉ khác hoa/thường trên Windows (cùng 1 file vật lý).
			newName = oldName
		} else {
			// Nếu file đích đã tồn tại (khác tên gốc), sinh tên không trùng để tuyệt đối không ghi đè ảnh khác.
			newName = pickNonCollidingName(coversDir, base, newExt)
		}
		newPath := filepath.Join(coversDir, newName)

		if err := writeCoverAtomic(coversDir, newPath, optBytes); err != nil {
			// Lỗi ghi file -> giữ nguyên file cũ và tiếp tục các ảnh khác.
			summary.Errors++
			continue
		}

		if !sameTarget {
			if err := renameCoverRefInDB(store, oldName, newName); err != nil {
				// Cập nhật DB lỗi -> xóa file mới vừa ghi để giữ nguyên trạng thái cũ.
				_ = os.Remove(newPath)
				summary.Errors++
				continue
			}
			replacedOldNames[strings.ToLower(oldName)] = true
		}

		summary.Optimized++
		summary.BytesSaved += int64(len(raw) - len(optBytes))
	}

	// Dọn các file không còn được tham chiếu trong works.cover_file hoặc work_sources.cover_file
	// (bao gồm file .png/.webp cũ vừa đổi sang .jpg và các file mồ côi cũ).
	// Bỏ qua các file không nằm trong danh sách vừa thay thế mà có ModTime mới (tránh xóa nhầm ảnh vừa thêm).
	finalRefs, err := listReferencedCoverFiles(store)
	if err == nil {
		refSet := make(map[string]bool, len(finalRefs))
		for _, name := range finalRefs {
			refSet[strings.ToLower(name)] = true
		}
		orphanCutoff := startedAt.Add(-orphanGracePeriod)
		for _, diskName := range listFlatCoverFiles(coversDir) {
			low := strings.ToLower(diskName)
			if refSet[low] {
				continue
			}
			diskPath := filepath.Join(coversDir, diskName)
			if !replacedOldNames[low] {
				if info, statErr := os.Stat(diskPath); statErr == nil {
					if info.ModTime().After(orphanCutoff) {
						continue
					}
				}
			}
			if rmErr := os.Remove(diskPath); rmErr == nil {
				summary.RemovedOrphans++
			}
		}
	}

	return summary, nil
}

func pickNonCollidingName(coversDir, base, ext string) string {
	candidate := base + ext
	if _, err := os.Stat(filepath.Join(coversDir, candidate)); os.IsNotExist(err) {
		return candidate
	}
	for i := 1; i <= 10000; i++ {
		cand := fmt.Sprintf("%s_opt_%d%s", base, i, ext)
		if _, err := os.Stat(filepath.Join(coversDir, cand)); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s_opt_%d%s", base, time.Now().UnixNano(), ext)
}

func listReferencedCoverFiles(store *db.Store) ([]string, error) {
	rows, err := store.DB().Query(`
		SELECT cover_file FROM works WHERE COALESCE(cover_file, '') != ''
		UNION
		SELECT cover_file FROM work_sources WHERE COALESCE(cover_file, '') != ''
	`)
	if err != nil {
		return nil, fmt.Errorf("không đọc được danh sách ảnh bìa từ database: %w", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		clean := filepath.Base(strings.TrimSpace(name))
		if clean == "" || clean == "." || clean == string(filepath.Separator) {
			continue
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, rows.Err()
}

func listFlatCoverFiles(coversDir string) []string {
	entries, err := os.ReadDir(coversDir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".mv-cover-") && strings.HasSuffix(name, ".tmp") {
			continue
		}
		out = append(out, name)
	}
	return out
}

func renameCoverRefInDB(store *db.Store, oldName, newName string) error {
	tx, err := store.DB().Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.Exec(`UPDATE works SET cover_file = ? WHERE cover_file = ?`, newName, oldName); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE work_sources SET cover_file = ? WHERE cover_file = ?`, newName, oldName); err != nil {
		return err
	}
	return tx.Commit()
}

func writeCoverAtomic(dir, destPath string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mv-cover-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := paths.ReplaceFileAtomic(tmpPath, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
