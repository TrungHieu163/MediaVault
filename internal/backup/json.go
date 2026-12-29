package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mediavault/internal/db"
)

const (
	// CurrentJSONFormatVersion là phiên bản định dạng sao lưu JSON hiện tại.
	CurrentJSONFormatVersion = 1

	maxJSONBytes = 128 * 1024 * 1024 // 128 MB
)

// LibrarySnapshot là biểu diễn dữ liệu đầy đủ, độc lập với SQLite, dùng chung cho
// xuất/nhập JSON và công cụ Gộp (Merge) từ cả ZIP lẫn JSON. Không bao giờ chứa config.json.
type LibrarySnapshot struct {
	FormatVersion int                   `json:"format_version"`
	SchemaVersion int                   `json:"schema_version"`
	AppVersion    string                `json:"app_version"`
	CreatedAt     string                `json:"created_at"`
	Works         []SnapshotWork        `json:"works"`
	Series        []SnapshotSeries      `json:"series"`
	DeletedWorks  []SnapshotDeletedWork `json:"deleted_works"`
}

type SnapshotWork struct {
	UUID           string             `json:"uuid"`
	Category       string             `json:"category"`
	Status         string             `json:"status"`
	Title          *string            `json:"title,omitempty"`
	Year           *int               `json:"year,omitempty"`
	Description    *string            `json:"description,omitempty"`
	CoverFile      *string            `json:"cover_file,omitempty"`
	Total          *int               `json:"total,omitempty"`
	Chapters       *int               `json:"chapters,omitempty"`
	Unit           *string            `json:"unit,omitempty"`
	ReleaseStatus  *string            `json:"release_status,omitempty"`
	Progress       int                `json:"progress"`
	Notes          string             `json:"notes"`
	TagsLocked     bool               `json:"tags_locked"`
	CreatorsLocked bool               `json:"creators_locked"`
	CreatedAt      string             `json:"created_at"`
	UpdatedAt      string             `json:"updated_at"`
	Source         *SnapshotSource    `json:"source,omitempty"`
	Aliases        []SnapshotAlias    `json:"aliases,omitempty"`
	Tags           []SnapshotTag      `json:"tags,omitempty"`
	Creators       []SnapshotCreator  `json:"creators,omitempty"`
	Parts          []SnapshotPart     `json:"parts,omitempty"`
	Platforms      []SnapshotPlatform `json:"platforms,omitempty"`
	Links          []SnapshotLink     `json:"links,omitempty"`
	Relations      []SnapshotRelation `json:"source_relations,omitempty"`
}

type SnapshotSource struct {
	Source      string  `json:"source"`
	SourceType  string  `json:"source_type"`
	SourceID    string  `json:"source_id"`
	Title       *string `json:"title,omitempty"`
	Year        *int    `json:"year,omitempty"`
	Description *string `json:"description,omitempty"`
	CoverFile   *string `json:"cover_file,omitempty"`
	CoverURL    *string `json:"cover_url,omitempty"`
	Total       *int    `json:"total,omitempty"`
	Chapters      *int    `json:"chapters,omitempty"`
	Unit          *string `json:"unit,omitempty"`
	ReleaseStatus *string `json:"release_status,omitempty"`
	SiteURL       *string `json:"site_url,omitempty"`
	RawJSON     *string `json:"raw_json,omitempty"`
	SyncedAt    string  `json:"synced_at"`
}

type SnapshotAlias struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

type SnapshotTag struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

type SnapshotCreator struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

type SnapshotPart struct {
	UUID         string  `json:"uuid"`
	Position     int     `json:"position"`
	Label        string  `json:"label"`
	Tooltip      string  `json:"tooltip,omitempty"`
	SourcePartID *string `json:"source_part_id,omitempty"`
	Done         bool    `json:"done"`
	Hidden       bool    `json:"hidden"`
}

type SnapshotPlatform struct {
	Name       string `json:"name"`
	FromSource bool   `json:"from_source"`
	Played     bool   `json:"played"`
}

