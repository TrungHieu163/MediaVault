package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"mediavault/internal/config"
	"mediavault/internal/db"
)

func TestAppUnlockWorkField_CoverOfflinePreservesUserCoverAndOnlineRestores(t *testing.T) {
	pngBytes, err := base64.StdEncoding.DecodeString(testTinyPNG)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}

	var allowDownload int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&allowDownload) == 0 {
			http.Error(w, "offline simulated", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	app := newBatchTestApp(t, "")

	// Tạo tác phẩm có nguồn, ảnh nguồn ban đầu tồn tại trên đĩa.
	srcCover := "w1_source.png"
	if err := os.WriteFile(filepath.Join(app.paths.CoversDir, srcCover), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:  "anime",
		Status:    "active",
		Source:    "anilist",
		SourceID:  "1234",
		Title:     "Test Cover Work",
		CoverFile: srcCover,
		CoverURL:  srv.URL + "/cover.png",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Người dùng thay ảnh riêng -> ảnh nguồn cũ bị xóa khỏi đĩa, ws.cover_file = NULL.
	updated, err := app.UpdateWork(UpdateWorkRequest{
		UUID:         created.UUID,
		Status:       "active",
		Title:        "Test Cover Work",
		CoverAction:  "replace",
		CoverDataURL: "data:image/png;base64," + testTinyPNG,
	})
	if err != nil {
		t.Fatalf("UpdateWork replace: %v", err)
	}
	userCoverFile := updated.CoverFile
	if userCoverFile == "" {
		t.Fatalf("expected user cover file saved")
	}
	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, srcCover)); !os.IsNotExist(err) {
		t.Fatalf("expected old source cover %s deleted after replace", srcCover)
	}

	// 1. Khi tải ảnh nguồn lỗi (offline): UnlockWorkField("cover") PHẢI trả lỗi và GIỮ NGUYÊN ảnh riêng trên đĩa & DB.
	if _, err := app.UnlockWorkField(created.UUID, "cover"); err == nil {
		t.Fatalf("expected error unlocking cover while source cover download fails")
	}
	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, userCoverFile)); err != nil {
		t.Fatalf("user cover %s MUST still exist on disk after failed unlock: %v", userCoverFile, err)
	}
	afterFail, err := app.store.GetWorkDetail(created.UUID)
	if err != nil || afterFail.CoverFile != userCoverFile {
		t.Fatalf("expected DB cover unchanged (%q), got %q (err=%v)", userCoverFile, afterFail.CoverFile, err)
	}

	// 2. Khi tải ảnh nguồn thành công (online): tải trước -> mở khóa -> xóa ảnh riêng cũ, hiện ảnh nguồn mới.
	atomic.StoreInt32(&allowDownload, 1)
	reverted, err := app.UnlockWorkField(created.UUID, "cover")
	if err != nil {
		t.Fatalf("UnlockWorkField(cover) online failed: %v", err)
	}
	if reverted.CoverFile == "" || reverted.CoverFile == userCoverFile {
		t.Fatalf("expected new source cover file, got %q", reverted.CoverFile)
	}
	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, reverted.CoverFile)); err != nil {
		t.Fatalf("restored source cover missing on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, userCoverFile)); !os.IsNotExist(err) {
		t.Fatalf("expected old user cover %s deleted after successful unlock", userCoverFile)
	}
}

func TestAppUpdateWork_ClearCoverRedownloadsSourceOnlineAndAllowsOffline(t *testing.T) {
	pngBytes, err := base64.StdEncoding.DecodeString(testTinyPNG)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}

	var allowDownload int32 = 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&allowDownload) == 0 {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	app := newBatchTestApp(t, "")
	created, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category: "anime",
		Status:   "active",
		Source:   "anilist",
		SourceID: "2234",
		Title:    "Clear Cover Test",
		CoverURL: srv.URL + "/cover.png",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Thay ảnh riêng rồi bấm "Xóa ảnh" (clear) khi online -> phải tải lại ảnh nguồn và hiển thị ngay.
	replaced, err := app.UpdateWork(UpdateWorkRequest{
		UUID:         created.UUID,
		Status:       "active",
		Title:        "Clear Cover Test",
		CoverAction:  "replace",
		CoverDataURL: "data:image/png;base64," + testTinyPNG,
	})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	clearedOnline, err := app.UpdateWork(UpdateWorkRequest{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Clear Cover Test",
		CoverAction: "clear",
	})
	if err != nil {
		t.Fatalf("clear online: %v", err)
	}
	if clearedOnline.CoverFile == "" || clearedOnline.CoverFile == replaced.CoverFile {
		t.Fatalf("expected source cover restored on clear while online, got %q", clearedOnline.CoverFile)
	}

	// Thay ảnh riêng lại rồi bấm "Xóa ảnh" (clear) khi offline -> vẫn cho clear thành công (trống ảnh tạm, sẽ tải ở lần Làm mới sau).
	atomic.StoreInt32(&allowDownload, 0)
	if _, err := app.UpdateWork(UpdateWorkRequest{
		UUID:         created.UUID,
		Status:       "active",
		Title:        "Clear Cover Test",
		CoverAction:  "replace",
		CoverDataURL: "data:image/png;base64," + testTinyPNG,
	}); err != nil {
		t.Fatalf("replace 2: %v", err)
	}
	clearedOffline, err := app.UpdateWork(UpdateWorkRequest{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Clear Cover Test",
		CoverAction: "clear",
	})
	if err != nil {
		t.Fatalf("clear offline should still succeed, got error: %v", err)
	}
	if clearedOffline.CoverFile != "" {
		t.Errorf("expected empty cover when cleared offline without local source file, got %q", clearedOffline.CoverFile)
	}
}

