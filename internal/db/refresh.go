package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LockedFieldInfo mô tả một trường đang bị khóa (đã sửa tay đè lên dữ liệu nguồn).
type LockedFieldInfo struct {
	Field         string `json:"field"`         // "title" | "year" | "total" | "description" | "cover" | "creators" | "tags"
	SourcePreview string `json:"sourcePreview"` // bản xem trước ngắn của dữ liệu gốc từ nguồn
}

// SourceRefInfo chứa thông tin tối thiểu để gọi API làm mới lại tác phẩm từ nguồn.
type SourceRefInfo struct {
	WorkUUID   string `json:"workUuid"`
	Category   string `json:"category"`
	Status     string `json:"status"`
	Title      string `json:"title"`
	Source     string `json:"source"`
	SourceType string `json:"sourceType"`
	SourceID   string `json:"sourceId"`
	CoverFile  string `json:"coverFile"`
	CoverURL   string `json:"coverUrl"`
}

// RefreshSourceInput là dữ liệu mới tải về từ nguồn ngoài để cập nhật phần gốc (work_sources).
type RefreshSourceInput struct {
	WorkUUID    string
	Title       string
	Year        *int
	Description string
	CoverFile   string // file mới tải (hoặc giữ nguyên file nguồn cũ nếu URL không đổi)
	CoverURL    string
	SiteURL     string
	Total       *int
	Chapters    *int
	Unit        string
	Aliases     []string
	Tags        []string
	Creators    []string
	Platforms   []string
	Parts       []SourcePartInput
	Relations   []SourceRelationInput
	RawJSON     string
}

func equalNormalizedStringSet(a, b []string) bool {
	setA := map[string]bool{}
	for _, s := range a {
		if k := strings.ToLower(strings.TrimSpace(s)); k != "" {
			setA[k] = true
		}
	}
	setB := map[string]bool{}
	for _, s := range b {
		if k := strings.ToLower(strings.TrimSpace(s)); k != "" {
			setB[k] = true
		}
	}
	if len(setA) != len(setB) {
		return false
	}
	for k := range setA {
		if !setB[k] {
			return false
		}
	}
	return true
}

func truncatePreview(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if cleaned == "" {
		return "Trống"
	}
	r := []rune(cleaned)
	if len(r) <= maxRunes {
		return cleaned
	}
	return string(r[:maxRunes]) + "…"
}

