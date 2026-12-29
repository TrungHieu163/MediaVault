package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"mediavault/internal/backup"
	"mediavault/internal/config"
	"mediavault/internal/covers"
	"mediavault/internal/db"
	"mediavault/internal/paths"
	"mediavault/internal/sources"
	"mediavault/internal/update"
)

// appVersion có thể được truyền lúc build bản phát hành qua: -ldflags "-X main.appVersion=1.0.0"
var appVersion = "0.1.0"

// AppInfo cung cấp thông tin cơ bản và đường dẫn portable cho giao diện hiển thị.
type AppInfo struct {
	Version         string         `json:"version"`
	WebViewVersion  string         `json:"webViewVersion"`
	DBSchemaVersion int            `json:"dbSchemaVersion"`
	Paths           paths.AppPaths `json:"paths"`
}

// CreateManualRequest là dữ liệu giao diện gửi lên khi thêm tác phẩm nhập tay.
type CreateManualRequest struct {
	Category     string   `json:"category"`
	Status       string   `json:"status"`
	Title        string   `json:"title"`
	Year         *int     `json:"year"`
	Total        *int     `json:"total"`
	Chapters      *int     `json:"chapters"`
	Unit          string   `json:"unit"`
	ReleaseStatus string   `json:"releaseStatus"`
	Description   string   `json:"description"`
	CoverDataURL string   `json:"coverDataUrl"`
	Aliases      []string `json:"aliases"`
	UserTags     []string `json:"userTags"`
	Creators     []string `json:"creators"`
	Platforms    []string `json:"platforms"`
}

// UpdateWorkRequest là dữ liệu giao diện gửi lên khi chỉnh sửa thông tin tác phẩm.
type UpdateWorkRequest struct {
	UUID         string   `json:"uuid"`
	Status       string   `json:"status"`
	Title        string   `json:"title"`
	Year         *int     `json:"year"`
	Total        *int     `json:"total"`
	Chapters      *int     `json:"chapters"`
	Unit          string   `json:"unit"`
	ReleaseStatus string   `json:"releaseStatus"`
	Description   string   `json:"description"`
	CoverAction  string   `json:"coverAction"` // "keep" | "replace" | "clear"
	CoverDataURL string   `json:"coverDataUrl"`
	Aliases      []string `json:"aliases"`
	UserTags     []string `json:"userTags"`
	Creators     []string `json:"creators"`
	Platforms    []string `json:"platforms"`
}

// AddFromSourceRequest là dữ liệu giao diện gửi lên khi chọn thêm tác phẩm từ nguồn ngoài.
type AddFromSourceRequest struct {
	Category        string   `json:"category"`
	Status          string   `json:"status"`
	Source          string   `json:"source"`
	SourceID        string   `json:"sourceId"`
	PlayedPlatforms []string `json:"playedPlatforms"`
}

var errStoreNotReady = errors.New("database chưa sẵn sàng")

// App chứa các hàm Go được Wails đưa sang cho frontend gọi.
type App struct {
	ctxMu              sync.RWMutex
	ctx                context.Context
	started            atomic.Bool
	mu                 sync.RWMutex // bảo vệ vòng đời a.store và a.dbSchemaVersion
	configMu           sync.Mutex   // đồng bộ mọi luồng đọc -> sửa -> ghi data/config.json
	closeMu            sync.Mutex
	closingConfirmed   bool
	closeFlushPending  bool
	closeFallbackDelay time.Duration // mặc định 1.5s; có thể thu ngắn trong unit test
	onBeforeCloseEmit  func()        // hook tùy chọn cho unit test
	onConfirmQuit      func()        // hook tùy chọn cho unit test
	refreshMu          sync.Mutex
	refreshCancel      context.CancelFunc
	batchMu            sync.Mutex
	batchCancel        context.CancelFunc
	updating           atomic.Bool
	updateMu           sync.Mutex
	lastUpdateCheck    *update.CheckResult
	paths              paths.AppPaths
	store              *db.Store
	anilist            *sources.AniListAdapter
	ranobedb           *sources.RanobeDBAdapter
	updater            *update.Checker
	coverClient        *http.Client // nil ở bản chạy thật (dùng client chống SSRF mặc định); chỉ gán trong unit test
	recMu              sync.Mutex
	recSessions        map[string]*recSession
	rawgTestAdapter    *sources.RAWGAdapter // chỉ dùng trong unit test để mock RAWG
	webViewVersion     string
	dbSchemaVersion    int
}

func (a *App) getCtx() context.Context {
	a.ctxMu.RLock()
	ctx := a.ctx
	a.ctxMu.RUnlock()
	return ctx
}

func (a *App) setCtx(ctx context.Context) {
	a.ctxMu.Lock()
	a.ctx = ctx
	a.ctxMu.Unlock()
}

func (a *App) cancelBackgroundTasks() {
	a.CancelBatchAdd()
	a.CancelBatchRefresh()
}

func (a *App) withStore(fn func(*db.Store) error) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.store == nil {
		return errStoreNotReady
	}
	return fn(a.store)
}

func withStoreVal[T any](a *App, fn func(*db.Store) (T, error)) (T, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.store == nil {
		var zero T
		return zero, errStoreNotReady
	}
	return fn(a.store)
}

func NewApp(appPaths paths.AppPaths, store *db.Store, webViewVersion string, dbSchemaVersion int) *App {
	return &App{
		paths:           appPaths,
		store:           store,
		anilist:         sources.NewAniListAdapter(),
		ranobedb:        sources.NewRanobeDBAdapter(),
		updater:         update.NewChecker(update.DefaultRepo),
		webViewVersion:  webViewVersion,
		dbSchemaVersion: dbSchemaVersion,
	}
}

func (a *App) startup(ctx context.Context) {
	a.setCtx(ctx)
	a.started.Store(true)

	// Mở SQLite sau khi SingleInstanceLock xác nhận đây là tiến trình chính duy nhất.
	a.mu.Lock()
	needOpen := a.store == nil
	a.mu.Unlock()
	if needOpen {
		store, err := db.Open(a.paths.DBPath, a.paths.BackupsDir)
		if err != nil {
			paths.ShowFatalErrorDialog("MediaVault — Lỗi Database", err.Error())
			os.Exit(1)
		}
		schemaVer, err := store.SchemaVersion()
		if err != nil {
			_ = store.Close()
			paths.ShowFatalErrorDialog("MediaVault — Lỗi Database", err.Error())
			os.Exit(1)
		}
		a.mu.Lock()
		a.store = store
		a.dbSchemaVersion = schemaVer
		a.mu.Unlock()
	}

	// Nén ảnh bìa cũ một lần duy nhất (tự sao lưu ZIP trước; sao lưu lỗi thì dừng không nén).
	a.runOneTimeCoverOptimization()

	// Dọn một lần duy nhất các file ảnh nguồn cũ còn sót ở những tác phẩm đã có ảnh riêng (sao lưu ZIP an toàn trước).
	a.runOneTimeShadowedCoverCleanup()

	// Sau khi bản mới đã khởi động ổn định (DB + cửa sổ sẵn sàng), dọn file MediaVault.old.exe ở nền.
	if a.paths.BaseDir != "" {
		go func(dir string) {
			_ = update.CleanupOldExecutable(dir)
		}(a.paths.BaseDir)
	}
}

// wasPrimaryInstance cho biết tiến trình này đã thực sự vào startup (không bị SingleInstanceLock thoát sớm).
func (a *App) wasPrimaryInstance() bool {
	return a.started.Load()
}

// onSecondInstanceLaunch được Wails gọi khi người dùng mở thêm lần 2 — đưa cửa sổ hiện có lên trước.
func (a *App) onSecondInstanceLaunch(_ options.SecondInstanceData) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return
	}
	runtime.WindowUnminimise(appCtx)
	runtime.WindowShow(appCtx)
	runtime.Show(appCtx)
}

// beforeClose chặn đóng cửa sổ lần đầu để giao diện kịp lưu ghi chú cá nhân đang gõ dở
// trước khi đóng SQLite và chạy tự sao lưu. Có hẹn giờ dự phòng 1.5 giây để không bao giờ treo việc đóng app.
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.closeMu.Lock()
	if a.closingConfirmed {
		a.closeMu.Unlock()
		return false
	}
	if a.closeFlushPending {
		a.closeMu.Unlock()
		return true
	}
	a.closeFlushPending = true
	emitHook := a.onBeforeCloseEmit
	delay := a.closeFallbackDelay
	if delay <= 0 {
		delay = 1500 * time.Millisecond
	}
	a.closeMu.Unlock()

	if emitHook != nil {
		emitHook()
	} else if ctx != nil {
		runtime.EventsEmit(ctx, "app:before-close")
	} else if appCtx := a.getCtx(); appCtx != nil {
		runtime.EventsEmit(appCtx, "app:before-close")
	}

	// Hẹn giờ dự phòng: nếu WebView bị treo hoặc không phản hồi kịp thì vẫn đóng cửa sổ bình thường.
	go func(d time.Duration) {
		time.Sleep(d)
		a.ConfirmReadyToClose()
	}(delay)

	return true
}

// ConfirmReadyToClose được giao diện gọi ngay sau khi đã lưu xong ghi chú đang chờ để hoàn tất việc đóng cửa sổ.
func (a *App) ConfirmReadyToClose() {
	a.closeMu.Lock()
	if a.closingConfirmed {
		a.closeMu.Unlock()
		return
	}
	a.closingConfirmed = true
	a.closeFlushPending = false
	quitHook := a.onConfirmQuit
	a.closeMu.Unlock()

	if quitHook != nil {
		quitHook()
		return
	}
	if appCtx := a.getCtx(); appCtx != nil {
		runtime.Quit(appCtx)
	}
}

func (a *App) shutdown(_ context.Context) {
	a.cancelBackgroundTasks()

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return
	}
	a.runAutoBackupOnShutdownLocked()
	_ = a.store.Close()
	a.store = nil
}

// runOneTimeCoverOptimization tự nén toàn bộ ảnh bìa đang có 1 lần duy nhất nếu chưa từng chạy.
// Luôn sao lưu ZIP trước; nếu sao lưu lỗi sẽ dừng ngay, không nén ảnh và không đánh dấu đã làm.
func (a *App) runOneTimeCoverOptimization() {
	if strings.TrimSpace(a.paths.ConfigPath) == "" {
		return
	}
	a.configMu.Lock()
	cfg, err := config.Load(a.paths.ConfigPath)
	a.configMu.Unlock()
	if err != nil || cfg.CoversOptimized {
		return
	}
	if err := a.withStore(func(store *db.Store) error {
		_, optErr := covers.OptimizeExistingLibrary(store, a.paths.CoversDir, func() (string, error) {
			return backup.CreatePreOptimizeBackup(store, a.paths.CoversDir, a.paths.BackupsDir, appVersion)
		})
		return optErr
	}); err != nil {
		// Sao lưu trước khi nén thất bại -> dừng an toàn, giữ nguyên ảnh gốc, thử lại ở lần mở sau.
		return
	}
	a.configMu.Lock()
	if latest, loadErr := config.Load(a.paths.ConfigPath); loadErr == nil {
		latest.CoversOptimized = true
		_ = config.Save(a.paths.ConfigPath, latest)
	}
	a.configMu.Unlock()
}

// runOneTimeShadowedCoverCleanup dọn 1 lần duy nhất các file ảnh nguồn cũ bị ảnh riêng của người dùng che.
// Luôn tạo bản sao lưu ZIP an toàn trước khi sửa DB và xóa file; nếu sao lưu lỗi sẽ dừng ngay, không xóa gì.
func (a *App) runOneTimeShadowedCoverCleanup() {
	if strings.TrimSpace(a.paths.ConfigPath) == "" {
		return
	}
	a.configMu.Lock()
	cfg, err := config.Load(a.paths.ConfigPath)
	a.configMu.Unlock()
	if err != nil || cfg.ShadowedCoversCleaned {
		return
	}
	count, err := withStoreVal(a, func(store *db.Store) (int, error) {
		return store.CountShadowedSourceCovers()
	})
	if err != nil {
		return
	}
	if count == 0 {
		a.configMu.Lock()
		if latest, loadErr := config.Load(a.paths.ConfigPath); loadErr == nil {
			latest.ShadowedCoversCleaned = true
			_ = config.Save(a.paths.ConfigPath, latest)
		}
		a.configMu.Unlock()
		return
	}
	shadowed, err := withStoreVal(a, func(store *db.Store) ([]string, error) {
		if _, bErr := backup.CreatePreOptimizeBackup(store, a.paths.CoversDir, a.paths.BackupsDir, appVersion); bErr != nil {
			return nil, bErr
		}
		return store.CleanupShadowedSourceCovers()
	})
	if err != nil {
		return
	}
	removeCoverFiles(a.paths.CoversDir, shadowed)
	a.configMu.Lock()
	if latest, loadErr := config.Load(a.paths.ConfigPath); loadErr == nil {
		latest.ShadowedCoversCleaned = true
		_ = config.Save(a.paths.ConfigPath, latest)
	}
	a.configMu.Unlock()
}

