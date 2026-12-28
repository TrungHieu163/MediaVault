package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// LatestSchemaVersion là phiên bản schema mới nhất mà bản app này hỗ trợ.
	LatestSchemaVersion = 7
	// MaxBackupFiles giới hạn số bản sao lưu an toàn (pre-restore, pre-delete, pre-migrate, pre-optimize)
	// giữ lại trong data/backups/, tính chung cả nhóm.
	MaxBackupFiles = 5
)

type migrationStep struct {
	version int
	name    string
	sql     string
}

// defaultMigrations chứa toàn bộ các bước nâng cấp schema theo thứ tự tăng dần.
// Khi cần đổi cấu trúc bảng ở phiên bản sau, chỉ thêm bước mới, không sửa bước cũ.
var defaultMigrations = []migrationStep{
	{
		version: 1,
		name:    "init_schema_v1",
		sql:     schemaV1SQL,
	},
	{
		version: 2,
		name:    "add_creators_tables",
		sql:     schemaV2SQL,
	},
	{
		version: 3,
		name:    "add_chapters_columns",
		sql:     schemaV3SQL,
	},
	{
		version: 4,
		name:    "add_part_tooltip",
		sql:     schemaV4SQL,
	},
	{
		version: 5,
		name:    "work_platforms_nocase",
		sql:     schemaV5SQL,
	},
	{
		version: 6,
		name:    "work_tags_locked_source_origin",
		sql:     schemaV6SQL,
	},
	{
		version: 7,
		name:    "add_release_status",
		sql:     schemaV7SQL,
	},
}

const schemaV1SQL = `
CREATE TABLE works (
  uuid         TEXT PRIMARY KEY,
  category     TEXT NOT NULL CHECK (category IN ('game','anime','manga','novel')),
  status       TEXT NOT NULL CHECK (status IN ('active','completed','planned','dropped')),
  title        TEXT,
  title_search TEXT,
  year         INTEGER,
  description  TEXT,
  cover_file   TEXT,
  total        INTEGER,
  unit         TEXT CHECK (unit IS NULL OR unit IN ('episode','volume','chapter')),
  progress     INTEGER NOT NULL DEFAULT 0,
  notes        TEXT NOT NULL DEFAULT '',
  tags_locked  INTEGER NOT NULL DEFAULT 0,
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);

CREATE TABLE work_sources (
  work_uuid    TEXT PRIMARY KEY REFERENCES works(uuid) ON DELETE CASCADE,
  source       TEXT NOT NULL,
  source_type  TEXT NOT NULL CHECK (source_type IN ('game','anime','manga','novel')),
  source_id    TEXT NOT NULL,
  title        TEXT,
  title_search TEXT,
  year         INTEGER,
  description  TEXT,
  cover_file   TEXT,
  cover_url    TEXT,
  total        INTEGER,
  unit         TEXT CHECK (unit IS NULL OR unit IN ('episode','volume','chapter')),
  site_url     TEXT,
  raw_json     TEXT,
  synced_at    TEXT NOT NULL,
  UNIQUE (source, source_type, source_id)
);

CREATE TABLE aliases (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name      TEXT NOT NULL,
  search    TEXT NOT NULL,
  origin    TEXT NOT NULL CHECK (origin IN ('source','user')),
  UNIQUE (work_uuid, name, origin)
);

CREATE TABLE tags (
  id   INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE work_tags (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  tag_id    INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  origin    TEXT NOT NULL CHECK (origin IN ('source','user')),
  PRIMARY KEY (work_uuid, tag_id, origin)
);

CREATE TABLE parts (
  uuid           TEXT PRIMARY KEY,
  work_uuid      TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  position       INTEGER NOT NULL,
  label          TEXT NOT NULL,
  source_part_id TEXT,
  done           INTEGER NOT NULL DEFAULT 0,
  hidden         INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE work_platforms (
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  from_source INTEGER NOT NULL DEFAULT 0,
  played      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (work_uuid, name)
);

CREATE TABLE links (
  uuid      TEXT PRIMARY KEY,
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  label     TEXT NOT NULL DEFAULT '',
  url       TEXT NOT NULL,
  position  INTEGER NOT NULL
);

CREATE TABLE series (
  uuid       TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE series_members (
  series_uuid TEXT NOT NULL REFERENCES series(uuid) ON DELETE CASCADE,
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  role        TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (series_uuid, work_uuid)
);
CREATE UNIQUE INDEX one_series_per_work ON series_members(work_uuid);

CREATE TABLE source_relations (
  work_uuid          TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  source             TEXT NOT NULL,
  target_source_type TEXT NOT NULL CHECK (target_source_type IN ('game','anime','manga','novel')),
  target_source_id   TEXT NOT NULL,
  relation           TEXT NOT NULL,
  UNIQUE (work_uuid, source, target_source_type, target_source_id)
);

CREATE TABLE deleted_works (
  uuid       TEXT PRIMARY KEY,
  deleted_at TEXT NOT NULL
);

CREATE INDEX idx_works_cat_status      ON works(category, status);
CREATE INDEX idx_works_updated         ON works(updated_at DESC);
CREATE INDEX idx_aliases_work          ON aliases(work_uuid);
CREATE INDEX idx_aliases_search        ON aliases(search);
CREATE INDEX idx_parts_work            ON parts(work_uuid, position);
CREATE INDEX idx_links_work            ON links(work_uuid, position);
CREATE INDEX idx_source_relations_join ON source_relations(source, target_source_type, target_source_id);
`

