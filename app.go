package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/google/uuid"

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
		// Dọn file ảnh vừa lưu nếu ghi DB thất bại để tránh rác trong data/covers/.
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	return detail, nil
}