// runAutoBackupOnShutdownLocked tự sao lưu ZIP mỗi lần đóng app (ghi đè file ngày hôm nay, giữ 5 ngày gần nhất).
// Nếu sao lưu thất bại thì ghi lại lỗi vào config.json để cảnh báo ở lần mở app sau, không bao giờ chặn việc đóng app.
func (a *App) runAutoBackupOnShutdownLocked() {
	a.configMu.Lock()
	defer a.configMu.Unlock()

	if a.store == nil {
		return
	}
	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil || !cfg.AutoBackupEnabled {
		return
	}
	targetDir := strings.TrimSpace(cfg.AutoBackupDir)
	if targetDir == "" {
		targetDir = a.paths.BackupsDir
	}
	res, err := backup.RunDailyAutoBackup(
		a.store,
		a.paths.CoversDir,
		targetDir,
		appVersion,
		time.Now(),
		backup.AutoBackupMaxKeep,
	)
	if err != nil {
		cfg.LastAutoBackupError = strings.TrimSpace(err.Error())
		cfg.LastAutoBackupErrorAt = time.Now().UTC().Format(time.RFC3339)
		_ = config.Save(a.paths.ConfigPath, cfg)
		return
	}
	changed := false
	if res.Created {
		cfg.LastAutoBackupDay = res.DayKey
		cfg.LastAutoBackupAt = res.SavedAt
		changed = true
	}
	if cfg.LastAutoBackupError != "" || cfg.LastAutoBackupErrorAt != "" {
		cfg.LastAutoBackupError = ""
		cfg.LastAutoBackupErrorAt = ""
		changed = true
	}
	if changed {
		_ = config.Save(a.paths.ConfigPath, cfg)
	}
}

// GetAppInfo trả về phiên bản app, phiên bản schema DB và các đường dẫn thư mục data/ đang dùng.
func (a *App) GetAppInfo() AppInfo {
	a.mu.RLock()
	schemaVer := a.dbSchemaVersion
	a.mu.RUnlock()
	return AppInfo{
		Version:         appVersion,
		WebViewVersion:  a.webViewVersion,
		DBSchemaVersion: schemaVer,
		Paths:           a.paths,
	}
}

// ListWorks trả về danh sách tác phẩm theo mục, trạng thái và (tùy chọn) tác giả/studio đang lọc.
func (a *App) ListWorks(category, status, creator string) ([]db.WorkSummary, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.WorkSummary, error) {
		return store.ListWorks(category, status, creator)
	})
}

// QueryWorks tìm kiếm, lọc đa tiêu chí và sắp xếp danh sách tác phẩm.
func (a *App) QueryWorks(filter db.ListWorksFilter) ([]db.WorkSummary, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.WorkSummary, error) {
		return store.QueryWorks(filter)
	})
}

// QueryWorksPage truy vấn phân trang trực tiếp từ SQLite (LIMIT / OFFSET).
func (a *App) QueryWorksPage(filter db.ListWorksFilter, page, pageSize int) (db.WorkPageResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkPageResult, error) {
		return store.QueryWorksPage(filter, page, pageSize)
	})
}

// GetFilterOptions trả về danh sách các giá trị lọc hiện có (Năm, Hệ máy, Series, Studio/Tác giả, Tag).
func (a *App) GetFilterOptions() (db.FilterOptions, error) {
	return withStoreVal(a, func(store *db.Store) (db.FilterOptions, error) {
		return store.GetFilterOptions()
	})
}

// GetWorkDetail trả về chi tiết đầy đủ của một tác phẩm.
func (a *App) GetWorkDetail(workUUID string) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.GetWorkDetail(workUUID)
	})
}

// GetCounts trả về số lượng tác phẩm cho Sidebar và thanh 4 tab trạng thái.
func (a *App) GetCounts(activeCategory string) (db.CountsSummary, error) {
	return withStoreVal(a, func(store *db.Store) (db.CountsSummary, error) {
		return store.GetCounts(activeCategory)
	})
}

// CheckDuplicateTitle kiểm tra xem trong cùng mục đã có tác phẩm trùng tên hay chưa.
func (a *App) CheckDuplicateTitle(category, title string) ([]db.WorkSummary, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.WorkSummary, error) {
		return store.FindWorksByNormalizedTitle(category, title)
	})
}

// CreateManualWork lưu tác phẩm nhập tay mới cùng ảnh bìa cục bộ (nếu có).
func (a *App) CreateManualWork(req CreateManualRequest) (db.WorkDetail, error) {
	workUUID := uuid.NewString()

	coverFile, err := saveBase64Cover(a.paths.CoversDir, workUUID, "user", req.CoverDataURL)
	if err != nil {
		return db.WorkDetail{}, err
	}

	detail, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.CreateManualWork(db.CreateManualWorkInput{
			UUID:        workUUID,
			Category:    req.Category,
			Status:      req.Status,
			Title:       req.Title,
			Year:        req.Year,
			Total:       req.Total,
			Chapters:      req.Chapters,
			Unit:          req.Unit,
			ReleaseStatus: req.ReleaseStatus,
			Description:   req.Description,
			CoverFile:   coverFile,
			Aliases:     req.Aliases,
			UserTags:    req.UserTags,
			Creators:    req.Creators,
			Platforms:   req.Platforms,
		})
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	return detail, nil
}

// ensureSourceCoverAvailable kiểm tra tác phẩm có nguồn đã có file ảnh nguồn hợp lệ trên đĩa chưa.
// Nếu ws.cover_file trống hoặc thiếu file trên đĩa mà có cover_url, tải lại ảnh nguồn trước khi sửa DB/xóa ảnh riêng.
// Trả về (available, newlyDownloadedFile, prevCoverFile, err) để caller có thể rollback nếu bước cập nhật DB sau đó lỗi.
func (a *App) ensureSourceCoverAvailable(workUUID string) (bool, string, string, error) {
	ref, err := withStoreVal(a, func(store *db.Store) (db.SourceRefInfo, error) {
		return store.GetWorkSourceRef(workUUID)
	})
	if err != nil {
		if errors.Is(err, errStoreNotReady) {
			return false, "", "", err
		}
		// Tác phẩm nhập tay (chưa gắn nguồn) -> không cần tải ảnh nguồn.
		return false, "", "", nil
	}
	if ref.CoverFile != "" {
		if _, statErr := os.Stat(filepath.Join(a.paths.CoversDir, ref.CoverFile)); statErr == nil {
			return true, "", ref.CoverFile, nil
		}
	}
	if strings.TrimSpace(ref.CoverURL) == "" {
		return false, "", ref.CoverFile, nil
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 15*time.Second)
	suffix := fmt.Sprintf("source_%d_%s", time.Now().UnixMilli(), uuid.NewString()[:8])
	saved, dlErr := sources.DownloadCover(ctx, a.coverClient, ref.CoverURL, a.paths.CoversDir, workUUID, suffix)
	cancel()
	if dlErr != nil || saved == "" {
		if dlErr == nil {
			dlErr = fmt.Errorf("không lưu được file ảnh bìa từ nguồn")
		}
		return false, "", ref.CoverFile, dlErr
	}
	if err := a.withStore(func(store *db.Store) error {
		return store.SetSourceCoverFile(workUUID, saved)
	}); err != nil {
		_ = os.Remove(filepath.Join(a.paths.CoversDir, saved))
		return false, "", ref.CoverFile, err
	}
	return true, saved, ref.CoverFile, nil
}

// UpdateWork cập nhật thông tin tác phẩm và quản lý file ảnh bìa mới/cũ.
func (a *App) UpdateWork(req UpdateWorkRequest) (db.WorkDetail, error) {
	// Kiểm tra sớm dữ liệu đầu vào trước khi ghi/tải ảnh để tránh để lại tác dụng phụ khi input không hợp lệ.
	if strings.TrimSpace(req.Title) == "" {
		return db.WorkDetail{}, fmt.Errorf("tên tác phẩm không được để trống")
	}
	switch req.Status {
	case "active", "completed", "planned", "dropped":
	default:
		return db.WorkDetail{}, fmt.Errorf("trạng thái không hợp lệ: %q", req.Status)
	}
	if req.Year != nil && (*req.Year < 1900 || *req.Year > 2100) {
		return db.WorkDetail{}, fmt.Errorf("năm phải nằm trong khoảng 1900–2100")
	}
	if req.Total != nil && *req.Total <= 0 {
		return db.WorkDetail{}, fmt.Errorf("số tập/vol phải lớn hơn 0")
	}
	if req.Chapters != nil && *req.Chapters <= 0 {
		return db.WorkDetail{}, fmt.Errorf("số chương phải lớn hơn 0")
	}
	if _, err := db.NormalizeReleaseStatus(req.ReleaseStatus); err != nil {
		return db.WorkDetail{}, err
	}

	var newCoverFile string
	var downloadedSourceCover string
	var prevSourceCover string
	switch req.CoverAction {
	case "replace":
		if strings.TrimSpace(req.CoverDataURL) == "" {
			return db.WorkDetail{}, fmt.Errorf("chưa có ảnh bìa mới để thay thế")
		}
		// Thêm dấu thời gian + thành phần ngẫu nhiên tránh đụng tên trong cùng 1ms và tránh cache WebView.
		suffix := fmt.Sprintf("user_%d_%s", time.Now().UnixMilli(), uuid.NewString()[:8])
		saved, err := saveBase64Cover(a.paths.CoversDir, req.UUID, suffix, req.CoverDataURL)
		if err != nil {
			return db.WorkDetail{}, err
		}
		if strings.TrimSpace(saved) == "" {
			return db.WorkDetail{}, fmt.Errorf("chưa có ảnh bìa mới để thay thế")
		}
		newCoverFile = saved
	case "clear":
		// Với tác phẩm có nguồn đã bị xóa file nguồn trước đó: thử tải lại ảnh nguồn trước để hiện ngay ảnh nguồn.
		// Nếu tải lỗi (vd đang offline), vẫn cho phép clear; ảnh nguồn sẽ tự được tải lại ở lần Làm mới sau.
		_, downloadedSourceCover, prevSourceCover, _ = a.ensureSourceCoverAvailable(req.UUID)
	}

	type updateOut struct {
		detail    db.WorkDetail
		oldCovers []string
	}
	out, err := withStoreVal(a, func(store *db.Store) (updateOut, error) {
		detail, oldCovers, err := store.UpdateWork(db.UpdateWorkInput{
			UUID:        req.UUID,
			Status:      req.Status,
			Title:       req.Title,
			Year:        req.Year,
			Total:       req.Total,
			Chapters:      req.Chapters,
			Unit:          req.Unit,
			ReleaseStatus: req.ReleaseStatus,
			Description:   req.Description,
			CoverAction: req.CoverAction,
			CoverFile:   newCoverFile,
			Aliases:     req.Aliases,
			UserTags:    req.UserTags,
			Creators:    req.Creators,
			Platforms:   req.Platforms,
		})
		return updateOut{detail: detail, oldCovers: oldCovers}, err
	})
	if err != nil {
		if newCoverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, newCoverFile))
		}
		if downloadedSourceCover != "" {
			_ = a.withStore(func(store *db.Store) error {
				return store.SetSourceCoverFile(req.UUID, prevSourceCover)
			})
			_ = os.Remove(filepath.Join(a.paths.CoversDir, downloadedSourceCover))
		}
		return db.WorkDetail{}, err
	}

	removeCoverFiles(a.paths.CoversDir, out.oldCovers)
	return out.detail, nil
}

