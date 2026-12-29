package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// WorkSummary là bản tóm tắt gọn cho Master List (và sau này là List/Grid).
type WorkSummary struct {
	UUID      string `json:"uuid"`
	Category  string `json:"category"`
	Status    string `json:"status"`
	Title     string `json:"title"`
	Year      *int   `json:"year"`
	CoverFile string `json:"coverFile"`
	Source     string `json:"source"`     // "" nếu nhập tay
	Creator    string `json:"creator"`    // tên Studio / Tác giả hiển thị ở Master List
	SeriesName string `json:"seriesName"` // tên Series (nếu có), dùng cho cột Series ở chế độ Danh sách
	Total      *int   `json:"total"`
	Chapters   *int   `json:"chapters"`
	Unit       string `json:"unit"`
	Progress   int    `json:"progress"`
	PartsTotal int    `json:"partsTotal"`
	PartsDone  int    `json:"partsDone"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// AliasItem lưu từng tên phụ kèm nguồn gốc ('source' | 'user').
type AliasItem struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

// PlatformItem lưu hệ máy của Game.
type PlatformItem struct {
	Name       string `json:"name"`
	FromSource bool   `json:"fromSource"`
	Played     bool   `json:"played"`
}

// WorkDetail là thông tin chi tiết hiển thị ở Detail Pane.
type WorkDetail struct {
	UUID             string         `json:"uuid"`
	Category         string         `json:"category"`
	Status           string         `json:"status"`
	Title            string         `json:"title"`
	Year             *int           `json:"year"`
	Description      string         `json:"description"`
	CoverFile        string         `json:"coverFile"`
	Total             *int               `json:"total"`
	Chapters          *int               `json:"chapters"`
	Unit              string             `json:"unit"`
	ReleaseStatus     string             `json:"releaseStatus"`
	Progress          int                `json:"progress"`
	Notes            string         `json:"notes"`
	Source           string         `json:"source"`
	SourceID         string         `json:"sourceId"`
	SiteURL          string         `json:"siteUrl"`
	SyncedAt         string         `json:"syncedAt"`
	Aliases          []AliasItem    `json:"aliases"`
	Tags             []string       `json:"tags"`
	UserTags         []string       `json:"userTags"`
	Creators         []string       `json:"creators"`
	SameCreatorWorks  []WorkSummary      `json:"sameCreatorWorks"`
	Series            *SeriesDetail      `json:"series"`
	SeriesSuggestions []SeriesSuggestion `json:"seriesSuggestions"`
	Platforms         []PlatformItem     `json:"platforms"`
	Parts             []PartItem         `json:"parts"`
	Links             []LinkItem         `json:"links"`
	LockedFields      []LockedFieldInfo  `json:"lockedFields"`
	CreatedAt         string             `json:"createdAt"`
	UpdatedAt         string             `json:"updatedAt"`
}

// CountsSummary chứa số lượng cho Sidebar (4 mục + tất cả) và Thanh trạng thái (4 trạng thái + tất cả).
type CountsSummary struct {
	Total      int            `json:"total"`
	ByCategory map[string]int `json:"byCategory"`
	ByStatus   map[string]int `json:"byStatus"`
	StatusAll  int            `json:"statusAll"`
}

// CreateManualWorkInput là dữ liệu đầu vào khi người dùng thêm tác phẩm thủ công.
type CreateManualWorkInput struct {
	UUID        string   `json:"uuid"`
	Category    string   `json:"category"`
	Status      string   `json:"status"`
	Title       string   `json:"title"`
	Year        *int     `json:"year"`
	Total         *int     `json:"total"`
	Chapters      *int     `json:"chapters"`
	Unit          string   `json:"unit"` // "episode" | "volume" | "chapter" (rỗng -> mặc định theo mục)
	ReleaseStatus string   `json:"releaseStatus"`
	Description   string   `json:"description"`
	CoverFile   string   `json:"coverFile"`
	Aliases     []string `json:"aliases"`
	UserTags    []string `json:"userTags"`
	Creators    []string `json:"creators"`
	Platforms   []string `json:"platforms"`
}

var validCategories = map[string]bool{
	"game":  true,
	"anime": true,
	"manga": true,
	"novel": true,
}

var validStatuses = map[string]bool{
	"active":    true,
	"completed": true,
	"planned":   true,
	"dropped":   true,
}

var validReleaseStatuses = map[string]bool{
	"releasing": true,
	"finished":  true,
	"upcoming":  true,
	"hiatus":    true,
	"cancelled": true,
}

// IsValidReleaseStatus kiểm tra mã tình trạng phát hành có thuộc 5 giá trị hợp lệ hay không.
func IsValidReleaseStatus(code string) bool {
	return validReleaseStatuses[strings.ToLower(strings.TrimSpace(code))]
}

// NormalizeReleaseStatus chuẩn hóa mã tình trạng phát hành; chấp nhận chuỗi rỗng (chưa rõ / bỏ trống).
func NormalizeReleaseStatus(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", nil
	}
	if !validReleaseStatuses[s] {
		return "", fmt.Errorf("tình trạng phát hành không hợp lệ: %q", raw)
	}
	return s, nil
}

// ReleaseStatusLabel trả về nhãn tiếng Việt cho tình trạng phát hành (trống nếu không có).
func ReleaseStatusLabel(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "releasing":
		return "Đang ra"
	case "finished":
		return "Hoàn thành"
	case "upcoming":
		return "Sắp ra"
	case "hiatus":
		return "Tạm ngưng"
	case "cancelled":
		return "Đã hủy"
	default:
		return ""
	}
}

// CreateManualWork thêm một tác phẩm nhập tay mới vào SQLite (chỉ bắt buộc Tên, Mục, Trạng thái).
func (s *Store) CreateManualWork(in CreateManualWorkInput) (WorkDetail, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return WorkDetail{}, fmt.Errorf("tên tác phẩm không được để trống")
	}
	if !validCategories[in.Category] {
		return WorkDetail{}, fmt.Errorf("mục không hợp lệ: %q", in.Category)
	}
	if !validStatuses[in.Status] {
		return WorkDetail{}, fmt.Errorf("trạng thái không hợp lệ: %q", in.Status)
	}
	if in.Year != nil && (*in.Year < 1900 || *in.Year > 2100) {
		return WorkDetail{}, fmt.Errorf("năm phát hành phải nằm trong khoảng 1900–2100")
	}
	if in.Total != nil && *in.Total <= 0 {
		return WorkDetail{}, fmt.Errorf("tổng số tập/vol phải lớn hơn 0")
	}
	if in.Chapters != nil && *in.Chapters <= 0 {
		return WorkDetail{}, fmt.Errorf("số chương phải lớn hơn 0")
	}
	releaseStatus, err := NormalizeReleaseStatus(in.ReleaseStatus)
	if err != nil {
		return WorkDetail{}, err
	}
	if in.Category == "game" {
		releaseStatus = ""
	}

	id := strings.TrimSpace(in.UUID)
	if id == "" {
		id = uuid.NewString()
	}

	now := time.Now().UTC().Format(time.RFC3339)
	titleSearch := NormalizeSearch(title)

	var descVal any
	if d := strings.TrimSpace(in.Description); d != "" {
		descVal = d
	}
	var coverVal any
	if c := strings.TrimSpace(in.CoverFile); c != "" {
		coverVal = c
	}
	var yearVal any
	if in.Year != nil {
		yearVal = *in.Year
	}
	var releaseStatusVal any
	if releaseStatus != "" {
		releaseStatusVal = releaseStatus
	}

	// Đơn vị tiến độ mặc định theo từng mục (Game không dùng total/chapters/unit).
	var totalVal any
	var chaptersVal any
	var unitVal any
	effectiveUnit := ""
	switch in.Category {
	case "anime":
		unitVal = "episode"
		effectiveUnit = "episode"
		if in.Total != nil {
			totalVal = *in.Total
		}
	case "manga", "novel":
		if in.Total != nil {
			totalVal = *in.Total
			unitVal = "volume"
			effectiveUnit = "volume"
		}
		if in.Chapters != nil {
			chaptersVal = *in.Chapters
		}
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể bắt đầu giao dịch lưu tác phẩm: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec(`
		INSERT INTO works (
			uuid, category, status, title, title_search,
			year, description, cover_file, total, chapters, unit, release_status,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, in.Category, in.Status, title, titleSearch, yearVal, descVal, coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal, now, now)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể lưu tác phẩm vào database: %w", err)
	}

	// Lưu tên phụ do người dùng nhập (bỏ trùng lặp và bỏ dòng trống).
	seenAliases := map[string]bool{}
	for _, raw := range in.Aliases {
		alias := strings.TrimSpace(raw)
		if alias == "" {
			continue
		}
		key := strings.ToLower(alias)
		if seenAliases[key] {
			continue
		}
		seenAliases[key] = true

		_, err = tx.Exec(`
			INSERT OR IGNORE INTO aliases (work_uuid, name, search, origin)
			VALUES (?, ?, ?, 'user')
		`, id, alias, NormalizeSearch(alias))
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể lưu tên phụ %q: %w", alias, err)
		}
	}

	// Lưu tag tự thêm của người dùng (origin='user').
	if err := replaceUserTagsTx(tx, id, in.UserTags); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể lưu tag tự thêm: %w", err)
	}

	// Lưu Hãng phát triển (Game) / Studio (Anime) / Tác giả (Manga, Novel).
	seenCreators := map[string]bool{}
	for _, raw := range in.Creators {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seenCreators[key] {
			continue
		}
		seenCreators[key] = true

		creatorID, err := upsertCreatorTx(tx, name)
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể lưu tác giả/studio %q: %w", name, err)
		}
		_, err = tx.Exec(`
			INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin)
			VALUES (?, ?, 'user')
		`, id, creatorID)
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể gắn tác giả/studio %q: %w", name, err)
		}
	}

	// Lưu hệ máy đã chơi (chỉ áp dụng cho Game).
	if in.Category == "game" {
		seenPlat := map[string]bool{}
		for _, raw := range in.Platforms {
			plat := strings.TrimSpace(raw)
			if plat == "" {
				continue
			}
			key := strings.ToLower(plat)
			if seenPlat[key] {
				continue
			}
			seenPlat[key] = true

			_, err = tx.Exec(`
				INSERT OR IGNORE INTO work_platforms (work_uuid, name, from_source, played)
				VALUES (?, ?, 0, 1)
			`, id, plat)
			if err != nil {
				return WorkDetail{}, fmt.Errorf("không thể lưu hệ máy %q: %w", plat, err)
			}
		}
	}

	// Tự tạo checklist Vol 1..N nếu người dùng nhập tổng số vol (đơn vị volume) cho Manga/Novel.
	if (in.Category == "manga" || in.Category == "novel") && effectiveUnit == "volume" && in.Total != nil && *in.Total > 0 {
		if err := syncVolumeChecklistTx(tx, id, *in.Total); err != nil {
			return WorkDetail{}, fmt.Errorf("không thể tạo checklist Vol: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể hoàn tất lưu tác phẩm: %w", err)
	}

	return s.GetWorkDetail(id)
}

