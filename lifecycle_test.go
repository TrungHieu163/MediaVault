package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"mediavault/internal/config"
	"mediavault/internal/db"
	"mediavault/internal/paths"
)

func TestAutoBackupErrorRecordedExposedDismissedAndClearedOnSuccess(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	backupsDir := filepath.Join(dir, "backups")
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Thư viện cần có ít nhất 1 tác phẩm để tự sao lưu không bị bỏ qua.
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category: "anime",
		Status:   "active",
		Title:    "Backup Alert Test Anime",
	}); err != nil {
		t.Fatal(err)
	}

	// Tạo một file thường rồi đặt làm thư mục tự sao lưu để ép RunDailyAutoBackup thất bại.
	badTarget := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(badTarget, []byte("block"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.AutoBackupEnabled = true
	cfg.AutoBackupDir = badTarget
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	app := NewApp(paths.AppPaths{
		BaseDir:    dir,
		DataDir:    dir,
		DBPath:     dbPath,
		ConfigPath: cfgPath,
		CoversDir:  coversDir,
		BackupsDir: backupsDir,
	}, store, "test", 4)

	// 1. Giả lập đóng app khi thư mục tự sao lưu lỗi -> lỗi phải được lưu vào config.json và hiện qua GetSettings.
	app.runAutoBackupOnShutdownLocked()

	settings, err := app.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if settings.LastAutoBackupError == "" {
		t.Fatalf("expected LastAutoBackupError to be recorded on shutdown failure")
	}
	if settings.LastAutoBackupErrorAt == "" {
		t.Fatalf("expected LastAutoBackupErrorAt timestamp to be recorded")
	}

	// 2. Bấm "Đã hiểu" (DismissAutoBackupError) -> xóa cảnh báo lỗi.
	if err := app.DismissAutoBackupError(); err != nil {
		t.Fatalf("DismissAutoBackupError failed: %v", err)
	}
	afterDismiss, err := app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if afterDismiss.LastAutoBackupError != "" || afterDismiss.LastAutoBackupErrorAt != "" {
		t.Fatalf("expected error cleared after dismiss, got err=%q at=%q", afterDismiss.LastAutoBackupError, afterDismiss.LastAutoBackupErrorAt)
	}

	// 3. Ghi lại lỗi một lần nữa, rồi sửa thư mục về hợp lệ và chạy tự sao lưu thành công -> lỗi cũ phải tự xóa!
	app.runAutoBackupOnShutdownLocked()
	recheck, err := app.GetSettings()
	if err != nil || recheck.LastAutoBackupError == "" {
		t.Fatalf("expected error recorded again before recovery, got %+v (err=%v)", recheck, err)
	}

	cfgFix, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfgFix.AutoBackupDir = backupsDir
	if err := config.Save(cfgPath, cfgFix); err != nil {
		t.Fatal(err)
	}

	app.runAutoBackupOnShutdownLocked()

	recovered, err := app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if recovered.LastAutoBackupError != "" || recovered.LastAutoBackupErrorAt != "" {
		t.Fatalf("expected error auto-cleared after successful backup, got err=%q at=%q", recovered.LastAutoBackupError, recovered.LastAutoBackupErrorAt)
	}
	if recovered.LastAutoBackupAt == "" {
		t.Fatalf("expected LastAutoBackupAt set after successful backup")
	}
}

func TestBeforeCloseWaitsForFlushAndConfirmsQuit(t *testing.T) {
	var emitted atomic.Int32
	var quitCalled atomic.Int32

	app := NewApp(paths.AppPaths{}, nil, "test", 4)
	app.closeFallbackDelay = 2 * time.Second
	app.onBeforeCloseEmit = func() {
		emitted.Add(1)
	}
	app.onConfirmQuit = func() {
		quitCalled.Add(1)
	}

	// Lần gọi đầu tiên phải chặn đóng (prevent=true) và gửi sự kiện cho frontend lưu ghi chú.
	if prevent := app.beforeClose(nil); !prevent {
		t.Fatalf("expected first beforeClose to return prevent=true")
	}
	if emitted.Load() != 1 {
		t.Fatalf("expected 1 before-close emit, got %d", emitted.Load())
	}

	// Nếu người dùng bấm đóng lần nữa trong lúc đang lưu -> vẫn chặn và không gửi sự kiện trùng.
	if prevent := app.beforeClose(nil); !prevent {
		t.Fatalf("expected second beforeClose while pending to return prevent=true")
	}
	if emitted.Load() != 1 {
		t.Fatalf("expected still 1 emit while pending, got %d", emitted.Load())
	}

	// Frontend lưu xong ghi chú và gọi ConfirmReadyToClose -> kích hoạt thoát đúng 1 lần.
	app.ConfirmReadyToClose()
	if quitCalled.Load() != 1 {
		t.Fatalf("expected quit called once after ConfirmReadyToClose, got %d", quitCalled.Load())
	}

	// Khi Wails gọi lại beforeClose để hoàn tất thoát -> phải cho phép đóng (prevent=false).
	if prevent := app.beforeClose(nil); prevent {
		t.Fatalf("expected beforeClose after ConfirmReadyToClose to return prevent=false")
	}
}

func TestBeforeCloseFallbackTimerPreventsHang(t *testing.T) {
	quitDone := make(chan struct{}, 1)

	app := NewApp(paths.AppPaths{}, nil, "test", 4)
	app.closeFallbackDelay = 40 * time.Millisecond
	app.onBeforeCloseEmit = func() {}
	app.onConfirmQuit = func() {
		select {
		case quitDone <- struct{}{}:
		default:
		}
	}

	if prevent := app.beforeClose(nil); !prevent {
		t.Fatalf("expected prevent=true initially")
	}

	select {
	case <-quitDone:
		// OK: hẹn giờ dự phòng đã tự gọi thoát để không treo app.
	case <-time.After(1 * time.Second):
		t.Fatalf("expected fallback timer to confirm close when frontend does not respond")
	}

	if prevent := app.beforeClose(nil); prevent {
		t.Fatalf("expected prevent=false after fallback timer fired")
	}
}

func TestClearWebViewCacheFreesCacheAndSchedulesFullClean(t *testing.T) {
	dir := t.TempDir()
	webviewDir := filepath.Join(dir, "webview")
	cfgPath := filepath.Join(dir, "config.json")

	cacheFile := filepath.Join(webviewDir, "EBWebView", "Default", "Cache", "data_1")
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cacheFile, make([]byte, 8192), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(paths.AppPaths{
		BaseDir:    dir,
		DataDir:    dir,
		ConfigPath: cfgPath,
		WebviewDir: webviewDir,
	}, nil, "test", 4)

	res, err := app.ClearWebViewCache()
	if err != nil {
		t.Fatalf("ClearWebViewCache failed: %v", err)
	}
	if res.FreedBytes != 8192 || res.RemainingBytes != 0 || !res.ScheduledFullClean {
		t.Fatalf("unexpected ClearWebViewCacheResult: %+v", res)
	}

	settings, err := app.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if !settings.ClearWebViewPending {
		t.Fatalf("expected ClearWebViewPending=true in settings")
	}
	if settings.WebViewSizeBytes != 0 {
		t.Fatalf("expected WebViewSizeBytes=0, got %d", settings.WebViewSizeBytes)
	}
}
