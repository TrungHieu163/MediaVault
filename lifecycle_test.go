package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mediavault/internal/config"
	"mediavault/internal/db"
	"mediavault/internal/paths"
	"mediavault/internal/sources"
	"mediavault/internal/update"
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

func TestConfigLoadErrorNotOverwrittenOnSave(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	corruptRaw := `{"rawg_api_key":"KEEP_MY_KEY", broken_json`
	if err := os.WriteFile(cfgPath, []byte(corruptRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(paths.AppPaths{
		BaseDir:    dir,
		DataDir:    dir,
		ConfigPath: cfgPath,
		WebviewDir: filepath.Join(dir, "webview"),
	}, nil, "test", 4)

	if _, err := app.SaveAppearance("light", "orange"); err == nil {
		t.Fatalf("SaveAppearance must return error when config.json is corrupt")
	}
	if _, err := app.SaveRAWGAPIKey("new-key"); err == nil {
		t.Fatalf("SaveRAWGAPIKey must return error when config.json is corrupt")
	}
	if _, err := app.SaveAutoBackupSettings(false, ""); err == nil {
		t.Fatalf("SaveAutoBackupSettings must return error when config.json is corrupt")
	}
	if _, err := app.ClearWebViewCache(); err == nil {
		t.Fatalf("ClearWebViewCache must return error when config.json is corrupt")
	}

	got, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != corruptRaw {
		t.Fatalf("corrupt config.json was overwritten: got %q", string(got))
	}
}

func TestConcurrentStoreAccessAndShutdownRaceFree(t *testing.T) {
	app := newBatchTestApp(t, "")
	if _, err := app.CreateManualWork(CreateManualRequest{
		Category: "anime",
		Status:   "active",
		Title:    "Concurrent Anime",
	}); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 25; j++ {
				_, _ = app.ListWorks("all", "all", "")
				_ = app.GetAppInfo()
				_, _ = app.SaveAppearance("dark", "blue")
			}
		}()
	}

	time.Sleep(5 * time.Millisecond)
	app.shutdown(nil)

	for i := 0; i < 4; i++ {
		<-done
	}

	// Sau shutdown, a.store == nil -> mọi RPC DB / backup phải trả lỗi gọn thay vì panic.
	if _, err := app.ListWorks("all", "all", ""); err == nil {
		t.Fatalf("expected error from ListWorks after shutdown")
	}
	if _, err := app.CreatePreDeleteBackup(); err == nil {
		t.Fatalf("expected error from CreatePreDeleteBackup after shutdown")
	}
	if _, err := app.RestoreBackupZIPOverwrite("missing.zip"); err == nil {
		t.Fatalf("expected error from RestoreBackupZIPOverwrite after shutdown")
	}
}

func TestDownloadAndApplyUpdateValidatesCachedCheckResult(t *testing.T) {
	app := newBatchTestApp(t, "")

	// Chưa gọi CheckForUpdate -> phải từ chối ngay.
	if err := app.DownloadAndApplyUpdate("https://evil.example/a.exe", strings.Repeat("a", 64), 100); err == nil {
		t.Fatalf("expected rejection when no cached CheckResult exists")
	}

	// Giả lập đã cache 1 CheckResult hợp lệ.
	app.updateMu.Lock()
	app.lastUpdateCheck = &update.CheckResult{
		UpdateAvailable: true,
		DownloadURL:     "https://github.com/TrungHieu163/MediaVault/releases/download/v1.0.0/MediaVault.exe",
		ExpectedSHA256:  strings.Repeat("b", 64),
		AssetSize:       1234,
	}
	app.updateMu.Unlock()

	// Frontend gửi URL hoặc SHA-256 bị giả mạo -> phải bị từ chối.
	if err := app.DownloadAndApplyUpdate("https://evil.example/MediaVault.exe", strings.Repeat("b", 64), 1234); err == nil || !strings.Contains(err.Error(), "không khớp") {
		t.Fatalf("expected mismatch rejection for tampered URL, got %v", err)
	}
	if err := app.DownloadAndApplyUpdate("https://github.com/TrungHieu163/MediaVault/releases/download/v1.0.0/MediaVault.exe", strings.Repeat("c", 64), 1234); err == nil || !strings.Contains(err.Error(), "không khớp") {
		t.Fatalf("expected mismatch rejection for tampered SHA-256, got %v", err)
	}
}

