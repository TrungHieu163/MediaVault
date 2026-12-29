package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SourceRelationInput là một quan hệ từ nguồn ngoài để lưu vào bảng source_relations.
type SourceRelationInput struct {
	Source           string
	TargetSourceType string
	TargetSourceID   string
	Relation         string
}

// SourcePartInput là một phần con (DLC / bản mở rộng hoặc tập Vol) từ nguồn.
type SourcePartInput struct {
	SourcePartID string
	Label        string
	Tooltip      string
}

// CreateFromSourceInput là dữ liệu chuẩn hóa để tạo tác phẩm mới từ nguồn (AniList, RAWG, ...).
type CreateFromSourceInput struct {
	UUID            string
	Category        string
	Status          string
	Source          string
	SourceType      string
	SourceID        string
	Title           string
	Year            *int
	Description     string
	CoverFile       string // file đã tải về data/covers/
	CoverURL        string
	SiteURL         string
	Total           *int
	Chapters        *int
	Unit            string
	ReleaseStatus   string
	Aliases         []string
	Tags            []string
	Creators        []string
	Platforms       []string // hệ máy phát hành từ nguồn (Game)
	PlayedPlatforms []string // hệ máy người dùng đã tick khi thêm (Game)
	Parts           []SourcePartInput
	Relations       []SourceRelationInput
	RawJSON         string
}

