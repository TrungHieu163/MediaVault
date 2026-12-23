package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mediavault/internal/db"
)

func TestDailyAutoBackupOncePerDayAndRetention(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	autoDir := filepath.Join(dir, "custom-auto-backups")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "c1.png"), []byte("cover-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	day1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)

	// 1. Thư viện trống -> không tạo file tự sao lưu.
	resEmpty, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.1", "", day1, AutoBackupMaxKeep)
	if err != nil {
		t.Fatalf("empty RunDailyAutoBackup failed: %v", err)
	}
	if resEmpty.Created || resEmpty.SkippedReason != "empty_library" {
		t.Fatalf("expected skipped empty_library, got %+v", resEmpty)
	}

	// Thêm 1 tác phẩm vào thư viện.
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category:  "game",
		Status:    "active",
		Title:     "Test Game",
		CoverFile: "c1.png",
	}); err != nil {
		t.Fatal(err)
	}

	// Đặt sẵn 1 file ZIP thủ công của người dùng trong cùng thư mục để kiểm chứng PruneAutoBackups KHÔNG XÓA nó!
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	unrelatedPath := filepath.Join(autoDir, "MyManualBackup.zip")
	if err := os.WriteFile(unrelatedPath, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Đóng app lần 1 ngày 10/12 -> tạo MediaVault-auto-20261210.zip.
	res1, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.1", "", day1, AutoBackupMaxKeep)
	if err != nil {
		t.Fatalf("day1 RunDailyAutoBackup failed: %v", err)
	}
	if !res1.Created || res1.DayKey != "2026-12-10" {
		t.Fatalf("expected created on 2026-12-10, got %+v", res1)
	}
	summary, err := InspectZIP(res1.FilePath)
	if err != nil || summary.WorkCount != 1 || summary.CoverCount != 1 {
		t.Fatalf("auto backup ZIP invalid: summary=%+v err=%v", summary, err)
	}

	// 3. Đóng app lần 2 cùng ngày (có truyền lastBackupDay lẫn khi lastBackupDay rỗng) -> KHÔNG tạo thêm.
	resDupA, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.1", res1.DayKey, day1.Add(time.Hour), AutoBackupMaxKeep)
	if err != nil || resDupA.Created || resDupA.SkippedReason != "already_backed_up_today" {
		t.Fatalf("expected skip by lastBackupDay, got %+v (err=%v)", resDupA, err)
	}
	resDupB, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.1", "", day1.Add(2*time.Hour), AutoBackupMaxKeep)
	if err != nil || resDupB.Created || resDupB.SkippedReason != "already_backed_up_today" {
		t.Fatalf("expected skip by existing file, got %+v (err=%v)", resDupB, err)
	}

	// 4. Giả lập thêm 11 ngày tiếp theo (tổng 12 ngày) -> chỉ giữ đúng 10 bản mới nhất!
	lastDay := res1.DayKey
	for i := 1; i <= 11; i++ {
		d := day1.AddDate(0, 0, i)
		r, err := RunDailyAutoBackup(store, coversDir, autoDir, "1.0.1", lastDay, d, AutoBackupMaxKeep)
		if err != nil {
			t.Fatalf("day +%d failed: %v", i, err)
		}
		if !r.Created {
			t.Fatalf("expected backup created on day +%d, got %+v", i, r)
		}
		lastDay = r.DayKey
	}

	// 2 bản cũ nhất (20261210 và 20261211) phải bị xóa; 10 bản mới nhất (20261212..20261221) còn nguyên.
	for _, removedDay := range []string{"20261210", "20261211"} {
		p := filepath.Join(autoDir, fmt.Sprintf("MediaVault-auto-%s.zip", removedDay))
		if fileExists(p) {
			t.Fatalf("expected old auto backup %s pruned", p)
		}
	}
	for d := 12; d <= 21; d++ {
		p := filepath.Join(autoDir, fmt.Sprintf("MediaVault-auto-202612%02d.zip", d))
		if !fileExists(p) {
			t.Fatalf("expected recent auto backup %s kept", p)
		}
	}

	// File ZIP khác của người dùng trong cùng thư mục phải còn nguyên!
	if !fileExists(unrelatedPath) {
		t.Fatalf("unrelated user file must never be deleted by PruneAutoBackups")
	}
}
