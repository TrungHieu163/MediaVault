package backup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mediavault/internal/db"
)

func TestAutoBackupEveryCloseOverwriteRetentionAndFailureSafety(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	autoDir := filepath.Join(dir, "custom-auto-backups")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "c1.png"), []byte("cover-bytes-1"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	day1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)

	// 1. Thư viện trống -> bỏ qua, không tạo file tự sao lưu.
	resEmpty, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.2", day1, AutoBackupMaxKeep)
	if err != nil {
		t.Fatalf("empty RunDailyAutoBackup failed: %v", err)
	}
	if resEmpty.Created || resEmpty.SkippedReason != "empty_library" {
		t.Fatalf("expected skipped empty_library, got %+v", resEmpty)
	}

	// Thêm tác phẩm thứ nhất.
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category:  "game",
		Status:    "active",
		Title:     "Game 1",
		CoverFile: "c1.png",
	}); err != nil {
		t.Fatal(err)
	}

	// Đặt sẵn 1 file ZIP thủ công khác trong cùng thư mục để đảm bảo PruneAutoBackups KHÔNG xóa nó.
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	unrelatedPath := filepath.Join(autoDir, "MyManualBackup.zip")
	if err := os.WriteFile(unrelatedPath, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Đóng app lần 1 ngày 10/12 -> tạo MediaVault-auto-20261210.zip (1 tác phẩm).
	res1, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.2", day1, AutoBackupMaxKeep)
	if err != nil {
		t.Fatalf("day1 first close failed: %v", err)
	}
	if !res1.Created || res1.DayKey != "2026-12-10" {
		t.Fatalf("expected created on 2026-12-10, got %+v", res1)
	}
	sum1, err := InspectZIP(res1.FilePath)
	if err != nil || sum1.WorkCount != 1 || sum1.CoverCount != 1 {
		t.Fatalf("first auto backup ZIP invalid: summary=%+v err=%v", sum1, err)
	}

	// 3. Thêm tác phẩm thứ 2 rồi đóng app lần 2 CÙNG NGÀY -> GHI ĐÈ file ngày hôm nay (2 tác phẩm, vẫn 1 file).
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category: "anime",
		Status:   "completed",
		Title:    "Anime 2",
	}); err != nil {
		t.Fatal(err)
	}
	res2, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.2", day1.Add(3*time.Hour), AutoBackupMaxKeep)
	if err != nil {
		t.Fatalf("day1 second close failed: %v", err)
	}
	if !res2.Created || res2.FilePath != res1.FilePath {
		t.Fatalf("expected same-day file overwritten at %s, got %+v", res1.FilePath, res2)
	}
	sum2, err := InspectZIP(res2.FilePath)
	if err != nil || sum2.WorkCount != 2 {
		t.Fatalf("expected overwritten ZIP to have 2 works, got summary=%+v err=%v", sum2, err)
	}

	// 4a. Giả lập lỗi khi ghi/thay thế file mới (giữ khóa mở file đích giống tình huống file đang bị chương trình khác mở trên Windows)
	// -> hàm trả lỗi, dọn sạch file .tmp và file MediaVault-auto-20261210.zip cũ PHẢI CÒN NGUYÊN từng byte!
	origBytes, err := os.ReadFile(res2.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	lockedHandle, err := os.Open(res2.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	_, lockErr := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.2", day1.Add(4*time.Hour), AutoBackupMaxKeep)
	_ = lockedHandle.Close()
	if lockErr == nil {
		t.Fatalf("expected error when destination auto-backup file is locked")
	}

	// 4b. Giả lập lỗi khi xuất DB (store đã đóng) -> trả lỗi và file cũ vẫn còn nguyên.
	brokenStore, err := db.Open(filepath.Join(dir, "broken.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = brokenStore.Close()
	if _, err := RunDailyAutoBackup(brokenStore, coversDir, autoDir, "1.0.2", day1.Add(5*time.Hour), AutoBackupMaxKeep); err == nil {
		t.Fatalf("expected error when store is closed")
	}

	afterFailBytes, err := os.ReadFile(res2.FilePath)
	if err != nil {
		t.Fatalf("existing auto backup disappeared after failed write: %v", err)
	}
	if !bytes.Equal(origBytes, afterFailBytes) {
		t.Fatalf("existing auto backup was corrupted after failed write!")
	}
	// Không để sót file .tmp nào trong autoDir sau khi lỗi.
	entries, _ := os.ReadDir(autoDir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("leftover temp file found after failed backup: %s", e.Name())
		}
	}

	// 5. Đặt thêm các file thuộc nhóm bản an toàn vào cùng thư mục để kiểm tra cách ly 2 nhóm.
	safetyFiles := []string{
		"pre-restore-20261201-100000.000.zip",
		"pre-delete-20261202-100000.000.zip",
		"library-pre-migrate-v2-to-v3-20261203.db",
	}
	for _, name := range safetyFiles {
		if err := os.WriteFile(filepath.Join(autoDir, name), []byte("safety"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Giả lập thêm 6 ngày tiếp theo (tổng 7 ngày: 10..16) -> chỉ giữ đúng 5 file MediaVault-auto-* mới nhất (12..16)!
	for i := 1; i <= 6; i++ {
		d := day1.AddDate(0, 0, i)
		r, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.9", d, AutoBackupMaxKeep)
		if err != nil {
			t.Fatalf("day +%d failed: %v", i, err)
		}
		if !r.Created {
			t.Fatalf("expected backup created on day +%d, got %+v", i, r)
		}
	}

	for _, removedDay := range []string{"20261210", "20261211"} {
		p := filepath.Join(autoDir, fmt.Sprintf("MediaVault-auto-%s.zip", removedDay))
		if fileExists(p) {
			t.Fatalf("expected old auto backup %s pruned", p)
		}
	}
	for d := 12; d <= 16; d++ {
		p := filepath.Join(autoDir, fmt.Sprintf("MediaVault-auto-202612%02d.zip", d))
		if !fileExists(p) {
			t.Fatalf("expected recent auto backup %s kept", p)
		}
	}

	// Dọn nhóm MediaVault-auto-* tuyệt đối KHÔNG được xóa file nhóm an toàn hay file người dùng tự đặt tên.
	for _, name := range safetyFiles {
		if !fileExists(filepath.Join(autoDir, name)) {
			t.Fatalf("safety backup %s must never be deleted by PruneAutoBackups", name)
		}
	}
	if !fileExists(unrelatedPath) {
		t.Fatalf("unrelated user file must never be deleted by PruneAutoBackups")
	}

	// Ngược lại, dọn nhóm bản an toàn (db.PruneBackups) cũng KHÔNG được xóa bất kỳ file MediaVault-auto-* hay file người dùng nào.
	if err := db.PruneBackups(autoDir, db.MaxBackupFiles); err != nil {
		t.Fatalf("db.PruneBackups failed: %v", err)
	}
	for d := 12; d <= 16; d++ {
		p := filepath.Join(autoDir, fmt.Sprintf("MediaVault-auto-202612%02d.zip", d))
		if !fileExists(p) {
			t.Fatalf("auto backup %s must never be deleted by db.PruneBackups", p)
		}
	}
	if !fileExists(unrelatedPath) {
		t.Fatalf("unrelated user file must never be deleted by db.PruneBackups")
	}
}

func TestPruneAutoBackupsCaseInsensitiveSort(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"mediavault-auto-20261201.zip", // cũ nhất -> phải bị xóa
		"MediaVault-auto-20261202.zip",
		"MEDIAVAULT-AUTO-20261203.zip",
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("z"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := PruneAutoBackups(dir, 2); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(dir, "mediavault-auto-20261201.zip")) {
		t.Fatalf("expected oldest lowercase auto backup pruned")
	}
	if !fileExists(filepath.Join(dir, "MediaVault-auto-20261202.zip")) || !fileExists(filepath.Join(dir, "MEDIAVAULT-AUTO-20261203.zip")) {
		t.Fatalf("expected newest 2 auto backups kept regardless of case")
	}
}
