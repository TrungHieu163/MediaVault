package db

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCreatesFreshDatabaseAndSchemaV1(t *testing.T) {
	// Dùng thư mục có cả dấu cách và tiếng Việt để kiểm chứng đường dẫn Windows.
	dir := filepath.Join(t.TempDir(), "Thư mục thử MediaVault")
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected library.db to be created: %v", err)
	}

	ver, err := store.SchemaVersion()
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if ver != LatestSchemaVersion {
		t.Fatalf("schema version = %d, want %d", ver, LatestSchemaVersion)
	}

	// Kiểm tra đủ toàn bộ các bảng theo DATABASE.md (v2).
	expectedTables := []string{
		"works",
		"work_sources",
		"aliases",
		"tags",
		"work_tags",
		"creators",
		"work_creators",
		"parts",
		"work_platforms",
		"links",
		"series",
		"series_members",
		"source_relations",
		"deleted_works",
	}
	for _, tbl := range expectedTables {
		var name string
		err := store.DB().QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?;`,
			tbl,
		).Scan(&name)
		if err != nil {
			t.Fatalf("expected table %q to exist: %v", tbl, err)
		}
	}

	// Mở lần đầu không tạo backup thừa.
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		t.Fatalf("ReadDir backups failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("fresh DB should not create backups, got %d files", len(entries))
	}
}

func TestOpenIsIdempotentOnUpToDateDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	s1, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	s2, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer s2.Close()

	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		t.Fatalf("ReadDir backups failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("reopening up-to-date DB should not create backups, got %d", len(entries))
	}
}

func TestMigrationBacksUpBeforeUpgradeAndPreservesData(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open v1 failed: %v", err)
	}
	defer store.Close()

	// Chèn 1 bản ghi mẫu vào v1 để kiểm tra dữ liệu còn nguyên sau khi migrate.
	now := "2026-12-22T15:00:00Z"
	_, err = store.DB().Exec(`
		INSERT INTO works (uuid, category, status, title, title_search, created_at, updated_at)
		VALUES ('w-1', 'anime', 'active', 'Frieren', 'frieren', ?, ?)
	`, now, now)
	if err != nil {
		t.Fatalf("insert sample work failed: %v", err)
	}

	// Giả lập nâng cấp từ LatestSchemaVersion -> LatestSchemaVersion+1 (thêm bảng ratings như dự kiến mở rộng sau này).
	nextVer := LatestSchemaVersion + 1
	stepsNext := append([]migrationStep{}, defaultMigrations...)
	stepsNext = append(stepsNext, migrationStep{
		version: nextVer,
		name:    "add_ratings_table",
		sql: `CREATE TABLE ratings (
			work_uuid TEXT PRIMARY KEY REFERENCES works(uuid) ON DELETE CASCADE,
			score REAL,
			updated_at TEXT NOT NULL
		);`,
	})

	if err := migrateWithSteps(store.DB(), dbPath, backupsDir, stepsNext); err != nil {
		t.Fatalf("migrate to v%d failed: %v", nextVer, err)
	}

	ver, err := store.SchemaVersion()
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if ver != nextVer {
		t.Fatalf("version after upgrade = %d, want %d", ver, nextVer)
	}

	// Dữ liệu cũ phải còn nguyên.
	var title string
	if err := store.DB().QueryRow(`SELECT title FROM works WHERE uuid = 'w-1'`).Scan(&title); err != nil {
		t.Fatalf("existing row lost after migration: %v", err)
	}
	if title != "Frieren" {
		t.Fatalf("title = %q, want Frieren", title)
	}

	// Phải có đúng 1 bản backup trước migration trong backupsDir.
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		t.Fatalf("ReadDir backups failed: %v", err)
	}
	wantPrefix := fmt.Sprintf("library-pre-migrate-v%d-to-v%d-", LatestSchemaVersion, nextVer)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), wantPrefix) {
		t.Fatalf("expected 1 pre-migrate backup file with prefix %q, got %v", wantPrefix, entries)
	}

	// Bản backup cũng phải đọc được và giữ nguyên schema cũ + dữ liệu cũ.
	backupPath := filepath.Join(backupsDir, entries[0].Name())
	bakStore, err := Open(backupPath, "")
	if err != nil {
		t.Fatalf("opening backup DB failed: %v", err)
	}
	defer bakStore.Close()
	bakVer, _ := bakStore.SchemaVersion()
	if bakVer != LatestSchemaVersion {
		t.Fatalf("backup DB schema version = %d, want %d", bakVer, LatestSchemaVersion)
	}
	var bakTitle string
	if err := bakStore.DB().QueryRow(`SELECT title FROM works WHERE uuid = 'w-1'`).Scan(&bakTitle); err != nil || bakTitle != "Frieren" {
		t.Fatalf("backup DB missing data: title=%q err=%v", bakTitle, err)
	}
}

func TestFailedMigrationRollsBackCleanly(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open v1 failed: %v", err)
	}
	defer store.Close()

	badSteps := append([]migrationStep{}, defaultMigrations...)
	badSteps = append(badSteps, migrationStep{
		version: LatestSchemaVersion + 1,
		name:    "broken_step",
		sql:     `CREATE TABLE temp_should_rollback (id INT); INVALID SQL HERE;`,
	})

	err = migrateWithSteps(store.DB(), dbPath, backupsDir, badSteps)
	if err == nil {
		t.Fatalf("expected broken migration to fail, got nil")
	}

	// Phiên bản vẫn phải giữ ở LatestSchemaVersion.
	ver, _ := store.SchemaVersion()
	if ver != LatestSchemaVersion {
		t.Fatalf("version after rollback = %d, want %d", ver, LatestSchemaVersion)
	}

	// Bảng tạm trong bước lỗi phải được rollback hoàn toàn.
	var tbl string
	if err := store.DB().QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='temp_should_rollback'`).Scan(&tbl); err == nil {
		t.Fatalf("expected temp_should_rollback to be rolled back")
	}

	// Backup trước migration vẫn phải tồn tại.
	entries, _ := os.ReadDir(backupsDir)
	if len(entries) != 1 {
		t.Fatalf("expected 1 backup file even after rollback, got %d", len(entries))
	}
}

