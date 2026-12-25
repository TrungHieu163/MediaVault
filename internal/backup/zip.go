package backup

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"mediavault/internal/db"
)

const (
	// CurrentFormatVersion là phiên bản định dạng file sao lưu ZIP hiện tại.
	CurrentFormatVersion = 1

	maxManifestBytes     = 1 * 1024 * 1024        // 1 MB
	maxDBBytes           = 512 * 1024 * 1024      // 512 MB
	maxCoverBytes        = 20 * 1024 * 1024       // 20 MB mỗi ảnh bìa
	maxCoverEntries      = 20000                  // Tối đa 20.000 file ảnh bìa trong 1 ZIP
	maxTotalZipEntries   = maxCoverEntries + 64   // Giới hạn tổng số entry trong ZIP
	maxTotalExtractBytes = 2 * 1024 * 1024 * 1024 // Tổng dung lượng giải nén tối đa 2 GB
)

// Manifest lưu thông tin phiên bản định dạng bên trong manifest.json của file ZIP.
type Manifest struct {
	FormatVersion int    `json:"format_version"`
	SchemaVersion int    `json:"schema_version"`
	AppVersion    string `json:"app_version"`
	CreatedAt     string `json:"created_at"`
	WorkCount     int    `json:"work_count"`
	CoverCount    int    `json:"cover_count"`
}

// ExportResult tóm tắt kết quả sau khi xuất file sao lưu ZIP.
type ExportResult struct {
	FilePath   string `json:"filePath"`
	WorkCount  int    `json:"workCount"`
	CoverCount int    `json:"coverCount"`
	SizeBytes  int64  `json:"sizeBytes"`
	CreatedAt  string `json:"createdAt"`
}

// ZIPSummary là thông tin xem trước của file ZIP để người dùng xác nhận trước khi khôi phục.
type ZIPSummary struct {
	FilePath      string `json:"filePath"`
	FileName      string `json:"fileName"`
	FormatVersion int    `json:"formatVersion"`
	SchemaVersion int    `json:"schemaVersion"`
	AppVersion    string `json:"appVersion"`
	CreatedAt     string `json:"createdAt"`
	WorkCount     int    `json:"workCount"`
	CoverCount    int    `json:"coverCount"`
	SizeBytes     int64  `json:"sizeBytes"`
}

// RestoreResult tóm tắt kết quả sau khi khôi phục ghi đè thành công.
type RestoreResult struct {
	WorkCount        int    `json:"workCount"`
	CoverCount       int    `json:"coverCount"`
	SafetyBackupPath string `json:"safetyBackupPath"`
}

