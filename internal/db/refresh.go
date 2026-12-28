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
	Field         string `json:"field"`         // "title" | "year" | "total" | "chapters" | "description" | "cover" | "creators" | "tags"
	SourcePreview string `json:"sourcePreview"` // bản xem trước ngắn của dữ liệu gốc từ nguồn
}

// SourceRefInfo chứa thông tin tối thiểu để gọi API làm mới lại tác phẩm từ nguồn.
type SourceRefInfo struct {
	WorkUUID    string `json:"workUuid"`
	Category    string `json:"category"`
	Status      string `json:"status"`
	Title       string `json:"title"`
	Source      string `json:"source"`
	SourceType  string `json:"sourceType"`
	SourceID    string `json:"sourceId"`
	CoverFile   string `json:"coverFile"`
	CoverURL    string `json:"coverUrl"`
	CoverLocked bool   `json:"coverLocked"`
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
	Total         *int
	Chapters      *int
	Unit          string
	ReleaseStatus string
	Aliases       []string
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
		wTitle, wDesc, wCover, wReleaseStatus   sql.NullString
		wYear, wTotal, wChapters                sql.NullInt64
		tagsLocked, creatorsLocked              int
		wsTitle, wsDesc, wsCover                sql.NullString
		wsCoverURL                              sql.NullString
		wsYear, wsTotal, wsChapters             sql.NullInt64
		wsUnit, wsReleaseStatus                 sql.NullString
	)

	err := s.sqlDB.QueryRow(`
		SELECT
			w.title, w.year, w.description, w.cover_file, w.total, w.chapters, w.release_status,
			w.tags_locked, w.creators_locked,
			ws.title, ws.year, ws.description, ws.cover_file, ws.cover_url, ws.total, ws.chapters, ws.unit, ws.release_status
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(
		&wTitle, &wYear, &wDesc, &wCover, &wTotal, &wChapters, &wReleaseStatus,
		&tagsLocked, &creatorsLocked,
		&wsTitle, &wsYear, &wsDesc, &wsCover, &wsCoverURL, &wsTotal, &wsChapters, &wsUnit, &wsReleaseStatus,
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
	if wChapters.Valid {
		prev := "Chưa rõ"
		if wsChapters.Valid {
			prev = fmt.Sprintf("%d chương", wsChapters.Int64)
		}
		out = append(out, LockedFieldInfo{
			Field:         "chapters",
			SourcePreview: prev,
		})
	}
	if wReleaseStatus.Valid && category != "game" {
		prev := ReleaseStatusLabel(wsReleaseStatus.String)
		if prev == "" {
			prev = "Trống"
		}
		out = append(out, LockedFieldInfo{
			Field:         "release_status",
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
		if (!wsCover.Valid || strings.TrimSpace(wsCover.String) == "") &&
			(!wsCoverURL.Valid || strings.TrimSpace(wsCoverURL.String) == "") {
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
		if err != nil {
			return nil, fmt.Errorf("không đọc được studio/tác giả gốc từ nguồn: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			names = append(names, name)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		_ = rows.Close()
		out = append(out, LockedFieldInfo{
			Field:         "creators",
			SourcePreview: truncatePreview(strings.Join(names, ", "), 50),
		})
	}
	if tagsLocked == 1 {
		var cnt int
		if err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM work_tags WHERE work_uuid = ? AND origin = 'source'`, workUUID).Scan(&cnt); err != nil {
			return nil, err
		}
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
	var coverLocked int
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
			COALESCE(ws.cover_url, ''),
			CASE WHEN COALESCE(w.cover_file, '') != '' THEN 1 ELSE 0 END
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
		&coverLocked,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return SourceRefInfo{}, fmt.Errorf("tác phẩm này là bản nhập tay, chưa gắn nguồn để làm mới")
		}
		return SourceRefInfo{}, fmt.Errorf("không đọc được thông tin nguồn của tác phẩm: %w", err)
	}
	ref.CoverLocked = coverLocked == 1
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
			COALESCE(ws.cover_url, ''),
			CASE WHEN COALESCE(w.cover_file, '') != '' THEN 1 ELSE 0 END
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
		var coverLocked int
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
			&coverLocked,
		); err != nil {
			return nil, err
		}
		ref.CoverLocked = coverLocked == 1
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

	var srcYear, srcTotal, srcChapters, srcUnit, srcReleaseStatus, srcCoverFile any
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
	if category != "game" {
		if rs, err := NormalizeReleaseStatus(in.ReleaseStatus); err == nil && rs != "" {
			srcReleaseStatus = rs
		}
	}

	// Nếu người dùng đã thay ảnh bìa riêng (works.cover_file có giá trị), không giữ file ảnh nguồn thừa trên ổ đĩa.
	var oldCoversToRemove []string
	newCover := strings.TrimSpace(in.CoverFile)
	if oldUserCover.Valid && strings.TrimSpace(oldUserCover.String) != "" {
		srcCoverFile = nil
		if oldSourceCover.Valid && oldSourceCover.String != "" && oldSourceCover.String != oldUserCover.String {
			oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
		}
		if newCover != "" && newCover != oldUserCover.String {
			oldCoversToRemove = append(oldCoversToRemove, newCover)
		}
	} else {
		if newCover != "" {
			srcCoverFile = newCover
		} else if oldSourceCover.Valid && oldSourceCover.String != "" {
			srcCoverFile = oldSourceCover.String
		}
		if newCover != "" && oldSourceCover.Valid && oldSourceCover.String != "" &&
			oldSourceCover.String != newCover {
			oldCoversToRemove = append(oldCoversToRemove, oldSourceCover.String)
		}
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
		    release_status = ?,
		    site_url = ?,
		    raw_json = ?,
		    synced_at = ?
		WHERE work_uuid = ?
	`,
		srcTitle, NormalizeSearch(srcTitle), srcYear, strings.TrimSpace(in.Description),
		srcCoverFile, strings.TrimSpace(in.CoverURL), srcTotal, srcChapters, srcUnit, srcReleaseStatus,
		strings.TrimSpace(in.SiteURL), in.RawJSON, now, in.WorkUUID,
	); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật dữ liệu gốc từ nguồn: %w", err)
	}

	// 2. Tên phụ từ nguồn: chỉ thay origin='source', giữ nguyên toàn bộ origin='user' và tránh chèn trùng với tên phụ user đã có.
	if _, err := tx.Exec(`DELETE FROM aliases WHERE work_uuid = ? AND origin = 'source'`, in.WorkUUID); err != nil {
		return WorkDetail{}, nil, err
	}
	seenAliases := map[string]bool{}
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

	// 6. Checklist Vol / DLC: bổ sung phần mới, bỏ qua source_part_id đã có (kể cả hidden=1),
	// và khớp lại các mục có source_part_id = NULL theo số Vol (tập chính) hoặc nhãn (ngoại truyện)
	// để gán lại source_part_id và giữ nguyên done thay vì tạo trùng.
	type existingPartRow struct {
		uuid   string
		label  string
		spid   string
		pos    int
		done   int
		hidden int
	}
	existingOrdered := []existingPartRow{}
	existingBySPID := map[string]existingPartRow{}
	unclaimedByVol := map[int]existingPartRow{}
	unclaimedByLabel := map[string]existingPartRow{}
	claimedUUIDs := map[string]bool{}

	pRows, err := tx.Query(`
		SELECT uuid, label, COALESCE(source_part_id, ''), position, done, hidden
		FROM parts
		WHERE work_uuid = ?
		ORDER BY position ASC, uuid ASC
	`, in.WorkUUID)
	if err != nil {
		return WorkDetail{}, nil, err
	}
	for pRows.Next() {
		var row existingPartRow
		if err := pRows.Scan(&row.uuid, &row.label, &row.spid, &row.pos, &row.done, &row.hidden); err != nil {
			_ = pRows.Close()
			return WorkDetail{}, nil, err
		}
		existingOrdered = append(existingOrdered, row)
		if row.spid != "" {
			existingBySPID[row.spid] = row
		} else if category == "manga" || category == "novel" {
			// Cho cả dòng đã ẩn (hidden=1) tham gia khớp để tránh làm mới tạo lại Vol trùng;
			// ưu tiên dòng chưa ẩn (hidden=0) nếu cùng số Vol / nhãn.
			if volNum, ok := ExtractVolumeNumber("", row.label); ok {
				prev, exists := unclaimedByVol[volNum]
				if !exists || (prev.hidden == 1 && row.hidden == 0) {
					unclaimedByVol[volNum] = row
				}
			} else if lk := strings.ToLower(strings.TrimSpace(row.label)); lk != "" {
				prev, exists := unclaimedByLabel[lk]
				if !exists || (prev.hidden == 1 && row.hidden == 0) {
					unclaimedByLabel[lk] = row
				}
			}
		}
	}
	if err := pRows.Err(); err != nil {
		_ = pRows.Close()
		return WorkDetail{}, nil, err
	}
	_ = pRows.Close()

	// Helper tìm mục cũ (source_part_id = NULL) khớp theo số Vol hoặc theo nhãn ngoại truyện.
	findUnclaimedPart := func(spid, label string) (existingPartRow, bool) {
		if category != "manga" && category != "novel" {
			return existingPartRow{}, false
		}
		if volNum, ok := ExtractVolumeNumber(spid, label); ok {
			if row, exists := unclaimedByVol[volNum]; exists && !claimedUUIDs[row.uuid] {
				return row, true
			}
			return existingPartRow{}, false
		}
		if lk := strings.ToLower(strings.TrimSpace(label)); lk != "" {
			if row, exists := unclaimedByLabel[lk]; exists && !claimedUUIDs[row.uuid] {
				return row, true
			}
		}
		return existingPartRow{}, false
	}

	// Ưu tiên danh sách Parts tường minh từ nguồn (vd tập RanobeDB hoặc DLC RAWG);
	// nếu nguồn chỉ có tổng số vol (vd AniList) thì sinh Vol 1..N khi người dùng chưa khóa tổng số vol.
	var incomingParts []SourcePartInput
	if len(in.Parts) > 0 {
		if !workTotal.Valid || category == "game" {
			incomingParts = in.Parts
		}
	} else if (category == "manga" || category == "novel") && !workTotal.Valid && in.Unit == "volume" && in.Total != nil && *in.Total > 0 {
		incomingParts = NormalizeIncomingParts(category, nil, in.Total, in.Unit)
	}

	if len(incomingParts) > 0 {
		placedUUIDs := map[string]bool{}
		seenIncomingSPID := map[string]bool{}
		nextPos := 0

		for _, p := range incomingParts {
			label := strings.TrimSpace(p.Label)
			spid := strings.TrimSpace(p.SourcePartID)
			tooltip := strings.TrimSpace(p.Tooltip)
			if label == "" {
				continue
			}
			// Chống trùng SourcePartID trong cùng một payload từ nguồn.
			if spid != "" {
				if seenIncomingSPID[spid] {
					continue
				}
				seenIncomingSPID[spid] = true
			}
			nextPos++

			if spid != "" {
				if old, exists := existingBySPID[spid]; exists {
					placedUUIDs[old.uuid] = true
					if old.hidden == 0 {
						if _, err := tx.Exec(`
							UPDATE parts SET position = ?, label = ?, tooltip = ?
							WHERE uuid = ? AND work_uuid = ?
						`, nextPos, label, tooltip, old.uuid, in.WorkUUID); err != nil {
							return WorkDetail{}, nil, err
						}
					} else {
						if _, err := tx.Exec(`
							UPDATE parts SET position = ?
							WHERE uuid = ? AND work_uuid = ?
						`, nextPos, old.uuid, in.WorkUUID); err != nil {
							return WorkDetail{}, nil, err
						}
					}
					continue
				}
			}
			if old, matched := findUnclaimedPart(spid, label); matched {
				claimedUUIDs[old.uuid] = true
				placedUUIDs[old.uuid] = true
				if spid != "" {
					old.spid = spid
					existingBySPID[spid] = old
				}
				var spidVal any
				if spid != "" {
					spidVal = spid
				}
				if old.hidden == 1 {
					// Khớp lại dòng đã ẩn: chỉ gán lại source_part_id và cập nhật position, giữ nguyên hidden=1 và label cũ.
					if _, err := tx.Exec(`
						UPDATE parts SET position = ?, source_part_id = ?
						WHERE uuid = ? AND work_uuid = ?
					`, nextPos, spidVal, old.uuid, in.WorkUUID); err != nil {
						return WorkDetail{}, nil, err
					}
				} else {
					if _, err := tx.Exec(`
						UPDATE parts SET position = ?, source_part_id = ?, label = ?, tooltip = ?
						WHERE uuid = ? AND work_uuid = ?
					`, nextPos, spidVal, label, tooltip, old.uuid, in.WorkUUID); err != nil {
						return WorkDetail{}, nil, err
					}
				}
				continue
			}

			newUUID := uuid.NewString()
			placedUUIDs[newUUID] = true
			var spidVal any
			if spid != "" {
				spidVal = spid
			}
			if _, err := tx.Exec(`
				INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
				VALUES (?, ?, ?, ?, ?, ?, 0, 0)
			`, newUUID, in.WorkUUID, nextPos, label, tooltip, spidVal); err != nil {
				return WorkDetail{}, nil, err
			}
		}

		// Mục người dùng giữ lại (hoặc mục cũ không còn trong nguồn) xếp ở cuối theo thứ tự cũ.
		for _, old := range existingOrdered {
			if placedUUIDs[old.uuid] {
				continue
			}
			nextPos++
			if _, err := tx.Exec(`
				UPDATE parts SET position = ?
				WHERE uuid = ? AND work_uuid = ?
			`, nextPos, old.uuid, in.WorkUUID); err != nil {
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
		category     string
		oldUserCover sql.NullString
		srcCover     sql.NullString
		srcCoverURL  sql.NullString
		srcTotal     sql.NullInt64
		srcUnit      sql.NullString
		srcSource    sql.NullString
	)
	err := s.sqlDB.QueryRow(`
		SELECT
			w.category,
			w.cover_file,
			ws.cover_file,
			ws.cover_url,
			ws.total,
			ws.unit,
			ws.source
		FROM works w
		JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(&category, &oldUserCover, &srcCover, &srcCoverURL, &srcTotal, &srcUnit, &srcSource)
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
		if err == nil && (category == "manga" || category == "novel") {
			if srcUnit.String == "volume" && srcTotal.Valid && srcTotal.Int64 > 0 {
				var hasExplicitSourceParts int
				_ = tx.QueryRow(`SELECT COUNT(*) FROM parts WHERE work_uuid = ? AND source_part_id LIKE 'rdb-book-%'`, workUUID).Scan(&hasExplicitSourceParts)
				if strings.EqualFold(strings.TrimSpace(srcSource.String), "ranobedb") || hasExplicitSourceParts > 0 {
					// Với RanobeDB (đã có danh sách sách thật): không tự chèn thêm vol-* giả,
					// và xóa sạch mọi ô vol-* tạm chưa tick (done = 0) khi hoàn tác về nguồn.
					err = pruneExcessUncheckedManualVolsTx(tx, workUUID, 0)
				} else {
					err = syncVolumeChecklistTx(tx, workUUID, int(srcTotal.Int64))
				}
			} else {
				// Nguồn không có danh sách Vol (vd AniList chỉ có chapters hoặc chưa có tổng tập):
				// dọn sạch mọi ô vol-* tạm chưa tick (done = 0) khi hoàn tác về nguồn.
				err = pruneExcessUncheckedManualVolsTx(tx, workUUID, 0)
			}
		}
	case "chapters":
		_, err = tx.Exec(`UPDATE works SET chapters = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
	case "release_status":
		_, err = tx.Exec(`UPDATE works SET release_status = NULL, updated_at = ? WHERE uuid = ?`, now, workUUID)
	case "cover":
		// Không bao giờ xóa ảnh riêng của người dùng nếu nguồn có ảnh (cover_url) nhưng chưa có file cục bộ thay thế.
		if (!srcCover.Valid || strings.TrimSpace(srcCover.String) == "") &&
			srcCoverURL.Valid && strings.TrimSpace(srcCoverURL.String) != "" {
			return WorkDetail{}, nil, fmt.Errorf("chưa có file ảnh bìa gốc từ nguồn để hoàn tác (hãy kết nối mạng rồi thử lại)")
		}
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
		// Mở khóa tags_locked và chỉ xóa các tag nguồn cũ bị khóa (origin='locked_source');
		// tuyệt đối KHÔNG xóa tag cá nhân (origin='user') của người dùng.
		_, err = tx.Exec(`UPDATE works SET tags_locked = 0, updated_at = ? WHERE uuid = ?`, now, workUUID)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM work_tags WHERE work_uuid = ? AND origin = 'locked_source'`, workUUID)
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

// SetSourceCoverFile cập nhật tên file ảnh bìa nguồn trong work_sources (dùng khi hoàn tác bìa và tải lại từ cover_url).
func (s *Store) SetSourceCoverFile(workUUID, coverFile string) error {
	var val any
	if c := strings.TrimSpace(coverFile); c != "" {
		val = c
	}
	_, err := s.sqlDB.Exec(`UPDATE work_sources SET cover_file = ? WHERE work_uuid = ?`, val, workUUID)
	return err
}

// CountShadowedSourceCovers đếm số tác phẩm đang có file ảnh nguồn bị che bởi ảnh bìa riêng của người dùng.
func (s *Store) CountShadowedSourceCovers() (int, error) {
	var count int
	err := s.sqlDB.QueryRow(`
		SELECT COUNT(*)
		FROM work_sources ws
		JOIN works w ON w.uuid = ws.work_uuid
		WHERE COALESCE(w.cover_file, '') != ''
		  AND COALESCE(ws.cover_file, '') != ''
		  AND w.cover_file != ws.cover_file
	`).Scan(&count)
	return count, err
}

// CleanupShadowedSourceCovers dọn tham chiếu work_sources.cover_file của các tác phẩm đã được người dùng
// thay ảnh bìa riêng (works.cover_file khác rỗng và khác ws.cover_file), trả về danh sách file cũ để xóa khỏi đĩa.
func (s *Store) CleanupShadowedSourceCovers() ([]string, error) {
	rows, err := s.sqlDB.Query(`
		SELECT ws.work_uuid, ws.cover_file
		FROM work_sources ws
		JOIN works w ON w.uuid = ws.work_uuid
		WHERE COALESCE(w.cover_file, '') != ''
		  AND COALESCE(ws.cover_file, '') != ''
		  AND w.cover_file != ws.cover_file
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct {
		workUUID string
		file     string
	}
	var targets []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.workUUID, &p.file); err != nil {
			return nil, err
		}
		targets = append(targets, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	if len(targets) == 0 {
		return nil, nil
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	files := make([]string, 0, len(targets))
	for _, t := range targets {
		if _, err := tx.Exec(`UPDATE work_sources SET cover_file = NULL WHERE work_uuid = ?`, t.workUUID); err != nil {
			return nil, err
		}
		files = append(files, t.file)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return files, nil
}
