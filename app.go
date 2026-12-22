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
	"mediavault/internal/sources"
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

// AddFromSourceRequest là dữ liệu giao diện gửi lên khi chọn thêm tác phẩm từ nguồn ngoài.
type AddFromSourceRequest struct {
	Category        string   `json:"category"`
	Status          string   `json:"status"`
	Source          string   `json:"source"`
	SourceID        string   `json:"sourceId"`
	PlayedPlatforms []string `json:"playedPlatforms"`
}

// App chứa các hàm Go được Wails đưa sang cho frontend gọi.
type App struct {
	ctx             context.Context
	paths           paths.AppPaths
	store           *db.Store
	anilist         *sources.AniListAdapter
	webViewVersion  string
	dbSchemaVersion int
}

func NewApp(appPaths paths.AppPaths, store *db.Store, webViewVersion string, dbSchemaVersion int) *App {
	return &App{
		paths:           appPaths,
		store:           store,
		anilist:         sources.NewAniListAdapter(),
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

// SearchSource tìm kiếm tác phẩm từ nguồn phù hợp theo mục (Bước 7: AniList cho Anime/Manga/Novel)
// và gắn sẵn cờ đánh dấu tác phẩm đã có trong thư viện hoặc trùng tên cùng mục.
func (a *App) SearchSource(category, query string) ([]sources.SearchItem, error) {
	adapter, err := a.adapterForCategory(category)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 25*time.Second)
	defer cancel()

	items, err := adapter.Search(ctx, category, query)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}

	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.SourceID
	}
	existingMap, err := a.store.GetExistingSourceIDs(adapter.Name(), category, ids)
	if err != nil {
		return nil, err
	}

	for i := range items {
		if existingMap[items[i].SourceID] {
			items[i].AlreadyInDB = true
			continue
		}
		// Nếu chưa trùng theo ID, kiểm tra thêm cảnh báo trùng tên trong cùng mục.
		if dups, err := a.store.FindWorksByNormalizedTitle(category, items[i].Title); err == nil && len(dups) > 0 {
			items[i].DuplicateOf = dups[0].Title
		}
	}
	return items, nil
}

// AddWorkFromSource lấy chi tiết tác phẩm từ nguồn, tải ảnh bìa về data/covers/ rồi lưu vào SQLite.
func (a *App) AddWorkFromSource(req AddFromSourceRequest) (db.WorkDetail, error) {
	adapter, err := a.adapterForCategory(req.Category)
	if err != nil {
		return db.WorkDetail{}, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()

	data, err := adapter.GetDetail(ctx, req.Category, req.SourceID)
	if err != nil {
		return db.WorkDetail{}, err
	}

	workUUID := uuid.NewString()
	coverFile := ""
	if data.CoverURL != "" {
		// Tải ảnh bìa về lưu cục bộ để tắt mạng vẫn hiển thị đầy đủ.
		if saved, err := sources.DownloadCover(ctx, nil, data.CoverURL, a.paths.CoversDir, workUUID, "source"); err == nil {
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
		})
	}

	detail, err := a.store.CreateWorkFromSource(db.CreateFromSourceInput{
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
		Unit:            data.Unit,
		Aliases:         data.Aliases,
		Tags:            data.Tags,
		Creators:        data.Creators,
		Platforms:       data.Platforms,
		PlayedPlatforms: req.PlayedPlatforms,
		Parts:           parts,
		Relations:       rels,
		RawJSON:         data.RawJSON,
	})
	if err != nil {
		if coverFile != "" {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, coverFile))
		}
		return db.WorkDetail{}, err
	}
	return detail, nil
}

func (a *App) adapterForCategory(category string) (sources.Adapter, error) {
	if a.anilist != nil && a.anilist.SupportsCategory(category) {
		return a.anilist, nil
	}
	if category == "game" {
		return nil, fmt.Errorf("tìm kiếm Game từ RAWG sẽ được bật ở Bước 8")
	}
	return nil, fmt.Errorf("chưa có nguồn dữ liệu cho mục %q", category)
}

func (a *App) requestContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}