// ExportZIP chụp library.db bằng VACUUM INTO và đóng gói cùng toàn bộ ảnh bìa trong data/covers/
// và manifest.json thành 1 file ZIP. Tuyệt đối không đưa config.json (API key) vào file sao lưu.
func ExportZIP(store *db.Store, coversDir, destPath, appVersion string) (ExportResult, error) {
	if store == nil {
		return ExportResult{}, fmt.Errorf("database chưa sẵn sàng")
	}
	destPath = strings.TrimSpace(destPath)
	if destPath == "" {
		return ExportResult{}, fmt.Errorf("chưa chọn đường dẫn lưu file sao lưu")
	}

	schemaVer, err := store.SchemaVersion()
	if err != nil {
		return ExportResult{}, err
	}
	workCount, err := store.WorkCount()
	if err != nil {
		return ExportResult{}, err
	}

	// Chụp SQLite sạch ra thư mục tạm bằng VACUUM INTO (gồm đủ cả dữ liệu trong WAL).
	tmpDir, err := os.MkdirTemp("", "mediavault-export-*")
	if err != nil {
		return ExportResult{}, fmt.Errorf("không tạo được thư mục tạm để sao lưu: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	snapDBPath := filepath.Join(tmpDir, "library.db")
	if err := store.SnapshotTo(snapDBPath); err != nil {
		return ExportResult{}, err
	}

	// Thu thập danh sách ảnh bìa phẳng ngay trong data/covers/ (bỏ qua thư mục con và file ẩn).
	coverFiles, err := listFlatFiles(coversDir)
	if err != nil {
		return ExportResult{}, fmt.Errorf("không đọc được thư mục ảnh bìa: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return ExportResult{}, fmt.Errorf("không tạo được thư mục lưu file sao lưu: %w", err)
	}

	// Ghi ra file tạm cùng thư mục đích rồi đổi tên để tránh tạo file ZIP hỏng nếu bị ngắt giữa chừng.
	tmpZipFile, err := os.CreateTemp(filepath.Dir(destPath), ".mv-backup-*.zip.tmp")
	if err != nil {
		return ExportResult{}, fmt.Errorf("không tạo được file sao lưu tại %s: %w", destPath, err)
	}
	tmpZipPath := tmpZipFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpZipPath)
		}
	}()

	zw := zip.NewWriter(tmpZipFile)
	createdAt := time.Now().UTC().Format(time.RFC3339)

	manifest := Manifest{
		FormatVersion: CurrentFormatVersion,
		SchemaVersion: schemaVer,
		AppVersion:    appVersion,
		CreatedAt:     createdAt,
		WorkCount:     workCount,
		CoverCount:    len(coverFiles),
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		_ = tmpZipFile.Close()
		return ExportResult{}, err
	}
	manifestBytes = append(manifestBytes, '\n')

	if err := writeZipBytes(zw, "manifest.json", manifestBytes); err != nil {
		_ = zw.Close()
		_ = tmpZipFile.Close()
		return ExportResult{}, fmt.Errorf("không ghi được manifest.json vào ZIP: %w", err)
	}
	if err := writeZipFile(zw, "library.db", snapDBPath); err != nil {
		_ = zw.Close()
		_ = tmpZipFile.Close()
		return ExportResult{}, fmt.Errorf("không ghi được library.db vào ZIP: %w", err)
	}
	for _, name := range coverFiles {
		srcPath := filepath.Join(coversDir, name)
		if err := writeZipFile(zw, "covers/"+name, srcPath); err != nil {
			_ = zw.Close()
			_ = tmpZipFile.Close()
			return ExportResult{}, fmt.Errorf("không ghi được ảnh bìa %s vào ZIP: %w", name, err)
		}
	}

	if err := zw.Close(); err != nil {
		_ = tmpZipFile.Close()
		return ExportResult{}, fmt.Errorf("không hoàn tất được file ZIP: %w", err)
	}
	if err := tmpZipFile.Sync(); err != nil {
		_ = tmpZipFile.Close()
		return ExportResult{}, fmt.Errorf("không đồng bộ được dữ liệu file ZIP xuống đĩa: %w", err)
	}
	if err := tmpZipFile.Close(); err != nil {
		return ExportResult{}, fmt.Errorf("không đóng được file ZIP: %w", err)
	}

	if err := replaceFileAtomic(tmpZipPath, destPath); err != nil {
		return ExportResult{}, fmt.Errorf("không thể lưu file sao lưu tới %s: %w", destPath, err)
	}
	cleanupTmp = false

	var sizeBytes int64
	if info, err := os.Stat(destPath); err == nil {
		sizeBytes = info.Size()
	}

	return ExportResult{
		FilePath:   destPath,
		WorkCount:  workCount,
		CoverCount: len(coverFiles),
		SizeBytes:  sizeBytes,
		CreatedAt:  createdAt,
	}, nil
}