const schemaV2SQL = `
ALTER TABLE works ADD COLUMN creators_locked INTEGER NOT NULL DEFAULT 0;

CREATE TABLE creators (
  id     INTEGER PRIMARY KEY,
  name   TEXT NOT NULL UNIQUE COLLATE NOCASE,
  search TEXT NOT NULL
);

CREATE TABLE work_creators (
  work_uuid  TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  creator_id INTEGER NOT NULL REFERENCES creators(id) ON DELETE CASCADE,
  origin     TEXT NOT NULL CHECK (origin IN ('source','user')),
  PRIMARY KEY (work_uuid, creator_id, origin)
);

CREATE INDEX idx_work_creators_creator ON work_creators(creator_id);
CREATE INDEX idx_creators_search       ON creators(search);
`

const schemaV3SQL = `
ALTER TABLE works ADD COLUMN chapters INTEGER;
ALTER TABLE work_sources ADD COLUMN chapters INTEGER;
`

const schemaV4SQL = `
ALTER TABLE parts ADD COLUMN tooltip TEXT NOT NULL DEFAULT '';
`

const schemaV5SQL = `
CREATE TABLE work_platforms_new (
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name        TEXT NOT NULL COLLATE NOCASE,
  from_source INTEGER NOT NULL DEFAULT 0,
  played      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (work_uuid, name)
);

INSERT INTO work_platforms_new (work_uuid, name, from_source, played)
SELECT
  work_uuid,
  MIN(name),
  MAX(from_source),
  MAX(played)
FROM work_platforms
GROUP BY work_uuid, LOWER(name);

DROP TABLE work_platforms;
ALTER TABLE work_platforms_new RENAME TO work_platforms;
`

const schemaV6SQL = `
CREATE TABLE work_tags_new (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  tag_id    INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  origin    TEXT NOT NULL CHECK (origin IN ('source','user','locked_source')),
  PRIMARY KEY (work_uuid, tag_id, origin)
);

INSERT INTO work_tags_new (work_uuid, tag_id, origin)
SELECT work_uuid, tag_id, origin
FROM work_tags;

DROP TABLE work_tags;
ALTER TABLE work_tags_new RENAME TO work_tags;
`

const schemaV7SQL = `
ALTER TABLE works ADD COLUMN release_status TEXT CHECK (release_status IS NULL OR release_status IN ('','releasing','finished','upcoming','hiatus','cancelled'));
ALTER TABLE work_sources ADD COLUMN release_status TEXT CHECK (release_status IS NULL OR release_status IN ('releasing','finished','upcoming','hiatus','cancelled'));
`

func readUserVersion(sqlDB *sql.DB) (int, error) {
	var version int
	if err := sqlDB.QueryRow(`PRAGMA user_version;`).Scan(&version); err != nil {
		return 0, fmt.Errorf("không đọc được phiên bản database: %w", err)
	}
	return version, nil
}

