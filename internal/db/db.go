package db

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"mediavault/internal/paths"
	_ "modernc.org/sqlite"
)

// Store quản lý kết nối SQLite duy nhất của ứng dụng.
type Store struct {
	sqlDB  *sql.DB
	dbPath string
}

// Open mở (hoặc tạo mới) file library.db, bật các PRAGMA cần thiết và chạy migration.
func Open(dbPath, backupsDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("không thể tạo thư mục chứa database: %w", err)
	}
	if backupsDir != "" {
		if err := os.MkdirAll(backupsDir, 0o755); err != nil {
			return nil, fmt.Errorf("không thể tạo thư mục sao lưu: %w", err)
		}
	}

	dsn := buildSQLiteDSN(dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("không thể mở database SQLite: %w", err)
	}

	// Giới hạn 1 kết nối đồng thời giúp SQLite tránh lỗi SQLITE_BUSY và đảm bảo PRAGMA luôn áp dụng nhất quán.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("không thể kết nối tới database SQLite: %w", err)
	}

	if err := applyPragmas(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	if err := migrateWithSteps(sqlDB, dbPath, backupsDir, defaultMigrations); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return &Store{
		sqlDB:  sqlDB,
		dbPath: dbPath,
	}, nil
}

// Close đóng kết nối database sạch sẽ khi tắt ứng dụng.
func (s *Store) Close() error {
	if s == nil || s.sqlDB == nil {
		return nil
	}
	// Gom dữ liệu WAL về file chính trước khi đóng để file .db luôn gọn gàng khi người dùng chép thư mục.
	_, _ = s.sqlDB.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	return s.sqlDB.Close()
}

// DB trả về *sql.DB bên dưới cho các truy vấn nội bộ.
func (s *Store) DB() *sql.DB {
	return s.sqlDB
}

// SchemaVersion trả về giá trị PRAGMA user_version hiện tại của database.
func (s *Store) SchemaVersion() (int, error) {
	return readUserVersion(s.sqlDB)
}

// SnapshotTo chụp toàn bộ database hiện tại (gồm cả WAL) thành một file SQLite độc lập bằng VACUUM INTO.
// Ghi vào file tạm cạnh đích rồi thay thế nguyên tử sang destPath (không bao giờ xóa destPath trước).
func (s *Store) SnapshotTo(destPath string) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("không thể tạo thư mục đích cho bản chụp DB: %w", err)
	}
	// Tạo tên file tạm duy nhất rồi gỡ ngay file rỗng vì SQLite VACUUM INTO yêu cầu file đích chưa tồn tại.
	tmpFile, err := os.CreateTemp(dir, ".mv-snapshot-*.db.tmp")
	if err != nil {
		return fmt.Errorf("không thể tạo file tạm cho bản chụp DB: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpPath)

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := s.sqlDB.Exec(`VACUUM INTO ?;`, tmpPath); err != nil {
		return fmt.Errorf("chụp database bằng VACUUM INTO thất bại: %w", err)
	}
	if err := paths.ReplaceFileAtomic(tmpPath, destPath); err != nil {
		return fmt.Errorf("không thể lưu bản chụp DB tới %s: %w", destPath, err)
	}
	cleanup = false
	return nil
}

// WorkCount trả về tổng số tác phẩm hiện có trong thư viện.
func (s *Store) WorkCount() (int, error) {
	var count int
	if err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM works`).Scan(&count); err != nil {
		return 0, fmt.Errorf("không thể đếm số tác phẩm: %w", err)
	}
	return count, nil
}

func buildSQLiteDSN(dbPath string) string {
	// Dùng URI file:///... để hỗ trợ đường dẫn Windows có ổ đĩa (C:/...), dấu cách, tiếng Việt
	// và đảm bảo mọi kết nối SQLite tự áp dụng PRAGMA ngay khi mở.
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		absPath = dbPath
	}
	slashed := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{
		Scheme: "file",
		Path:   slashed,
	}
	q := u.Query()
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	return u.String()
}

func applyPragmas(sqlDB *sql.DB) error {
	pragmas := []string{
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA busy_timeout = 5000;`,
	}
	for _, stmt := range pragmas {
		if _, err := sqlDB.Exec(stmt); err != nil {
			return fmt.Errorf("không thể thiết lập %s: %w", stmt, err)
		}
	}

	var fk int
	if err := sqlDB.QueryRow(`PRAGMA foreign_keys;`).Scan(&fk); err != nil {
		return fmt.Errorf("không kiểm tra được PRAGMA foreign_keys: %w", err)
	}
	if fk != 1 {
		return fmt.Errorf("SQLite chưa bật foreign_keys")
	}
	return nil
}