// InspectZIP kiểm tra cấu trúc, an toàn đường dẫn (chống Zip Slip), kiểm tra phiên bản
// và trả thông tin tóm tắt của file ZIP trước khi người dùng xác nhận khôi phục.
func InspectZIP(zipPath string) (ZIPSummary, error) {
	info, err := os.Stat(zipPath)
	if err != nil {
		return ZIPSummary{}, fmt.Errorf("không tìm thấy file sao lưu: %w", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return ZIPSummary{}, fmt.Errorf("file không phải định dạng ZIP hợp lệ: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxTotalZipEntries {
		return ZIPSummary{}, fmt.Errorf("file ZIP chứa quá nhiều mục (vượt giới hạn %d mục)", maxTotalZipEntries)
	}

	var manifestEntry *zip.File
	hasDB := false
	coverCount := 0

	for _, f := range zr.File {
		kind, _, err := classifySafeZipEntry(f.Name, f.FileInfo().IsDir())
		if err != nil {
			return ZIPSummary{}, err
		}
		switch kind {
		case entryManifest:
			if manifestEntry != nil {
				return ZIPSummary{}, fmt.Errorf("file ZIP chứa trùng lặp manifest.json")
			}
			manifestEntry = f
		case entryDB:
			if hasDB {
				return ZIPSummary{}, fmt.Errorf("file ZIP chứa trùng lặp library.db")
			}
			hasDB = true
		case entryCover:
			coverCount++
			if coverCount > maxCoverEntries {
				return ZIPSummary{}, fmt.Errorf("file ZIP chứa quá nhiều ảnh bìa (vượt giới hạn %d mục)", maxCoverEntries)
			}
		}
	}

	if manifestEntry == nil {
		return ZIPSummary{}, fmt.Errorf("file ZIP thiếu manifest.json (không phải bản sao lưu của MediaVault)")
	}
	if !hasDB {
		return ZIPSummary{}, fmt.Errorf("file ZIP thiếu library.db (bản sao lưu không đầy đủ)")
	}

	m, _, err := readManifestEntry(manifestEntry)
	if err != nil {
		return ZIPSummary{}, err
	}
	if err := validateManifestVersion(m); err != nil {
		return ZIPSummary{}, err
	}

	return ZIPSummary{
		FilePath:      zipPath,
		FileName:      filepath.Base(zipPath),
		FormatVersion: m.FormatVersion,
		SchemaVersion: m.SchemaVersion,
		AppVersion:    m.AppVersion,
		CreatedAt:     m.CreatedAt,
		WorkCount:     m.WorkCount,
		CoverCount:    coverCount,
		SizeBytes:     info.Size(),
	}, nil
}

// StagedRestore giữ thư mục tạm chứa dữ liệu đã giải nén & kiểm chứng sẵn sàng để thay thế.
type StagedRestore struct {
	RootDir    string
	DBPath     string
	CoversDir  string
	WorkCount  int
	CoverCount int
}

// ExtractAndVerifyZIP giải nén an toàn file ZIP vào thư mục tạm, kiểm tra SQLite hợp lệ
// (và tự migrate nếu bản sao lưu ở schema cũ hơn) trước khi chạm vào dữ liệu thật của người dùng.
func ExtractAndVerifyZIP(zipPath string) (*StagedRestore, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("file không phải định dạng ZIP hợp lệ: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxTotalZipEntries {
		return nil, fmt.Errorf("file ZIP chứa quá nhiều mục (vượt giới hạn %d mục)", maxTotalZipEntries)
	}

	tmpRoot, err := os.MkdirTemp("", "mediavault-restore-*")
	if err != nil {
		return nil, fmt.Errorf("không tạo được thư mục tạm để khôi phục: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmpRoot)
		}
	}()

	stagedDBPath := filepath.Join(tmpRoot, "library.db")
	stagedCoversDir := filepath.Join(tmpRoot, "covers")
	if err := os.MkdirAll(stagedCoversDir, 0o755); err != nil {
		return nil, err
	}

	var manifest *Manifest
	hasDB := false
	coverCount := 0
	var totalExtracted int64

	for _, f := range zr.File {
		kind, cleanName, err := classifySafeZipEntry(f.Name, f.FileInfo().IsDir())
		if err != nil {
			return nil, err
		}

		switch kind {
		case entryDirIgnore:
			continue
		case entryManifest:
			if manifest != nil {
				return nil, fmt.Errorf("file ZIP chứa trùng lặp manifest.json")
			}
			m, manifestBytes, err := readManifestEntry(f)
			if err != nil {
				return nil, err
			}
			totalExtracted += manifestBytes
			if totalExtracted > maxTotalExtractBytes {
				return nil, fmt.Errorf("tổng dung lượng giải nén file ZIP vượt quá giới hạn an toàn")
			}
			if err := validateManifestVersion(m); err != nil {
				return nil, err
			}
			manifest = &m
		case entryDB:
			if hasDB {
				return nil, fmt.Errorf("file ZIP chứa trùng lặp library.db")
			}
			remaining := maxTotalExtractBytes - totalExtracted
			if remaining <= 0 {
				return nil, fmt.Errorf("tổng dung lượng giải nén file ZIP vượt quá giới hạn an toàn")
			}
			limit := int64(maxDBBytes)
			if remaining < limit {
				limit = remaining
			}
			n, err := extractZipFileLimited(f, stagedDBPath, limit)
			if err != nil {
				return nil, fmt.Errorf("không giải nén được library.db: %w", err)
			}
			totalExtracted += n
			hasDB = true
		case entryCover:
			coverCount++
			if coverCount > maxCoverEntries {
				return nil, fmt.Errorf("file ZIP chứa quá nhiều ảnh bìa (vượt giới hạn %d mục)", maxCoverEntries)
			}
			remaining := maxTotalExtractBytes - totalExtracted
			if remaining <= 0 {
				return nil, fmt.Errorf("tổng dung lượng giải nén file ZIP vượt quá giới hạn an toàn")
			}
			limit := int64(maxCoverBytes)
			if remaining < limit {
				limit = remaining
			}
			dest := filepath.Join(stagedCoversDir, cleanName)
			// Kiểm tra lại đường dẫn tuyệt đối để chắc chắn tuyệt đối không thoát ra khỏi stagedCoversDir.
			rel, err := filepath.Rel(stagedCoversDir, dest)
			if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
				return nil, fmt.Errorf("phát hiện đường dẫn ảnh bìa không an toàn trong ZIP: %q", f.Name)
			}
			n, err := extractZipFileLimited(f, dest, limit)
			if err != nil {
				return nil, fmt.Errorf("không giải nén được ảnh bìa %s: %w", cleanName, err)
			}
			totalExtracted += n
		}
	}

	if manifest == nil {
		return nil, fmt.Errorf("file ZIP thiếu manifest.json (không phải bản sao lưu hợp lệ của MediaVault)")
	}
	if !hasDB {
		return nil, fmt.Errorf("file ZIP thiếu library.db")
	}

	// Mở thử file DB trong thư mục tạm để kiểm tra toàn vẹn SQLite, từ chối user_version > app,
	// và tự nâng cấp schema nếu bản sao lưu tạo bởi bản MediaVault cũ hơn.
	testStore, err := db.Open(stagedDBPath, "")
	if err != nil {
		return nil, fmt.Errorf("file database trong bản sao lưu không hợp lệ hoặc mới hơn phiên bản ứng dụng: %w", err)
	}
	workCount, countErr := testStore.WorkCount()
	closeErr := testStore.Close()
	if countErr != nil {
		return nil, fmt.Errorf("không đọc được dữ liệu trong bản sao lưu: %w", countErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("lỗi đóng database tạm sau khi kiểm tra: %w", closeErr)
	}

	// Dọn file -wal/-shm tạm nếu có sau khi testStore.Close() đã checkpoint.
	_ = os.Remove(stagedDBPath + "-wal")
	_ = os.Remove(stagedDBPath + "-shm")

	ok = true
	return &StagedRestore{
		RootDir:    tmpRoot,
		DBPath:     stagedDBPath,
		CoversDir:  stagedCoversDir,
		WorkCount:  workCount,
		CoverCount: coverCount,
	}, nil
}

// ReplaceLibraryFiles ghi đè data/library.db và data/covers/ từ dữ liệu đã kiểm chứng.
// Yêu cầu kết nối SQLite hiện tại PHẢI đã được đóng trước khi gọi hàm này.
// An toàn:
//  1. Chép toàn bộ ảnh bìa mới sang thư mục staging cùng ổ đĩa (<coversDir>.restoring) TRƯỚC khi đụng vào dữ liệu thật.
//  2. Thay thế library.db bằng file tạm nguyên tử rồi mới xóa -wal/-shm.
//  3. Tráo thư mục ảnh bìa (<coversDir> -> <coversDir>.old, <coversDir>.restoring -> <coversDir>) rồi mới xóa .old.
//  4. Nếu có bất kỳ lỗi nào giữa chừng, tự động hoàn tác cả coversDir lẫn library.db (kể cả xóa DB mới nếu trước đó chưa có)
//     và gộp lỗi hoàn tác vào thông báo lỗi trả về.
func ReplaceLibraryFiles(dbPath, coversDir string, staged *StagedRestore) error {
	cleanCoversDir := filepath.Clean(coversDir)
	if info, statErr := os.Stat(cleanCoversDir); statErr == nil && !info.IsDir() {
		return fmt.Errorf("đường dẫn ảnh bìa không phải là thư mục hợp lệ: %s", cleanCoversDir)
	}
	// 0. Chuẩn bị toàn bộ ảnh bìa mới trong thư mục staging riêng biệt cùng ổ đĩa trước khi chạm vào dữ liệu thật.
	newCovers, err := listFlatFiles(staged.CoversDir)
	if err != nil {
		return fmt.Errorf("không đọc được ảnh bìa trong bản sao lưu: %w", err)
	}
	coversParent := filepath.Dir(cleanCoversDir)
	if err := os.MkdirAll(coversParent, 0o755); err != nil {
		return fmt.Errorf("không tạo được thư mục cha của covers: %w", err)
	}
	stagingCoversDir, err := os.MkdirTemp(coversParent, ".covers-restoring-*")
	if err != nil {
		return fmt.Errorf("không tạo được thư mục staging ảnh bìa: %w", err)
	}
	oldCoversDir := filepath.Join(coversParent, fmt.Sprintf(".%s-old-%d", filepath.Base(cleanCoversDir), time.Now().UnixNano()))
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(stagingCoversDir)
		}
	}()
	for _, name := range newCovers {
		if err := copyFileSynced(filepath.Join(staged.CoversDir, name), filepath.Join(stagingCoversDir, name)); err != nil {
			return fmt.Errorf("không chuẩn bị được ảnh bìa %s: %w", name, err)
		}
	}

	// 1. Lưu bản dự phòng tạm của library.db cũ để có thể rollback nếu bước tráo thư mục ảnh bị lỗi.
	prevDB := dbPath + ".prev"
	hasPrevDB := false
	if _, statErr := os.Stat(dbPath); statErr == nil {
		if err := copyFileSynced(dbPath, prevDB); err != nil {
			return fmt.Errorf("không thể sao lưu tạm library.db cũ trước khi ghi đè: %w", err)
		}
		hasPrevDB = true
	}
	rollbackDB := func() error {
		if hasPrevDB {
			return replaceFileAtomic(prevDB, dbPath)
		}
		if rmErr := os.Remove(dbPath); rmErr != nil && !os.IsNotExist(rmErr) {
			return rmErr
		}
		return nil
	}

	// 2. Thay thế library.db (copy sang file tạm cạnh đích, Sync rồi đổi tên nguyên tử).
	tmpNewDB := dbPath + ".restoring"
	if err := copyFileSynced(staged.DBPath, tmpNewDB); err != nil {
		if hasPrevDB {
			_ = os.Remove(prevDB)
		}
		return fmt.Errorf("không chép được library.db mới: %w", err)
	}
	if err := replaceFileAtomic(tmpNewDB, dbPath); err != nil {
		_ = os.Remove(tmpNewDB)
		if hasPrevDB {
			_ = os.Remove(prevDB)
		}
		return fmt.Errorf("không thay được library.db (hãy đảm bảo không có chương trình khác đang mở file): %w", err)
	}

	// Chỉ xóa WAL/SHM cũ SAU KHI library.db mới đã thay thế thành công.
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")

	// 3. Tráo thư mục ảnh bìa nguyên tử: coversDir -> oldCoversDir, staging -> coversDir, sau đó mới xóa oldCoversDir.
	hasOldCovers := false
	if _, statErr := os.Stat(cleanCoversDir); statErr == nil {
		if err := os.Rename(cleanCoversDir, oldCoversDir); err != nil {
			if rbErr := rollbackDB(); rbErr != nil {
				return fmt.Errorf("không thể tách thư mục ảnh bìa cũ: %w (lỗi hoàn tác DB: %v)", err, rbErr)
			}
			return fmt.Errorf("không thể tách thư mục ảnh bìa cũ: %w", err)
		}
		hasOldCovers = true
	}

	if err := os.Rename(stagingCoversDir, cleanCoversDir); err != nil {
		var rbErrs []string
		if hasOldCovers {
			if covRbErr := os.Rename(oldCoversDir, cleanCoversDir); covRbErr != nil {
				rbErrs = append(rbErrs, fmt.Sprintf("hoàn tác covers: %v", covRbErr))
			}
		}
		if dbRbErr := rollbackDB(); dbRbErr != nil {
			rbErrs = append(rbErrs, fmt.Sprintf("hoàn tác DB: %v", dbRbErr))
		}
		if len(rbErrs) > 0 {
			return fmt.Errorf("không thể kích hoạt thư mục ảnh bìa mới: %w (lỗi hoàn tác: %s)", err, strings.Join(rbErrs, "; "))
		}
		return fmt.Errorf("không thể kích hoạt thư mục ảnh bìa mới: %w", err)
	}
	cleanupStaging = false

	// Toàn bộ DB + ảnh bìa mới đã nằm đúng vị trí -> dọn bản dự phòng DB cũ và thư mục ảnh cũ.
	if hasPrevDB {
		_ = os.Remove(prevDB)
	}
	if hasOldCovers {
		_ = os.RemoveAll(oldCoversDir)
	}
	return nil
}