func migrateWithSteps(sqlDB *sql.DB, dbPath, backupsDir string, steps []migrationStep) error {
	if len(steps) == 0 {
		return nil
	}
	latest := steps[len(steps)-1].version

	current, err := readUserVersion(sqlDB)
	if err != nil {
		return err
	}

	if current > latest {
		return fmt.Errorf(
			"database này được tạo bởi phiên bản MediaVault mới hơn (schema v%d > v%d). Hãy cập nhật ứng dụng trước khi mở để tránh hỏng dữ liệu",
			current, latest,
		)
	}
	if current == latest {
		return nil
	}

	// Nếu là database đã có sẵn (current > 0) và sắp nâng cấp, bắt buộc sao lưu trước.
	if current > 0 && backupsDir != "" {
		if _, err := backupDatabaseBeforeMigration(sqlDB, backupsDir, current, latest); err != nil {
			return fmt.Errorf("sao lưu trước khi nâng cấp database thất bại (đã dừng migration để bảo vệ dữ liệu): %w", err)
		}
	}

	for _, step := range steps {
		if step.version <= current {
			continue
		}
		if err := runSingleMigration(sqlDB, step); err != nil {
			return fmt.Errorf("nâng cấp database lên v%d (%s) thất bại (file: %s): %w", step.version, step.name, dbPath, err)
		}
		current = step.version
	}
	return nil
}

func runSingleMigration(sqlDB *sql.DB, step migrationStep) error {
	tx, err := sqlDB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec(step.sql); err != nil {
		return err
	}
	// PRAGMA user_version không nhận placeholder '?', nhưng step.version là số nguyên nội bộ an toàn.
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d;`, step.version)); err != nil {
		return err
	}
	return tx.Commit()
}

// backupDatabaseBeforeMigration chụp một bản library.db hoàn chỉnh vào data/backups/ bằng VACUUM INTO.
func backupDatabaseBeforeMigration(sqlDB *sql.DB, backupsDir string, fromVer, toVer int) (string, error) {
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		return "", err
	}

	stamp := time.Now().UTC().Format("20060102-150405.000")
	name := fmt.Sprintf("library-pre-migrate-v%d-to-v%d-%s.db", fromVer, toVer, stamp)
	dest := filepath.Join(backupsDir, name)

	// VACUUM INTO tạo bản sao SQLite độc lập, bao gồm cả dữ liệu đang nằm trong WAL.
	if _, err := sqlDB.Exec(`VACUUM INTO ?;`, dest); err != nil {
		return "", err
	}

	if err := PruneBackups(backupsDir, MaxBackupFiles); err != nil {
		return dest, err
	}
	return dest, nil
}

// isSafetyBackupFile nhận diện các file thuộc nhóm "bản sao lưu an toàn" do app tự tạo
// (pre-restore, pre-delete, pre-migrate / library-pre-migrate, pre-optimize).
// Không bao giờ khớp với MediaVault-auto-* hay file do người dùng tự đặt tên.
func isSafetyBackupFile(name string) bool {
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".db") && !strings.HasSuffix(lower, ".zip") {
		return false
	}
	return strings.HasPrefix(lower, "pre-restore-") ||
		strings.HasPrefix(lower, "pre-delete-") ||
		strings.HasPrefix(lower, "pre-migrate-") ||
		strings.HasPrefix(lower, "library-pre-migrate-") ||
		strings.HasPrefix(lower, "pre-optimize-")
}

// PruneBackups chỉ giữ lại tối đa maxKeep file mới nhất trong nhóm bản sao lưu an toàn
// (pre-restore, pre-delete, pre-migrate, pre-optimize), tính chung cả nhóm.
// Tuyệt đối không xóa MediaVault-auto-* và không đụng vào file do người dùng tự đặt tên.
func PruneBackups(backupsDir string, maxKeep int) error {
	if maxKeep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	type backupFile struct {
		path    string
		modTime time.Time
		name    string
	}
	var files []backupFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !isSafetyBackupFile(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, backupFile{
			path:    filepath.Join(backupsDir, e.Name()),
			modTime: info.ModTime(),
			name:    e.Name(),
		})
	}

	if len(files) <= maxKeep {
		return nil
	}

	// Sắp xếp mới nhất trước; trùng thời gian thì so sánh tên file giảm dần.
	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].name > files[j].name
		}
		return files[i].modTime.After(files[j].modTime)
	})

	for _, old := range files[maxKeep:] {
		if err := os.Remove(old.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