func TestPreviewAttachSourceIncludesChaptersFieldForMangaAndNovel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":          4242,
					"type":        "MANGA",
					"format":      "NOVEL",
					"title":       map[string]any{"romaji": "Preview Chapters Novel"},
					"volumes":     10,
					"chapters":    nil,
					"description": "Desc",
				},
			},
		})
	}))
	defer srv.Close()

	app := newBatchTestApp(t, srv.URL)
	ch50 := 50
	created, err := app.CreateManualWork(CreateManualRequest{
		Category: "novel",
		Status:   "active",
		Title:    "Preview Chapters Novel",
		Chapters: &ch50,
	})
	if err != nil {
		t.Fatal(err)
	}

	pv, err := app.PreviewAttachSource(created.UUID, "anilist", "4242")
	if err != nil {
		t.Fatalf("PreviewAttachSource failed: %v", err)
	}
	var chapField *AttachFieldPreview
	for i := range pv.Fields {
		if pv.Fields[i].Field == "chapters" {
			chapField = &pv.Fields[i]
			break
		}
	}
	if chapField == nil {
		t.Fatalf("expected 'chapters' field in AttachPreviewResponse, got %+v", pv.Fields)
	}
	if !chapField.Changed || !chapField.DefaultKeepUser || chapField.CurrentValue != "50 chương" || chapField.SourceValue != "—" {
		t.Fatalf("unexpected chapters preview field: %+v", *chapField)
	}
}

func TestAddAndRefreshAbortCleanlyWhenContextCanceledDuringCoverDownload(t *testing.T) {
	var cancelFn context.CancelFunc
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cover.png" {
			// Hủy ctx ngay khi ảnh đang tải (trước khi ghi DB).
			if cancelFn != nil {
				cancelFn()
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":         5551,
					"type":       "ANIME",
					"format":     "TV",
					"title":      map[string]any{"romaji": "Canceled Anime"},
					"coverImage": map[string]any{"extraLarge": srv.URL + "/cover.png"},
				},
			},
		})
	}))
	defer srv.Close()

	app := newBatchTestApp(t, srv.URL)
	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	ctx, cancel := context.WithCancel(context.Background())
	cancelFn = cancel
	defer cancel()

	// addWorkFromSourceCtx: ctx bị hủy sau bước DownloadCover -> phải trả lỗi và KHÔNG ghi vào DB.
	if _, err := app.addWorkFromSourceCtx(ctx, AddFromSourceRequest{
		Category: "anime",
		Status:   "active",
		Source:   "anilist",
		SourceID: "5551",
	}); err == nil {
		t.Fatalf("expected addWorkFromSourceCtx to fail when ctx canceled after DownloadCover")
	}
	list, err := app.ListWorks("all", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("canceled addWorkFromSourceCtx must not insert into DB, got %d works", len(list))
	}

	// refreshSingleRef: tạo sẵn 1 anime, sau đó hủy ctx trong bước DownloadCover -> không cập nhật title mới vào DB.
	existing, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "anime",
		Status:     "active",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "5551",
		Title:      "Original Title",
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := app.store.GetWorkSourceRef(existing.UUID)
	if err != nil {
		t.Fatal(err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	cancelFn = cancel2
	defer cancel2()

	if _, err := app.refreshSingleRef(ctx2, ref); err == nil {
		t.Fatalf("expected refreshSingleRef to fail when ctx canceled after DownloadCover")
	}
	got, err := app.store.GetWorkDetail(existing.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Original Title" {
		t.Fatalf("canceled refreshSingleRef must not update DB, got title=%q", got.Title)
	}
}
