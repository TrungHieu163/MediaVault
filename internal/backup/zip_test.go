package backup

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediavault/internal/db"
)

func TestExportAndRestoreZIPOverwriteExcludesConfigAndRestoresCovers(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	dbPath := filepath.Join(dataDir, "library.db")
	coversDir := filepath.Join(dataDir, "covers")
	backupsDir := filepath.Join(dataDir, "backups")
	configPath := filepath.Join(dataDir, "config.json")

	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Đặt 1 file config.json chứa API key bí mật cạnh DB — tuyệt đối không được lọt vào ZIP.
	if err := os.WriteFile(configPath, []byte(`{"rawg_api_key":"TOP_SECRET_KEY"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Tạo 2 tác phẩm + 2 file ảnh bìa cục bộ.
	if err := os.WriteFile(filepath.Join(coversDir, "p3r_source.jpg"), []byte("fake-jpg-p3r"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "frieren_source.jpg"), []byte("fake-jpg-frieren"), 0o644); err != nil {
		t.Fatal(err)
	}

	w1, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category:  "game",
		Status:    "active",
		Title:     "Persona 3 Reload",
		CoverFile: "p3r_source.jpg",
		Creators:  []string{"Atlus"},
		Platforms: []string{"PC"},
	})
	if err != nil {
		t.Fatalf("create w1 failed: %v", err)
	}
	w2, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category:  "anime",
		Status:    "completed",
		Title:     "Sousou no Frieren",
		CoverFile: "frieren_source.jpg",
		Creators:  []string{"Madhouse"},
	})
	if err != nil {
		t.Fatalf("create w2 failed: %v", err)
	}

	// 1. Xuất sao lưu ZIP.
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	exp, err := ExportZIP(store, coversDir, zipPath, "0.1.0")
	if err != nil {
		t.Fatalf("ExportZIP failed: %v", err)
	}
	if exp.WorkCount != 2 || exp.CoverCount != 2 {
		t.Fatalf("unexpected export counts: %+v", exp)
	}

	// Kiểm tra bên trong ZIP có đủ manifest.json, library.db, 2 ảnh bìa và KHÔNG có config.json.
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open exported zip failed: %v", err)
	}
	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
		if strings.Contains(strings.ToLower(f.Name), "config") {
			t.Fatalf("config.json must NEVER be included in backup ZIP, found %q", f.Name)
		}
	}
	zr.Close()
	for _, req := range []string{"manifest.json", "library.db", "covers/p3r_source.jpg", "covers/frieren_source.jpg"} {
		if !found[req] {
			t.Fatalf("expected %q inside backup ZIP, got %v", req, found)
		}
	}

	// 2. InspectZIP trả đúng tóm tắt.
	summary, err := InspectZIP(zipPath)
	if err != nil {
		t.Fatalf("InspectZIP failed: %v", err)
	}
	if summary.WorkCount != 2 || summary.CoverCount != 2 || summary.FormatVersion != CurrentFormatVersion {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// 3. Xóa sạch 2 tác phẩm và ảnh bìa (và thêm 1 tác phẩm rác + ảnh rác để chắc chắn bị ghi đè).
	if _, err := store.DeleteWork(w1.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteWork(w2.UUID); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(coversDir, "p3r_source.jpg"))
	_ = os.Remove(filepath.Join(coversDir, "frieren_source.jpg"))
	_ = os.WriteFile(filepath.Join(coversDir, "stale.jpg"), []byte("stale"), 0o644)
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "planned",
		Title:    "Temporary Item",
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Tạo backup an toàn trước khi ghi đè, giải nén & xác thực, đóng DB, thay file, mở lại DB.
	safetyPath, err := CreateSafetyBackup(store, coversDir, backupsDir, "0.1.0")
	if err != nil {
		t.Fatalf("CreateSafetyBackup failed: %v", err)
	}
	if _, err := os.Stat(safetyPath); err != nil {
		t.Fatalf("expected safety backup file at %s: %v", safetyPath, err)
	}

	staged, err := ExtractAndVerifyZIP(zipPath)
	if err != nil {
		t.Fatalf("ExtractAndVerifyZIP failed: %v", err)
	}
	defer os.RemoveAll(staged.RootDir)

	if err := store.Close(); err != nil {
		t.Fatalf("store.Close failed: %v", err)
	}
	if err := ReplaceLibraryFiles(dbPath, coversDir, staged); err != nil {
		t.Fatalf("ReplaceLibraryFiles failed: %v", err)
	}

	reopened, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("reopen after restore failed: %v", err)
	}
	defer reopened.Close()

	works, err := reopened.ListWorks("all", "all", "")
	if err != nil {
		t.Fatalf("ListWorks after restore failed: %v", err)
	}
	if len(works) != 2 {
		t.Fatalf("expected 2 restored works, got %d (%+v)", len(works), works)
	}

	// Kiểm tra ảnh bìa cũ được khôi phục đầy đủ và ảnh rác stale.jpg đã bị dọn.
	if b, err := os.ReadFile(filepath.Join(coversDir, "p3r_source.jpg")); err != nil || string(b) != "fake-jpg-p3r" {
		t.Fatalf("p3r cover not restored properly: %q err=%v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(coversDir, "frieren_source.jpg")); err != nil || string(b) != "fake-jpg-frieren" {
		t.Fatalf("frieren cover not restored properly: %q err=%v", string(b), err)
	}
	if _, err := os.Stat(filepath.Join(coversDir, "stale.jpg")); !os.IsNotExist(err) {
		t.Fatalf("expected stale.jpg to be removed on overwrite restore")
	}
	// config.json bên ngoài vẫn còn nguyên.
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("expected config.json to remain untouched: %v", err)
	}
}

func TestRestoreZIPRejectsPathTraversal(t *testing.T) {
	badNames := []string{
		"../evil.txt",
		"covers/../../config.json",
		`covers\..\evil.jpg`,
		"/etc/passwd",
		"covers/sub/nested.jpg",
		"config.json",
	}

	for _, bad := range badNames {
		zipPath := filepath.Join(t.TempDir(), "malicious.zip")
		f, err := os.Create(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, err := zw.Create(bad)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("evil"))
		_ = zw.Close()
		_ = f.Close()

		if _, err := InspectZIP(zipPath); err == nil {
			t.Fatalf("InspectZIP should reject malicious entry %q", bad)
		}
		if _, err := ExtractAndVerifyZIP(zipPath); err == nil {
			t.Fatalf("ExtractAndVerifyZIP should reject malicious entry %q", bad)
		}
	}
}

func TestRestoreZIPRejectsNewerVersion(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
	}{
		{
			name: "newer format_version",
			manifest: Manifest{
				FormatVersion: CurrentFormatVersion + 1,
				SchemaVersion: db.LatestSchemaVersion,
			},
		},
		{
			name: "newer schema_version",
			manifest: Manifest{
				FormatVersion: CurrentFormatVersion,
				SchemaVersion: db.LatestSchemaVersion + 1,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipPath := filepath.Join(t.TempDir(), "future.zip")
			f, err := os.Create(zipPath)
			if err != nil {
				t.Fatal(err)
			}
			zw := zip.NewWriter(f)
			mBytes, _ := json.Marshal(tc.manifest)
			_ = writeZipBytes(zw, "manifest.json", mBytes)
			_ = writeZipBytes(zw, "library.db", []byte("dummy"))
			_ = zw.Close()
			_ = f.Close()

			_, err = InspectZIP(zipPath)
			if err == nil || !strings.Contains(err.Error(), "mới hơn") {
				t.Fatalf("expected newer-version rejection error, got %v", err)
			}
			_, err = ExtractAndVerifyZIP(zipPath)
			if err == nil || !strings.Contains(err.Error(), "mới hơn") {
				t.Fatalf("ExtractAndVerifyZIP expected newer-version rejection, got %v", err)
			}
		})
	}
}

func TestCreatePreDeleteBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	backupsDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category: "game",
		Status:   "active",
		Title:    "Keep Me Safe",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Tạo bản sao lưu trước khi xóa thành công -> tạo file pre-delete-*.zip hợp lệ.
	zipPath, err := CreatePreDeleteBackup(store, coversDir, backupsDir, "1.0.7")
	if err != nil {
		t.Fatalf("CreatePreDeleteBackup failed: %v", err)
	}
	base := filepath.Base(zipPath)
	if !strings.HasPrefix(base, "pre-delete-") || !strings.HasSuffix(base, ".zip") {
		t.Fatalf("unexpected pre-delete filename: %q", base)
	}
	summary, err := InspectZIP(zipPath)
	if err != nil {
		t.Fatalf("InspectZIP on pre-delete backup failed: %v", err)
	}
	if summary.WorkCount != 1 {
		t.Fatalf("expected 1 work in pre-delete backup, got %d", summary.WorkCount)
	}

	// 2. Khi DB đã đóng (sao lưu lỗi) -> phải trả về lỗi để tầng gọi dừng xóa.
	_ = store.Close()
	if _, err := CreatePreDeleteBackup(store, coversDir, backupsDir, "1.0.7"); err == nil {
		t.Fatalf("expected error when backup fails on closed DB")
	}
}

func TestReplaceLibraryFilesRollbackDBWhenCoversCopyFails(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, []byte("OLD_DB_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "old_cover.jpg"), []byte("OLD_COVER"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Tạo staged với DB mới nhưng đặt coversDir đích trùng 1 file thường để ép bước chép ảnh bìa thất bại.
	stagedRoot := t.TempDir()
	stagedDB := filepath.Join(stagedRoot, "library.db")
	stagedCovers := filepath.Join(stagedRoot, "covers")
	_ = os.MkdirAll(stagedCovers, 0o755)
	_ = os.WriteFile(stagedDB, []byte("NEW_DB_DATA"), 0o644)
	_ = os.WriteFile(filepath.Join(stagedCovers, "new_cover.jpg"), []byte("NEW_COVER"), 0o644)

	// Tạo 1 file thường làm coversDir để MkdirAll/copy thất bại sau khi DB đã bị thay.
	badCoversTarget := filepath.Join(dir, "not-a-covers-dir")
	_ = os.WriteFile(badCoversTarget, []byte("block"), 0o644)

	err := ReplaceLibraryFiles(dbPath, badCoversTarget, &StagedRestore{
		RootDir:   stagedRoot,
		DBPath:    stagedDB,
		CoversDir: stagedCovers,
	})
	if err == nil {
		t.Fatalf("expected ReplaceLibraryFiles error when covers target is not a directory")
	}

	// DB cũ phải được khôi phục nguyên vẹn!
	gotDB, readErr := os.ReadFile(dbPath)
	if readErr != nil || string(gotDB) != "OLD_DB_DATA" {
		t.Fatalf("expected old library.db rolled back, got %q (err=%v)", string(gotDB), readErr)
	}
}

func TestApplyMergeIgnoresTraversalCoverNames(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	_ = os.MkdirAll(coversDir, 0o755)
	store, err := db.Open(filepath.Join(dir, "library.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Tạo thư mục incoming có file nhạy cảm ở thư mục cha.
	incRoot := t.TempDir()
	incCovers := filepath.Join(incRoot, "covers")
	_ = os.MkdirAll(incCovers, 0o755)
	_ = os.WriteFile(filepath.Join(incRoot, "secret.txt"), []byte("SECRET"), 0o644)

	badCover := "../secret.txt"
	snap := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
		Works: []SnapshotWork{
			{
				UUID:      "w-trav",
				Category:  "game",
				Status:    "active",
				Title:     strPtr("Traversal Test"),
				CoverFile: &badCover,
			},
		},
	}

	res, err := ApplyMerge(store, coversDir, snap, incCovers, MergeOptions{DefaultStrategy: MergeUseIncoming})
	if err != nil {
		t.Fatalf("ApplyMerge failed: %v", err)
	}
	if res.CoversRestored != 0 {
		t.Fatalf("must not copy traversal cover file, got CoversRestored=%d", res.CoversRestored)
	}
	got, err := store.GetWorkDetail("w-trav")
	if err != nil {
		t.Fatal(err)
	}
	if got.CoverFile != "" {
		t.Fatalf("expected traversal cover_file stripped to empty, got %q", got.CoverFile)
	}
}

func TestZIPRejectsDuplicateManifestAndDB(t *testing.T) {
	validManifest, _ := json.Marshal(Manifest{
		FormatVersion: CurrentFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
	})

	cases := []struct {
		name    string
		entries [][2]string
	}{
		{
			name: "duplicate manifest.json",
			entries: [][2]string{
				{"manifest.json", string(validManifest)},
				{"manifest.json", string(validManifest)},
				{"library.db", "dummy"},
			},
		},
		{
			name: "duplicate library.db",
			entries: [][2]string{
				{"manifest.json", string(validManifest)},
				{"library.db", "dummy1"},
				{"library.db", "dummy2"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipPath := filepath.Join(t.TempDir(), "dup.zip")
			f, err := os.Create(zipPath)
			if err != nil {
				t.Fatal(err)
			}
			zw := zip.NewWriter(f)
			for _, e := range tc.entries {
				_ = writeZipBytes(zw, e[0], []byte(e[1]))
			}
			_ = zw.Close()
			_ = f.Close()

			if _, err := InspectZIP(zipPath); err == nil {
				t.Fatalf("InspectZIP should reject %s", tc.name)
			}
			if _, err := ExtractAndVerifyZIP(zipPath); err == nil {
				t.Fatalf("ExtractAndVerifyZIP should reject %s", tc.name)
			}
		})
	}
}

func TestReplaceLibraryFilesStagedCoversPreserveOldCoversAndRemoveNewDBOnFailure(t *testing.T) {
	// Trường hợp 1: chưa có DB cũ (hasPrevDB=false), bước tráo covers thất bại -> DB mới tạo phải bị xóa sạch.
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	badCoversTarget := filepath.Join(dir, "locked_covers")
	// Tạo một thư mục con rồi mở file bên trong để os.Rename trên Windows bị từ chối khi tráo coversDir.
	if err := os.MkdirAll(badCoversTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	lockFilePath := filepath.Join(badCoversTarget, "keep_old.jpg")
	lockFile, err := os.OpenFile(lockFilePath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = lockFile.WriteString("ORIGINAL_COVER")
	defer lockFile.Close()

	stagedRoot := t.TempDir()
	stagedDB := filepath.Join(stagedRoot, "library.db")
	stagedCovers := filepath.Join(stagedRoot, "covers")
	_ = os.MkdirAll(stagedCovers, 0o755)
	_ = os.WriteFile(stagedDB, []byte("NEW_DB_DATA"), 0o644)
	_ = os.WriteFile(filepath.Join(stagedCovers, "keep_old.jpg"), []byte("OVERWRITTEN_COVER"), 0o644)

	err = ReplaceLibraryFiles(dbPath, badCoversTarget, &StagedRestore{
		RootDir:   stagedRoot,
		DBPath:    stagedDB,
		CoversDir: stagedCovers,
	})
	_ = lockFile.Close()
	if err == nil {
		t.Fatalf("expected ReplaceLibraryFiles error when coversDir is locked by open handle")
	}

	// File ảnh cũ trong coversDir KHÔNG bị ghi đè nửa chừng!
	gotCov, readErr := os.ReadFile(lockFilePath)
	if readErr != nil || string(gotCov) != "ORIGINAL_COVER" {
		t.Fatalf("expected original cover untouched after staged failure, got %q (err=%v)", string(gotCov), readErr)
	}
	// DB mới tạo (khi hasPrevDB=false) phải được xóa khi rollback.
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected newly created library.db removed on rollback when hasPrevDB=false")
	}

	// Trường hợp 2: có sẵn DB cũ (hasPrevDB=true), bước tráo covers thất bại -> DB cũ và ảnh cũ đều được giữ nguyên.
	if err := os.WriteFile(dbPath, []byte("EXISTING_OLD_DB"), 0o644); err != nil {
		t.Fatal(err)
	}
	lockFile2, err := os.OpenFile(lockFilePath, os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	err = ReplaceLibraryFiles(dbPath, badCoversTarget, &StagedRestore{
		RootDir:   stagedRoot,
		DBPath:    stagedDB,
		CoversDir: stagedCovers,
	})
	_ = lockFile2.Close()
	if err == nil {
		t.Fatalf("expected ReplaceLibraryFiles error on locked coversDir with existing DB")
	}
	if gotDB, readErr := os.ReadFile(dbPath); readErr != nil || string(gotDB) != "EXISTING_OLD_DB" {
		t.Fatalf("expected existing DB rolled back to EXISTING_OLD_DB, got %q (err=%v)", string(gotDB), readErr)
	}
	if gotCov, readErr := os.ReadFile(lockFilePath); readErr != nil || string(gotCov) != "ORIGINAL_COVER" {
		t.Fatalf("expected original cover untouched on second rollback, got %q (err=%v)", string(gotCov), readErr)
	}
}

func TestReplaceLibraryFilesUsesFreshStagingDirIgnoringStaleRestoringDir(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	if err := os.WriteFile(dbPath, []byte("OLD_DB"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "old.jpg"), []byte("OLD"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Tạo thư mục .restoring cũ có file rác để đảm bảo ReplaceLibraryFiles không bao giờ lẫn file rác vào covers mới.
	staleDir := coversDir + ".restoring"
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "stale-garbage.jpg"), []byte("GARBAGE"), 0o644); err != nil {
		t.Fatal(err)
	}

	stagedRoot := t.TempDir()
	stagedDB := filepath.Join(stagedRoot, "library.db")
	stagedCovers := filepath.Join(stagedRoot, "covers")
	if err := os.WriteFile(stagedDB, []byte("NEW_DB"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stagedCovers, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedCovers, "fresh.jpg"), []byte("FRESH"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ReplaceLibraryFiles(dbPath, coversDir, &StagedRestore{
		RootDir:   stagedRoot,
		DBPath:    stagedDB,
		CoversDir: stagedCovers,
	}); err != nil {
		t.Fatalf("ReplaceLibraryFiles failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(coversDir, "stale-garbage.jpg")); !os.IsNotExist(err) {
		t.Fatalf("expected stale-garbage.jpg not to pollute restored coversDir")
	}
	if got, err := os.ReadFile(filepath.Join(coversDir, "fresh.jpg")); err != nil || string(got) != "FRESH" {
		t.Fatalf("expected fresh.jpg restored, got %q (err=%v)", string(got), err)
	}
}

func strPtr(s string) *string { return &s }
