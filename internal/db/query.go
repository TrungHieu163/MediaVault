package db

import (
	"fmt"
	"strings"
)

// ListWorksFilter chứa toàn bộ tiêu chí tìm kiếm, lọc và sắp xếp thư viện.
type ListWorksFilter struct {
	Category        string   `json:"category"`        // "all" | "game" | "anime" | "manga" | "novel"
	Status          string   `json:"status"`          // "all" | "active" | "completed" | "planned" | "dropped"
	Query           string   `json:"query"`           // tên chính, tên Nhật, tên phụ (có dấu hoặc không dấu)
	Source          string   `json:"source"`          // "" | "anilist" | "rawg" | "manual"
	ManualOnly      bool     `json:"manualOnly"`      // chỉ hiện tác phẩm chưa gắn nguồn
	HasLockedFields bool     `json:"hasLockedFields"` // chỉ hiện tác phẩm có nguồn và có ít nhất 1 trường bị sửa đè (khóa)
	MissingCover    bool     `json:"missingCover"`    // chỉ hiện tác phẩm chưa có ảnh bìa
	ReleaseStatus   string   `json:"releaseStatus"`   // "" | "releasing" | "finished" | "upcoming" | "hiatus" | "cancelled"
	Year            *int     `json:"year"`
	Platform        string   `json:"platform"` // hệ máy đã tick chơi (played = 1)
	SeriesUUID      string   `json:"seriesUuid"`
	Creator         string   `json:"creator"`
	Tags            []string `json:"tags"`   // chọn nhiều tag (khớp TẤT CẢ tag đã chọn)
	SortBy          string   `json:"sortBy"` // "updated_desc" | "created_desc" | "title_asc"
}

// SeriesOption là mục chọn gọn cho dropdown lọc theo Series.
type SeriesOption struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// FilterOptions cung cấp danh sách giá trị lọc thực tế đang có trong thư viện.
type FilterOptions struct {
	Years     []int          `json:"years"`
	Platforms []string       `json:"platforms"`
	Series    []SeriesOption `json:"series"`
	Creators  []string       `json:"creators"`
	Tags      []string       `json:"tags"`
	UserTags  []string       `json:"userTags"`
}