// UpdateWorkStatus đổi nhanh trạng thái tác phẩm.
func (a *App) UpdateWorkStatus(workUUID, status string) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.UpdateWorkStatus(workUUID, status)
	})
}

// UpdateWorkNotes tự lưu ghi chú cá nhân của tác phẩm.
func (a *App) UpdateWorkNotes(workUUID, notes string) (string, error) {
	return withStoreVal(a, func(store *db.Store) (string, error) {
		return store.UpdateWorkNotes(workUUID, notes)
	})
}

// IncrementWorkProgress thực hiện nút "+1" (tăng bộ đếm hoặc đánh dấu Vol/DLC đầu tiên chưa tick).
func (a *App) IncrementWorkProgress(workUUID string) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.IncrementWorkProgress(workUUID)
	})
}

// SetWorkProgress cập nhật trực tiếp bộ đếm tiến độ (Anime hoặc Manga/Novel đang ra).
func (a *App) SetWorkProgress(workUUID string, progress int, unit string) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.SetWorkProgress(workUUID, progress, unit)
	})
}

// SetWorkTotalVolumes đặt tổng số vol cho Manga/Novel và tự sinh checklist Vol 1..N.
func (a *App) SetWorkTotalVolumes(workUUID string, totalVol int) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.SetWorkTotalVolumes(workUUID, totalVol)
	})
}

// SetWorkTotalChapters cập nhật trực tiếp tổng số chap cho Manga/Novel.
func (a *App) SetWorkTotalChapters(workUUID string, totalChapters int) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.SetWorkTotalChapters(workUUID, totalChapters)
	})
}

// ToggleWorkPart tick / bỏ tick một Vol hoặc DLC trong checklist.
func (a *App) ToggleWorkPart(workUUID, partUUID string, done bool) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.ToggleWorkPart(workUUID, partUUID, done)
	})
}

// SetAllMainVolumesDone đánh dấu toàn bộ tập chính (bỏ qua ngoại truyện/DLC) hoặc bỏ đánh dấu toàn bộ checklist Vol.
func (a *App) SetAllMainVolumesDone(workUUID string, done bool) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.SetAllMainVolumesDone(workUUID, done)
	})
}

// MarkVolumesUpTo đánh dấu mục Vol được chọn và toàn bộ tập chính đứng trước nó.
func (a *App) MarkVolumesUpTo(workUUID, targetPartUUID string) (db.ProgressActionResult, error) {
	return withStoreVal(a, func(store *db.Store) (db.ProgressActionResult, error) {
		return store.MarkVolumesUpTo(workUUID, targetPartUUID)
	})
}

// MarkWorkProgressComplete đánh dấu đã xem/đọc hết toàn bộ tập chính và chương (nếu có tổng số).
func (a *App) MarkWorkProgressComplete(workUUID string) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.MarkWorkProgressComplete(workUUID)
	})
}

// CompleteWorkWithOption chuyển sang trạng thái Đã hoàn thành, tùy chọn đánh dấu xem/đọc hết hay giữ nguyên tiến độ.
func (a *App) CompleteWorkWithOption(workUUID string, markAllProgress bool) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.CompleteWorkWithOption(workUUID, markAllProgress)
	})
}

// AddWorkPart thêm thủ công 1 DLC / bản mở rộng vào checklist.
func (a *App) AddWorkPart(workUUID, label string) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.AddWorkPart(workUUID, label)
	})
}

// RemoveWorkPart ẩn mục thừa từ nguồn hoặc xóa mục thủ công chưa tick khỏi checklist.
func (a *App) RemoveWorkPart(workUUID, partUUID string) (db.WorkDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.RemoveWorkPart(workUUID, partUUID)
	})
}

// ListSeries trả về toàn bộ nhóm Series hiện có.
func (a *App) ListSeries() ([]db.SeriesInfo, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.SeriesInfo, error) {
		return store.ListSeries()
	})
}

// GetSeriesDetail đọc chi tiết 1 Series cùng toàn bộ tác phẩm thành viên.
func (a *App) GetSeriesDetail(seriesUUID string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.GetSeriesDetail(seriesUUID)
	})
}

// CreateSeries tạo một nhóm Series mới.
func (a *App) CreateSeries(name string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.CreateSeries(name)
	})
}

// RenameSeries đổi tên một nhóm Series.
func (a *App) RenameSeries(seriesUUID, newName string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.RenameSeries(seriesUUID, newName)
	})
}

// DeleteSeries xóa nhóm Series (không xóa tác phẩm bên trong).
func (a *App) DeleteSeries(seriesUUID string) error {
	return a.withStore(func(store *db.Store) error {
		return store.DeleteSeries(seriesUUID)
	})
}

// AddWorkToSeries thêm tác phẩm vào Series kèm nhãn vai trò ngắn (tùy chọn).
func (a *App) AddWorkToSeries(seriesUUID, workUUID, role string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.AddWorkToSeries(seriesUUID, workUUID, role)
	})
}

// UpdateSeriesMemberRole sửa nhãn vai trò của tác phẩm trong Series.
func (a *App) UpdateSeriesMemberRole(seriesUUID, workUUID, role string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.UpdateSeriesMemberRole(seriesUUID, workUUID, role)
	})
}

// RemoveWorkFromSeries gỡ tác phẩm khỏi Series.
func (a *App) RemoveWorkFromSeries(seriesUUID, workUUID string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.RemoveWorkFromSeries(seriesUUID, workUUID)
	})
}

// AcceptSeriesSuggestion xác nhận gợi ý nối 2 tác phẩm từ relations của API.
func (a *App) AcceptSeriesSuggestion(workUUID, targetWorkUUID, suggestedRole string) (db.SeriesDetail, error) {
	return withStoreVal(a, func(store *db.Store) (db.SeriesDetail, error) {
		return store.AcceptSeriesSuggestion(workUUID, targetWorkUUID, suggestedRole)
	})
}

// ToggleWorkPlatform đánh dấu hoặc bỏ đánh dấu hệ máy đã chơi cho Game.
func (a *App) ToggleWorkPlatform(workUUID, name string, played bool) ([]db.PlatformItem, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.PlatformItem, error) {
		return store.ToggleWorkPlatform(workUUID, name, played)
	})
}

// AddWorkLink thêm link cá nhân (chỉ nhận http/https).
func (a *App) AddWorkLink(workUUID, label, rawURL string) ([]db.LinkItem, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.LinkItem, error) {
		return store.AddWorkLink(workUUID, label, rawURL)
	})
}

// DeleteWorkLink xóa link cá nhân.
func (a *App) DeleteWorkLink(workUUID, linkUUID string) ([]db.LinkItem, error) {
	return withStoreVal(a, func(store *db.Store) ([]db.LinkItem, error) {
		return store.DeleteWorkLink(workUUID, linkUUID)
	})
}

// AddWorkUserTag thêm một tag tự đặt (origin='user') vào tác phẩm.
func (a *App) AddWorkUserTag(workUUID, tagName string) ([]string, error) {
	return withStoreVal(a, func(store *db.Store) ([]string, error) {
		return store.AddWorkUserTag(workUUID, tagName)
	})
}

// RemoveWorkUserTag xóa một tag tự đặt (origin='user') khỏi tác phẩm.
func (a *App) RemoveWorkUserTag(workUUID, tagName string) ([]string, error) {
	return withStoreVal(a, func(store *db.Store) ([]string, error) {
		return store.RemoveWorkUserTag(workUUID, tagName)
	})
}

// DeleteWork xóa tác phẩm, ghi nhận vào deleted_works và dọn ảnh bìa cục bộ.
func (a *App) DeleteWork(workUUID string) error {
	coversToRemove, err := withStoreVal(a, func(store *db.Store) ([]string, error) {
		return store.DeleteWork(workUUID)
	})
	if err != nil {
		return err
	}
	removeCoverFiles(a.paths.CoversDir, coversToRemove)
	return nil
}

// CreatePreDeleteBackup tạo bản sao lưu ZIP an toàn ("pre-delete-*.zip") vào data/backups/ trước khi xóa hàng loạt.
// Nếu trả về lỗi, giao diện phải dừng lại và không xóa bất kỳ tác phẩm nào.
func (a *App) CreatePreDeleteBackup() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return "", errStoreNotReady
	}
	return backup.CreatePreDeleteBackup(a.store, a.paths.CoversDir, a.paths.BackupsDir, appVersion)
}

// OpenExternalURL mở link bằng trình duyệt mặc định sau khi kiểm tra chỉ là http hoặc https.
func (a *App) OpenExternalURL(rawURL string) error {
	validURL, err := db.ValidateHTTPURL(rawURL)
	if err != nil {
		return err
	}
	appCtx := a.getCtx()
	if appCtx == nil {
		return fmt.Errorf("ứng dụng chưa sẵn sàng để mở trình duyệt")
	}
	runtime.BrowserOpenURL(appCtx, validURL)
	return nil
}

// SearchSource tìm kiếm tác phẩm từ nguồn phù hợp theo mục (Novel mặc định AniList, hỗ trợ chuyển sang RanobeDB)
// và gắn sẵn cờ đánh dấu tác phẩm đã có trong thư viện hoặc trùng (kể cả trùng anilist_id giữa AniList và RanobeDB).
func (a *App) SearchSource(category, query, sourceName string) ([]sources.SearchItem, error) {
	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()
	return a.searchSourceCtx(ctx, category, sourceName, query, 3)
}

type creatorSearcher interface {
	SearchByCreator(ctx context.Context, category, creator string) ([]sources.SearchItem, error)
}

// SearchSourceByCreator tìm tác phẩm từ nguồn theo tên Studio (Game/Anime) hoặc Tác giả (Manga/Novel).
func (a *App) SearchSourceByCreator(category, creator, sourceName string) ([]sources.SearchItem, error) {
	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()

	adapter, err := a.adapterFor(category, sourceName)
	if err != nil {
		return nil, err
	}
	cs, ok := adapter.(creatorSearcher)
	if !ok {
		return nil, fmt.Errorf("nguồn %s chưa hỗ trợ tìm theo Studio / tác giả", adapter.Name())
	}
	items, err := cs.SearchByCreator(ctx, category, creator)
	if err != nil {
		return nil, err
	}
	return a.annotateSearchItems(ctx, adapter.Name(), category, items, 3)
}

func (a *App) searchSourceCtx(ctx context.Context, category, sourceName, query string, maxCrossChecks int) ([]sources.SearchItem, error) {
	adapter, err := a.adapterFor(category, sourceName)
	if err != nil {
		return nil, err
	}

	items, err := adapter.Search(ctx, category, query)
	if err != nil {
		return nil, err
	}
	return a.annotateSearchItems(ctx, adapter.Name(), category, items, maxCrossChecks)
}

func (a *App) annotateSearchItems(ctx context.Context, sourceName, category string, items []sources.SearchItem, maxCrossChecks int) ([]sources.SearchItem, error) {
	if len(items) == 0 {
		return items, nil
	}

	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.SourceID
	}
	existingMap, err := withStoreVal(a, func(store *db.Store) (map[string]bool, error) {
		return store.GetExistingSourceIDs(sourceName, category, ids)
	})
	if err != nil {
		return nil, err
	}

	for i := range items {
		if existingMap[items[i].SourceID] {
			items[i].AlreadyInDB = true
		}
	}

	// Yêu cầu 4: Khi tìm trên RanobeDB, dùng anilist_id để cảnh báo trùng bộ đã có từ AniList.
	if sourceName == "ranobedb" && category == "novel" && maxCrossChecks > 0 {
		a.annotateRanobeDBAniListDuplicates(ctx, items, maxCrossChecks)
	}

	for i := range items {
		if items[i].AlreadyInDB || items[i].DuplicateOf != "" {
			continue
		}
		// Nếu chưa trùng theo ID hoặc anilist_id, kiểm tra thêm cảnh báo trùng tên trong cùng mục.
		title := items[i].Title
		if dups, err := withStoreVal(a, func(store *db.Store) ([]db.WorkSummary, error) {
			return store.FindWorksByNormalizedTitle(category, title)
		}); err == nil && len(dups) > 0 {
			items[i].DuplicateOf = dups[0].Title
		}
	}
	return items, nil
}