type SnapshotLink struct {
	UUID     string `json:"uuid"`
	Label    string `json:"label"`
	URL      string `json:"url"`
	Position int    `json:"position"`
}

type SnapshotRelation struct {
	Source           string `json:"source"`
	TargetSourceType string `json:"target_source_type"`
	TargetSourceID   string `json:"target_source_id"`
	Relation         string `json:"relation"`
}

type SnapshotSeries struct {
	UUID      string                 `json:"uuid"`
	Name      string                 `json:"name"`
	UpdatedAt string                 `json:"updated_at"`
	Members   []SnapshotSeriesMember `json:"members"`
}

type SnapshotSeriesMember struct {
	WorkUUID string `json:"work_uuid"`
	Role     string `json:"role"`
}

type SnapshotDeletedWork struct {
	UUID      string `json:"uuid"`
	DeletedAt string `json:"deleted_at"`
}

// BackupFileSummary là bản xem trước thống nhất cho cả file ZIP lẫn file JSON.
type BackupFileSummary struct {
	FilePath      string `json:"filePath"`
	FileName      string `json:"fileName"`
	Format        string `json:"format"` // "zip" | "json"
	FormatVersion int    `json:"formatVersion"`
	SchemaVersion int    `json:"schemaVersion"`
	AppVersion    string `json:"appVersion"`
	CreatedAt     string `json:"createdAt"`
	WorkCount     int    `json:"workCount"`
	SeriesCount   int    `json:"seriesCount"`
	DeletedCount  int    `json:"deletedCount"`
	CoverCount    int    `json:"coverCount"`
	SizeBytes     int64  `json:"sizeBytes"`
}

// EffectiveTitle trả về tên hiển thị hiệu lực của tác phẩm trong snapshot.
func (w SnapshotWork) EffectiveTitle() string {
	if w.Title != nil && strings.TrimSpace(*w.Title) != "" {
		return strings.TrimSpace(*w.Title)
	}
	if w.Source != nil && w.Source.Title != nil && strings.TrimSpace(*w.Source.Title) != "" {
		return strings.TrimSpace(*w.Source.Title)
	}
	return "Không rõ tên"
}

func (w SnapshotWork) EffectiveYear() *int {
	if w.Year != nil {
		return w.Year
	}
	if w.Source != nil {
		return w.Source.Year
	}
	return nil
}

func (w SnapshotWork) EffectiveTotal() *int {
	if w.Total != nil {
		return w.Total
	}
	if w.Source != nil {
		if (w.Category == "manga" || w.Category == "novel") && w.Source.Unit != nil && *w.Source.Unit == "chapter" {
			return nil
		}
		return w.Source.Total
	}
	return nil
}

func (w SnapshotWork) EffectiveChapters() *int {
	if w.Chapters != nil {
		return w.Chapters
	}
	if w.Source != nil {
		if w.Source.Chapters != nil {
			return w.Source.Chapters
		}
		if (w.Category == "manga" || w.Category == "novel") && w.Source.Unit != nil && *w.Source.Unit == "chapter" {
			return w.Source.Total
		}
	}
	return nil
}

func (w SnapshotWork) EffectiveUnit() string {
	if w.Unit != nil && *w.Unit != "" {
		return *w.Unit
	}
	if w.Source != nil && w.Source.Unit != nil {
		return *w.Source.Unit
	}
	return ""
}

func (w SnapshotWork) EffectiveReleaseStatus() string {
	if w.Category == "game" {
		return ""
	}
	if w.ReleaseStatus != nil {
		return strings.TrimSpace(*w.ReleaseStatus)
	}
	if w.Source != nil && w.Source.ReleaseStatus != nil {
		return strings.TrimSpace(*w.Source.ReleaseStatus)
	}
	return ""
}