// CreateWorkFromSource thêm tác phẩm từ nguồn ngoài, tách hoàn toàn dữ liệu gốc (work_sources)
// khỏi phần sửa tay (works để NULL các trường có thể khóa) và chặn trùng theo (nguồn + loại + ID).
func (s *Store) CreateWorkFromSource(in CreateFromSourceInput) (WorkDetail, error) {
	if !validCategories[in.Category] {
		return WorkDetail{}, fmt.Errorf("mục không hợp lệ: %q", in.Category)
	}
	if !validStatuses[in.Status] {
		return WorkDetail{}, fmt.Errorf("trạng thái không hợp lệ: %q", in.Status)
	}
	sourceName := strings.TrimSpace(in.Source)
	sourceID := strings.TrimSpace(in.SourceID)
	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = in.Category
	}
	if sourceName == "" || sourceID == "" {
		return WorkDetail{}, fmt.Errorf("thiếu thông tin nguồn hoặc ID nguồn")
	}

	// Chặn trùng tuyệt đối theo (nguồn + loại + ID).
	var existingUUID string
	err := s.sqlDB.QueryRow(`
		SELECT work_uuid FROM work_sources
		WHERE source = ? AND source_type = ? AND source_id = ?
	`, sourceName, sourceType, sourceID).Scan(&existingUUID)
	if err == nil {
		return WorkDetail{}, fmt.Errorf("tác phẩm này đã có trong thư viện (trùng nguồn %s #%s)", sourceName, sourceID)
	}
	if err != sql.ErrNoRows {
		return WorkDetail{}, fmt.Errorf("không thể kiểm tra trùng nguồn: %w", err)
	}

	id := strings.TrimSpace(in.UUID)
	if id == "" {
		id = uuid.NewString()
	}

	now := time.Now().UTC().Format(time.RFC3339)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Không rõ tên"
	}
	titleSearch := NormalizeSearch(title)

	var yearVal, totalVal, chaptersVal, unitVal, releaseStatusVal, coverFileVal any
	if in.Year != nil {
		yearVal = *in.Year
	}
	if in.Total != nil && *in.Total > 0 {
		totalVal = *in.Total
	}
	if in.Chapters != nil && *in.Chapters > 0 {
		chaptersVal = *in.Chapters
	}
	if strings.TrimSpace(in.Unit) != "" {
		unitVal = strings.TrimSpace(in.Unit)
	}
	if in.Category != "game" {
		if rs, err := NormalizeReleaseStatus(in.ReleaseStatus); err == nil && rs != "" {
			releaseStatusVal = rs
		}
	}
	if strings.TrimSpace(in.CoverFile) != "" {
		coverFileVal = strings.TrimSpace(in.CoverFile)
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể bắt đầu giao dịch lưu từ nguồn: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Các trường có thể khóa trong works để NULL để tự đọc từ work_sources qua COALESCE.
	if _, err := tx.Exec(`
		INSERT INTO works (
			uuid, category, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?)
	`, id, in.Category, in.Status, now, now); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể tạo tác phẩm: %w", err)
	}

	if _, err := tx.Exec(`
		INSERT INTO work_sources (
			work_uuid, source, source_type, source_id,
			title, title_search, year, description,
			cover_file, cover_url, total, chapters, unit, release_status,
			site_url, raw_json, synced_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		id, sourceName, sourceType, sourceID,
		title, titleSearch, yearVal, strings.TrimSpace(in.Description),
		coverFileVal, strings.TrimSpace(in.CoverURL), totalVal, chaptersVal, unitVal, releaseStatusVal,
		strings.TrimSpace(in.SiteURL), in.RawJSON, now,
	); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể lưu dữ liệu gốc từ nguồn: %w", err)
	}

	// Tên phụ từ nguồn (origin='source').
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
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO aliases (work_uuid, name, search, origin)
			VALUES (?, ?, ?, 'source')
		`, id, alias, NormalizeSearch(alias)); err != nil {
			return WorkDetail{}, fmt.Errorf("không thể lưu tên phụ từ nguồn: %w", err)
		}
	}

	// Thể loại & Tag chính thức từ nguồn (origin='source').
	seenTags := map[string]bool{}
	for _, raw := range in.Tags {
		tagName := strings.TrimSpace(raw)
		if tagName == "" {
			continue
		}
		key := strings.ToLower(tagName)
		if seenTags[key] {
			continue
		}
		seenTags[key] = true

		tagID, err := upsertTagTx(tx, tagName)
		if err != nil {
			return WorkDetail{}, fmt.Errorf("không thể lưu tag %q: %w", tagName, err)
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin)
			VALUES (?, ?, 'source')
		`, id, tagID); err != nil {
			return WorkDetail{}, fmt.Errorf("không thể gắn tag %q: %w", tagName, err)
		}
	}

	// Studio / Tác giả từ nguồn (origin='source').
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
			return WorkDetail{}, fmt.Errorf("không thể lưu studio/tác giả %q: %w", name, err)
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin)
			VALUES (?, ?, 'source')
		`, id, creatorID); err != nil {
			return WorkDetail{}, fmt.Errorf("không thể gắn studio/tác giả %q: %w", name, err)
		}
	}

	// Hệ máy phát hành & hệ máy đã chơi (chỉ Game).
	if in.Category == "game" {
		playedSet := map[string]bool{}
		for _, p := range in.PlayedPlatforms {
			if k := strings.ToLower(strings.TrimSpace(p)); k != "" {
				playedSet[k] = true
			}
		}
		for _, raw := range in.Platforms {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			played := 0
			if playedSet[strings.ToLower(name)] {
				played = 1
			}
			if _, err := tx.Exec(`
				INSERT OR IGNORE INTO work_platforms (work_uuid, name, from_source, played)
				VALUES (?, ?, 1, ?)
			`, id, name, played); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể lưu hệ máy từ nguồn: %w", err)
			}
		}
		for _, raw := range in.PlayedPlatforms {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if _, err := tx.Exec(`
				INSERT INTO work_platforms (work_uuid, name, from_source, played)
				VALUES (?, ?, 0, 1)
				ON CONFLICT(work_uuid, name) DO UPDATE SET played = 1
			`, id, name); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể lưu hệ máy đã chơi: %w", err)
			}
		}
	}

	// Checklist Vol / DLC: ưu tiên danh sách Parts tường minh từ nguồn (vd tập RanobeDB hoặc DLC RAWG),
	// nếu nguồn chỉ cung cấp tổng số vol (vd AniList) thì tự sinh Vol 1..N.
	if len(in.Parts) > 0 {
		pos := 0
		for _, p := range in.Parts {
			label := strings.TrimSpace(p.Label)
			if label == "" {
				continue
			}
			pos++
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, ?, ?, 0, 0)
			`, uuid.NewString(), id, pos, label, strings.TrimSpace(p.Tooltip), strings.TrimSpace(p.SourcePartID)); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể lưu danh sách phần con: %w", err)
			}
		}
	} else if (in.Category == "manga" || in.Category == "novel") && in.Unit == "volume" && in.Total != nil && *in.Total > 0 {
		for i := 1; i <= *in.Total; i++ {
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, '', ?, 0, 0)
			`, uuid.NewString(), id, i, fmt.Sprintf("Vol %d", i), fmt.Sprintf("vol-%d", i)); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể tạo checklist Vol: %w", err)
			}
		}
	}

	// Quan hệ từ nguồn để gợi ý nối Series sau này.
	for _, rel := range in.Relations {
		if !validCategories[rel.TargetSourceType] || strings.TrimSpace(rel.TargetSourceID) == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO source_relations (work_uuid, source, target_source_type, target_source_id, relation)
			VALUES (?, ?, ?, ?, ?)
		`, id, sourceName, rel.TargetSourceType, strings.TrimSpace(rel.TargetSourceID), rel.Relation); err != nil {
			return WorkDetail{}, fmt.Errorf("không thể lưu quan hệ nguồn: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể hoàn tất lưu tác phẩm từ nguồn: %w", err)
	}
	return s.GetWorkDetail(id)
}

func upsertTagTx(tx *sql.Tx, name string) (int64, error) {
	if _, err := tx.Exec(`INSERT OR IGNORE INTO tags (name) VALUES (?)`, name); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, name).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// GetExistingSourceIDs trả về tập source_id đã có trong thư viện cho cặp (source, source_type).
func (s *Store) GetExistingSourceIDs(source, sourceType string, sourceIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(sourceIDs) == 0 {
		return out, nil
	}

	placeholders := make([]string, len(sourceIDs))
	args := make([]any, 0, len(sourceIDs)+2)
	args = append(args, source, sourceType)
	for i, id := range sourceIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	query := fmt.Sprintf(`
		SELECT source_id FROM work_sources
		WHERE source = ? AND source_type = ? AND source_id IN (%s)
	`, strings.Join(placeholders, ","))

	rows, err := s.sqlDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, err
		}
		out[sid] = true
	}
	return out, rows.Err()
}

// GetExistingSourceKeys trả về tập khóa "source_type:source_id" của toàn bộ tác phẩm đã có trong thư viện từ nguồn này.
func (s *Store) GetExistingSourceKeys(source string) (map[string]bool, error) {
	out := map[string]bool{}
	src := strings.TrimSpace(source)
	if src == "" {
		return out, nil
	}
	rows, err := s.sqlDB.Query(`
		SELECT source_type, source_id FROM work_sources
		WHERE source = ?
	`, src)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st, sid string
		if err := rows.Scan(&st, &sid); err != nil {
			return nil, err
		}
		if st != "" && sid != "" {
			out[st+":"+sid] = true
		}
	}
	return out, rows.Err()
}

// GetAniListNovelMap trả về bản đồ anilist_id -> tiêu đề hiển thị của toàn bộ Novel từ AniList đang có trong thư viện.
// Dùng để cảnh báo trùng khi tìm kiếm trên RanobeDB (dựa vào trường anilist_id của RanobeDB).
func (s *Store) GetAniListNovelMap() (map[string]string, error) {
	rows, err := s.sqlDB.Query(`
		SELECT ws.source_id, COALESCE(w.title, ws.title, '')
		FROM work_sources ws
		JOIN works w ON w.uuid = ws.work_uuid
		WHERE ws.source = 'anilist' AND ws.source_type = 'novel'
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var sid, title string
		if err := rows.Scan(&sid, &title); err != nil {
			return nil, err
		}
		if sid != "" {
			out[sid] = title
		}
	}
	return out, rows.Err()
}