// AddWorkFromSource lấy chi tiết tác phẩm từ nguồn, tải ảnh bìa về data/covers/ rồi lưu vào SQLite.
func (a *App) AddWorkFromSource(req AddFromSourceRequest) (db.WorkDetail, error) {
	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()
	return a.addWorkFromSourceCtx(ctx, req)
}

func (a *App) addWorkFromSourceCtx(ctx context.Context, req AddFromSourceRequest) (db.WorkDetail, error) {
	adapter, err := a.adapterFor(req.Category, req.Source)
	if err != nil {
		return db.WorkDetail{}, err
	}

	data, err := adapter.GetDetail(ctx, req.Category, req.SourceID)
	if err != nil {
		return db.WorkDetail{}, err
	}

	workUUID := uuid.NewString()
	coverFile := ""
	if data.CoverURL != "" {
		// Tải ảnh bìa về lưu cục bộ để tắt mạng vẫn hiển thị đầy đủ.
		if saved, err := sources.DownloadCover(ctx, a.coverClient, data.CoverURL, a.paths.CoversDir, workUUID, "source"); err == nil {
			coverFile = saved
		}
	}
	if err := ctx.Err(); err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}

	rels := make([]db.SourceRelationInput, 0, len(data.Relations))
	for _, r := range data.Relations {
		rels = append(rels, db.SourceRelationInput{
			Source:           r.Source,
			TargetSourceType: r.TargetSourceType,
			TargetSourceID:   r.TargetSourceID,
			Relation:         r.Relation,
		})
	}
	parts := make([]db.SourcePartInput, 0, len(data.Parts))
	for _, p := range data.Parts {
		parts = append(parts, db.SourcePartInput{
			SourcePartID: p.SourcePartID,
			Label:        p.Label,
			Tooltip:      p.Tooltip,
		})
	}

	detail, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		if err := ctx.Err(); err != nil {
			return db.WorkDetail{}, err
		}
		return store.CreateWorkFromSource(db.CreateFromSourceInput{
			UUID:            workUUID,
			Category:        req.Category,
			Status:          req.Status,
			Source:          data.Source,
			SourceType:      data.SourceType,
			SourceID:        data.SourceID,
			Title:           data.Title,
			Year:            data.Year,
			Description:     data.Description,
			CoverFile:       coverFile,
			CoverURL:        data.CoverURL,
			SiteURL:         data.SiteURL,
			Total:           data.Total,
			Chapters:        data.Chapters,
			Unit:            data.Unit,
			ReleaseStatus:   data.ReleaseStatus,
			Aliases:         data.Aliases,
			Tags:            data.Tags,
			Creators:        data.Creators,
			Platforms:       data.Platforms,
			PlayedPlatforms: req.PlayedPlatforms,
			Parts:           parts,
			Relations:       rels,
			RawJSON:         data.RawJSON,
		})
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	return detail, nil
}

// SettingsInfo trả về thông tin cài đặt hiện tại cho màn hình Cài đặt.
type SettingsInfo struct {
	RawgAPIKey             string `json:"rawgApiKey"`
	HasRawgKey             bool   `json:"hasRawgKey"`
	Theme                  string `json:"theme"`
	Accent                 string `json:"accent"`
	UIFont                 string `json:"uiFont"`
	AutoBackupEnabled      bool   `json:"autoBackupEnabled"`
	AutoBackupDir          string `json:"autoBackupDir"`
	EffectiveAutoBackupDir string `json:"effectiveAutoBackupDir"`
	LastAutoBackupDay      string `json:"lastAutoBackupDay"`
	LastAutoBackupAt       string `json:"lastAutoBackupAt"`
	LastAutoBackupError    string `json:"lastAutoBackupError"`
	LastAutoBackupErrorAt  string `json:"lastAutoBackupErrorAt"`
	WebViewSizeBytes       int64  `json:"webViewSizeBytes"`
	ClearWebViewPending    bool   `json:"clearWebViewPending"`
	Version                string `json:"version"`
	RepoURL                string `json:"repoUrl"`
	DataDir                string `json:"dataDir"`
	ConfigPath             string `json:"configPath"`
}

// AttachFieldPreview mô tả 1 trường sẽ thay đổi khi gắn/đổi nguồn để người dùng xem trước.
type AttachFieldPreview struct {
	Field           string `json:"field"` // "title" | "year" | "total" | "chapters" | "description" | "cover" | "creators" | "tags"
	Label           string `json:"label"`
	CurrentValue    string `json:"currentValue"`
	SourceValue     string `json:"sourceValue"`
	Changed         bool   `json:"changed"`
	DefaultKeepUser bool   `json:"defaultKeepUser"`
}

// AttachPreviewResponse là kết quả xem trước trước khi xác nhận gắn/đổi nguồn.
type AttachPreviewResponse struct {
	WorkUUID              string                 `json:"workUuid"`
	Source                string                 `json:"source"`
	SourceID              string                 `json:"sourceId"`
	SourceName            string                 `json:"sourceName"`
	SiteURL               string                 `json:"siteUrl"`
	CoverURL              string                 `json:"coverUrl"`
	Fields                []AttachFieldPreview   `json:"fields"`
	MatchedDoneVols       int                    `json:"matchedDoneVols"`
	UnmatchedDoneParts    []db.UnmatchedPartInfo `json:"unmatchedDoneParts"`
	DuplicateAniListTitle string                 `json:"duplicateAnilistTitle,omitempty"`
}

// AttachSourceRequest là yêu cầu xác nhận gắn/đổi nguồn sau khi người dùng đã xem trước.
type AttachSourceRequest struct {
	WorkUUID            string   `json:"workUuid"`
	Source              string   `json:"source"`
	SourceID            string   `json:"sourceId"`
	KeepFields          []string `json:"keepFields"`
	UnmatchedPartAction string   `json:"unmatchedPartAction"` // "" | "keep" | "drop"
}

func (a *App) buildSettingsInfo(cfg config.Config) SettingsInfo {
	effDir := strings.TrimSpace(cfg.AutoBackupDir)
	if effDir == "" {
		effDir = a.paths.BackupsDir
	}
	return SettingsInfo{
		RawgAPIKey:             cfg.RawgAPIKey,
		HasRawgKey:             cfg.RawgAPIKey != "",
		Theme:                  cfg.Theme,
		Accent:                 cfg.Accent,
		UIFont:                 cfg.UIFont,
		AutoBackupEnabled:      cfg.AutoBackupEnabled,
		AutoBackupDir:          cfg.AutoBackupDir,
		EffectiveAutoBackupDir: effDir,
		LastAutoBackupDay:      cfg.LastAutoBackupDay,
		LastAutoBackupAt:       cfg.LastAutoBackupAt,
		LastAutoBackupError:    cfg.LastAutoBackupError,
		LastAutoBackupErrorAt:  cfg.LastAutoBackupErrorAt,
		WebViewSizeBytes:       paths.DirSizeBytes(a.paths.WebviewDir),
		ClearWebViewPending:    cfg.ClearWebViewOnStart,
		Version:                appVersion,
		RepoURL:                "https://github.com/" + update.DefaultRepo,
		DataDir:                a.paths.DataDir,
		ConfigPath:             a.paths.ConfigPath,
	}
}

// GetSettings đọc cài đặt hiện tại từ data/config.json.
func (a *App) GetSettings() (SettingsInfo, error) {
	a.configMu.Lock()
	cfg, err := config.Load(a.paths.ConfigPath)
	a.configMu.Unlock()
	if err != nil {
		return SettingsInfo{}, err
	}
	return a.buildSettingsInfo(cfg), nil
}

// SaveRAWGAPIKey lưu RAWG API key vào data/config.json.
func (a *App) SaveRAWGAPIKey(apiKey string) (SettingsInfo, error) {
	a.configMu.Lock()
	defer a.configMu.Unlock()

	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		return SettingsInfo{}, err
	}
	cfg.RawgAPIKey = strings.TrimSpace(apiKey)
	if err := config.Save(a.paths.ConfigPath, cfg); err != nil {
		return SettingsInfo{}, err
	}
	return a.buildSettingsInfo(cfg), nil
}

// SaveAppearance lưu chế độ giao diện (dark/light) và màu nhấn (blue/orange/#RRGGBB) vào data/config.json.
func (a *App) SaveAppearance(theme, accent string) (SettingsInfo, error) {
	t := strings.ToLower(strings.TrimSpace(theme))
	if t != "dark" && t != "light" {
		return SettingsInfo{}, fmt.Errorf("chế độ giao diện không hợp lệ: %q", theme)
	}
	ac, ok := config.NormalizeAccent(accent)
	if !ok {
		return SettingsInfo{}, fmt.Errorf("màu nhấn không hợp lệ: %q", accent)
	}

	a.configMu.Lock()
	defer a.configMu.Unlock()

	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		return SettingsInfo{}, err
	}
	cfg.Theme = t
	cfg.Accent = ac
	if err := config.Save(a.paths.ConfigPath, cfg); err != nil {
		return SettingsInfo{}, err
	}
	return a.buildSettingsInfo(cfg), nil
}

// SaveUIFont lưu cài đặt font giao diện ("be_vietnam_pro" | "segoe_ui" | "custom:<FontName>") vào data/config.json.
func (a *App) SaveUIFont(font string) (SettingsInfo, error) {
	normFont, ok := config.NormalizeUIFont(font)
	if !ok {
		return SettingsInfo{}, fmt.Errorf("tên font giao diện không hợp lệ: %q", font)
	}

	a.configMu.Lock()
	defer a.configMu.Unlock()

	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		return SettingsInfo{}, err
	}
	cfg.UIFont = normFont
	if err := config.Save(a.paths.ConfigPath, cfg); err != nil {
		return SettingsInfo{}, err
	}
	return a.buildSettingsInfo(cfg), nil
}

// PickAutoBackupDir mở hộp thoại chọn thư mục của Windows cho tính năng tự sao lưu khi đóng app.
func (a *App) PickAutoBackupDir() (string, error) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return "", fmt.Errorf("ứng dụng chưa sẵn sàng để mở hộp thoại chọn thư mục")
	}
	a.configMu.Lock()
	cfg, _ := config.Load(a.paths.ConfigPath)
	a.configMu.Unlock()
	startDir := strings.TrimSpace(cfg.AutoBackupDir)
	if startDir == "" {
		startDir = a.paths.BackupsDir
	}
	dir, err := runtime.OpenDirectoryDialog(appCtx, runtime.OpenDialogOptions{
		Title:            "Chọn thư mục tự sao lưu hằng ngày (ZIP)",
		DefaultDirectory: startDir,
	})
	if err != nil {
		return "", fmt.Errorf("không mở được hộp thoại chọn thư mục: %w", err)
	}
	return strings.TrimSpace(dir), nil
}

// SaveAutoBackupSettings lưu bật/tắt và thư mục tự sao lưu hằng ngày vào data/config.json.
func (a *App) SaveAutoBackupSettings(enabled bool, dir string) (SettingsInfo, error) {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir != "" {
		if err := backup.CheckDirWritable(cleanDir); err != nil {
			return SettingsInfo{}, err
		}
	}

	a.configMu.Lock()
	defer a.configMu.Unlock()

	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		return SettingsInfo{}, err
	}
	cfg.AutoBackupEnabled = enabled
	cfg.AutoBackupDir = cleanDir
	// Người dùng vừa cập nhật lại cài đặt tự sao lưu -> xóa cảnh báo lỗi cũ.
	cfg.LastAutoBackupError = ""
	cfg.LastAutoBackupErrorAt = ""
	if err := config.Save(a.paths.ConfigPath, cfg); err != nil {
		return SettingsInfo{}, err
	}
	return a.buildSettingsInfo(cfg), nil
}

// ClearWebViewCacheResult tóm tắt kết quả sau khi người dùng bấm dọn cache WebView2 trong Cài đặt.
type ClearWebViewCacheResult struct {
	FreedBytes         int64 `json:"freedBytes"`
	RemainingBytes     int64 `json:"remainingBytes"`
	ScheduledFullClean bool  `json:"scheduledFullClean"`
}