// listLockedFields kiểm tra tác phẩm có gắn nguồn đang khóa những trường nào và lấy bản xem trước gốc offline.
func (s *Store) listLockedFields(workUUID, category string) ([]LockedFieldInfo, error) {
	var (
		wTitle, wDesc, wCover        sql.NullString
		wYear, wTotal                sql.NullInt64
		tagsLocked, creatorsLocked   int
		wsTitle, wsDesc, wsCover     sql.NullString
		wsYear, wsTotal              sql.NullInt64
		wsUnit                       sql.NullString
	)

	err := s.sqlDB.QueryRow(`
		SELECT
			w.title, w.year, w.description, w.cover_file, w.total,
			w.tags_locked, w.creators_locked,
			ws.title, ws.year, ws.description, ws.cover_file, ws.total, ws.unit
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(
		&wTitle, &wYear, &wDesc, &wCover, &wTotal,
		&tagsLocked, &creatorsLocked,
		&wsTitle, &wsYear, &wsDesc, &wsCover, &wsTotal, &wsUnit,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return []LockedFieldInfo{}, nil
		}
		return nil, fmt.Errorf("không kiểm tra được trường đã khóa: %w", err)
	}

	out := []LockedFieldInfo{}

	if wTitle.Valid {
		out = append(out, LockedFieldInfo{
			Field:         "title",
			SourcePreview: truncatePreview(wsTitle.String, 50),
		})
	}
	if wYear.Valid {
		prev := "Trống"
		if wsYear.Valid {
			prev = fmt.Sprintf("%d", wsYear.Int64)
		}
		out = append(out, LockedFieldInfo{
			Field:         "year",
			SourcePreview: prev,
		})
	}
	if wTotal.Valid {
		prev := "Chưa rõ"
		if wsTotal.Valid {
			switch category {
			case "anime":
				prev = fmt.Sprintf("%d tập", wsTotal.Int64)
			case "manga", "novel":
				if wsUnit.String == "chapter" {
					prev = fmt.Sprintf("%d chương", wsTotal.Int64)
				} else {
					prev = fmt.Sprintf("%d vol", wsTotal.Int64)
				}
			default:
				prev = fmt.Sprintf("%d", wsTotal.Int64)
			}
		}
		out = append(out, LockedFieldInfo{
			Field:         "total",
			SourcePreview: prev,
		})
	}
	if wDesc.Valid {
		out = append(out, LockedFieldInfo{
			Field:         "description",
			SourcePreview: truncatePreview(wsDesc.String, 60),
		})
	}
	if wCover.Valid {
		prev := "Ảnh bìa từ nguồn"
		if !wsCover.Valid || strings.TrimSpace(wsCover.String) == "" {
			prev = "Không có ảnh từ nguồn"
		}
		out = append(out, LockedFieldInfo{
			Field:         "cover",
			SourcePreview: prev,
		})
	}
	if creatorsLocked == 1 {
		names := []string{}
		rows, err := s.sqlDB.Query(`
			SELECT cr.name
			FROM work_creators wc
			JOIN creators cr ON cr.id = wc.creator_id
			WHERE wc.work_uuid = ? AND wc.origin = 'source'
			ORDER BY cr.name COLLATE NOCASE ASC
		`, workUUID)
		if err == nil {
			for rows.Next() {
				var name string
				if rows.Scan(&name) == nil {
					names = append(names, name)
				}
			}
			rows.Close()
		}
		out = append(out, LockedFieldInfo{
			Field:         "creators",
			SourcePreview: truncatePreview(strings.Join(names, ", "), 50),
		})
	}
	if tagsLocked == 1 {
		var cnt int
		_ = s.sqlDB.QueryRow(`SELECT COUNT(*) FROM work_tags WHERE work_uuid = ? AND origin = 'source'`, workUUID).Scan(&cnt)
		prev := "Không có tag từ nguồn"
		if cnt > 0 {
			prev = fmt.Sprintf("%d tag từ nguồn", cnt)
		}
		out = append(out, LockedFieldInfo{
			Field:         "tags",
			SourcePreview: prev,
		})
	}

	return out, nil
}

// GetWorkSourceRef đọc thông tin liên kết nguồn của 1 tác phẩm để phục vụ làm mới.
func (s *Store) GetWorkSourceRef(workUUID string) (SourceRefInfo, error) {
	var ref SourceRefInfo
	err := s.sqlDB.QueryRow(`
		SELECT
			w.uuid,
			w.category,
			w.status,
			COALESCE(w.title, ws.title, '') AS eff_title,
			ws.source,
			ws.source_type,
			ws.source_id,
			COALESCE(ws.cover_file, ''),
			COALESCE(ws.cover_url, '')
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(
		&ref.WorkUUID,
		&ref.Category,
		&ref.Status,
		&ref.Title,
		&ref.Source,
		&ref.SourceType,
		&ref.SourceID,
		&ref.CoverFile,
		&ref.CoverURL,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return SourceRefInfo{}, fmt.Errorf("tác phẩm này là bản nhập tay, chưa gắn nguồn để làm mới")
		}
		return SourceRefInfo{}, fmt.Errorf("không đọc được thông tin nguồn của tác phẩm: %w", err)
	}
	return ref, nil
}