// CreateSafetyBackup tạo một bản sao lưu ZIP tự động trong data/backups/ trước khi ghi đè/gộp
// và dọn giữ tối đa 10 bản mới nhất.
func CreateSafetyBackup(store *db.Store, coversDir, backupsDir, appVersion string) (string, error) {
	return createSafetyBackupWithPrefix(store, coversDir, backupsDir, appVersion, "pre-restore", "khôi phục")
}

// CreatePreDeleteBackup tạo một bản sao lưu ZIP tự động trong data/backups/ trước khi xóa hàng loạt
// và dọn giữ tối đa 10 bản mới nhất. Nếu tạo thất bại, người gọi PHẢI dừng và không xóa tác phẩm nào.
func CreatePreDeleteBackup(store *db.Store, coversDir, backupsDir, appVersion string) (string, error) {
	return createSafetyBackupWithPrefix(store, coversDir, backupsDir, appVersion, "pre-delete", "xóa hàng loạt")
}

// CreatePreOptimizeBackup tạo một bản sao lưu ZIP tự động trong data/backups/ trước khi nén ảnh bìa hàng loạt
// và dọn giữ tối đa 10 bản mới nhất. Nếu tạo thất bại, người gọi PHẢI dừng và không nén ảnh nào.
func CreatePreOptimizeBackup(store *db.Store, coversDir, backupsDir, appVersion string) (string, error) {
	return createSafetyBackupWithPrefix(store, coversDir, backupsDir, appVersion, "pre-optimize", "tối ưu ảnh bìa")
}