func (w SnapshotWork) ProgressSummary() string {
	visTotal := 0
	visDone := 0
	for _, p := range w.Parts {
		if !p.Hidden {
			visTotal++
			if p.Done {
				visDone++
			}
		}
	}
	if visTotal > 0 {
		unit := "vol"
		if w.Category == "game" {
			unit = "DLC"
		}
		return fmt.Sprintf("%d/%d %s", visDone, visTotal, unit)
	}
	if w.Category == "anime" {
		if t := w.EffectiveTotal(); t != nil && *t > 0 {
			return fmt.Sprintf("%d/%d tập", w.Progress, *t)
		}
		if w.Progress > 0 {
			return fmt.Sprintf("%d tập", w.Progress)
		}
		return ""
	}
	if w.Category == "manga" || w.Category == "novel" {
		if w.EffectiveUnit() == "volume" {
			if t := w.EffectiveTotal(); t != nil && *t > 0 {
				return fmt.Sprintf("%d/%d vol", w.Progress, *t)
			}
		}
		if ch := w.EffectiveChapters(); ch != nil && *ch > 0 {
			return fmt.Sprintf("%d/%d chương", w.Progress, *ch)
		}
		if w.Progress > 0 {
			unit := "chương"
			if w.EffectiveUnit() == "volume" {
				unit = "vol"
			}
			return fmt.Sprintf("%d %s", w.Progress, unit)
		}
	}
	return ""
}