func upsertCreatorTx(tx *sql.Tx, name string) (int64, error) {
	if _, err := tx.Exec(`
		INSERT OR IGNORE INTO creators (name, search)
		VALUES (?, ?)
	`, name, NormalizeSearch(name)); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM creators WHERE name = ? COLLATE NOCASE`, name).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// ListWorks trả về danh sách tác phẩm lọc theo mục, trạng thái và (tùy chọn) tên tác giả/studio/hãng phát triển.
func (s *Store) ListWorks(category, status, creator string) ([]WorkSummary, error) {
	where := []string{}
	args := []any{}

	if category != "" && category != "all" {
		if !validCategories[category] {
			return nil, fmt.Errorf("mục lọc không hợp lệ: %q", category)
		}
		where = append(where, "w.category = ?")
		args = append(args, category)
	}
	if status != "" && status != "all" {
		if !validStatuses[status] {
			return nil, fmt.Errorf("trạng thái lọc không hợp lệ: %q", status)
		}
		where = append(where, "w.status = ?")
		args = append(args, status)
	}
	if c := strings.TrimSpace(creator); c != "" {
		where = append(where, `EXISTS (
			SELECT 1
			FROM work_creators wc
			JOIN creators cr ON cr.id = wc.creator_id
			WHERE wc.work_uuid = w.uuid
			  AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
			  AND cr.name = ? COLLATE NOCASE
		)`)
		args = append(args, c)
	}

	query := `
		SELECT
			w.uuid,
			w.category,
			w.status,
			COALESCE(w.title, ws.title, '') AS eff_title,
			COALESCE(w.year, ws.year) AS eff_year,
			COALESCE(w.cover_file, ws.cover_file, '') AS eff_cover,
			COALESCE(ws.source, '') AS source_name,
			COALESCE((
				SELECT cr.name
				FROM work_creators wc
				JOIN creators cr ON cr.id = wc.creator_id
				WHERE wc.work_uuid = w.uuid
				  AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
				ORDER BY cr.name COLLATE NOCASE ASC
				LIMIT 1
			), '') AS primary_creator,
			COALESCE((
				SELECT s.name
				FROM series_members sm
				JOIN series s ON s.uuid = sm.series_uuid
				WHERE sm.work_uuid = w.uuid
				LIMIT 1
			), '') AS series_name,
			CASE
				WHEN w.total IS NOT NULL THEN w.total
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN NULL
				ELSE ws.total
			END AS eff_total,
			CASE
				WHEN w.chapters IS NOT NULL THEN w.chapters
				WHEN ws.chapters IS NOT NULL THEN ws.chapters
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN ws.total
				ELSE NULL
			END AS eff_chapters,
			COALESCE(w.unit, ws.unit, '') AS eff_unit,
			w.progress,
			(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0) AS parts_total,
			(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0 AND p.done = 1) AS parts_done,
			w.created_at,
			w.updated_at
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
	`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY w.updated_at DESC, eff_title COLLATE NOCASE ASC"

	rows, err := s.sqlDB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("không thể đọc danh sách tác phẩm: %w", err)
	}
	defer rows.Close()

	return scanWorkSummaries(rows)
}

func scanWorkSummaries(rows *sql.Rows) ([]WorkSummary, error) {
	list := []WorkSummary{}
	for rows.Next() {
		var item WorkSummary
		var year sql.NullInt64
		var total sql.NullInt64
		var chapters sql.NullInt64
		if err := rows.Scan(
			&item.UUID,
			&item.Category,
			&item.Status,
			&item.Title,
			&year,
			&item.CoverFile,
			&item.Source,
			&item.Creator,
			&item.SeriesName,
			&total,
			&chapters,
			&item.Unit,
			&item.Progress,
			&item.PartsTotal,
			&item.PartsDone,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("lỗi đọc dòng tác phẩm: %w", err)
		}
		if year.Valid {
			y := int(year.Int64)
			item.Year = &y
		}
		if total.Valid {
			t := int(total.Int64)
			item.Total = &t
		}
		if chapters.Valid {
			ch := int(chapters.Int64)
			item.Chapters = &ch
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lỗi duyệt danh sách tác phẩm: %w", err)
	}
	return list, nil
}

// GetWorkDetail đọc toàn bộ thông tin chi tiết của một tác phẩm theo UUID.
func (s *Store) GetWorkDetail(workUUID string) (WorkDetail, error) {
	var d WorkDetail
	var year sql.NullInt64
	var total sql.NullInt64
	var chapters sql.NullInt64
	var tagsLocked int
	var creatorsLocked int

	err := s.sqlDB.QueryRow(`
		SELECT
			w.uuid,
			w.category,
			w.status,
			COALESCE(w.title, ws.title, '') AS eff_title,
			COALESCE(w.year, ws.year) AS eff_year,
			COALESCE(w.description, ws.description, '') AS eff_desc,
			COALESCE(w.cover_file, ws.cover_file, '') AS eff_cover,
			CASE
				WHEN w.total IS NOT NULL THEN w.total
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN NULL
				ELSE ws.total
			END AS eff_total,
			CASE
				WHEN w.chapters IS NOT NULL THEN w.chapters
				WHEN ws.chapters IS NOT NULL THEN ws.chapters
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN ws.total
				ELSE NULL
			END AS eff_chapters,
			COALESCE(w.unit, ws.unit, '') AS eff_unit,
			COALESCE(w.release_status, ws.release_status, '') AS eff_release_status,
			w.progress,
			w.notes,
			w.tags_locked,
			w.creators_locked,
			COALESCE(ws.source, '') AS source_name,
			COALESCE(ws.source_id, '') AS source_id,
			COALESCE(ws.site_url, '') AS site_url,
			COALESCE(ws.synced_at, '') AS synced_at,
			w.created_at,
			w.updated_at
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(
		&d.UUID,
		&d.Category,
		&d.Status,
		&d.Title,
		&year,
		&d.Description,
		&d.CoverFile,
		&total,
		&chapters,
		&d.Unit,
		&d.ReleaseStatus,
		&d.Progress,
		&d.Notes,
		&tagsLocked,
		&creatorsLocked,
		&d.Source,
		&d.SourceID,
		&d.SiteURL,
		&d.SyncedAt,
		&d.CreatedAt,
		&d.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return WorkDetail{}, fmt.Errorf("không tìm thấy tác phẩm")
		}
		return WorkDetail{}, fmt.Errorf("không thể đọc chi tiết tác phẩm: %w", err)
	}
	if year.Valid {
		y := int(year.Int64)
		d.Year = &y
	}
	if total.Valid {
		t := int(total.Int64)
		d.Total = &t
	}
	if chapters.Valid {
		ch := int(chapters.Int64)
		d.Chapters = &ch
	}
	if d.Category == "game" {
		d.ReleaseStatus = ""
	}

	// Đọc danh sách tên phụ.
	d.Aliases = []AliasItem{}
	aliasRows, err := s.sqlDB.Query(`
		SELECT name, origin FROM aliases
		WHERE work_uuid = ?
		ORDER BY CASE origin WHEN 'user' THEN 0 ELSE 1 END, name COLLATE NOCASE ASC
	`, workUUID)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể đọc tên phụ: %w", err)
	}
	defer aliasRows.Close()
	for aliasRows.Next() {
		var a AliasItem
		if err := aliasRows.Scan(&a.Name, &a.Origin); err != nil {
			return WorkDetail{}, err
		}
		d.Aliases = append(d.Aliases, a)
	}
	if err := aliasRows.Err(); err != nil {
		return WorkDetail{}, err
	}
	_ = aliasRows.Close()

	// Đọc danh sách Thể loại / Tag hiệu lực từ nguồn (origin='source' khi mở khóa,
	// hoặc origin='locked_source' khi người dùng chọn giữ tag nguồn cũ lúc đổi nguồn)
	// và tách riêng Tag tự thêm của người dùng (origin='user').
	d.Tags = []string{}
	if d.Source != "" {
		tagOrigin := "source"
		if tagsLocked == 1 {
			tagOrigin = "locked_source"
		}
		tagRows, err := s.sqlDB.Query(`
			SELECT t.name
			FROM work_tags wt
			JOIN tags t ON t.id = wt.tag_id
			WHERE wt.work_uuid = ? AND wt.origin = ?
			ORDER BY t.name COLLATE NOCASE ASC
		`, workUUID, tagOrigin)
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể đọc thể loại/tag: %w", err)
		}
		defer tagRows.Close()
		for tagRows.Next() {
			var name string
			if err := tagRows.Scan(&name); err != nil {
				return WorkDetail{}, err
			}
			d.Tags = append(d.Tags, name)
		}
		if err := tagRows.Err(); err != nil {
			return WorkDetail{}, err
		}
		_ = tagRows.Close()
	}

	d.UserTags = []string{}
	userTagRows, err := s.sqlDB.Query(`
		SELECT t.name
		FROM work_tags wt
		JOIN tags t ON t.id = wt.tag_id
		WHERE wt.work_uuid = ? AND wt.origin = 'user'
		ORDER BY t.name COLLATE NOCASE ASC
	`, workUUID)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể đọc tag tự thêm: %w", err)
	}
	defer userTagRows.Close()
	for userTagRows.Next() {
		var name string
		if err := userTagRows.Scan(&name); err != nil {
			return WorkDetail{}, err
		}
		d.UserTags = append(d.UserTags, name)
	}
	if err := userTagRows.Err(); err != nil {
		return WorkDetail{}, err
	}
	_ = userTagRows.Close()

	// Đọc danh sách Hãng phát triển / Studio / Tác giả đang có hiệu lực.
	creatorOrigin := "user"
	if d.Source != "" && creatorsLocked == 0 {
		creatorOrigin = "source"
	}
	d.Creators = []string{}
	creatorRows, err := s.sqlDB.Query(`
		SELECT cr.name
		FROM work_creators wc
		JOIN creators cr ON cr.id = wc.creator_id
		WHERE wc.work_uuid = ? AND wc.origin = ?
		ORDER BY cr.name COLLATE NOCASE ASC
	`, workUUID, creatorOrigin)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể đọc tác giả/studio: %w", err)
	}
	defer creatorRows.Close()
	for creatorRows.Next() {
		var name string
		if err := creatorRows.Scan(&name); err != nil {
			return WorkDetail{}, err
		}
		d.Creators = append(d.Creators, name)
	}
	if err := creatorRows.Err(); err != nil {
		return WorkDetail{}, err
	}
	_ = creatorRows.Close()

	// Tìm các tác phẩm khác trong thư viện có chung ít nhất 1 tác giả/studio/hãng phát triển.
	d.SameCreatorWorks = []WorkSummary{}
	if len(d.Creators) > 0 {
		sameRows, err := s.sqlDB.Query(`
			SELECT DISTINCT
				w.uuid,
				w.category,
				w.status,
				COALESCE(w.title, ws.title, '') AS eff_title,
				COALESCE(w.year, ws.year) AS eff_year,
				COALESCE(w.cover_file, ws.cover_file, '') AS eff_cover,
				COALESCE(ws.source, '') AS source_name,
				COALESCE((
					SELECT cr.name
					FROM work_creators wc2
					JOIN creators cr ON cr.id = wc2.creator_id
					WHERE wc2.work_uuid = w.uuid
					  AND wc2.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
					ORDER BY cr.name COLLATE NOCASE ASC
					LIMIT 1
				), '') AS primary_creator,
				COALESCE((
					SELECT s.name
					FROM series_members sm
					JOIN series s ON s.uuid = sm.series_uuid
					WHERE sm.work_uuid = w.uuid
					LIMIT 1
				), '') AS series_name,
				CASE
					WHEN w.total IS NOT NULL THEN w.total
					WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN NULL
					ELSE ws.total
				END AS eff_total,
				CASE
					WHEN w.chapters IS NOT NULL THEN w.chapters
					WHEN ws.chapters IS NOT NULL THEN ws.chapters
					WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN ws.total
					ELSE NULL
				END AS eff_chapters,
				COALESCE(w.unit, ws.unit, '') AS eff_unit,
				w.progress,
				(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0) AS parts_total,
				(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0 AND p.done = 1) AS parts_done,
				w.created_at,
				w.updated_at
			FROM works w
			LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
			JOIN work_creators wc ON wc.work_uuid = w.uuid
				AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
			WHERE w.uuid != ?
			  AND wc.creator_id IN (
				SELECT creator_id FROM work_creators
				WHERE work_uuid = ? AND origin = ?
			  )
			ORDER BY COALESCE(w.year, ws.year) DESC, eff_title COLLATE NOCASE ASC
		`, workUUID, workUUID, creatorOrigin)
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể tìm tác phẩm cùng tác giả: %w", err)
		}
		sameList, err := scanWorkSummaries(sameRows)
		sameRows.Close()
		if err != nil {
			return WorkDetail{}, err
		}
		d.SameCreatorWorks = sameList
	}

	// Đọc danh sách hệ máy (Game).
	d.Platforms = []PlatformItem{}
	platRows, err := s.sqlDB.Query(`
		SELECT name, from_source, played FROM work_platforms
		WHERE work_uuid = ?
		ORDER BY played DESC, name COLLATE NOCASE ASC
	`, workUUID)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể đọc hệ máy: %w", err)
	}
	defer platRows.Close()
	for platRows.Next() {
		var p PlatformItem
		var fromSrc, played int
		if err := platRows.Scan(&p.Name, &fromSrc, &played); err != nil {
			return WorkDetail{}, err
		}
		p.FromSource = fromSrc == 1
		p.Played = played == 1
		d.Platforms = append(d.Platforms, p)
	}
	if err := platRows.Err(); err != nil {
		return WorkDetail{}, err
	}
	_ = platRows.Close()

	// Đọc danh sách Vol / DLC checklist đang hiển thị.
	parts, err := s.listVisibleParts(workUUID)
	if err != nil {
		return WorkDetail{}, err
	}
	d.Parts = parts

	// Đọc nhóm Series hiện tại và gợi ý nối từ relations của API.
	seriesDetail, err := s.getWorkSeriesDetail(workUUID)
	if err != nil {
		return WorkDetail{}, err
	}
	d.Series = seriesDetail
	currentSeriesUUID := ""
	if seriesDetail != nil {
		currentSeriesUUID = seriesDetail.UUID
	}
	suggestions, err := s.getSeriesSuggestions(workUUID, currentSeriesUUID)
	if err != nil {
		return WorkDetail{}, err
	}
	d.SeriesSuggestions = suggestions

	// Đọc danh sách link cá nhân.
	links, err := s.listWorkLinks(workUUID)
	if err != nil {
		return WorkDetail{}, err
	}
	d.Links = links

	// Đọc danh sách các trường đang bị khóa (chỉ có ý nghĩa khi tác phẩm đã gắn nguồn).
	if d.Source != "" {
		locked, err := s.listLockedFields(workUUID, d.Category)
		if err != nil {
			return WorkDetail{}, err
		}
		d.LockedFields = locked
	} else {
		d.LockedFields = []LockedFieldInfo{}
	}

	return d, nil
}