func createSafetyBackupWithPrefix(store *db.Store, coversDir, backupsDir, appVersion, prefix, actionLabel string) (string, error) {
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		return "", fmt.Errorf("không tạo được thư mục backups/: %w", err)
	}
	stamp := time.Now().UTC().Format("20060102-150405.000")
	dest := filepath.Join(backupsDir, fmt.Sprintf("%s-%s.zip", prefix, stamp))

	if _, err := ExportZIP(store, coversDir, dest, appVersion); err != nil {
		return "", fmt.Errorf("tạo bản sao lưu an toàn trước khi %s thất bại: %w", actionLabel, err)
	}
	if err := db.PruneBackups(backupsDir, db.MaxBackupFiles); err != nil {
		return dest, err
	}
	return dest, nil
}

type zipEntryKind int

const (
	entryDirIgnore zipEntryKind = iota
	entryManifest
	entryDB
	entryCover
)

// classifySafeZipEntry kiểm tra tuyệt đối chống Zip Slip và chỉ cho phép đúng các file thuộc định dạng MediaVault.
func classifySafeZipEntry(rawName string, isDir bool) (zipEntryKind, string, error) {
	if strings.Contains(rawName, "\\") {
		return 0, "", fmt.Errorf("file ZIP chứa đường dẫn không an toàn: %q", rawName)
	}
	if strings.HasPrefix(rawName, "/") || strings.Contains(rawName, ":") {
		return 0, "", fmt.Errorf("file ZIP chứa đường dẫn tuyệt đối bị chặn: %q", rawName)
	}

	parts := strings.Split(rawName, "/")
	for _, seg := range parts {
		if seg == ".." {
			return 0, "", fmt.Errorf("file ZIP chứa đường dẫn thoát thư mục (..): %q", rawName)
		}
	}

	cleaned := path.Clean(rawName)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return 0, "", fmt.Errorf("file ZIP chứa đường dẫn không hợp lệ: %q", rawName)
	}

	if isDir {
		if cleaned == "covers" {
			return entryDirIgnore, "", nil
		}
		return 0, "", fmt.Errorf("file ZIP chứa thư mục không hợp lệ: %q", rawName)
	}

	switch cleaned {
	case "manifest.json":
		return entryManifest, "manifest.json", nil
	case "library.db":
		return entryDB, "library.db", nil
	}

	if strings.HasPrefix(cleaned, "covers/") {
		base := strings.TrimPrefix(cleaned, "covers/")
		if base == "" || base == "." || base == ".." || strings.Contains(base, "/") {
			return 0, "", fmt.Errorf("file ảnh bìa trong ZIP có đường dẫn không hợp lệ: %q", rawName)
		}
		return entryCover, base, nil
	}

	return 0, "", fmt.Errorf("file ZIP chứa mục không thuộc bản sao lưu MediaVault: %q", rawName)
}