// ReadLibrarySnapshot đọc toàn bộ thư viện hiện tại trong SQLite thành LibrarySnapshot
// bên trong 1 giao dịch chỉ đọc duy nhất để đảm bảo ảnh chụp nhất quán tại cùng một thời điểm.
func ReadLibrarySnapshot(store *db.Store, appVersion string) (LibrarySnapshot, error) {
	if store == nil {
		return LibrarySnapshot{}, fmt.Errorf("database chưa sẵn sàng")
	}
	sqlDB := store.DB()
	schemaVer, err := store.SchemaVersion()
	if err != nil {
		return LibrarySnapshot{}, err
	}

	tx, err := sqlDB.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return LibrarySnapshot{}, fmt.Errorf("không thể bắt đầu giao dịch đọc snapshot: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	snap := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: schemaVer,
		AppVersion:    appVersion,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		Works:         []SnapshotWork{},
		Series:        []SnapshotSeries{},
		DeletedWorks:  []SnapshotDeletedWork{},
	}

	// 1. Đọc toàn bộ bảng works.
	workIndex := map[string]int{}
	wRows, err := tx.Query(`
		SELECT
			uuid, category, status, title, year, description, cover_file,
			total, chapters, unit, release_status, progress, notes, tags_locked, creators_locked,
			created_at, updated_at
		FROM works
		ORDER BY created_at ASC, uuid ASC
	`)
	if err != nil {
		return LibrarySnapshot{}, fmt.Errorf("không đọc được bảng works: %w", err)
	}
	defer wRows.Close()
	for wRows.Next() {
		var (
			w                                    SnapshotWork
			title, desc, cover, unit, relStatus  sql.NullString
			year, total, chapters                sql.NullInt64
			tagsLocked, creatorsLocked           int
		)
		if err := wRows.Scan(
			&w.UUID, &w.Category, &w.Status, &title, &year, &desc, &cover,
			&total, &chapters, &unit, &relStatus, &w.Progress, &w.Notes, &tagsLocked, &creatorsLocked,
			&w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return LibrarySnapshot{}, err
		}
		w.Title = nullStrPtr(title)
		w.Year = nullIntPtr(year)
		w.Description = nullStrPtr(desc)
		w.CoverFile = nullStrPtr(cover)
		w.Total = nullIntPtr(total)
		w.Chapters = nullIntPtr(chapters)
		w.Unit = nullStrPtr(unit)
		w.ReleaseStatus = nullStrPtr(relStatus)
		w.TagsLocked = tagsLocked == 1
		w.CreatorsLocked = creatorsLocked == 1
		workIndex[w.UUID] = len(snap.Works)
		snap.Works = append(snap.Works, w)
	}
	if err := wRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = wRows.Close()

	// 2. Đọc work_sources.
	wsRows, err := tx.Query(`
		SELECT
			work_uuid, source, source_type, source_id, title, year, description,
			cover_file, cover_url, total, chapters, unit, release_status, site_url, raw_json, synced_at
		FROM work_sources
	`)
	if err != nil {
		return LibrarySnapshot{}, fmt.Errorf("không đọc được work_sources: %w", err)
	}
	defer wsRows.Close()
	for wsRows.Next() {
		var (
			workUUID                                                      string
			src                                                           SnapshotSource
			title, desc, coverFile, coverURL, unit, relStatus, sURL, raw  sql.NullString
			year, total, chapters                                         sql.NullInt64
		)
		if err := wsRows.Scan(
			&workUUID, &src.Source, &src.SourceType, &src.SourceID,
			&title, &year, &desc, &coverFile, &coverURL,
			&total, &chapters, &unit, &relStatus, &sURL, &raw, &src.SyncedAt,
		); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[workUUID]; ok {
			src.Title = nullStrPtr(title)
			src.Year = nullIntPtr(year)
			src.Description = nullStrPtr(desc)
			src.CoverFile = nullStrPtr(coverFile)
			src.CoverURL = nullStrPtr(coverURL)
			src.Total = nullIntPtr(total)
			src.Chapters = nullIntPtr(chapters)
			src.Unit = nullStrPtr(unit)
			src.ReleaseStatus = nullStrPtr(relStatus)
			src.SiteURL = nullStrPtr(sURL)
			src.RawJSON = nullStrPtr(raw)
			sCopy := src
			snap.Works[idx].Source = &sCopy
		}
	}
	if err := wsRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = wsRows.Close()

	// 3. Aliases.
	aRows, err := tx.Query(`SELECT work_uuid, name, origin FROM aliases ORDER BY origin ASC, name COLLATE NOCASE ASC`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer aRows.Close()
	for aRows.Next() {
		var wu, name, origin string
		if err := aRows.Scan(&wu, &name, &origin); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			snap.Works[idx].Aliases = append(snap.Works[idx].Aliases, SnapshotAlias{Name: name, Origin: origin})
		}
	}
	if err := aRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = aRows.Close()

	// 4. Tags.
	tRows, err := tx.Query(`
		SELECT wt.work_uuid, t.name, wt.origin
		FROM work_tags wt
		JOIN tags t ON t.id = wt.tag_id
		ORDER BY wt.origin ASC, t.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer tRows.Close()
	for tRows.Next() {
		var wu, name, origin string
		if err := tRows.Scan(&wu, &name, &origin); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			snap.Works[idx].Tags = append(snap.Works[idx].Tags, SnapshotTag{Name: name, Origin: origin})
		}
	}
	if err := tRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = tRows.Close()

	// 5. Creators.
	cRows, err := tx.Query(`
		SELECT wc.work_uuid, c.name, wc.origin
		FROM work_creators wc
		JOIN creators c ON c.id = wc.creator_id
		ORDER BY wc.origin ASC, c.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer cRows.Close()
	for cRows.Next() {
		var wu, name, origin string
		if err := cRows.Scan(&wu, &name, &origin); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			snap.Works[idx].Creators = append(snap.Works[idx].Creators, SnapshotCreator{Name: name, Origin: origin})
		}
	}
	if err := cRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = cRows.Close()

	// 6. Parts (Vol / DLC).
	pRows, err := tx.Query(`
		SELECT work_uuid, uuid, position, label, COALESCE(tooltip, ''), source_part_id, done, hidden
		FROM parts
		ORDER BY position ASC, uuid ASC
	`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer pRows.Close()
	for pRows.Next() {
		var (
			wu           string
			p            SnapshotPart
			spid         sql.NullString
			done, hidden int
		)
		if err := pRows.Scan(&wu, &p.UUID, &p.Position, &p.Label, &p.Tooltip, &spid, &done, &hidden); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			p.SourcePartID = nullStrPtr(spid)
			p.Done = done == 1
			p.Hidden = hidden == 1
			snap.Works[idx].Parts = append(snap.Works[idx].Parts, p)
		}
	}
	if err := pRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = pRows.Close()

	// 7. Platforms (Game).
	plRows, err := tx.Query(`SELECT work_uuid, name, from_source, played FROM work_platforms ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer plRows.Close()
	for plRows.Next() {
		var (
			wu         string
			pl         SnapshotPlatform
			fs, played int
		)
		if err := plRows.Scan(&wu, &pl.Name, &fs, &played); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			pl.FromSource = fs == 1
			pl.Played = played == 1
			snap.Works[idx].Platforms = append(snap.Works[idx].Platforms, pl)
		}
	}
	if err := plRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = plRows.Close()

	// 8. Links.
	lRows, err := tx.Query(`SELECT work_uuid, uuid, label, url, position FROM links ORDER BY position ASC, uuid ASC`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer lRows.Close()
	for lRows.Next() {
		var wu string
		var l SnapshotLink
		if err := lRows.Scan(&wu, &l.UUID, &l.Label, &l.URL, &l.Position); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			snap.Works[idx].Links = append(snap.Works[idx].Links, l)
		}
	}
	if err := lRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = lRows.Close()

	// 9. Source relations.
	rRows, err := tx.Query(`
		SELECT work_uuid, source, target_source_type, target_source_id, relation
		FROM source_relations
	`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer rRows.Close()
	for rRows.Next() {
		var wu string
		var rel SnapshotRelation
		if err := rRows.Scan(&wu, &rel.Source, &rel.TargetSourceType, &rel.TargetSourceID, &rel.Relation); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := workIndex[wu]; ok {
			snap.Works[idx].Relations = append(snap.Works[idx].Relations, rel)
		}
	}
	if err := rRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = rRows.Close()

	// 10. Series & members.
	serIndex := map[string]int{}
	sRows, err := tx.Query(`SELECT uuid, name, updated_at FROM series ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer sRows.Close()
	for sRows.Next() {
		var ser SnapshotSeries
		if err := sRows.Scan(&ser.UUID, &ser.Name, &ser.UpdatedAt); err != nil {
			return LibrarySnapshot{}, err
		}
		ser.Members = []SnapshotSeriesMember{}
		serIndex[ser.UUID] = len(snap.Series)
		snap.Series = append(snap.Series, ser)
	}
	if err := sRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = sRows.Close()

	smRows, err := tx.Query(`SELECT series_uuid, work_uuid, role FROM series_members`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer smRows.Close()
	for smRows.Next() {
		var su, wu, role string
		if err := smRows.Scan(&su, &wu, &role); err != nil {
			return LibrarySnapshot{}, err
		}
		if idx, ok := serIndex[su]; ok {
			snap.Series[idx].Members = append(snap.Series[idx].Members, SnapshotSeriesMember{
				WorkUUID: wu,
				Role:     role,
			})
		}
	}
	if err := smRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = smRows.Close()

	// 11. Deleted works (phục vụ chế độ Gộp).
	dRows, err := tx.Query(`SELECT uuid, deleted_at FROM deleted_works ORDER BY deleted_at ASC`)
	if err != nil {
		return LibrarySnapshot{}, err
	}
	defer dRows.Close()
	for dRows.Next() {
		var d SnapshotDeletedWork
		if err := dRows.Scan(&d.UUID, &d.DeletedAt); err != nil {
			return LibrarySnapshot{}, err
		}
		snap.DeletedWorks = append(snap.DeletedWorks, d)
	}
	if err := dRows.Err(); err != nil {
		return LibrarySnapshot{}, err
	}
	_ = dRows.Close()

	return snap, nil
}

// ExportJSON xuất toàn bộ dữ liệu thư viện ra file JSON gọn nhẹ (không gồm ảnh bìa và không gồm config.json).
func ExportJSON(store *db.Store, destPath, appVersion string) (ExportResult, error) {
	destPath = strings.TrimSpace(destPath)
	if destPath == "" {
		return ExportResult{}, fmt.Errorf("chưa chọn đường dẫn lưu file sao lưu JSON")
	}

	snap, err := ReadLibrarySnapshot(store, appVersion)
	if err != nil {
		return ExportResult{}, err
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return ExportResult{}, fmt.Errorf("không mã hóa được dữ liệu JSON: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return ExportResult{}, fmt.Errorf("không tạo được thư mục lưu file: %w", err)
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(destPath), ".mv-backup-*.json.tmp")
	if err != nil {
		return ExportResult{}, fmt.Errorf("không tạo được file tạm tại %s: %w", destPath, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return ExportResult{}, fmt.Errorf("không ghi được file JSON: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return ExportResult{}, fmt.Errorf("không đồng bộ được file JSON xuống đĩa: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return ExportResult{}, err
	}
	if err := replaceFileAtomic(tmpPath, destPath); err != nil {
		return ExportResult{}, fmt.Errorf("không lưu được file JSON tới %s: %w", destPath, err)
	}
	cleanupTmp = false

	var sizeBytes int64
	if info, err := os.Stat(destPath); err == nil {
		sizeBytes = info.Size()
	}

	return ExportResult{
		FilePath:   destPath,
		WorkCount:  len(snap.Works),
		CoverCount: 0,
		SizeBytes:  sizeBytes,
		CreatedAt:  snap.CreatedAt,
	}, nil
}

// LoadJSONSnapshot đọc và kiểm tra tính hợp lệ của file sao lưu JSON (từ chối phiên bản mới hơn app).
func LoadJSONSnapshot(jsonPath string) (LibrarySnapshot, int64, error) {
	info, err := os.Stat(jsonPath)
	if err != nil {
		return LibrarySnapshot{}, 0, fmt.Errorf("không tìm thấy file sao lưu JSON: %w", err)
	}
	if info.Size() > maxJSONBytes {
		return LibrarySnapshot{}, 0, fmt.Errorf("file JSON quá lớn (vượt quá giới hạn 128 MB)")
	}

	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return LibrarySnapshot{}, 0, fmt.Errorf("không đọc được file JSON: %w", err)
	}

	var snap LibrarySnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return LibrarySnapshot{}, 0, fmt.Errorf("file không phải JSON sao lưu hợp lệ của MediaVault: %w", err)
	}
	if err := validateSnapshotVersion(snap); err != nil {
		return LibrarySnapshot{}, 0, err
	}
	if err := validateSnapshotData(snap); err != nil {
		return LibrarySnapshot{}, 0, err
	}
	return snap, info.Size(), nil
}

// InspectBackupFile nhận diện và kiểm tra sơ bộ file sao lưu (.zip hoặc .json).
func InspectBackupFile(filePath string) (BackupFileSummary, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filePath)))
	switch ext {
	case ".zip":
		z, err := InspectZIP(filePath)
		if err != nil {
			return BackupFileSummary{}, err
		}
		return BackupFileSummary{
			FilePath:      z.FilePath,
			FileName:      z.FileName,
			Format:        "zip",
			FormatVersion: z.FormatVersion,
			SchemaVersion: z.SchemaVersion,
			AppVersion:    z.AppVersion,
			CreatedAt:     z.CreatedAt,
			WorkCount:     z.WorkCount,
			CoverCount:    z.CoverCount,
			SizeBytes:     z.SizeBytes,
		}, nil
	case ".json":
		snap, size, err := LoadJSONSnapshot(filePath)
		if err != nil {
			return BackupFileSummary{}, err
		}
		return BackupFileSummary{
			FilePath:      filePath,
			FileName:      filepath.Base(filePath),
			Format:        "json",
			FormatVersion: snap.FormatVersion,
			SchemaVersion: snap.SchemaVersion,
			AppVersion:    snap.AppVersion,
			CreatedAt:     snap.CreatedAt,
			WorkCount:     len(snap.Works),
			SeriesCount:   len(snap.Series),
			DeletedCount:  len(snap.DeletedWorks),
			CoverCount:    0,
			SizeBytes:     size,
		}, nil
	default:
		return BackupFileSummary{}, fmt.Errorf("chỉ hỗ trợ file sao lưu định dạng .zip hoặc .json")
	}
}