// GetCounts đếm số tác phẩm theo từng mục (cho Sidebar) và theo từng trạng thái trong mục đang chọn.
func (s *Store) GetCounts(activeCategory string) (CountsSummary, error) {
	out := CountsSummary{
		ByCategory: map[string]int{
			"game":  0,
			"anime": 0,
			"manga": 0,
			"novel": 0,
		},
		ByStatus: map[string]int{
			"active":    0,
			"completed": 0,
			"planned":   0,
			"dropped":   0,
		},
	}

	catRows, err := s.sqlDB.Query(`SELECT category, COUNT(*) FROM works GROUP BY category`)
	if err != nil {
		return out, fmt.Errorf("không thể đếm số lượng theo mục: %w", err)
	}
	defer catRows.Close()
	for catRows.Next() {
		var cat string
		var cnt int
		if err := catRows.Scan(&cat, &cnt); err != nil {
			return out, err
		}
		out.ByCategory[cat] = cnt
		out.Total += cnt
	}
	if err := catRows.Err(); err != nil {
		return out, err
	}
	_ = catRows.Close()

	var statusRows *sql.Rows
	if activeCategory != "" && activeCategory != "all" {
		if !validCategories[activeCategory] {
			return out, fmt.Errorf("mục không hợp lệ: %q", activeCategory)
		}
		statusRows, err = s.sqlDB.Query(
			`SELECT status, COUNT(*) FROM works WHERE category = ? GROUP BY status`,
			activeCategory,
		)
	} else {
		statusRows, err = s.sqlDB.Query(`SELECT status, COUNT(*) FROM works GROUP BY status`)
	}
	if err != nil {
		return out, fmt.Errorf("không thể đếm số lượng theo trạng thái: %w", err)
	}
	defer statusRows.Close()
	for statusRows.Next() {
		var st string
		var cnt int
		if err := statusRows.Scan(&st, &cnt); err != nil {
			return out, err
		}
		out.ByStatus[st] = cnt
		out.StatusAll += cnt
	}
	if err := statusRows.Err(); err != nil {
		return out, err
	}
	_ = statusRows.Close()

	return out, nil
}