// WorkPageResult chứa một trang dữ liệu phân trang trực tiếp bằng SQLite (LIMIT / OFFSET).
type WorkPageResult struct {
	Items      []WorkSummary `json:"items"`
	Total      int           `json:"total"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
}

// QueryWorks tìm kiếm, lọc và sắp xếp danh sách tác phẩm theo toàn bộ tiêu chí trong ListWorksFilter.
func (s *Store) QueryWorks(f ListWorksFilter) ([]WorkSummary, error) {
	whereSQL, args, orderBy, err := buildWorksWhereAndOrder(f)
	if err != nil {
		return nil, err
	}

	query := workSummarySelectBase + whereSQL + " ORDER BY " + orderBy
	rows, err := s.sqlDB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("không thể tìm kiếm và lọc danh sách tác phẩm: %w", err)
	}
	defer rows.Close()

	return scanWorkSummaries(rows)
}

// QueryWorksPage truy vấn phân trang trực tiếp từ SQLite (LIMIT / OFFSET) để chạy nhanh kể cả khi thư viện rất lớn.
func (s *Store) QueryWorksPage(f ListWorksFilter, page, pageSize int) (WorkPageResult, error) {
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	if page < 1 {
		page = 1
	}

	whereSQL, args, orderBy, err := buildWorksWhereAndOrder(f)
	if err != nil {
		return WorkPageResult{}, err
	}

	var total int
	countSQL := `
		SELECT COUNT(*)
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
	` + whereSQL
	if err := s.sqlDB.QueryRow(countSQL, args...).Scan(&total); err != nil {
		return WorkPageResult{}, fmt.Errorf("không thể đếm danh sách tác phẩm: %w", err)
	}

	totalPages := 1
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * pageSize

	pageArgs := make([]any, 0, len(args)+2)
	pageArgs = append(pageArgs, args...)
	pageArgs = append(pageArgs, pageSize, offset)

	query := workSummarySelectBase + whereSQL + " ORDER BY " + orderBy + " LIMIT ? OFFSET ?"
	rows, err := s.sqlDB.Query(query, pageArgs...)
	if err != nil {
		return WorkPageResult{}, fmt.Errorf("không thể đọc trang danh sách tác phẩm: %w", err)
	}
	defer rows.Close()

	items, err := scanWorkSummaries(rows)
	if err != nil {
		return WorkPageResult{}, err
	}
	return WorkPageResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

const workSummarySelectBase = `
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

func buildWorksWhereAndOrder(f ListWorksFilter) (string, []any, string, error) {
	where := []string{}
	args := []any{}

	if f.Category != "" && f.Category != "all" {
		if !validCategories[f.Category] {
			return "", nil, "", fmt.Errorf("mục lọc không hợp lệ: %q", f.Category)
		}
		where = append(where, "w.category = ?")
		args = append(args, f.Category)
	}

	if f.Status != "" && f.Status != "all" {
		if !validStatuses[f.Status] {
			return "", nil, "", fmt.Errorf("trạng thái lọc không hợp lệ: %q", f.Status)
		}
		where = append(where, "w.status = ?")
		args = append(args, f.Status)
	}

	// Tìm kiếm theo tên chính, tên gốc tiếng Nhật, tên phụ và Studio / Tác giả (kể cả gõ không dấu).
	if rawQ := strings.TrimSpace(f.Query); rawQ != "" {
		normQ := NormalizeSearch(rawQ)
		lowerQ := strings.ToLower(rawQ)
		likeNorm := "%" + escapeLike(normQ) + "%"
		likeRaw := "%" + escapeLike(lowerQ) + "%"
		where = append(where, `(
			COALESCE(w.title_search, ws.title_search, '') LIKE ? ESCAPE '\'
			OR LOWER(COALESCE(w.title, ws.title, '')) LIKE ? ESCAPE '\'
			OR EXISTS (
				SELECT 1 FROM aliases a
				WHERE a.work_uuid = w.uuid
				  AND (a.search LIKE ? ESCAPE '\' OR LOWER(a.name) LIKE ? ESCAPE '\')
			)
			OR EXISTS (
				SELECT 1
				FROM work_creators wc
				JOIN creators cr ON cr.id = wc.creator_id
				WHERE wc.work_uuid = w.uuid
				  AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
				  AND (cr.search LIKE ? ESCAPE '\' OR LOWER(cr.name) LIKE ? ESCAPE '\')
			)
		)`)
		args = append(args, likeNorm, likeRaw, likeNorm, likeRaw, likeNorm, likeRaw)
	}

	// Lọc theo nguồn hoặc chỉ nhập tay.
	if f.ManualOnly || f.Source == "manual" {
		where = append(where, "ws.work_uuid IS NULL")
	} else if src := strings.TrimSpace(f.Source); src != "" && src != "all" {
		where = append(where, "ws.source = ?")
		args = append(args, src)
	}

	// Lọc tác phẩm có nguồn và có ít nhất 1 trường bị người dùng sửa đè (đã khóa).
	if f.HasLockedFields {
		where = append(where, `(
			ws.work_uuid IS NOT NULL AND (
				w.title IS NOT NULL
				OR w.year IS NOT NULL
				OR w.description IS NOT NULL
				OR w.cover_file IS NOT NULL
				OR w.total IS NOT NULL
				OR w.chapters IS NOT NULL
				OR w.release_status IS NOT NULL
				OR w.tags_locked = 1
				OR w.creators_locked = 1
			)
		)`)
	}

	if f.MissingCover {
		where = append(where, `COALESCE(w.cover_file, ws.cover_file, '') = ''`)
	}

	if rs := strings.TrimSpace(f.ReleaseStatus); rs != "" && rs != "all" {
		if !validReleaseStatuses[rs] {
			return "", nil, "", fmt.Errorf("tình trạng phát hành không hợp lệ: %q", f.ReleaseStatus)
		}
		where = append(where, "w.category != 'game' AND COALESCE(w.release_status, ws.release_status, '') = ?")
		args = append(args, rs)
	}

	if f.Year != nil && *f.Year > 0 {
		where = append(where, "COALESCE(w.year, ws.year) = ?")
		args = append(args, *f.Year)
	}

	if plat := strings.TrimSpace(f.Platform); plat != "" {
		where = append(where, `EXISTS (
			SELECT 1 FROM work_platforms wp
			WHERE wp.work_uuid = w.uuid
			  AND wp.played = 1
			  AND wp.name = ? COLLATE NOCASE
		)`)
		args = append(args, plat)
	}

	if ser := strings.TrimSpace(f.SeriesUUID); ser != "" {
		where = append(where, `EXISTS (
			SELECT 1 FROM series_members sm
			WHERE sm.work_uuid = w.uuid AND sm.series_uuid = ?
		)`)
		args = append(args, ser)
	}

	if c := strings.TrimSpace(f.Creator); c != "" {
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

	// Lọc theo nhiều Thể loại/Tag (AND: tác phẩm phải có đủ tất cả tag đã chọn).
	seenTags := map[string]bool{}
	for _, rawTag := range f.Tags {
		tName := strings.TrimSpace(rawTag)
		if tName == "" {
			continue
		}
		key := strings.ToLower(tName)
		if seenTags[key] {
			continue
		}
		seenTags[key] = true
		where = append(where, `EXISTS (
			SELECT 1
			FROM work_tags wt
			JOIN tags tg ON tg.id = wt.tag_id
			WHERE wt.work_uuid = w.uuid
			  AND (
				wt.origin = 'user'
				OR (wt.origin = 'source' AND w.tags_locked = 0 AND ws.work_uuid IS NOT NULL)
				OR (wt.origin = 'locked_source' AND w.tags_locked = 1 AND ws.work_uuid IS NOT NULL)
			  )
			  AND tg.name = ? COLLATE NOCASE
		)`)
		args = append(args, tName)
	}

	orderBy := "w.updated_at DESC, eff_title COLLATE NOCASE ASC"
	switch f.SortBy {
	case "created_desc":
		orderBy = "w.created_at DESC, eff_title COLLATE NOCASE ASC"
	case "title_asc":
		orderBy = "COALESCE(w.title_search, ws.title_search, '') ASC, eff_title COLLATE NOCASE ASC"
	case "category_asc":
		orderBy = `CASE w.category
			WHEN 'game' THEN 0
			WHEN 'anime' THEN 1
			WHEN 'manga' THEN 2
			WHEN 'novel' THEN 3
			ELSE 4
		END ASC, COALESCE(w.title_search, ws.title_search, '') ASC, eff_title COLLATE NOCASE ASC`
	case "year_desc":
		orderBy = `CASE WHEN COALESCE(w.year, ws.year) IS NULL THEN 1 ELSE 0 END ASC,
			COALESCE(w.year, ws.year) DESC,
			COALESCE(w.title_search, ws.title_search, '') ASC,
			eff_title COLLATE NOCASE ASC`
	case "year_asc":
		orderBy = `CASE WHEN COALESCE(w.year, ws.year) IS NULL THEN 1 ELSE 0 END ASC,
			COALESCE(w.year, ws.year) ASC,
			COALESCE(w.title_search, ws.title_search, '') ASC,
			eff_title COLLATE NOCASE ASC`
	case "", "updated_desc":
		orderBy = "w.updated_at DESC, eff_title COLLATE NOCASE ASC"
	default:
		return "", nil, "", fmt.Errorf("kiểu sắp xếp không hợp lệ: %q", f.SortBy)
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	return whereSQL, args, orderBy, nil
}

// GetFilterOptions tổng hợp các giá trị lọc (Năm, Hệ máy đã chơi, Series, Studio/Tác giả, Thể loại/Tag)
// hiện đang có trong thư viện để hiển thị ở bảng Bộ lọc.
func (s *Store) GetFilterOptions() (FilterOptions, error) {
	out := FilterOptions{
		Years:     []int{},
		Platforms: []string{},
		Series:    []SeriesOption{},
		Creators:  []string{},
		Tags:      []string{},
		UserTags:  []string{},
	}

	// 1. Năm phát hành (giảm dần).
	yRows, err := s.sqlDB.Query(`
		SELECT DISTINCT COALESCE(w.year, ws.year) AS y
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE COALESCE(w.year, ws.year) IS NOT NULL
		ORDER BY y DESC
	`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách năm: %w", err)
	}
	defer yRows.Close()
	for yRows.Next() {
		var y int
		if err := yRows.Scan(&y); err != nil {
			return out, fmt.Errorf("lỗi đọc năm: %w", err)
		}
		out.Years = append(out.Years, y)
	}
	if err := yRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách năm: %w", err)
	}
	_ = yRows.Close()

	// 2. Hệ máy đã chơi (played = 1).
	pRows, err := s.sqlDB.Query(`
		SELECT DISTINCT name FROM work_platforms
		WHERE played = 1
		ORDER BY name COLLATE NOCASE ASC
	`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách hệ máy: %w", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var name string
		if err := pRows.Scan(&name); err != nil {
			return out, fmt.Errorf("lỗi đọc hệ máy: %w", err)
		}
		out.Platforms = append(out.Platforms, name)
	}
	if err := pRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách hệ máy: %w", err)
	}
	_ = pRows.Close()

	// 3. Nhóm Series.
	sRows, err := s.sqlDB.Query(`SELECT uuid, name FROM series ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách Series: %w", err)
	}
	defer sRows.Close()
	for sRows.Next() {
		var item SeriesOption
		if err := sRows.Scan(&item.UUID, &item.Name); err != nil {
			return out, fmt.Errorf("lỗi đọc Series: %w", err)
		}
		out.Series = append(out.Series, item)
	}
	if err := sRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách Series: %w", err)
	}
	_ = sRows.Close()

	// 4. Studio / Tác giả đang gắn trên tác phẩm.
	cRows, err := s.sqlDB.Query(`
		SELECT DISTINCT cr.name
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		JOIN work_creators wc ON wc.work_uuid = w.uuid
			AND wc.origin = CASE WHEN w.creators_locked = 1 OR ws.work_uuid IS NULL THEN 'user' ELSE 'source' END
		JOIN creators cr ON cr.id = wc.creator_id
		ORDER BY cr.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách Studio/Tác giả: %w", err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var name string
		if err := cRows.Scan(&name); err != nil {
			return out, fmt.Errorf("lỗi đọc Studio/Tác giả: %w", err)
		}
		out.Creators = append(out.Creators, name)
	}
	if err := cRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách Studio/Tác giả: %w", err)
	}
	_ = cRows.Close()

	// 5. Thể loại / Tag đang có hiệu lực trên ít nhất 1 tác phẩm (cả tag nguồn và tag tự thêm).
	tRows, err := s.sqlDB.Query(`
		SELECT DISTINCT tg.name
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		JOIN work_tags wt ON wt.work_uuid = w.uuid
			AND (
				wt.origin = 'user'
				OR (wt.origin = 'source' AND w.tags_locked = 0 AND ws.work_uuid IS NOT NULL)
				OR (wt.origin = 'locked_source' AND w.tags_locked = 1 AND ws.work_uuid IS NOT NULL)
			)
		JOIN tags tg ON tg.id = wt.tag_id
		ORDER BY tg.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách tag: %w", err)
	}
	defer tRows.Close()
	for tRows.Next() {
		var name string
		if err := tRows.Scan(&name); err != nil {
			return out, fmt.Errorf("lỗi đọc tag: %w", err)
		}
		out.Tags = append(out.Tags, name)
	}
	if err := tRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách tag: %w", err)
	}
	_ = tRows.Close()

	// 6. Tag tự thêm của người dùng (origin='user') để ưu tiên gợi ý tick nhanh.
	utRows, err := s.sqlDB.Query(`
		SELECT DISTINCT tg.name
		FROM work_tags wt
		JOIN tags tg ON tg.id = wt.tag_id
		WHERE wt.origin = 'user'
		ORDER BY tg.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return out, fmt.Errorf("không đọc được danh sách tag tự thêm: %w", err)
	}
	defer utRows.Close()
	for utRows.Next() {
		var name string
		if err := utRows.Scan(&name); err != nil {
			return out, fmt.Errorf("lỗi đọc tag tự thêm: %w", err)
		}
		out.UserTags = append(out.UserTags, name)
	}
	if err := utRows.Err(); err != nil {
		return out, fmt.Errorf("lỗi duyệt danh sách tag tự thêm: %w", err)
	}
	_ = utRows.Close()

	return out, nil
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