// parseRanobeDBAniListID trích xuất anilist_id từ raw_json của RanobeDB (hỗ trợ cả dạng phẳng lẫn bọc trong "series").
func parseRanobeDBAniListID(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var parsed struct {
		AniListID *int `json:"anilist_id"`
		Series    *struct {
			AniListID *int `json:"anilist_id"`
		} `json:"series"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return ""
	}
	if parsed.AniListID != nil && *parsed.AniListID > 0 {
		return strconv.Itoa(*parsed.AniListID)
	}
	if parsed.Series != nil && parsed.Series.AniListID != nil && *parsed.Series.AniListID > 0 {
		return strconv.Itoa(*parsed.Series.AniListID)
	}
	return ""
}

// GetRanobeDBAniListIDs đọc toàn bộ anilist_id được lưu trong raw_json của các Novel từ RanobeDB.
// Dùng để ẩn các Novel đã có trong thư viện qua RanobeDB khi hiển thị gợi ý từ AniList.
func (s *Store) GetRanobeDBAniListIDs() (map[string]bool, error) {
	rows, err := s.sqlDB.Query(`
		SELECT raw_json FROM work_sources
		WHERE source = 'ranobedb' AND source_type = 'novel' AND COALESCE(raw_json, '') != ''
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if id := parseRanobeDBAniListID(raw); id != "" {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// GetNormalizedTitleIndex trả về bảng tra cứu category -> normalizedName -> displayTitle
// cho toàn bộ tên chính và tên phụ (không phân biệt hoa thường, dấu) của các tác phẩm trong thư viện.
func (s *Store) GetNormalizedTitleIndex() (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	add := func(cat, norm, display string) {
		n := strings.TrimSpace(norm)
		if cat == "" || n == "" {
			return
		}
		if out[cat] == nil {
			out[cat] = map[string]string{}
		}
		if _, exists := out[cat][n]; !exists {
			out[cat][n] = display
		}
	}

	wRows, err := s.sqlDB.Query(`
		SELECT w.category,
		       COALESCE(w.title, ws.title, '') AS eff_title,
		       COALESCE(w.title_search, ws.title_search, '') AS eff_search
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
	`)
	if err != nil {
		return nil, err
	}
	defer wRows.Close()
	for wRows.Next() {
		var cat, effTitle, effSearch string
		if err := wRows.Scan(&cat, &effTitle, &effSearch); err != nil {
			return nil, err
		}
		if effSearch == "" && effTitle != "" {
			effSearch = NormalizeSearch(effTitle)
		}
		add(cat, effSearch, effTitle)
	}
	if err := wRows.Err(); err != nil {
		return nil, err
	}
	_ = wRows.Close()

	aRows, err := s.sqlDB.Query(`
		SELECT w.category,
		       COALESCE(w.title, ws.title, '') AS eff_title,
		       a.search,
		       a.name
		FROM aliases a
		JOIN works w ON w.uuid = a.work_uuid
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
	`)
	if err != nil {
		return nil, err
	}
	defer aRows.Close()
	for aRows.Next() {
		var cat, effTitle, search, name string
		if err := aRows.Scan(&cat, &effTitle, &search, &name); err != nil {
			return nil, err
		}
		if search == "" && name != "" {
			search = NormalizeSearch(name)
		}
		add(cat, search, effTitle)
	}
	return out, aRows.Err()
}

// GetWorkSourceRawJSON đọc raw_json lưu trong work_sources của một tác phẩm (trả chuỗi rỗng nếu chưa có).
func (s *Store) GetWorkSourceRawJSON(workUUID string) (string, error) {
	var raw sql.NullString
	err := s.sqlDB.QueryRow(`SELECT raw_json FROM work_sources WHERE work_uuid = ?`, workUUID).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return raw.String, nil
}

// AttachSourceInput chứa dữ liệu gắn hoặc đổi nguồn cho một tác phẩm đã tồn tại trong thư viện.
type AttachSourceInput struct {
	WorkUUID   string
	Source     string
	SourceType string
	SourceID   string
	Title      string
	Year       *int
	Description string
	CoverFile  string // file ảnh mới tải về data/covers/
	CoverURL   string
	SiteURL    string
	Total         *int
	Chapters      *int
	Unit          string
	ReleaseStatus string
	Aliases       []string
	Tags       []string
	Creators   []string
	Platforms  []string
	Parts      []SourcePartInput
	Relations  []SourceRelationInput
	RawJSON    string
	// KeepFields liệt kê các trường người dùng muốn GIỮ bản hiện tại (khóa lại):
	// "title", "year", "total", "chapters", "description", "cover", "creators", "tags".
	KeepFields []string
	// UnmatchedPartAction quyết định cách xử lý các Vol đã đánh dấu (done=1) không khớp được với nguồn mới:
	// "keep" (giữ lại trong checklist) hoặc "drop" (bỏ theo xác nhận người dùng).
	// Nếu có mục không khớp mà trường này để trống, AttachSourceToWork sẽ từ chối và báo lỗi thay vì tự bỏ.
	UnmatchedPartAction string
}

// AttachSourceToWork gắn nguồn mới (hoặc đổi nguồn) cho tác phẩm đã có mà không mất ghi chú, link,
// hệ máy đã chơi, hay vol/DLC đã hoàn thành. Trả về chi tiết mới và danh sách file ảnh cũ cần dọn.
func (s *Store) AttachSourceToWork(in AttachSourceInput) (WorkDetail, []string, error) {
	current, err := s.GetWorkDetail(in.WorkUUID)
	if err != nil {
		return WorkDetail{}, nil, err
	}

	sourceName := strings.TrimSpace(in.Source)
	sourceID := strings.TrimSpace(in.SourceID)
	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = current.Category
	}
	if sourceName == "" || sourceID == "" {
		return WorkDetail{}, nil, fmt.Errorf("thiếu thông tin nguồn hoặc ID nguồn")
	}
	if sourceType != current.Category {
		return WorkDetail{}, nil, fmt.Errorf("loại nguồn (%s) không khớp với mục của tác phẩm (%s)", sourceType, current.Category)
	}

	// Chặn trùng nếu cặp (source, source_type, source_id) đã thuộc về tác phẩm KHÁC.
	var ownerUUID string
	err = s.sqlDB.QueryRow(`
		SELECT work_uuid FROM work_sources
		WHERE source = ? AND source_type = ? AND source_id = ?
	`, sourceName, sourceType, sourceID).Scan(&ownerUUID)
	if err == nil && ownerUUID != in.WorkUUID {
		return WorkDetail{}, nil, fmt.Errorf("nguồn %s #%s đã được gắn cho một tác phẩm khác trong thư viện", sourceName, sourceID)
	}
	if err != nil && err != sql.ErrNoRows {
		return WorkDetail{}, nil, fmt.Errorf("không kiểm tra được trùng nguồn: %w", err)
	}

	// Đọc ảnh bìa cũ để dọn sau khi commit nếu có thay thế.
	var oldUserCover, oldSourceCover sql.NullString
	if err := s.sqlDB.QueryRow(`
		SELECT w.cover_file, ws.cover_file
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, in.WorkUUID).Scan(&oldUserCover, &oldSourceCover); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không đọc được ảnh bìa hiện tại: %w", err)
	}

	keep := map[string]bool{}
	for _, f := range in.KeepFields {
		keep[strings.ToLower(strings.TrimSpace(f))] = true
	}

	now := time.Now().UTC().Format(time.RFC3339)
	srcTitle := strings.TrimSpace(in.Title)
	if srcTitle == "" {
		srcTitle = "Không rõ tên"
	}

	var srcYear, srcTotal, srcUnit, srcReleaseStatus, srcCoverFile any
	if in.Year != nil {
		srcYear = *in.Year
	}
	var srcChapters any
	if in.Total != nil && *in.Total > 0 {
		srcTotal = *in.Total
	}
	if in.Chapters != nil && *in.Chapters > 0 {
		srcChapters = *in.Chapters
	}
	if u := strings.TrimSpace(in.Unit); u != "" {
		srcUnit = u
	}
	if current.Category != "game" {
		if rs, err := NormalizeReleaseStatus(in.ReleaseStatus); err == nil && rs != "" {
			srcReleaseStatus = rs
		}
	}
	if cf := strings.TrimSpace(in.CoverFile); cf != "" {
		srcCoverFile = cf
	}

	// Tính giá trị lưu ở bảng works (NULL = mở khóa để lấy từ nguồn; có giá trị = giữ bản hiện tại).
	var wTitle, wTitleSearch, wYear, wDesc, wCover, wTotal, wChapters, wUnit, wReleaseStatus any
	if keep["title"] {
		wTitle = current.Title
		wTitleSearch = NormalizeSearch(current.Title)
	}
	if keep["year"] && current.Year != nil {
		wYear = *current.Year
	}
	if keep["description"] {
		wDesc = current.Description
	}
	var oldCoversToRemove []string
	newCoverFile := strings.TrimSpace(in.CoverFile)
	if keep["cover"] && current.CoverFile != "" {
		wCover = current.CoverFile
		// Người dùng giữ ảnh riêng -> không lưu file ảnh nguồn thừa trên ổ đĩa (vẫn giữ cover_url).
		srcCoverFile = nil
		if oldSourceCover.Valid && oldSourceCover.String != "" && oldSourceCover.String != current.CoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
		}
		// Nếu caller đã tải sẵn newCoverFile nhưng người dùng giữ ảnh riêng, đưa vào danh sách dọn để tránh rò rỉ file.
		if newCoverFile != "" && newCoverFile != current.CoverFile {
			oldCoversToRemove = append(oldCoversToRemove, newCoverFile)
		}
	} else if newCoverFile == "" && current.CoverFile != "" {
		// Tải ảnh mới từ nguồn thất bại (hoặc nguồn không có ảnh): giữ nguyên ảnh cũ trong works.cover_file để không mất ảnh.
		wCover = current.CoverFile
		srcCoverFile = nil
		if oldUserCover.Valid && oldUserCover.String != "" && oldUserCover.String != current.CoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldUserCover.String)
		}
		if oldSourceCover.Valid && oldSourceCover.String != "" && oldSourceCover.String != current.CoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
		}
	} else {
		if oldUserCover.Valid && oldUserCover.String != "" && oldUserCover.String != newCoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldUserCover.String)
		}
		if oldSourceCover.Valid && oldSourceCover.String != "" && oldSourceCover.String != newCoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
		}
	}
	if keep["total"] && current.Total != nil {
		wTotal = *current.Total
		if current.Unit != "" {
			wUnit = current.Unit
		}
	}
	if keep["chapters"] && current.Chapters != nil {
		wChapters = *current.Chapters
	}
	if current.Category != "game" && keep["release_status"] {
		wReleaseStatus = current.ReleaseStatus
	}

	tagsLocked := 0
	if keep["tags"] {
		tagsLocked = 1
	}
	creatorsLocked := 0
	if keep["creators"] {
		creatorsLocked = 1
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể bắt đầu giao dịch gắn nguồn: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// 1. Cập nhật bảng work_sources (insert mới hoặc thay thế nguồn cũ).
	if _, err := tx.Exec(`
		INSERT INTO work_sources (
			work_uuid, source, source_type, source_id,
			title, title_search, year, description,
			cover_file, cover_url, total, chapters, unit, release_status,
			site_url, raw_json, synced_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(work_uuid) DO UPDATE SET
			source = excluded.source,
			source_type = excluded.source_type,
			source_id = excluded.source_id,
			title = excluded.title,
			title_search = excluded.title_search,
			year = excluded.year,
			description = excluded.description,
			cover_file = excluded.cover_file,
			cover_url = excluded.cover_url,
			total = excluded.total,
			chapters = excluded.chapters,
			unit = excluded.unit,
			release_status = excluded.release_status,
			site_url = excluded.site_url,
			raw_json = excluded.raw_json,
			synced_at = excluded.synced_at
	`,
		in.WorkUUID, sourceName, sourceType, sourceID,
		srcTitle, NormalizeSearch(srcTitle), srcYear, strings.TrimSpace(in.Description),
		srcCoverFile, strings.TrimSpace(in.CoverURL), srcTotal, srcChapters, srcUnit, srcReleaseStatus,
		strings.TrimSpace(in.SiteURL), in.RawJSON, now,
	); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể lưu thông tin nguồn: %w", err)
	}

	// 2. Cập nhật bảng works theo lựa chọn giữ hay nhận từ nguồn (clear works.chapters trừ khi keep["chapters"]).
	if _, err := tx.Exec(`
		UPDATE works
		SET title = ?,
		    title_search = ?,
		    year = ?,
		    description = ?,
		    cover_file = ?,
		    total = ?,
		    chapters = ?,
		    unit = ?,
		    release_status = ?,
		    tags_locked = ?,
		    creators_locked = ?,
		    updated_at = ?
		WHERE uuid = ?
	`, wTitle, wTitleSearch, wYear, wDesc, wCover, wTotal, wChapters, wUnit, wReleaseStatus, tagsLocked, creatorsLocked, now, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật trường của tác phẩm: %w", err)
	}

	// 3. Tên phụ: luôn giữ toàn bộ tên phụ cũ (cả tên phụ tự thêm lẫn tên phụ từ nguồn trước khi đổi nguồn)
	// và bổ sung tên phụ mới từ nguồn (khử trùng không phân biệt hoa thường giữa origin='user' và 'source').
	existingOldAliases := make([]string, 0, len(current.Aliases)+1)
	for _, a := range current.Aliases {
		if strings.TrimSpace(a.Name) != "" {
			existingOldAliases = append(existingOldAliases, strings.TrimSpace(a.Name))
		}
	}
	if current.Source != "" && !keep["title"] && strings.TrimSpace(current.Title) != "" &&
		!strings.EqualFold(strings.TrimSpace(current.Title), srcTitle) {
		existingOldAliases = append(existingOldAliases, strings.TrimSpace(current.Title))
	}

	if _, err := tx.Exec(`DELETE FROM aliases WHERE work_uuid = ? AND origin = 'source'`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
	effectiveTitle := srcTitle
	if keep["title"] && strings.TrimSpace(current.Title) != "" {
		effectiveTitle = strings.TrimSpace(current.Title)
	}
	seenAliases := map[string]bool{
		strings.ToLower(srcTitle):       true,
		strings.ToLower(effectiveTitle): true,
	}
	// Đọc sẵn tên phụ origin='user' đang có trong DB để tránh chèn trùng với origin='source'.
	uaRows, err := tx.Query(`SELECT name FROM aliases WHERE work_uuid = ? AND origin = 'user'`, in.WorkUUID)
	if err != nil {
		return WorkDetail{}, nil, err
	}
	for uaRows.Next() {
		var uName string
		if err := uaRows.Scan(&uName); err != nil {
			_ = uaRows.Close()
			return WorkDetail{}, nil, err
		}
		if k := strings.ToLower(strings.TrimSpace(uName)); k != "" {
			seenAliases[k] = true
		}
	}
	if err := uaRows.Err(); err != nil {
		_ = uaRows.Close()
		return WorkDetail{}, nil, err
	}
	_ = uaRows.Close()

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
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO aliases (work_uuid, name, search, origin)
			VALUES (?, ?, ?, 'source')
		`, in.WorkUUID, alias, NormalizeSearch(alias)); err != nil {
			return WorkDetail{}, nil, err
		}
	}
	// Khi đổi nguồn (hoặc gắn nguồn vào tác phẩm đã có tên phụ cũ): giữ lại các tên phụ cũ chưa có ở nguồn mới.
	for _, oldName := range existingOldAliases {
		key := strings.ToLower(oldName)
		if seenAliases[key] {
			continue
		}
		seenAliases[key] = true
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO aliases (work_uuid, name, search, origin)
			VALUES (?, ?, ?, 'user')
		`, in.WorkUUID, oldName, NormalizeSearch(oldName)); err != nil {
			return WorkDetail{}, nil, err
		}
	}

	// 4. Tag: thay origin='source' và dọn origin='locked_source' cũ;
	// nếu người dùng chọn giữ bản hiện tại thì lưu bản sao current.Tags vào origin='locked_source'
	// (tách biệt hoàn toàn với tag cá nhân origin='user').
	if _, err := tx.Exec(`DELETE FROM work_tags WHERE work_uuid = ? AND origin IN ('source', 'locked_source')`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
	seenTags := map[string]bool{}
	for _, raw := range in.Tags {
		tagName := strings.TrimSpace(raw)
		if tagName == "" {
			continue
		}
		key := strings.ToLower(tagName)
		if seenTags[key] {
			continue
		}
		seenTags[key] = true
		tagID, err := upsertTagTx(tx, tagName)
		if err != nil {
			return WorkDetail{}, nil, err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin) VALUES (?, ?, 'source')`, in.WorkUUID, tagID); err != nil {
			return WorkDetail{}, nil, err
		}
	}
	if keep["tags"] {
		seenLockedTags := map[string]bool{}
		for _, raw := range current.Tags {
			tagName := strings.TrimSpace(raw)
			if tagName == "" {
				continue
			}
			key := strings.ToLower(tagName)
			if seenLockedTags[key] {
				continue
			}
			seenLockedTags[key] = true
			tagID, err := upsertTagTx(tx, tagName)
			if err != nil {
				return WorkDetail{}, nil, err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin) VALUES (?, ?, 'locked_source')`, in.WorkUUID, tagID); err != nil {
				return WorkDetail{}, nil, err
			}
		}
	}

	// 5. Studio / Tác giả: thay origin='source'; nếu giữ bản hiện tại thì lưu current.Creators vào origin='user'.
	if _, err := tx.Exec(`DELETE FROM work_creators WHERE work_uuid = ? AND origin = 'source'`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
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
		cid, err := upsertCreatorTx(tx, name)
		if err != nil {
			return WorkDetail{}, nil, err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin) VALUES (?, ?, 'source')`, in.WorkUUID, cid); err != nil {
			return WorkDetail{}, nil, err
		}
	}
	if keep["creators"] {
		if _, err := tx.Exec(`DELETE FROM work_creators WHERE work_uuid = ? AND origin = 'user'`, in.WorkUUID); err != nil {
			return WorkDetail{}, nil, err
		}
		for _, name := range current.Creators {
			cid, err := upsertCreatorTx(tx, name)
			if err != nil {
				return WorkDetail{}, nil, err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin) VALUES (?, ?, 'user')`, in.WorkUUID, cid); err != nil {
				return WorkDetail{}, nil, err
			}
		}
	} else {
		_, _ = tx.Exec(`DELETE FROM work_creators WHERE work_uuid = ? AND origin = 'user'`, in.WorkUUID)
	}

	// 6. Hệ máy (chỉ Game): thêm hệ máy phát hành từ nguồn, KHÔNG BAO GIỜ bỏ tick played=1.
	if current.Category == "game" {
		if _, err := tx.Exec(`UPDATE work_platforms SET from_source = 0 WHERE work_uuid = ?`, in.WorkUUID); err != nil {
			return WorkDetail{}, nil, err
		}
		for _, raw := range in.Platforms {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if _, err := tx.Exec(`
				INSERT INTO work_platforms (work_uuid, name, from_source, played)
				VALUES (?, ?, 1, 0)
				ON CONFLICT(work_uuid, name) DO UPDATE SET from_source = 1
			`, in.WorkUUID, name); err != nil {
				return WorkDetail{}, nil, err
			}
		}
		// Dọn các máy cũ của nguồn trước mà người dùng chưa từng tick.
		_, _ = tx.Exec(`DELETE FROM work_platforms WHERE work_uuid = ? AND from_source = 0 AND played = 0`, in.WorkUUID)
	}

	// 7. Checklist Vol / DLC:
	// - Với Manga/Novel: khi người dùng chọn giữ tổng số vol (keep["total"] = true) thì KHÔNG ghi đè parts;
	//   ngược lại, khớp các Vol đã đánh dấu theo số tập sang nguồn mới; nếu có mục done=1 không khớp được
	//   thì PHẢI có quyết định tường minh từ người dùng ("keep" hoặc "drop"), tuyệt đối không tự bỏ.
	// - Với Game: bổ sung DLC mới từ nguồn, không bao giờ xóa DLC đã đánh dấu.
	if current.Category == "manga" || current.Category == "novel" {
		if !keep["total"] {
			normalizedIncoming := NormalizeIncomingParts(current.Category, in.Parts, in.Total, in.Unit)
			if len(normalizedIncoming) > 0 {
				plan := PlanPartMigration(current.Parts, current.Category, in.Parts, in.Total, in.Unit)
				action := strings.ToLower(strings.TrimSpace(in.UnmatchedPartAction))
				if len(plan.UnmatchedDone) > 0 {
					if action != "keep" && action != "drop" {
						return WorkDetail{}, nil, fmt.Errorf(
							"có %d mục đã đánh dấu không khớp với danh sách tập của nguồn mới — hãy chọn giữ lại hoặc bỏ trước khi xác nhận",
							len(plan.UnmatchedDone),
						)
					}
				}

				// Ghi nhớ các source_part_id đã bị người dùng ẩn trước đó (cùng nguồn) và các mục không khớp cần giữ lại.
				hiddenBySPID := map[string]bool{}
				unmatchedKeepSet := map[string]bool{}
				if action == "keep" {
					for _, um := range plan.UnmatchedDone {
						unmatchedKeepSet[um.UUID] = true
					}
				}

				type keptPart struct {
					uuid    string
					label   string
					tooltip string
					done    int
				}
				var preserved []keptPart

				pRows, err := tx.Query(`
					SELECT uuid, label, COALESCE(tooltip, ''), COALESCE(source_part_id, ''), done, hidden
					FROM parts
					WHERE work_uuid = ?
					ORDER BY position ASC, uuid ASC
				`, in.WorkUUID)
				if err != nil {
					return WorkDetail{}, nil, err
				}
				for pRows.Next() {
					var puuid, label, tooltip, spid string
					var done, hidden int
					if err := pRows.Scan(&puuid, &label, &tooltip, &spid, &done, &hidden); err != nil {
						_ = pRows.Close()
						return WorkDetail{}, nil, err
					}
					if hidden == 1 && spid != "" {
						hiddenBySPID[spid] = true
					}
					if unmatchedKeepSet[puuid] {
						preserved = append(preserved, keptPart{
							uuid:    puuid,
							label:   label,
							tooltip: tooltip,
							done:    done,
						})
					}
				}
				if err := pRows.Err(); err != nil {
					_ = pRows.Close()
					return WorkDetail{}, nil, err
				}
				_ = pRows.Close()

				if _, err := tx.Exec(`DELETE FROM parts WHERE work_uuid = ?`, in.WorkUUID); err != nil {
					return WorkDetail{}, nil, err
				}

				pos := 0
				for idx, np := range normalizedIncoming {
					pos++
					doneInt := 0
					if plan.MatchedIncoming[idx] {
						doneInt = 1
					}
					hiddenInt := 0
					if np.SourcePartID != "" && hiddenBySPID[np.SourcePartID] && doneInt == 0 {
						hiddenInt = 1
					}
					if _, err := tx.Exec(`
						INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?)
					`, uuid.NewString(), in.WorkUUID, pos, np.Label, np.Tooltip, np.SourcePartID, doneInt, hiddenInt); err != nil {
						return WorkDetail{}, nil, err
					}
				}

				// Giữ lại các mục đã đánh dấu không khớp (chuyển source_part_id = NULL để trở thành mục người dùng bảo toàn).
				for _, kp := range preserved {
					pos++
					if _, err := tx.Exec(`
						INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
						VALUES (?, ?, ?, ?, ?, NULL, ?, 0)
					`, kp.uuid, in.WorkUUID, pos, kp.label, kp.tooltip, kp.done); err != nil {
						return WorkDetail{}, nil, err
					}
				}
			} else if current.Source != sourceName || current.SourceID != sourceID {
				// Nguồn mới không có danh sách tập (vd AniList đang ra) hoặc đổi từ tác phẩm thủ công / khác nguồn/ID:
				// giữ nguyên toàn bộ Vol đã có, xóa source_part_id cũ để không xung đột khi làm mới nguồn mới.
				if _, err := tx.Exec(`UPDATE parts SET source_part_id = NULL WHERE work_uuid = ?`, in.WorkUUID); err != nil {
					return WorkDetail{}, nil, err
				}
			}
		} else if current.Source != sourceName || current.SourceID != sourceID {
			// Người dùng giữ danh sách tập / tổng số vol cũ khi gắn nguồn từ thủ công hoặc đổi sang nguồn/ID khác:
			// vẫn phải xóa source_part_id cũ (vd 'rdb-book-*' / 'vol-*') để tránh
			// làm sai UnlockWorkField("total") và tránh trùng Vol khi Refresh nguồn mới.
			if _, err := tx.Exec(`UPDATE parts SET source_part_id = NULL WHERE work_uuid = ?`, in.WorkUUID); err != nil {
				return WorkDetail{}, nil, err
			}
		}
	} else {
		existingPartIDs := map[string]bool{}
		var maxPos int
		pRows, err := tx.Query(`SELECT COALESCE(source_part_id, ''), position FROM parts WHERE work_uuid = ?`, in.WorkUUID)
		if err != nil {
			return WorkDetail{}, nil, err
		}
		for pRows.Next() {
			var spid string
			var pos int
			if err := pRows.Scan(&spid, &pos); err != nil {
				_ = pRows.Close()
				return WorkDetail{}, nil, err
			}
			if spid != "" {
				existingPartIDs[spid] = true
			}
			if pos > maxPos {
				maxPos = pos
			}
		}
		if err := pRows.Err(); err != nil {
			_ = pRows.Close()
			return WorkDetail{}, nil, err
		}
		_ = pRows.Close()

		for _, p := range in.Parts {
			label := strings.TrimSpace(p.Label)
			spid := strings.TrimSpace(p.SourcePartID)
			if label == "" || (spid != "" && existingPartIDs[spid]) {
				continue
			}
			maxPos++
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, ?, ?, 0, 0)
			`, uuid.NewString(), in.WorkUUID, maxPos, label, strings.TrimSpace(p.Tooltip), spid); err != nil {
				return WorkDetail{}, nil, err
			}
		}
	}

	// 8. Quan hệ nguồn để gợi ý Series.
	if _, err := tx.Exec(`DELETE FROM source_relations WHERE work_uuid = ?`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
	for _, rel := range in.Relations {
		if !validCategories[rel.TargetSourceType] || strings.TrimSpace(rel.TargetSourceID) == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO source_relations (work_uuid, source, target_source_type, target_source_id, relation)
			VALUES (?, ?, ?, ?, ?)
		`, in.WorkUUID, sourceName, rel.TargetSourceType, strings.TrimSpace(rel.TargetSourceID), rel.Relation); err != nil {
			return WorkDetail{}, nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể hoàn tất gắn nguồn: %w", err)
	}

	detail, err := s.GetWorkDetail(in.WorkUUID)
	if err != nil {
		return WorkDetail{}, oldCoversToRemove, err
	}
	return detail, oldCoversToRemove, nil
}