// FindWorksByNormalizedTitle kiểm tra có tác phẩm trùng tên (bỏ dấu, không phân biệt hoa thường)
// trong cùng một mục hay không để hiện cảnh báo nhẹ (vẫn cho thêm).
func (s *Store) FindWorksByNormalizedTitle(category, title string) ([]WorkSummary, error) {
	norm := NormalizeSearch(title)
	if norm == "" || !validCategories[category] {
		return []WorkSummary{}, nil
	}

	rows, err := s.sqlDB.Query(`
		SELECT DISTINCT
			w.uuid,
			w.category,
			w.status,
			COALESCE(w.title, ws.title, '') AS eff_title,
			COALESCE(w.year, ws.year) AS eff_year,
			COALESCE(w.cover_file, ws.cover_file, '') AS eff_cover,
			COALESCE(ws.source, '') AS source_name,
			COALESCE((
				SELECT cr.name
				FROM work_creators wc
				JOIN creators cr ON cr.id = wc.creator_id
				WHERE wc.work_uuid = w.uuid
				  AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
				ORDER BY cr.name COLLATE NOCASE ASC
				LIMIT 1
			), '') AS primary_creator,
			COALESCE((
				SELECT s.name
				FROM series_members sm
				JOIN series s ON s.uuid = sm.series_uuid
				WHERE sm.work_uuid = w.uuid
				LIMIT 1
			), '') AS series_name,
			CASE
				WHEN w.total IS NOT NULL THEN w.total
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN NULL
				ELSE ws.total
			END AS eff_total,
			CASE
				WHEN w.chapters IS NOT NULL THEN w.chapters
				WHEN ws.chapters IS NOT NULL THEN ws.chapters
				WHEN w.category IN ('manga','novel') AND COALESCE(ws.unit, '') = 'chapter' THEN ws.total
				ELSE NULL
			END AS eff_chapters,
			COALESCE(w.unit, ws.unit, '') AS eff_unit,
			w.progress,
			(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0) AS parts_total,
			(SELECT COUNT(*) FROM parts p WHERE p.work_uuid = w.uuid AND p.hidden = 0 AND p.done = 1) AS parts_done,
			w.created_at,
			w.updated_at
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		LEFT JOIN aliases a ON a.work_uuid = w.uuid
		WHERE w.category = ?
		  AND (COALESCE(w.title_search, ws.title_search) = ? OR a.search = ?)
		ORDER BY w.updated_at DESC
		LIMIT 5
	`, category, norm, norm)
	if err != nil {
		return nil, fmt.Errorf("không thể kiểm tra trùng tên: %w", err)
	}
	defer rows.Close()

	return scanWorkSummaries(rows)
}