func TestStartupShadowedCoverCleanup_BacksUpBeforeDeleteAndStopsOnBackupFailure(t *testing.T) {
	pngBytes, err := base64.StdEncoding.DecodeString(testTinyPNG)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}

	app := newBatchTestApp(t, "")

	// Seed 1 tác phẩm có đồng thời works.cover_file và work_sources.cover_file cũ (trạng thái trước bản sửa).
	srcFile := "legacy_source.png"
	userFile := "legacy_user.png"
	if err := os.WriteFile(filepath.Join(app.paths.CoversDir, srcFile), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.paths.CoversDir, userFile), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:  "anime",
		Status:    "active",
		Source:    "anilist",
		SourceID:  "3334",
		Title:     "Shadowed Cover Work",
		CoverFile: srcFile,
		CoverURL:  "https://example.com/legacy.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.DB().Exec(`UPDATE works SET cover_file = ? WHERE uuid = ?`, userFile, created.UUID); err != nil {
		t.Fatal(err)
	}

	// 1. Làm hỏng đường dẫn backupsDir (trỏ vào 1 file thường) để tạo bản sao lưu ZIP thất bại -> PHẢI dừng, không xóa file nào!
	badBackupPath := filepath.Join(app.paths.DataDir, "not-a-dir")
	if err := os.WriteFile(badBackupPath, []byte("block"), 0o644); err != nil {
		t.Fatal(err)
	}
	origBackupsDir := app.paths.BackupsDir
	app.paths.BackupsDir = badBackupPath

	app.runOneTimeShadowedCoverCleanup()

	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, srcFile)); err != nil {
		t.Fatalf("shadowed source cover MUST NOT be deleted when backup fails: %v", err)
	}
	cfgAfterFail, err := config.Load(app.paths.ConfigPath)
	if err != nil || cfgAfterFail.ShadowedCoversCleaned {
		t.Fatalf("ShadowedCoversCleaned must remain false when backup fails (got %v, err=%v)", cfgAfterFail.ShadowedCoversCleaned, err)
	}

	// 2. Khôi phục backupsDir hợp lệ -> tạo ZIP pre-optimize-* trước, rồi dọn srcFile, giữ userFile, đánh dấu đã chạy.
	app.paths.BackupsDir = origBackupsDir
	app.runOneTimeShadowedCoverCleanup()

	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, srcFile)); !os.IsNotExist(err) {
		t.Fatalf("expected shadowed source cover %s deleted after backup succeeded", srcFile)
	}
	if _, err := os.Stat(filepath.Join(app.paths.CoversDir, userFile)); err != nil {
		t.Fatalf("user cover %s must remain intact: %v", userFile, err)
	}
	cfgAfterOK, err := config.Load(app.paths.ConfigPath)
	if err != nil || !cfgAfterOK.ShadowedCoversCleaned {
		t.Fatalf("expected ShadowedCoversCleaned=true after cleanup (err=%v)", err)
	}

	entries, err := os.ReadDir(app.paths.BackupsDir)
	if err != nil {
		t.Fatal(err)
	}
	foundSafetyZIP := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pre-optimize-") && strings.HasSuffix(e.Name(), ".zip") {
			foundSafetyZIP = true
		}
	}
	if !foundSafetyZIP {
		t.Fatalf("expected safety backup ZIP created before deleting shadowed covers, got %v", entries)
	}
}