// ClearWebViewCache dọn ngay các file cache WebView2 không bị khóa và đặt lịch xóa sạch data/webview/
// khi đóng hoặc lần mở app kế tiếp (không ảnh hưởng dữ liệu thư viện hay cài đặt).
func (a *App) ClearWebViewCache() (ClearWebViewCacheResult, error) {
	cleanRes := paths.CleanWebViewCache(a.paths.WebviewDir)

	a.configMu.Lock()
	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		a.configMu.Unlock()
		return ClearWebViewCacheResult{}, err
	}
	cfg.ClearWebViewOnStart = true
	if err := config.Save(a.paths.ConfigPath, cfg); err != nil {
		a.configMu.Unlock()
		return ClearWebViewCacheResult{}, err
	}
	a.configMu.Unlock()

	return ClearWebViewCacheResult{
		FreedBytes:         cleanRes.FreedBytes,
		RemainingBytes:     paths.DirSizeBytes(a.paths.WebviewDir),
		ScheduledFullClean: true,
	}, nil
}

// DismissAutoBackupError xóa cảnh báo lỗi tự sao lưu gần nhất sau khi người dùng đã xem.
func (a *App) DismissAutoBackupError() error {
	a.configMu.Lock()
	defer a.configMu.Unlock()

	cfg, err := config.Load(a.paths.ConfigPath)
	if err != nil {
		return err
	}
	if cfg.LastAutoBackupError == "" && cfg.LastAutoBackupErrorAt == "" {
		return nil
	}
	cfg.LastAutoBackupError = ""
	cfg.LastAutoBackupErrorAt = ""
	return config.Save(a.paths.ConfigPath, cfg)
}

// TestRAWGAPIKey kiểm tra kết nối RAWG với API key người dùng đang nhập (không cần lưu trước).
func (a *App) TestRAWGAPIKey(apiKey string) error {
	ctx, cancel := context.WithTimeout(a.requestContext(), 15*time.Second)
	defer cancel()
	return sources.NewRAWGAdapter(apiKey).TestConnection(ctx)
}

// PreviewAttachSource tải dữ liệu từ nguồn được chọn và so sánh từng trường với tác phẩm hiện tại.
func (a *App) PreviewAttachSource(workUUID, sourceName, sourceID string) (AttachPreviewResponse, error) {
	current, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.GetWorkDetail(workUUID)
	})
	if err != nil {
		return AttachPreviewResponse{}, err
	}
	adapter, err := a.adapterFor(current.Category, sourceName)
	if err != nil {
		return AttachPreviewResponse{}, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 25*time.Second)
	defer cancel()

	data, err := adapter.GetDetail(ctx, current.Category, sourceID)
	if err != nil {
		return AttachPreviewResponse{}, err
	}

	yearStr := func(y *int) string {
		if y == nil {
			return "—"
		}
		return fmt.Sprintf("%d", *y)
	}
	totalStr := func(t *int, unit string) string {
		if t == nil || *t <= 0 {
			return "—"
		}
		if unit == "episode" || current.Category == "anime" {
			return fmt.Sprintf("%d tập", *t)
		}
		if unit == "chapter" {
			return fmt.Sprintf("%d chương", *t)
		}
		return fmt.Sprintf("%d vol", *t)
	}
	shortText := func(s string) string {
		s = strings.TrimSpace(s)
		if s == "" {
			return "—"
		}
		runes := []rune(s)
		if len(runes) > 120 {
			return string(runes[:120]) + "…"
		}
		return s
	}
	joinOrDash := func(list []string) string {
		if len(list) == 0 {
			return "—"
		}
		if len(list) > 6 {
			return strings.Join(list[:6], ", ") + fmt.Sprintf(" (+%d)", len(list)-6)
		}
		return strings.Join(list, ", ")
	}
	coverDesc := func(has bool) string {
		if has {
			return "Có ảnh bìa"
		}
		return "Chưa có bìa"
	}

	creatorLbl := "Tác giả"
	if current.Category == "game" || current.Category == "anime" {
		creatorLbl = "Studio"
	}

	fields := []AttachFieldPreview{
		{
			Field:        "title",
			Label:        "Tên chính",
			CurrentValue: shortText(current.Title),
			SourceValue:  shortText(data.Title),
			Changed:      !strings.EqualFold(strings.TrimSpace(current.Title), strings.TrimSpace(data.Title)),
		},
		{
			Field:           "year",
			Label:           "Năm",
			CurrentValue:    yearStr(current.Year),
			SourceValue:     yearStr(data.Year),
			Changed:         yearStr(current.Year) != yearStr(data.Year),
			DefaultKeepUser: current.Year != nil && data.Year == nil,
		},
	}

	if current.Category != "game" {
		lbl := "Số vol"
		if current.Category == "anime" {
			lbl = "Số tập"
		}
		fields = append(fields, AttachFieldPreview{
			Field:           "total",
			Label:           lbl,
			CurrentValue:    totalStr(current.Total, current.Unit),
			SourceValue:     totalStr(data.Total, data.Unit),
			Changed:         totalStr(current.Total, current.Unit) != totalStr(data.Total, data.Unit),
			DefaultKeepUser: current.Total != nil && data.Total == nil,
		})
	}
	if current.Category == "manga" || current.Category == "novel" {
		chaptersStr := func(ch *int) string {
			if ch == nil || *ch <= 0 {
				return "—"
			}
			return fmt.Sprintf("%d chương", *ch)
		}
		curChap := chaptersStr(current.Chapters)
		srcChap := chaptersStr(data.Chapters)
		if current.Chapters != nil || data.Chapters != nil {
			fields = append(fields, AttachFieldPreview{
				Field:           "chapters",
				Label:           "Số chap",
				CurrentValue:    curChap,
				SourceValue:     srcChap,
				Changed:         curChap != srcChap,
				DefaultKeepUser: current.Chapters != nil && data.Chapters == nil,
			})
		}
	}

	if current.Category != "game" {
		relStatusStr := func(code string) string {
			if lbl := db.ReleaseStatusLabel(code); lbl != "" {
				return lbl
			}
			return "—"
		}
		curRS := relStatusStr(current.ReleaseStatus)
		srcRS := relStatusStr(data.ReleaseStatus)
		if current.ReleaseStatus != "" || data.ReleaseStatus != "" {
			fields = append(fields, AttachFieldPreview{
				Field:           "release_status",
				Label:           "Tình trạng phát hành",
				CurrentValue:    curRS,
				SourceValue:     srcRS,
				Changed:         curRS != srcRS,
				DefaultKeepUser: current.ReleaseStatus != "" && data.ReleaseStatus == "",
			})
		}
	}

	fields = append(fields,
		AttachFieldPreview{
			Field:           "creators",
			Label:           creatorLbl,
			CurrentValue:    joinOrDash(current.Creators),
			SourceValue:     joinOrDash(data.Creators),
			Changed:         joinOrDash(current.Creators) != joinOrDash(data.Creators),
			DefaultKeepUser: len(current.Creators) > 0 && len(data.Creators) == 0,
		},
		AttachFieldPreview{
			Field:           "tags",
			Label:           "Thể loại & Tag",
			CurrentValue:    joinOrDash(current.Tags),
			SourceValue:     joinOrDash(data.Tags),
			Changed:         joinOrDash(current.Tags) != joinOrDash(data.Tags),
			DefaultKeepUser: len(current.Tags) > 0 && len(data.Tags) == 0,
		},
		AttachFieldPreview{
			Field:           "cover",
			Label:           "Ảnh bìa",
			CurrentValue:    coverDesc(current.CoverFile != ""),
			SourceValue:     coverDesc(data.CoverURL != ""),
			Changed:         data.CoverURL != "" || current.CoverFile != "",
			DefaultKeepUser: current.CoverFile != "" && (current.Source == "" || data.CoverURL == ""),
		},
		AttachFieldPreview{
			Field:           "description",
			Label:           "Mô tả / Tóm tắt",
			CurrentValue:    shortText(current.Description),
			SourceValue:     shortText(data.Description),
			Changed:         strings.TrimSpace(current.Description) != strings.TrimSpace(data.Description),
			DefaultKeepUser: strings.TrimSpace(current.Description) != "" && strings.TrimSpace(data.Description) == "",
		},
	)

	incomingParts := make([]db.SourcePartInput, 0, len(data.Parts))
	for _, p := range data.Parts {
		incomingParts = append(incomingParts, db.SourcePartInput{
			SourcePartID: p.SourcePartID,
			Label:        p.Label,
			Tooltip:      p.Tooltip,
		})
	}
	partPlan := db.PlanPartMigration(current.Parts, current.Category, incomingParts, data.Total, data.Unit)

	// Nếu chọn RanobeDB có anilist_id trùng với một bộ Novel AniList KHÁC đang có trong thư viện -> cảnh báo.
	dupAniTitle := ""
	if data.Source == "ranobedb" && data.AniListID != "" {
		if current.Source != "anilist" || current.SourceID != data.AniListID {
			if aniMap, err := withStoreVal(a, func(store *db.Store) (map[string]string, error) {
				return store.GetAniListNovelMap()
			}); err == nil {
				if title, exists := aniMap[data.AniListID]; exists {
					dupAniTitle = title
				}
			}
		}
	}

	return AttachPreviewResponse{
		WorkUUID:              current.UUID,
		Source:                data.Source,
		SourceID:              data.SourceID,
		SourceName:            data.Title,
		SiteURL:               data.SiteURL,
		CoverURL:              data.CoverURL,
		Fields:                fields,
		MatchedDoneVols:       partPlan.MatchedDoneCount,
		UnmatchedDoneParts:    partPlan.UnmatchedDone,
		DuplicateAniListTitle: dupAniTitle,
	}, nil
}

