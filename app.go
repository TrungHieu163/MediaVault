package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"mediavault/internal/db"
	"mediavault/internal/paths"
)

const appVersion = "0.1.0"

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
	Description  string   `json:"description"`
	CoverDataURL string   `json:"coverDataUrl"`
	Aliases      []string `json:"aliases"`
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
	Description  string   `json:"description"`
	CoverAction  string   `json:"coverAction"` // "keep" | "replace" | "clear"
	CoverDataURL string   `json:"coverDataUrl"`
	Aliases      []string `json:"aliases"`
	Creators     []string `json:"creators"`
	Platforms    []string `json:"platforms"`
}

// App chứa các hàm Go được Wails đưa sang cho frontend gọi.
type App struct {
	ctx             context.Context
	paths           paths.AppPaths
	store           *db.Store
	webViewVersion  string
	dbSchemaVersion int
}

func NewApp(appPaths paths.AppPaths, store *db.Store, webViewVersion string, dbSchemaVersion int) *App {
	return &App{
		paths:           appPaths,
		store:           store,
		webViewVersion:  webViewVersion,
		dbSchemaVersion: dbSchemaVersion,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	if a.store != nil {
		_ = a.store.Close()
	}
}

// GetAppInfo trả về phiên bản app, phiên bản schema DB và các đường dẫn thư mục data/ đang dùng.
func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Version:         appVersion,
		WebViewVersion:  a.webViewVersion,
		DBSchemaVersion: a.dbSchemaVersion,
		Paths:           a.paths,
	}
}

// ListWorks trả về danh sách tác phẩm theo mục, trạng thái và (tùy chọn) tác giả/studio đang lọc.
func (a *App) ListWorks(category, status, creator string) ([]db.WorkSummary, error) {
	return a.store.ListWorks(category, status, creator)
}

// GetWorkDetail trả về chi tiết đầy đủ của một tác phẩm.
func (a *App) GetWorkDetail(workUUID string) (db.WorkDetail, error) {
	return a.store.GetWorkDetail(workUUID)
}

// GetCounts trả về số lượng tác phẩm cho Sidebar và thanh 4 tab trạng thái.
func (a *App) GetCounts(activeCategory string) (db.CountsSummary, error) {
	return a.store.GetCounts(activeCategory)
}

// CheckDuplicateTitle kiểm tra xem trong cùng mục đã có tác phẩm trùng tên hay chưa.
func (a *App) CheckDuplicateTitle(category, title string) ([]db.WorkSummary, error) {
	return a.store.FindWorksByNormalizedTitle(category, title)
}

// CreateManualWork lưu tác phẩm nhập tay mới cùng ảnh bìa cục bộ (nếu có).
func (a *App) CreateManualWork(req CreateManualRequest) (db.WorkDetail, error) {
	workUUID := uuid.NewString()

	coverFile, err := saveBase64Cover(a.paths.CoversDir, workUUID, "user", req.CoverDataURL)
	if err != nil {
		return db.WorkDetail{}, err
	}

	detail, err := a.store.CreateManualWork(db.CreateManualWorkInput{
		UUID:        workUUID,
		Category:    req.Category,
		Status:      req.Status,
		Title:       req.Title,
		Year:        req.Year,
		Total:       req.Total,
		Description: req.Description,
		CoverFile:   coverFile,
		Aliases:     req.Aliases,
		Creators:    req.Creators,
		Platforms:   req.Platforms,
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	return detail, nil
}

// UpdateWork cập nhật thông tin tác phẩm và quản lý file ảnh bìa mới/cũ.
func (a *App) UpdateWork(req UpdateWorkRequest) (db.WorkDetail, error) {
	var newCoverFile string
	if req.CoverAction == "replace" {
		// Thêm dấu thời gian ngắn vào tên file để tránh trình duyệt/WebView giữ ảnh cũ trong cache.
		suffix := fmt.Sprintf("user_%d", time.Now().UnixMilli())
		saved, err := saveBase64Cover(a.paths.CoversDir, req.UUID, suffix, req.CoverDataURL)
		if err != nil {
			return db.WorkDetail{}, err
		}
		newCoverFile = saved
	}

	detail, oldCovers, err := a.store.UpdateWork(db.UpdateWorkInput{
		UUID:        req.UUID,
		Status:      req.Status,
		Title:       req.Title,
		Year:        req.Year,
		Total:       req.Total,
		Description: req.Description,
		CoverAction: req.CoverAction,
		CoverFile:   newCoverFile,
		Aliases:     req.Aliases,
		Creators:    req.Creators,
		Platforms:   req.Platforms,
	})
	if err != nil {
		if newCoverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, newCoverFile))
		}
		return db.WorkDetail{}, err
	}

	removeCoverFiles(a.paths.CoversDir, oldCovers)
	return detail, nil
}

// UpdateWorkStatus đổi nhanh trạng thái tác phẩm.
func (a *App) UpdateWorkStatus(workUUID, status string) (db.WorkDetail, error) {
	return a.store.UpdateWorkStatus(workUUID, status)
}

// UpdateWorkNotes tự lưu ghi chú cá nhân của tác phẩm.
func (a *App) UpdateWorkNotes(workUUID, notes string) (string, error) {
	return a.store.UpdateWorkNotes(workUUID, notes)
}

// ToggleWorkPlatform đánh dấu hoặc bỏ đánh dấu hệ máy đã chơi cho Game.
func (a *App) ToggleWorkPlatform(workUUID, name string, played bool) ([]db.PlatformItem, error) {
	return a.store.ToggleWorkPlatform(workUUID, name, played)
}

// AddWorkLink thêm link cá nhân (chỉ nhận http/https).
func (a *App) AddWorkLink(workUUID, label, rawURL string) ([]db.LinkItem, error) {
	return a.store.AddWorkLink(workUUID, label, rawURL)
}

// DeleteWorkLink xóa link cá nhân.
func (a *App) DeleteWorkLink(workUUID, linkUUID string) ([]db.LinkItem, error) {
	return a.store.DeleteWorkLink(workUUID, linkUUID)
}

// DeleteWork xóa tác phẩm, ghi nhận vào deleted_works và dọn ảnh bìa cục bộ.
func (a *App) DeleteWork(workUUID string) error {
	covers, err := a.store.DeleteWork(workUUID)
	if err != nil {
		return err
	}
	removeCoverFiles(a.paths.CoversDir, covers)
	return nil
}

// OpenExternalURL mở link bằng trình duyệt mặc định sau khi kiểm tra chỉ là http hoặc https.
func (a *App) OpenExternalURL(rawURL string) error {
	validURL, err := db.ValidateHTTPURL(rawURL)
	if err != nil {
		return err
	}
	if a.ctx == nil {
		return fmt.Errorf("ứng dụng chưa sẵn sàng để mở trình duyệt")
	}
	runtime.BrowserOpenURL(a.ctx, validURL)
	return nil
}