func TestRefusesNewerDatabaseVersion(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if _, err := store.DB().Exec(`PRAGMA user_version = 99;`); err != nil {
		t.Fatalf("set user_version=99 failed: %v", err)
	}
	_ = store.Close()

	_, err = Open(dbPath, backupsDir)
	if err == nil {
		t.Fatalf("expected Open to refuse newer DB version 99")
	}
	if !strings.Contains(err.Error(), "mới hơn") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPruneBackupsKeepsTenNewest(t *testing.T) {
	dir := t.TempDir()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 1; i <= 14; i++ {
		name := fmt.Sprintf("library-backup-%02d.db", i)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		ts := baseTime.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}

	if err := PruneBackups(dir, MaxBackupFiles); err != nil {
		t.Fatalf("PruneBackups failed: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 10 {
		t.Fatalf("remaining backups = %d, want 10", len(entries))
	}
	// 4 bản cũ nhất (01..04) phải đã bị xóa; 05..14 còn lại.
	for _, oldName := range []string{"library-backup-01.db", "library-backup-04.db"} {
		if _, err := os.Stat(filepath.Join(dir, oldName)); !os.IsNotExist(err) {
			t.Fatalf("expected old backup %s to be deleted", oldName)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "library-backup-14.db")); err != nil {
		t.Fatalf("expected newest backup to remain: %v", err)
	}
}

func TestSchemaConstraintsAndCascade(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	now := "2026-12-22T15:00:00Z"
	_, err = store.DB().Exec(`
		INSERT INTO works (uuid, category, status, title, title_search, created_at, updated_at)
		VALUES ('w-1', 'anime', 'active', 'Test 1', 'test 1', ?, ?),
		       ('w-2', 'anime', 'planned', 'Test 2', 'test 2', ?, ?)
	`, now, now, now, now)
	if err != nil {
		t.Fatalf("insert works failed: %v", err)
	}

	// 1. Chặn trùng (source, source_type, source_id).
	_, err = store.DB().Exec(`
		INSERT INTO work_sources (work_uuid, source, source_type, source_id, synced_at)
		VALUES ('w-1', 'anilist', 'anime', '154587', ?)
	`, now)
	if err != nil {
		t.Fatalf("insert source 1 failed: %v", err)
	}
	_, err = store.DB().Exec(`
		INSERT INTO work_sources (work_uuid, source, source_type, source_id, synced_at)
		VALUES ('w-2', 'anilist', 'anime', '154587', ?)
	`, now)
	if err == nil {
		t.Fatalf("expected UNIQUE(source, source_type, source_id) to reject duplicate")
	}

	// 2. Tag không phân biệt hoa thường (COLLATE NOCASE).
	if _, err := store.DB().Exec(`INSERT INTO tags (name) VALUES ('RPG')`); err != nil {
		t.Fatalf("insert tag RPG failed: %v", err)
	}
	if _, err := store.DB().Exec(`INSERT INTO tags (name) VALUES ('rpg')`); err == nil {
		t.Fatalf("expected tags.name COLLATE NOCASE to reject duplicate 'rpg'")
	}

	// 3. Mỗi tác phẩm thuộc tối đa 1 Series.
	_, err = store.DB().Exec(`INSERT INTO series (uuid, name, updated_at) VALUES ('s-1', 'S1', ?), ('s-2', 'S2', ?)`, now, now)
	if err != nil {
		t.Fatalf("insert series failed: %v", err)
	}
	if _, err := store.DB().Exec(`INSERT INTO series_members (series_uuid, work_uuid, role) VALUES ('s-1', 'w-1', 'Chính')`); err != nil {
		t.Fatalf("insert series member 1 failed: %v", err)
	}
	if _, err := store.DB().Exec(`INSERT INTO series_members (series_uuid, work_uuid, role) VALUES ('s-2', 'w-1', 'Khác')`); err == nil {
		t.Fatalf("expected one_series_per_work index to prevent adding same work to 2 series")
	}

	// 4. Xóa tác phẩm tự động xóa dòng liên quan (ON DELETE CASCADE).
	if _, err := store.DB().Exec(`DELETE FROM works WHERE uuid = 'w-1'`); err != nil {
		t.Fatalf("delete work failed: %v", err)
	}
	var cnt int
	_ = store.DB().QueryRow(`SELECT COUNT(*) FROM work_sources WHERE work_uuid = 'w-1'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected work_sources cascade delete, got %d rows", cnt)
	}
	_ = store.DB().QueryRow(`SELECT COUNT(*) FROM series_members WHERE work_uuid = 'w-1'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected series_members cascade delete, got %d rows", cnt)
	}
}