// AttachSourceToWork gắn hoặc đổi liên kết nguồn cho tác phẩm đã có, tải ảnh bìa về data/covers/.
func (a *App) AttachSourceToWork(req AttachSourceRequest) (db.WorkDetail, error) {
	current, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.GetWorkDetail(req.WorkUUID)
	})
	if err != nil {
		return db.WorkDetail{}, err
	}
	adapter, err := a.adapterFor(current.Category, req.Source)
	if err != nil {
		return db.WorkDetail{}, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()

	data, err := adapter.GetDetail(ctx, current.Category, req.SourceID)
	if err != nil {
		return db.WorkDetail{}, err
	}

	keepCover := false
	for _, f := range req.KeepFields {
		if strings.EqualFold(strings.TrimSpace(f), "cover") {
			keepCover = true
			break
		}
	}
	coverFile := ""
	if data.CoverURL != "" && !(keepCover && current.CoverFile != "") {
		suffix := fmt.Sprintf("source_%d_%s", time.Now().UnixMilli(), uuid.NewString()[:8])
		if saved, err := sources.DownloadCover(ctx, a.coverClient, data.CoverURL, a.paths.CoversDir, current.UUID, suffix); err == nil {
			coverFile = saved
		}
	}

	rels := make([]db.SourceRelationInput, 0, len(data.Relations))
	for _, r := range data.Relations {
		rels = append(rels, db.SourceRelationInput{
			Source:           r.Source,
			TargetSourceType: r.TargetSourceType,
			TargetSourceID:   r.TargetSourceID,
			Relation:         r.Relation,
		})
	}
	parts := make([]db.SourcePartInput, 0, len(data.Parts))
	for _, p := range data.Parts {
		parts = append(parts, db.SourcePartInput{
			SourcePartID: p.SourcePartID,
			Label:        p.Label,
			Tooltip:      p.Tooltip,
		})
	}

	type attachOut struct {
		detail    db.WorkDetail
		oldCovers []string
	}
	out, err := withStoreVal(a, func(store *db.Store) (attachOut, error) {
		detail, oldCovers, err := store.AttachSourceToWork(db.AttachSourceInput{
			WorkUUID:            current.UUID,
			Source:              data.Source,
			SourceType:          data.SourceType,
			SourceID:            data.SourceID,
			Title:               data.Title,
			Year:                data.Year,
			Description:         data.Description,
			CoverFile:           coverFile,
			CoverURL:            data.CoverURL,
			SiteURL:             data.SiteURL,
			Total:               data.Total,
			Chapters:            data.Chapters,
			Unit:                data.Unit,
			ReleaseStatus:       data.ReleaseStatus,
			Aliases:             data.Aliases,
			Tags:                data.Tags,
			Creators:            data.Creators,
			Platforms:           data.Platforms,
			Parts:               parts,
			Relations:           rels,
			RawJSON:             data.RawJSON,
			KeepFields:          req.KeepFields,
			UnmatchedPartAction: req.UnmatchedPartAction,
		})
		return attachOut{detail: detail, oldCovers: oldCovers}, err
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	removeCoverFiles(a.paths.CoversDir, out.oldCovers)
	return out.detail, nil
}

// RefreshScopeCounts trả về số lượng tác phẩm có nguồn ứng với từng phạm vi làm mới nhóm.
type RefreshScopeCounts struct {
	Active   int `json:"active"`
	Category int `json:"category"`
	All      int `json:"all"`
}

// BatchRefreshProgress được gửi liên tục qua sự kiện Wails "refresh:progress" khi làm mới nhóm.
type BatchRefreshProgress struct {
	Current   int    `json:"current"`
	Total     int    `json:"total"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

// BatchRefreshItemResult lưu kết quả làm mới của từng tác phẩm trong hàng đợi.
type BatchRefreshItemResult struct {
	WorkUUID string `json:"workUuid"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	OK       bool   `json:"ok"`
	Error    string `json:"error"`
}

// BatchRefreshResult là báo cáo tổng kết sau khi kết thúc làm mới nhóm.
type BatchRefreshResult struct {
	Total     int                      `json:"total"`
	Succeeded int                      `json:"succeeded"`
	Failed    int                      `json:"failed"`
	Canceled  bool                     `json:"canceled"`
	Items     []BatchRefreshItemResult `json:"items"`
}

// RefreshWorkFromSource làm mới dữ liệu gốc từ nguồn (AniList/RAWG) cho 1 tác phẩm.
// Không đổi updated_at, không ghi đè các trường đã khóa, không mất tiến độ hay hệ máy đã chơi.
func (a *App) RefreshWorkFromSource(workUUID string) (db.WorkDetail, error) {
	ref, err := withStoreVal(a, func(store *db.Store) (db.SourceRefInfo, error) {
		return store.GetWorkSourceRef(workUUID)
	})
	if err != nil {
		return db.WorkDetail{}, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()

	return a.refreshSingleRef(ctx, ref)
}

// UnlockWorkField mở khóa và hoàn tác một trường đã sửa tay về lại dữ liệu gốc từ nguồn.
// Với trường ảnh bìa ("cover"): nếu file ảnh nguồn đã bị xóa hoặc thiếu trên đĩa mà có cover_url,
// phải tải lại được ảnh nguồn TRƯỚC rồi mới mở khóa và xóa ảnh riêng; nếu tải lỗi sẽ báo lỗi và giữ nguyên ảnh riêng.
func (a *App) UnlockWorkField(workUUID, field string) (db.WorkDetail, error) {
	var downloadedSourceCover, prevSourceCover string
	if strings.EqualFold(strings.TrimSpace(field), "cover") {
		_, dl, prev, err := a.ensureSourceCoverAvailable(workUUID)
		if err != nil {
			return db.WorkDetail{}, fmt.Errorf("không tải lại được ảnh bìa gốc từ nguồn (đã giữ nguyên ảnh bìa hiện tại): %w", err)
		}
		downloadedSourceCover = dl
		prevSourceCover = prev
	}

	type unlockOut struct {
		detail    db.WorkDetail
		oldCovers []string
	}
	out, err := withStoreVal(a, func(store *db.Store) (unlockOut, error) {
		detail, oldCovers, err := store.UnlockWorkField(workUUID, field)
		return unlockOut{detail: detail, oldCovers: oldCovers}, err
	})
	if err != nil {
		if downloadedSourceCover != "" {
			_ = a.withStore(func(store *db.Store) error {
				return store.SetSourceCoverFile(workUUID, prevSourceCover)
			})
			_ = os.Remove(filepath.Join(a.paths.CoversDir, downloadedSourceCover))
		}
		return db.WorkDetail{}, err
	}
	removeCoverFiles(a.paths.CoversDir, out.oldCovers)
	return out.detail, nil
}

// GetRefreshScopeCounts đếm số tác phẩm có nguồn theo các phạm vi làm mới nhóm.
func (a *App) GetRefreshScopeCounts(activeCategory string) (RefreshScopeCounts, error) {
	return withStoreVal(a, func(store *db.Store) (RefreshScopeCounts, error) {
		activeRefs, err := store.ListSourceRefs("all", "active")
		if err != nil {
			return RefreshScopeCounts{}, err
		}
		allRefs, err := store.ListSourceRefs("all", "all")
		if err != nil {
			return RefreshScopeCounts{}, err
		}
		catCount := len(allRefs)
		if activeCategory != "" && activeCategory != "all" {
			catRefs, err := store.ListSourceRefs(activeCategory, "all")
			if err != nil {
				return RefreshScopeCounts{}, err
			}
			catCount = len(catRefs)
		}
		return RefreshScopeCounts{
			Active:   len(activeRefs),
			Category: catCount,
			All:      len(allRefs),
		}, nil
	})
}

// CancelBatchRefresh hủy ngang quá trình làm mới nhóm đang chạy (nếu có).
func (a *App) CancelBatchRefresh() {
	a.refreshMu.Lock()
	cancel := a.refreshCancel
	a.refreshMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RefreshGroupFromSource làm mới lần lượt một nhóm tác phẩm có nguồn qua hàng đợi giãn cách (tôn trọng rate limit).
// scope: "active" (đang theo dõi/chơi), "category" (mục đang chọn), hoặc "all" (toàn bộ có nguồn).
func (a *App) RefreshGroupFromSource(scope, activeCategory string) (BatchRefreshResult, error) {
	refs, err := withStoreVal(a, func(store *db.Store) ([]db.SourceRefInfo, error) {
		switch strings.ToLower(strings.TrimSpace(scope)) {
		case "", "active":
			return store.ListSourceRefs("all", "active")
		case "category":
			cat := activeCategory
			if cat == "" {
				cat = "all"
			}
			return store.ListSourceRefs(cat, "all")
		case "all":
			return store.ListSourceRefs("all", "all")
		default:
			return nil, fmt.Errorf("phạm vi làm mới không hợp lệ: %q", scope)
		}
	})
	if err != nil {
		return BatchRefreshResult{}, err
	}

	res := BatchRefreshResult{
		Total: len(refs),
		Items: make([]BatchRefreshItemResult, 0, len(refs)),
	}
	if len(refs) == 0 {
		return res, nil
	}

	// Tránh chạy 2 hàng đợi làm mới cùng lúc.
	a.refreshMu.Lock()
	if a.refreshCancel != nil {
		a.refreshMu.Unlock()
		return BatchRefreshResult{}, fmt.Errorf("đang có một tiến trình làm mới nhóm đang chạy")
	}
	ctx, cancel := context.WithCancel(a.requestContext())
	a.refreshCancel = cancel
	a.refreshMu.Unlock()

	defer func() {
		cancel()
		a.refreshMu.Lock()
		a.refreshCancel = nil
		a.refreshMu.Unlock()
	}()

	emit := func(p BatchRefreshProgress) {
		if appCtx := a.getCtx(); appCtx != nil {
			runtime.EventsEmit(appCtx, "refresh:progress", p)
		}
	}

	var lastAniListAt time.Time
	var lastRanobeDBAt time.Time
	var lastRAWGAt time.Time

	for idx, ref := range refs {
		if ctx.Err() != nil {
			res.Canceled = true
			break
		}

		// Giãn cách hàng đợi theo từng nguồn để tránh chạm giới hạn lượt gọi (AniList ~30/phút, RanobeDB 60/phút).
		if ref.Source == "anilist" && !lastAniListAt.IsZero() {
			minGap := 2200 * time.Millisecond
			if rem := a.anilist.LastRateLimitRemaining(); rem >= 0 && rem <= 2 {
				minGap = 5 * time.Second
			}
			if wait := minGap - time.Since(lastAniListAt); wait > 0 {
				emit(BatchRefreshProgress{
					Current:   idx,
					Total:     len(refs),
					Succeeded: res.Succeeded,
					Failed:    res.Failed,
					Title:     ref.Title,
					Source:    ref.Source,
					Message:   "Đang giãn cách lượt gọi AniList...",
				})
				if !sleepWithContext(ctx, wait) {
					res.Canceled = true
					break
				}
			}
		} else if ref.Source == "ranobedb" && !lastRanobeDBAt.IsZero() {
			if wait := 1100*time.Millisecond - time.Since(lastRanobeDBAt); wait > 0 {
				emit(BatchRefreshProgress{
					Current:   idx,
					Total:     len(refs),
					Succeeded: res.Succeeded,
					Failed:    res.Failed,
					Title:     ref.Title,
					Source:    ref.Source,
					Message:   "Đang giãn cách lượt gọi RanobeDB...",
				})
				if !sleepWithContext(ctx, wait) {
					res.Canceled = true
					break
				}
			}
		} else if ref.Source == "rawg" && !lastRAWGAt.IsZero() {
			if wait := 350*time.Millisecond - time.Since(lastRAWGAt); wait > 0 {
				if !sleepWithContext(ctx, wait) {
					res.Canceled = true
					break
				}
			}
		}

		emit(BatchRefreshProgress{
			Current:   idx + 1,
			Total:     len(refs),
			Succeeded: res.Succeeded,
			Failed:    res.Failed,
			Title:     ref.Title,
			Source:    ref.Source,
			Message:   "Đang tải thông tin mới...",
		})

		itemCtx, itemCancel := context.WithTimeout(ctx, 30*time.Second)
		_, callErr := a.refreshSingleRef(itemCtx, ref)
		itemCancel()

		// Nếu AniList báo HTTP 429 (rate limit), chờ theo Retry-After rồi thử lại 1 lần.
		var rlErr *sources.RateLimitError
		if callErr != nil && errors.As(callErr, &rlErr) && ctx.Err() == nil {
			wait := rlErr.RetryAfter
			if wait < 3*time.Second {
				wait = 3 * time.Second
			}
			if wait > 65*time.Second {
				wait = 65 * time.Second
			}
			emit(BatchRefreshProgress{
				Current:   idx + 1,
				Total:     len(refs),
				Succeeded: res.Succeeded,
				Failed:    res.Failed,
				Title:     ref.Title,
				Source:    ref.Source,
				Message:   fmt.Sprintf("AniList đang giới hạn lượt gọi, chờ %d giây rồi thử lại...", int(wait.Seconds())),
			})
			if !sleepWithContext(ctx, wait) {
				res.Canceled = true
				break
			}
			retryCtx, retryCancel := context.WithTimeout(ctx, 30*time.Second)
			_, callErr = a.refreshSingleRef(retryCtx, ref)
			retryCancel()
		}

		if ref.Source == "anilist" {
			lastAniListAt = time.Now()
		} else if ref.Source == "ranobedb" {
			lastRanobeDBAt = time.Now()
		} else if ref.Source == "rawg" {
			lastRAWGAt = time.Now()
		}

		// Nếu thao tác cập nhật DB cho item này đã thành công (callErr == nil), phải ghi nhận kết quả
		// trước khi kiểm tra ctx.Err() để thoát vòng lặp.
		if callErr == nil {
			res.Succeeded++
			res.Items = append(res.Items, BatchRefreshItemResult{
				WorkUUID: ref.WorkUUID,
				Title:    ref.Title,
				Source:   ref.Source,
				OK:       true,
			})
			emit(BatchRefreshProgress{
				Current:   idx + 1,
				Total:     len(refs),
				Succeeded: res.Succeeded,
				Failed:    res.Failed,
				Title:     ref.Title,
				Source:    ref.Source,
			})
			if ctx.Err() != nil {
				res.Canceled = true
				break
			}
			continue
		}

		if ctx.Err() != nil {
			res.Canceled = true
			break
		}

		res.Failed++
		res.Items = append(res.Items, BatchRefreshItemResult{
			WorkUUID: ref.WorkUUID,
			Title:    ref.Title,
			Source:   ref.Source,
			OK:       false,
			Error:    callErr.Error(),
		})

		emit(BatchRefreshProgress{
			Current:   idx + 1,
			Total:     len(refs),
			Succeeded: res.Succeeded,
			Failed:    res.Failed,
			Title:     ref.Title,
			Source:    ref.Source,
		})
	}

	return res, nil
}

func (a *App) refreshSingleRef(ctx context.Context, ref db.SourceRefInfo) (db.WorkDetail, error) {
	adapter, err := a.adapterFor(ref.Category, ref.Source)
	if err != nil {
		return db.WorkDetail{}, err
	}
	if adapter.Name() != ref.Source {
		return db.WorkDetail{}, fmt.Errorf("không tìm thấy adapter cho nguồn %q", ref.Source)
	}

	var data sources.WorkData
	if ref.Source == "ranobedb" && a.ranobedb != nil {
		// Luôn gọi mới nhất khi bấm Làm mới (bỏ qua cache ngắn trong phiên).
		data, err = a.ranobedb.GetDetailFresh(ctx, ref.Category, ref.SourceID)
	} else {
		data, err = adapter.GetDetail(ctx, ref.Category, ref.SourceID)
	}
	if err != nil {
		return db.WorkDetail{}, err
	}

	// Chỉ tải lại ảnh bìa khi người dùng chưa khóa ảnh bìa riêng, và URL thay đổi hoặc file nguồn bị thiếu.
	coverFile := ""
	needDownloadCover := data.CoverURL != "" && !ref.CoverLocked
	if needDownloadCover && data.CoverURL == ref.CoverURL && ref.CoverFile != "" {
		if _, statErr := os.Stat(filepath.Join(a.paths.CoversDir, ref.CoverFile)); statErr == nil {
			needDownloadCover = false
		}
	}
	if needDownloadCover {
		suffix := fmt.Sprintf("source_%d_%s", time.Now().UnixMilli(), uuid.NewString()[:8])
		if saved, err := sources.DownloadCover(ctx, a.coverClient, data.CoverURL, a.paths.CoversDir, ref.WorkUUID, suffix); err == nil {
			coverFile = saved
		}
	}
	if err := ctx.Err(); err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}

	rels := make([]db.SourceRelationInput, 0, len(data.Relations))
	for _, r := range data.Relations {
		rels = append(rels, db.SourceRelationInput{
			Source:           r.Source,
			TargetSourceType: r.TargetSourceType,
			TargetSourceID:   r.TargetSourceID,
			Relation:         r.Relation,
		})
	}
	parts := make([]db.SourcePartInput, 0, len(data.Parts))
	for _, p := range data.Parts {
		parts = append(parts, db.SourcePartInput{
			SourcePartID: p.SourcePartID,
			Label:        p.Label,
			Tooltip:      p.Tooltip,
		})
	}

	type refreshOut struct {
		detail    db.WorkDetail
		oldCovers []string
	}
	out, err := withStoreVal(a, func(store *db.Store) (refreshOut, error) {
		if err := ctx.Err(); err != nil {
			return refreshOut{}, err
		}
		detail, oldCovers, err := store.RefreshWorkSource(db.RefreshSourceInput{
			WorkUUID:    ref.WorkUUID,
			Title:       data.Title,
			Year:        data.Year,
			Description: data.Description,
			CoverFile:   coverFile,
			CoverURL:    data.CoverURL,
			SiteURL:     data.SiteURL,
			Total:         data.Total,
			Chapters:      data.Chapters,
			Unit:          data.Unit,
			ReleaseStatus: data.ReleaseStatus,
			Aliases:       data.Aliases,
			Tags:        data.Tags,
			Creators:    data.Creators,
			Platforms:   data.Platforms,
			Parts:       parts,
			Relations:   rels,
			RawJSON:     data.RawJSON,
		})
		return refreshOut{detail: detail, oldCovers: oldCovers}, err
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	removeCoverFiles(a.paths.CoversDir, out.oldCovers)
	return out.detail, nil
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// ExportBackupZIP mở hộp thoại lưu file của Windows và xuất sao lưu ZIP (DB + toàn bộ ảnh bìa, không gồm config.json).
// Trả về nil nếu người dùng bấm Hủy ở hộp thoại chọn file.
func (a *App) ExportBackupZIP() (*backup.ExportResult, error) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return nil, fmt.Errorf("ứng dụng chưa sẵn sàng để mở hộp thoại lưu file")
	}

	defaultName := fmt.Sprintf("MediaVault-backup-%s.zip", time.Now().Format("20060102-150405"))
	destPath, err := runtime.SaveFileDialog(appCtx, runtime.SaveDialogOptions{
		Title:           "Xuất sao lưu MediaVault (ZIP)",
		DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "File sao lưu MediaVault (*.zip)", Pattern: "*.zip"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("không mở được hộp thoại lưu file: %w", err)
	}
	if strings.TrimSpace(destPath) == "" {
		return nil, nil
	}
	if !strings.HasSuffix(strings.ToLower(destPath), ".zip") {
		destPath += ".zip"
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return nil, errStoreNotReady
	}

	res, err := backup.ExportZIP(a.store, a.paths.CoversDir, destPath, appVersion)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// PickAndInspectBackupZIP mở hộp thoại chọn file ZIP và kiểm tra sơ bộ để người dùng xem trước trước khi khôi phục.
// Trả về nil nếu người dùng bấm Hủy.
func (a *App) PickAndInspectBackupZIP() (*backup.ZIPSummary, error) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return nil, fmt.Errorf("ứng dụng chưa sẵn sàng để mở hộp thoại chọn file")
	}

	zipPath, err := runtime.OpenFileDialog(appCtx, runtime.OpenDialogOptions{
		Title: "Chọn file sao lưu MediaVault (ZIP)",
		Filters: []runtime.FileFilter{
			{DisplayName: "File sao lưu MediaVault (*.zip)", Pattern: "*.zip"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("không mở được hộp thoại chọn file: %w", err)
	}
	if strings.TrimSpace(zipPath) == "" {
		return nil, nil
	}

	summary, err := backup.InspectZIP(zipPath)
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

// RestoreBackupZIPOverwrite khôi phục ghi đè toàn bộ thư viện + ảnh bìa từ file ZIP.
// Luôn giải nén kiểm chứng trước, tự tạo 1 bản sao lưu an toàn vào data/backups/ rồi mới ghi đè.
func (a *App) RestoreBackupZIPOverwrite(zipPath string) (backup.RestoreResult, error) {
	if strings.TrimSpace(zipPath) == "" {
		return backup.RestoreResult{}, fmt.Errorf("chưa chọn file sao lưu để khôi phục")
	}

	// 1. Giải nén và kiểm tra toàn vẹn DB trong thư mục tạm TRƯỚC khi chạm vào thư viện hiện tại.
	staged, err := backup.ExtractAndVerifyZIP(zipPath)
	if err != nil {
		return backup.RestoreResult{}, err
	}
	defer os.RemoveAll(staged.RootDir)

	// Hủy mọi tác vụ nền đang chạy trước khi khóa độc quyền và đóng DB.
	a.cancelBackgroundTasks()

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return backup.RestoreResult{}, errStoreNotReady
	}

	// 2. Tự động tạo 1 bản sao lưu ZIP an toàn vào data/backups/ trước khi ghi đè (giữ tối đa 10 bản).
	safetyPath, err := backup.CreateSafetyBackup(a.store, a.paths.CoversDir, a.paths.BackupsDir, appVersion)
	if err != nil {
		return backup.RestoreResult{}, err
	}

	// 3. Đóng kết nối SQLite hiện tại để giải phóng khóa file trên Windows.
	// Luôn đặt a.store = nil ngay sau Close() (kể cả khi Close trả lỗi) và thử mở lại kết nối trước khi trả lỗi.
	closeErr := a.store.Close()
	a.store = nil
	if closeErr != nil {
		if reopened, openErr := db.Open(a.paths.DBPath, a.paths.BackupsDir); openErr == nil {
			a.store = reopened
			if ver, err := reopened.SchemaVersion(); err == nil {
				a.dbSchemaVersion = ver
			}
		}
		return backup.RestoreResult{}, fmt.Errorf("không đóng được database hiện tại: %w", closeErr)
	}

	// 4. Thay thế library.db và data/covers/.
	replaceErr := backup.ReplaceLibraryFiles(a.paths.DBPath, a.paths.CoversDir, staged)

	// 5. Mở lại database (dù replaceErr có xảy ra hay không cũng cần mở lại để app không bị mất kết nối).
	reopened, openErr := db.Open(a.paths.DBPath, a.paths.BackupsDir)
	if openErr == nil {
		a.store = reopened
		if ver, err := reopened.SchemaVersion(); err == nil {
			a.dbSchemaVersion = ver
		}
	}

	if replaceErr != nil {
		return backup.RestoreResult{}, fmt.Errorf("khôi phục thất bại (bản sao lưu an toàn đã lưu tại %s): %w", safetyPath, replaceErr)
	}
	if openErr != nil {
		return backup.RestoreResult{}, fmt.Errorf("đã chép dữ liệu nhưng mở lại database lỗi (bản sao lưu an toàn tại %s): %w", safetyPath, openErr)
	}

	return backup.RestoreResult{
		WorkCount:        staged.WorkCount,
		CoverCount:       staged.CoverCount,
		SafetyBackupPath: safetyPath,
	}, nil
}

// BackupInspectPayload gom tóm tắt file sao lưu (.zip hoặc .json) kèm bản phân tích Gộp (Merge).
type BackupInspectPayload struct {
	Summary   backup.BackupFileSummary `json:"summary"`
	MergePlan backup.MergePlan         `json:"mergePlan"`
}

// MergeBackupRequest chứa lựa chọn xử lý xung đột và tùy chọn khi Gộp từ file ZIP hoặc JSON.
type MergeBackupRequest struct {
	FilePath         string            `json:"filePath"`
	DefaultStrategy  string            `json:"defaultStrategy"` // "keep_local" | "use_newer" | "use_incoming"
	PerConflict      map[string]string `json:"perConflict"`
	RestoreDeleted   bool              `json:"restoreDeleted"`
	RedownloadCovers bool              `json:"redownloadCovers"`
}

// ExportBackupJSON mở hộp thoại lưu file của Windows và xuất sao lưu JSON gọn nhẹ (không ảnh, không config.json).
func (a *App) ExportBackupJSON() (*backup.ExportResult, error) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return nil, fmt.Errorf("ứng dụng chưa sẵn sàng để mở hộp thoại lưu file")
	}

	defaultName := fmt.Sprintf("MediaVault-backup-%s.json", time.Now().Format("20060102-150405"))
	destPath, err := runtime.SaveFileDialog(appCtx, runtime.SaveDialogOptions{
		Title:           "Xuất sao lưu MediaVault (JSON)",
		DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "File sao lưu JSON (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("không mở được hộp thoại lưu file: %w", err)
	}
	if strings.TrimSpace(destPath) == "" {
		return nil, nil
	}
	if !strings.HasSuffix(strings.ToLower(destPath), ".json") {
		destPath += ".json"
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return nil, errStoreNotReady
	}

	res, err := backup.ExportJSON(a.store, destPath, appVersion)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// PickAndInspectBackupFile mở hộp thoại chọn file .zip hoặc .json, kiểm tra an toàn/phiên bản
// và tính sẵn danh sách xung đột + mục đã xóa cho chế độ Gộp (Merge).
func (a *App) PickAndInspectBackupFile() (*BackupInspectPayload, error) {
	appCtx := a.getCtx()
	if appCtx == nil {
		return nil, fmt.Errorf("ứng dụng chưa sẵn sàng để mở hộp thoại chọn file")
	}

	filePath, err := runtime.OpenFileDialog(appCtx, runtime.OpenDialogOptions{
		Title: "Chọn file sao lưu MediaVault (ZIP hoặc JSON)",
		Filters: []runtime.FileFilter{
			{DisplayName: "Sao lưu MediaVault (*.zip, *.json)", Pattern: "*.zip;*.json"},
			{DisplayName: "File ZIP (*.zip)", Pattern: "*.zip"},
			{DisplayName: "File JSON (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("không mở được hộp thoại chọn file: %w", err)
	}
	if strings.TrimSpace(filePath) == "" {
		return nil, nil
	}

	summary, err := backup.InspectBackupFile(filePath)
	if err != nil {
		return nil, err
	}

	snap, _, staged, err := backup.LoadSnapshotFromBackupFile(filePath)
	if err != nil {
		return nil, err
	}
	if staged != nil {
		defer os.RemoveAll(staged.RootDir)
	}

	plan, err := withStoreVal(a, func(store *db.Store) (backup.MergePlan, error) {
		return backup.PlanMerge(store, snap)
	})
	if err != nil {
		return nil, err
	}

	return &BackupInspectPayload{
		Summary:   summary,
		MergePlan: plan,
	}, nil
}

// RestoreBackupJSONOverwrite khôi phục ghi đè toàn bộ thư viện từ file JSON (tự tạo backup an toàn trước).
// Nếu redownloadCovers=true và máy có mạng, tự tải lại ảnh bìa từ cover_url của nguồn.
func (a *App) RestoreBackupJSONOverwrite(jsonPath string, redownloadCovers bool) (backup.RestoreResult, error) {
	if strings.TrimSpace(jsonPath) == "" {
		return backup.RestoreResult{}, fmt.Errorf("chưa chọn file JSON để khôi phục")
	}

	snap, _, err := backup.LoadJSONSnapshot(jsonPath)
	if err != nil {
		return backup.RestoreResult{}, err
	}

	// Hủy mọi tác vụ nền đang chạy trước khi lấy khóa độc quyền ghi đè DB.
	a.cancelBackgroundTasks()

	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return backup.RestoreResult{}, errStoreNotReady
	}
	safetyPath, err := backup.CreateSafetyBackup(a.store, a.paths.CoversDir, a.paths.BackupsDir, appVersion)
	if err != nil {
		a.mu.Unlock()
		return backup.RestoreResult{}, err
	}
	workCount, err := backup.RestoreJSONOverwrite(a.store, a.paths.CoversDir, snap)
	a.mu.Unlock()
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("khôi phục JSON thất bại (bản sao lưu an toàn đã lưu tại %s): %w", safetyPath, err)
	}

	coversDownloaded := 0
	if redownloadCovers {
		ctx, cancel := context.WithTimeout(a.requestContext(), 2*time.Minute)
		coversDownloaded, _ = a.redownloadMissingCoversSafe(ctx)
		cancel()
	}

	return backup.RestoreResult{
		WorkCount:        workCount,
		CoverCount:       coversDownloaded,
		SafetyBackupPath: safetyPath,
	}, nil
}

// MergeBackupFile gộp dữ liệu từ file ZIP hoặc JSON vào thư viện hiện tại theo lựa chọn xung đột của người dùng.
// Luôn tự tạo 1 bản sao lưu an toàn vào data/backups/ trước khi gộp.
func (a *App) MergeBackupFile(req MergeBackupRequest) (backup.MergeResult, error) {
	if strings.TrimSpace(req.FilePath) == "" {
		return backup.MergeResult{}, fmt.Errorf("chưa chọn file sao lưu để gộp")
	}

	snap, format, staged, err := backup.LoadSnapshotFromBackupFile(req.FilePath)
	if err != nil {
		return backup.MergeResult{}, err
	}
	incomingCoversDir := ""
	if staged != nil {
		defer os.RemoveAll(staged.RootDir)
		incomingCoversDir = staged.CoversDir
	}

	// Hủy mọi tác vụ nền đang chạy trước khi lấy khóa độc quyền gộp DB.
	a.cancelBackgroundTasks()

	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return backup.MergeResult{}, errStoreNotReady
	}
	safetyPath, err := backup.CreateSafetyBackup(a.store, a.paths.CoversDir, a.paths.BackupsDir, appVersion)
	if err != nil {
		a.mu.Unlock()
		return backup.MergeResult{}, err
	}
	res, err := backup.ApplyMerge(a.store, a.paths.CoversDir, snap, incomingCoversDir, backup.MergeOptions{
		DefaultStrategy: req.DefaultStrategy,
		PerConflict:     req.PerConflict,
		RestoreDeleted:  req.RestoreDeleted,
	})
	a.mu.Unlock()
	if err != nil {
		return backup.MergeResult{}, fmt.Errorf("gộp dữ liệu thất bại (bản sao lưu an toàn đã lưu tại %s): %w", safetyPath, err)
	}
	res.SafetyBackupPath = safetyPath

	if format == "json" && req.RedownloadCovers {
		ctx, cancel := context.WithTimeout(a.requestContext(), 2*time.Minute)
		dl, failed := a.redownloadMissingCoversSafe(ctx)
		cancel()
		res.CoversRestored += dl
		res.CoversFailed += failed
	}

	return res, nil
}

// redownloadMissingCoversSafe tải lại ảnh bìa thiếu một cách an toàn với vòng đời a.store
// (chỉ giữ RLock khi đọc/ghi SQLite, không giữ lock lúc tải mạng).
func (a *App) redownloadMissingCoversSafe(ctx context.Context) (int, int) {
	if a.paths.CoversDir == "" {
		return 0, 0
	}
	type missingItem struct {
		workUUID  string
		coverFile string
		coverURL  string
	}
	items, err := withStoreVal(a, func(store *db.Store) ([]missingItem, error) {
		rows, qErr := store.DB().Query(`
			SELECT ws.work_uuid, COALESCE(ws.cover_file, ''), COALESCE(ws.cover_url, '')
			FROM work_sources ws
			JOIN works w ON w.uuid = ws.work_uuid
			WHERE COALESCE(ws.cover_url, '') != ''
			  AND COALESCE(w.cover_file, '') = ''
		`)
		if qErr != nil {
			return nil, qErr
		}
		defer rows.Close()
		var list []missingItem
		for rows.Next() {
			var it missingItem
			if scanErr := rows.Scan(&it.workUUID, &it.coverFile, &it.coverURL); scanErr != nil {
				return nil, scanErr
			}
			if it.coverFile == "" {
				list = append(list, it)
			} else if _, statErr := os.Stat(filepath.Join(a.paths.CoversDir, it.coverFile)); statErr != nil {
				list = append(list, it)
			}
		}
		return list, rows.Err()
	})
	if err != nil {
		return 0, 0
	}

	downloaded, failed := 0, 0
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		saved, dlErr := sources.DownloadCover(itemCtx, a.coverClient, it.coverURL, a.paths.CoversDir, it.workUUID, "source")
		cancel()
		if dlErr != nil || saved == "" {
			failed++
			continue
		}
		if err := a.withStore(func(store *db.Store) error {
			return store.SetSourceCoverFile(it.workUUID, saved)
		}); err != nil {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, saved))
			failed++
			continue
		}
		downloaded++
	}
	return downloaded, failed
}

// CheckForUpdate kiểm tra bản phát hành mới nhất từ GitHub Releases (kho công khai, không cần token).
func (a *App) CheckForUpdate() (update.CheckResult, error) {
	ctx, cancel := context.WithTimeout(a.requestContext(), 20*time.Second)
	defer cancel()
	res, err := a.updater.CheckLatest(ctx, appVersion)
	if err == nil {
		copied := res
		a.updateMu.Lock()
		a.lastUpdateCheck = &copied
		a.updateMu.Unlock()
	}
	return res, err
}

// DownloadAndApplyUpdate tải MediaVault.new.exe, xác thực SHA-256, đổi tên thay thế bản cũ
// và khởi động lại ứng dụng. Tự khôi phục MediaVault.old.exe nếu bản mới không khởi động được.
// Luôn đối chiếu URL và SHA-256 với kết quả CheckForUpdate đã cache ở backend (không tin mù quáng dữ liệu từ frontend).
func (a *App) DownloadAndApplyUpdate(downloadURL, expectedSHA256 string, expectedSize int64) error {
	if !a.updating.CompareAndSwap(false, true) {
		return fmt.Errorf("đang có một tiến trình tự cập nhật đang chạy")
	}
	defer a.updating.Store(false)

	a.updateMu.Lock()
	cached := a.lastUpdateCheck
	a.updateMu.Unlock()
	if cached == nil || !cached.UpdateAvailable || strings.TrimSpace(cached.DownloadURL) == "" || strings.TrimSpace(cached.ExpectedSHA256) == "" {
		return fmt.Errorf("chưa có thông tin bản cập nhật đã kiểm chứng — hãy kiểm tra cập nhật trước")
	}
	if reqURL := strings.TrimSpace(downloadURL); reqURL != "" && reqURL != strings.TrimSpace(cached.DownloadURL) {
		return fmt.Errorf("đường dẫn tải cập nhật không khớp với kết quả kiểm tra mới nhất từ GitHub")
	}
	if reqHash := strings.TrimSpace(expectedSHA256); reqHash != "" && !strings.EqualFold(reqHash, strings.TrimSpace(cached.ExpectedSHA256)) {
		return fmt.Errorf("mã SHA-256 cập nhật không khớp với kết quả kiểm tra mới nhất từ GitHub")
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("không xác định được vị trí file đang chạy: %w", err)
	}
	if !update.IsPackagedExecutable(exePath) {
		return fmt.Errorf("chỉ hỗ trợ tự cập nhật khi chạy từ file MediaVault.exe đã đóng gói")
	}

	emit := func(p update.DownloadProgress) {
		if appCtx := a.getCtx(); appCtx != nil {
			runtime.EventsEmit(appCtx, "update:progress", p)
		}
	}

	dir := filepath.Dir(exePath)
	newExe := filepath.Join(dir, "MediaVault.new.exe")
	oldExe := filepath.Join(dir, "MediaVault.old.exe")

	ctx, cancel := context.WithTimeout(a.requestContext(), 5*time.Minute)
	defer cancel()

	// 1. Tải MediaVault.new.exe và kiểm tra mã SHA-256 chặt chẽ theo dữ liệu đã kiểm chứng ở backend.
	if err := a.updater.DownloadAndVerify(ctx, cached.DownloadURL, cached.ExpectedSHA256, cached.AssetSize, newExe, emit); err != nil {
		return err
	}

	// Hủy mọi tác vụ nền trước khi khóa DB và thay thế file thực thi.
	a.cancelBackgroundTasks()

	a.mu.Lock()
	defer a.mu.Unlock()

	emit(update.DownloadProgress{
		Stage:   "swapping",
		Percent: 100,
		Message: "Đang thay thế bản cũ (MediaVault.old.exe)...",
	})

	// 2. Đổi tên file đang chạy -> .old.exe và đưa .new.exe vào thay thế.
	if err := update.SwapExecutables(exePath, newExe, oldExe); err != nil {
		return err
	}

	// 3. Đóng database sạch sẽ trước khi mở bản mới (đặt a.store = nil để shutdown không chạy tự sao lưu).
	if a.store != nil {
		_ = a.store.Close()
		a.store = nil
	}

	// 4. Khởi động bản mới; nếu không chạy được thì lập tức khôi phục .old.exe và mở lại DB!
	if err := update.LaunchUpdatedExecutable(exePath); err != nil {
		_ = update.RollbackSwap(exePath, oldExe)
		if reopened, openErr := db.Open(a.paths.DBPath, a.paths.BackupsDir); openErr == nil {
			a.store = reopened
		}
		return fmt.Errorf("bản mới không khởi động được (đã tự khôi phục bản cũ): %w", err)
	}

	emit(update.DownloadProgress{
		Stage:   "restarting",
		Percent: 100,
		Message: "Đang khởi động lại MediaVault phiên bản mới...",
	})

	// 5. Thoát tiến trình cũ sớm để giải phóng khóa SingleInstanceLock và MediaVault.old.exe cho bản mới.
	// Đánh dấu đã xác nhận đóng để beforeClose không chặn bước khởi động lại sau khi cập nhật.
	a.closeMu.Lock()
	a.closingConfirmed = true
	a.closeFlushPending = false
	a.closeMu.Unlock()
	if appCtx := a.getCtx(); appCtx != nil {
		go func(c context.Context) {
			time.Sleep(100 * time.Millisecond)
			runtime.Quit(c)
		}(appCtx)
	}
	return nil
}

func (a *App) requestContext() context.Context {
	if appCtx := a.getCtx(); appCtx != nil {
		return appCtx
	}
	return context.Background()
}
