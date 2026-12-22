package db

import (
	"database/sql"
	"fmt"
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

// SourcePartInput là một phần con (DLC / bản mở rộng) từ nguồn.
type SourcePartInput struct {
	SourcePartID string
	Label        string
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
	Unit            string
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

	var yearVal, totalVal, unitVal, coverFileVal any
	if in.Year != nil {
		yearVal = *in.Year
	}
	if in.Total != nil && *in.Total > 0 {
		totalVal = *in.Total
	}
	if strings.TrimSpace(in.Unit) != "" {
		unitVal = strings.TrimSpace(in.Unit)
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
			cover_file, cover_url, total, unit,
			site_url, raw_json, synced_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		id, sourceName, sourceType, sourceID,
		title, titleSearch, yearVal, strings.TrimSpace(in.Description),
		coverFileVal, strings.TrimSpace(in.CoverURL), totalVal, unitVal,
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

	// Checklist Vol 1..N (Manga/Novel khi biết tổng số vol) hoặc DLC (Game).
	if (in.Category == "manga" || in.Category == "novel") && in.Unit == "volume" && in.Total != nil && *in.Total > 0 {
		for i := 1; i <= *in.Total; i++ {
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, ?, 0, 0)
			`, uuid.NewString(), id, i, fmt.Sprintf("Vol %d", i), fmt.Sprintf("vol-%d", i)); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể tạo checklist Vol: %w", err)
			}
		}
	} else if len(in.Parts) > 0 {
		for idx, p := range in.Parts {
			label := strings.TrimSpace(p.Label)
			if label == "" {
				continue
			}
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, ?, 0, 0)
			`, uuid.NewString(), id, idx+1, label, strings.TrimSpace(p.SourcePartID)); err != nil {
				return WorkDetail{}, fmt.Errorf("không thể lưu danh sách phần con: %w", err)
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