// RestoreJSONOverwrite ghi đè toàn bộ thư viện hiện tại từ một LibrarySnapshot JSON.
// Giữ lại các ảnh bìa đang có sẵn trong data/covers/ nếu bản khôi phục còn tham chiếu (kể cả ảnh tự dán),
// chỉ xóa con trỏ với file không tồn tại trên đĩa và dọn các file ảnh thừa sau khi khôi phục thành công.
func RestoreJSONOverwrite(store *db.Store, coversDir string, snap LibrarySnapshot) (int, error) {
	if store == nil {
		return 0, fmt.Errorf("database chưa sẵn sàng")
	}
	if err := validateSnapshotVersion(snap); err != nil {
		return 0, err
	}
	if err := validateSnapshotData(snap); err != nil {
		return 0, err
	}

	tx, err := store.DB().Begin()
	if err != nil {
		return 0, fmt.Errorf("không thể bắt đầu giao dịch khôi phục JSON: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Xóa toàn bộ dữ liệu cũ theo thứ tự an toàn khóa ngoại.
	tables := []string{
		"series_members",
		"series",
		"source_relations",
		"links",
		"work_platforms",
		"parts",
		"work_creators",
		"creators",
		"work_tags",
		"tags",
		"aliases",
		"work_sources",
		"works",
		"deleted_works",
	}
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return 0, fmt.Errorf("không thể dọn bảng %s: %w", tbl, err)
		}
	}

	// Chèn toàn bộ works: giữ lại tên ảnh bìa nếu file vẫn còn trên đĩa (cả ảnh tự dán và ảnh nguồn),
	// đặt nil nếu file chưa có trên máy để có thể tải lại từ cover_url sau đó.
	insertedUUIDs := map[string]bool{}
	keptCovers := map[string]bool{}
	for _, w := range snap.Works {
		clean := w
		if kept, name := resolveExistingCover(clean.CoverFile, coversDir); kept != nil {
			clean.CoverFile = kept
			keptCovers[strings.ToLower(name)] = true
		} else {
			clean.CoverFile = nil
		}
		if clean.Source != nil {
			srcCopy := *clean.Source
			if kept, name := resolveExistingCover(srcCopy.CoverFile, coversDir); kept != nil {
				srcCopy.CoverFile = kept
				keptCovers[strings.ToLower(name)] = true
			} else {
				srcCopy.CoverFile = nil
			}
			clean.Source = &srcCopy
		}
		if err := insertSnapshotWorkTx(tx, clean, clean.UUID); err != nil {
			return 0, fmt.Errorf("không khôi phục được tác phẩm %q: %w", clean.EffectiveTitle(), err)
		}
		insertedUUIDs[clean.UUID] = true
	}

	// Chèn Series & members.
	for _, ser := range snap.Series {
		if strings.TrimSpace(ser.UUID) == "" || strings.TrimSpace(ser.Name) == "" {
			continue
		}
		upd := ser.UpdatedAt
		if upd == "" {
			upd = time.Now().UTC().Format(time.RFC3339)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO series (uuid, name, updated_at) VALUES (?, ?, ?)`, ser.UUID, ser.Name, upd); err != nil {
			return 0, err
		}
		for _, m := range ser.Members {
			if !insertedUUIDs[m.WorkUUID] {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO series_members (series_uuid, work_uuid, role) VALUES (?, ?, ?)`, ser.UUID, m.WorkUUID, m.Role); err != nil {
				return 0, err
			}
		}
	}

	// Chèn deleted_works.
	for _, d := range snap.DeletedWorks {
		if strings.TrimSpace(d.UUID) == "" || insertedUUIDs[d.UUID] {
			continue
		}
		dt := d.DeletedAt
		if dt == "" {
			dt = time.Now().UTC().Format(time.RFC3339)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO deleted_works (uuid, deleted_at) VALUES (?, ?)`, d.UUID, dt); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("không thể hoàn tất khôi phục JSON: %w", err)
	}

	// Chỉ xóa các file ảnh bìa thừa trong data/covers/ không còn được bản khôi phục tham chiếu.
	if coversDir != "" {
		if oldCovers, err := listFlatFiles(coversDir); err == nil {
			for _, name := range oldCovers {
				if !keptCovers[strings.ToLower(name)] {
					_ = os.Remove(filepath.Join(coversDir, name))
				}
			}
		}
	}

	return len(snap.Works), nil
}

// safeFlatCoverPath xác nhận tên file ảnh bìa là tên phẳng (không chứa /, \, .., .)
// và đường dẫn đích nằm hoàn toàn bên trong dir (chống path traversal).
func safeFlatCoverPath(dir, rawName string) (string, string, bool) {
	if dir == "" {
		return "", "", false
	}
	name := strings.TrimSpace(rawName)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", "", false
	}
	base := filepath.Base(name)
	if base != name || base == "." || base == ".." {
		return "", "", false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	dst, err := filepath.Abs(filepath.Join(absDir, base))
	if err != nil {
		return "", "", false
	}
	rel, err := filepath.Rel(absDir, dst)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", "", false
	}
	return base, dst, true
}

// resolveExistingCover kiểm tra tên file ảnh bìa trong bản khôi phục có hợp lệ (không thoát thư mục covers)
// và vẫn còn tồn tại trên đĩa trong coversDir hay không.
func resolveExistingCover(raw *string, coversDir string) (*string, string) {
	if raw == nil || coversDir == "" {
		return nil, ""
	}
	base, dst, ok := safeFlatCoverPath(coversDir, *raw)
	if !ok || !fileExists(dst) {
		return nil, ""
	}
	return &base, base
}

func validateSnapshotVersion(snap LibrarySnapshot) error {
	if snap.FormatVersion <= 0 {
		return fmt.Errorf("file JSON thiếu format_version (không phải bản sao lưu hợp lệ của MediaVault)")
	}
	if snap.FormatVersion > CurrentJSONFormatVersion {
		return fmt.Errorf(
			"file sao lưu JSON có định dạng v%d mới hơn phiên bản ứng dụng (chỉ hỗ trợ tới v%d) — hãy cập nhật MediaVault trước khi khôi phục",
			snap.FormatVersion,
			CurrentJSONFormatVersion,
		)
	}
	if snap.SchemaVersion > db.LatestSchemaVersion {
		return fmt.Errorf(
			"file sao lưu tạo từ database phiên bản v%d mới hơn ứng dụng hiện tại (v%d) — hãy cập nhật MediaVault trước khi khôi phục",
			snap.SchemaVersion,
			db.LatestSchemaVersion,
		)
	}
	return nil
}

func validateSnapshotData(snap LibrarySnapshot) error {
	validCats := map[string]bool{"game": true, "anime": true, "manga": true, "novel": true}
	validStats := map[string]bool{"active": true, "completed": true, "planned": true, "dropped": true}
	for i, w := range snap.Works {
		if strings.TrimSpace(w.UUID) == "" {
			return fmt.Errorf("tác phẩm thứ %d trong file sao lưu thiếu UUID", i+1)
		}
		if !validCats[w.Category] {
			return fmt.Errorf("tác phẩm %q có mục không hợp lệ: %q", w.EffectiveTitle(), w.Category)
		}
		if !validStats[w.Status] {
			return fmt.Errorf("tác phẩm %q có trạng thái không hợp lệ: %q", w.EffectiveTitle(), w.Status)
		}
		if w.ReleaseStatus != nil && strings.TrimSpace(*w.ReleaseStatus) != "" && !db.IsValidReleaseStatus(*w.ReleaseStatus) {
			return fmt.Errorf("tác phẩm %q có tình trạng phát hành không hợp lệ: %q", w.EffectiveTitle(), *w.ReleaseStatus)
		}
		if w.Source != nil && w.Source.ReleaseStatus != nil && strings.TrimSpace(*w.Source.ReleaseStatus) != "" && !db.IsValidReleaseStatus(*w.Source.ReleaseStatus) {
			return fmt.Errorf("tác phẩm %q có tình trạng phát hành nguồn không hợp lệ: %q", w.EffectiveTitle(), *w.Source.ReleaseStatus)
		}
	}
	return nil
}

func nullStrPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func nullIntPtr(ni sql.NullInt64) *int {
	if !ni.Valid {
		return nil
	}
	v := int(ni.Int64)
	return &v
}