// ListSourceRefs trả về danh sách các tác phẩm có gắn nguồn theo bộ lọc mục / trạng thái để làm mới theo nhóm.
func (s *Store) ListSourceRefs(category, status string) ([]SourceRefInfo, error) {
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

	query := `
		SELECT
			w.uuid,
			w.category,
			w.status,
			COALESCE(w.title, ws.title, '') AS eff_title,
			ws.source,
			ws.source_type,
			ws.source_id,
			COALESCE(ws.cover_file, ''),
			COALESCE(ws.cover_url, '')
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
	`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY ws.source ASC, ws.synced_at ASC, eff_title COLLATE NOCASE ASC"

	rows, err := s.sqlDB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("không đọc được danh sách tác phẩm cần làm mới: %w", err)
	}
	defer rows.Close()

	list := []SourceRefInfo{}
	for rows.Next() {
		var ref SourceRefInfo
		if err := rows.Scan(
			&ref.WorkUUID,
			&ref.Category,
			&ref.Status,
			&ref.Title,
			&ref.Source,
			&ref.SourceType,
			&ref.SourceID,
			&ref.CoverFile,
			&ref.CoverURL,
		); err != nil {
			return nil, err
		}
		list = append(list, ref)
	}
	return list, rows.Err()
}

// RefreshWorkSource cập nhật dữ liệu gốc trong work_sources và các bảng origin='source' sau khi gọi API.
// Tuyệt đối KHÔNG đổi works.updated_at, KHÔNG ghi đè trường đã khóa trong works, KHÔNG bỏ tick hệ máy đã chơi,
// KHÔNG xóa phần đã đánh dấu (done=1) và KHÔNG thêm lại mục người dùng đã ẩn (hidden=1).
func (s *Store) RefreshWorkSource(in RefreshSourceInput) (WorkDetail, []string, error) {
	var (
		category       string
		sourceName     string
		oldUserCover   sql.NullString
		oldSourceCover sql.NullString
		workTotal      sql.NullInt64
	)

	err := s.sqlDB.QueryRow(`
		SELECT
			w.category,
			ws.source,
			w.cover_file,
			ws.cover_file,
			w.total
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, in.WorkUUID).Scan(&category, &sourceName, &oldUserCover, &oldSourceCover, &workTotal)
	if err != nil {
		if err == sql.ErrNoRows {
			return WorkDetail{}, nil, fmt.Errorf("tác phẩm này chưa gắn nguồn để làm mới")
		}
		return WorkDetail{}, nil, fmt.Errorf("không đọc được dữ liệu nguồn hiện tại: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	srcTitle := strings.TrimSpace(in.Title)
	if srcTitle == "" {
		srcTitle = "Không rõ tên"
	}

	var srcYear, srcTotal, srcChapters, srcUnit, srcCoverFile any
	if in.Year != nil {
		srcYear = *in.Year
	}
	if in.Total != nil && *in.Total > 0 {
		srcTotal = *in.Total
	}
	if in.Chapters != nil && *in.Chapters > 0 {
		srcChapters = *in.Chapters
	}
	if u := strings.TrimSpace(in.Unit); u != "" {
		srcUnit = u
	}

	// Nếu lần làm mới tải được file bìa mới thì dùng file mới, còn không thì giữ file bìa nguồn cũ.
	newCover := strings.TrimSpace(in.CoverFile)
	if newCover != "" {
		srcCoverFile = newCover
	} else if oldSourceCover.Valid && oldSourceCover.String != "" {
		srcCoverFile = oldSourceCover.String
	}

	var oldCoversToRemove []string
	if newCover != "" && oldSourceCover.Valid && oldSourceCover.String != "" &&
		oldSourceCover.String != newCover && oldSourceCover.String != oldUserCover.String {
		oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể bắt đầu giao dịch làm mới nguồn: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// 1. Chỉ cập nhật bảng work_sources (kèm synced_at); bảng works hoàn toàn giữ nguyên (cả updated_at).
	if _, err := tx.Exec(`
		UPDATE work_sources
		SET title = ?,
		    title_search = ?,
		    year = ?,
		    description = ?,
		    cover_file = ?,
		    cover_url = ?,
		    total = ?,
		    chapters = ?,
		    unit = ?,
		    site_url = ?,
		    raw_json = ?,
		    synced_at = ?
		WHERE work_uuid = ?
	`,
		srcTitle, NormalizeSearch(srcTitle), srcYear, strings.TrimSpace(in.Description),
		srcCoverFile, strings.TrimSpace(in.CoverURL), srcTotal, srcChapters, srcUnit,
		strings.TrimSpace(in.SiteURL), in.RawJSON, now, in.WorkUUID,
	); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật dữ liệu gốc từ nguồn: %w", err)
	}

	// 2. Tên phụ từ nguồn: chỉ thay origin='source', giữ nguyên toàn bộ origin='user'.
	if _, err := tx.Exec(`DELETE FROM aliases WHERE work_uuid = ? AND origin = 'source'`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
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
		`, in.WorkUUID, alias, NormalizeSearch(alias)); err != nil {
			return WorkDetail{}, nil, err
		}
	}

	// 3. Tag từ nguồn: chỉ thay origin='source', giữ nguyên origin='user' và works.tags_locked.
	if _, err := tx.Exec(`DELETE FROM work_tags WHERE work_uuid = ? AND origin = 'source'`, in.WorkUUID); err != nil {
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

	// 4. Studio / Tác giả từ nguồn: chỉ thay origin='source', giữ nguyên origin='user' và works.creators_locked.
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

	// 5. Hệ máy (chỉ Game): cập nhật máy phát hành từ nguồn, KHÔNG BAO GIỜ bỏ tick played=1.
	if category == "game" {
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
		_, _ = tx.Exec(`DELETE FROM work_platforms WHERE work_uuid = ? AND from_source = 0 AND played = 0`, in.WorkUUID)
	}

	// 6. Checklist Vol / DLC: chỉ bổ sung phần mới (bỏ qua mọi source_part_id đã có kể cả hidden=1),
	// không bao giờ xóa mục đã đánh dấu done=1.
	existingPartIDs := map[string]bool{}
	var maxPos int
	pRows, err := tx.Query(`SELECT COALESCE(source_part_id, ''), position FROM parts WHERE work_uuid = ?`, in.WorkUUID)
	if err != nil {
		return WorkDetail{}, nil, err
	}
	for pRows.Next() {
		var spid string
		var pos int
		if pRows.Scan(&spid, &pos) == nil {
			if spid != "" {
				existingPartIDs[spid] = true
			}
			if pos > maxPos {
				maxPos = pos
			}
		}
	}
	pRows.Close()

	// Ưu tiên danh sách Parts tường minh từ nguồn (vd tập RanobeDB hoặc DLC RAWG);
	// nếu nguồn chỉ có tổng số vol (vd AniList) thì sinh Vol 1..N khi người dùng chưa khóa tổng số vol.
	if len(in.Parts) > 0 {
		if !workTotal.Valid || category == "game" {
			for _, p := range in.Parts {
				label := strings.TrimSpace(p.Label)
				spid := strings.TrimSpace(p.SourcePartID)
				tooltip := strings.TrimSpace(p.Tooltip)
				if label == "" {
					continue
				}
				if spid != "" && existingPartIDs[spid] {
					// Cập nhật nhãn & tooltip cho mục chưa bị ẩn để tên đầy đủ luôn mới nhất.
					_, _ = tx.Exec(`
						UPDATE parts SET label = ?, tooltip = ?
						WHERE work_uuid = ? AND source_part_id = ? AND hidden = 0
					`, label, tooltip, in.WorkUUID, spid)
					continue
				}
				maxPos++
				if _, err := tx.Exec(`
					INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
					VALUES (?, ?, ?, ?, ?, ?, 0, 0)
				`, uuid.NewString(), in.WorkUUID, maxPos, label, tooltip, spid); err != nil {
					return WorkDetail{}, nil, err
				}
			}
		}
	} else if (category == "manga" || category == "novel") && !workTotal.Valid && in.Unit == "volume" && in.Total != nil && *in.Total > 0 {
		for i := 1; i <= *in.Total; i++ {
			spid := fmt.Sprintf("vol-%d", i)
			if existingPartIDs[spid] {
				continue
			}
			maxPos++
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, '', ?, 0, 0)
			`, uuid.NewString(), in.WorkUUID, maxPos, fmt.Sprintf("Vol %d", i), spid); err != nil {
				return WorkDetail{}, nil, err
			}
		}
	}

	// 7. Quan hệ nguồn mới nhất để gợi ý nối Series.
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
		return WorkDetail{}, nil, fmt.Errorf("không thể hoàn tất làm mới dữ liệu nguồn: %w", err)
	}

	detail, err := s.GetWorkDetail(in.WorkUUID)
	if err != nil {
		return WorkDetail{}, oldCoversToRemove, err
	}
	return detail, oldCoversToRemove, nil
}

// UnlockWorkField mở khóa và hoàn tác một trường đã sửa tay về lại dữ liệu gốc của nguồn (chạy offline).
// Trả về chi tiết mới và danh sách file ảnh sửa tay cũ cần dọn (nếu hoàn tác trường "cover").
func (s *Store) UnlockWorkField(workUUID, field string) (WorkDetail, []string, error) {
	f := strings.ToLower(strings.TrimSpace(field))

	var (
		category       string
		oldUserCover   sql.NullString
		srcCover       sql.NullString
		srcTotal       sql.NullInt64
		srcUnit        sql.NullString
	)
	err := s.sqlDB.QueryRow(`
		SELECT
			w.category,
			w.cover_file,
			ws.cover_file,
			ws.total,
			ws.unit
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(&category, &oldUserCover, &srcCover, &srcTotal, &srcUnit)
	if err != nil {
		if err == sql.ErrNoRows {
			return WorkDetail{}, nil, fmt.Errorf("chỉ có thể hoàn tác về nguồn cho tác phẩm đã gắn nguồn")
		}
		return WorkDetail{}, nil, fmt.Errorf("không đọc được thông tin tác phẩm: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var oldCoversToRemove []string

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể bắt đầu giao dịch hoàn tác trường: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	switch f {
	case "title":
		_, err = tx.Exec(`UPDATE works SET title = NULL, title_search = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
	case "year":
		_, err = tx.Exec(`UPDATE works SET year = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
	case "description":
		_, err = tx.Exec(`UPDATE works SET description = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
	case "total":
		_, err = tx.Exec(`UPDATE works SET total = NULL, unit = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
		if err == nil && (category == "manga" || category == "novel") && srcUnit.String == "volume" && srcTotal.Valid && srcTotal.Int64 > 0 {
			err = syncVolumeChecklistTx(tx, workUUID, int(srcTotal.Int64))
		}
	case "cover":
		_, err = tx.Exec(`UPDATE works SET cover_file = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
		if oldUserCover.Valid && oldUserCover.String != "" && oldUserCover.String != srcCover.String {
			oldCoversToRemove = append(oldCoversToRemove, oldUserCover.String)
		}
	case "creators":
		_, err = tx.Exec(`UPDATE works SET creators_locked = 0, updated_at = ? WHERE uuid = ?`, now, workUUID)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM work_creators WHERE work_uuid = ? AND origin = 'user'`, workUUID)
		}
	case "tags":
		_, err = tx.Exec(`UPDATE works SET tags_locked = 0, updated_at = ? WHERE uuid = ?`, now, workUUID)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM work_tags WHERE work_uuid = ? AND origin = 'user'`, workUUID)
		}
	default:
		return WorkDetail{}, nil, fmt.Errorf("trường không hợp lệ để hoàn tác: %q", field)
	}

	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể hoàn tác trường %q về nguồn: %w", f, err)
	}

	if err := tx.Commit(); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể lưu hoàn tác trường: %w", err)
	}

	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return WorkDetail{}, oldCoversToRemove, err
	}
	return detail, oldCoversToRemove, nil
}