func readManifestEntry(f *zip.File) (Manifest, int64, error) {
	rc, err := f.Open()
	if err != nil {
		return Manifest{}, 0, fmt.Errorf("không mở được manifest.json trong ZIP: %w", err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
	if err != nil {
		return Manifest{}, 0, fmt.Errorf("không đọc được manifest.json: %w", err)
	}
	if int64(len(data)) > maxManifestBytes {
		return Manifest{}, 0, fmt.Errorf("manifest.json quá lớn")
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, 0, fmt.Errorf("manifest.json không đúng định dạng JSON: %w", err)
	}
	return m, int64(len(data)), nil
}

func validateManifestVersion(m Manifest) error {
	if m.FormatVersion <= 0 {
		return fmt.Errorf("manifest.json thiếu thông tin format_version hợp lệ")
	}
	if m.FormatVersion > CurrentFormatVersion {
		return fmt.Errorf(
			"bản sao lưu này được tạo bởi phiên bản MediaVault mới hơn (định dạng v%d > v%d). Hãy cập nhật ứng dụng trước khi khôi phục",
			m.FormatVersion, CurrentFormatVersion,
		)
	}
	if m.SchemaVersion > db.LatestSchemaVersion {
		return fmt.Errorf(
			"bản sao lưu này chứa database phiên bản mới hơn ứng dụng hiện tại (schema v%d > v%d). Hãy cập nhật MediaVault trước khi khôi phục",
			m.SchemaVersion, db.LatestSchemaVersion,
		)
	}
	return nil
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func writeZipFile(zw *zip.Writer, entryName, srcPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = entryName
	hdr.Method = zip.Deflate

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

func extractZipFileLimited(f *zip.File, destPath string, limitBytes int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	out, err := os.Create(destPath)
	if err != nil {
		return 0, err
	}

	n, err := io.Copy(out, io.LimitReader(rc, limitBytes+1))
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(destPath)
		return 0, err
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return 0, closeErr
	}
	if n > limitBytes {
		_ = os.Remove(destPath)
		return 0, fmt.Errorf("file vượt quá kích thước an toàn cho phép")
	}
	return n, nil
}

func listFlatFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		names = append(names, e.Name())
	}
	return names, nil
}

func copyFile(src, dst string) error {
	return copyFileSynced(src, dst)
}

func copyFileSynced(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".mv-restore-*.tmp")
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

	if _, err := io.Copy(tmp, in); err != nil {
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
	if err := replaceFileAtomic(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
