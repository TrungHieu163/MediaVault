package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SeriesInfo là dòng tóm tắt gọn cho danh sách Series trong hộp thoại quản lý.
type SeriesInfo struct {
	UUID        string `json:"uuid"`
	Name        string `json:"name"`
	MemberCount int    `json:"memberCount"`
	UpdatedAt   string `json:"updatedAt"`
}

// SeriesMember biểu diễn một tác phẩm nằm trong nhóm Series kèm nhãn vai trò ngắn.
type SeriesMember struct {
	Work WorkSummary `json:"work"`
	Role string      `json:"role"`
}

// SeriesDetail chứa thông tin đầy đủ của một nhóm Series và toàn bộ thành viên.
type SeriesDetail struct {
	UUID      string         `json:"uuid"`
	Name      string         `json:"name"`
	UpdatedAt string         `json:"updatedAt"`
	Members   []SeriesMember `json:"members"`
}

// SeriesSuggestion biểu diễn 1 gợi ý nối từ dữ liệu relations của API (AniList / RAWG)
// với một tác phẩm khác đã có sẵn trong thư viện. Chỉ có hiệu lực khi người dùng xác nhận.
type SeriesSuggestion struct {
	TargetWork       WorkSummary `json:"targetWork"`
	RelationCode     string      `json:"relationCode"`
	RelationLabel    string      `json:"relationLabel"`
	TargetSeriesUUID string      `json:"targetSeriesUuid"`
	TargetSeriesName string      `json:"targetSeriesName"`
}

// ListSeries trả về toàn bộ nhóm Series cùng số lượng tác phẩm trong mỗi nhóm.
func (s *Store) ListSeries() ([]SeriesInfo, error) {
	rows, err := s.sqlDB.Query(`
		SELECT s.uuid, s.name, s.updated_at, COUNT(sm.work_uuid) AS member_count
		FROM series s
		LEFT JOIN series_members sm ON sm.series_uuid = s.uuid
		GROUP BY s.uuid
		ORDER BY s.name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("không thể đọc danh sách Series: %w", err)
	}
	defer rows.Close()

	list := []SeriesInfo{}
	for rows.Next() {
		var item SeriesInfo
		if err := rows.Scan(&item.UUID, &item.Name, &item.UpdatedAt, &item.MemberCount); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetSeriesDetail đọc thông tin một Series cùng toàn bộ tác phẩm thành viên.
func (s *Store) GetSeriesDetail(seriesUUID string) (SeriesDetail, error) {
	var d SeriesDetail
	err := s.sqlDB.QueryRow(`SELECT uuid, name, updated_at FROM series WHERE uuid = ?`, seriesUUID).Scan(
		&d.UUID, &d.Name, &d.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return SeriesDetail{}, fmt.Errorf("không tìm thấy nhóm Series")
		}
		return SeriesDetail{}, fmt.Errorf("không thể đọc Series: %w", err)
	}

	rows, err := s.sqlDB.Query(`
		SELECT
			sm.role,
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
		FROM series_members sm
		JOIN works w ON w.uuid = sm.work_uuid
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE sm.series_uuid = ?
		ORDER BY COALESCE(w.year, ws.year, 9999) ASC, COALESCE(w.title_search, ws.title_search, '') ASC
	`, seriesUUID)
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể đọc thành viên Series: %w", err)
	}
	defer rows.Close()

	d.Members = []SeriesMember{}
	for rows.Next() {
		var m SeriesMember
		var year, total, chapters sql.NullInt64
		if err := rows.Scan(
			&m.Role,
			&m.Work.UUID,
			&m.Work.Category,
			&m.Work.Status,
			&m.Work.Title,
			&year,
			&m.Work.CoverFile,
			&m.Work.Source,
			&m.Work.Creator,
			&total,
			&chapters,
			&m.Work.Unit,
			&m.Work.Progress,
			&m.Work.PartsTotal,
			&m.Work.PartsDone,
			&m.Work.CreatedAt,
			&m.Work.UpdatedAt,
		); err != nil {
			return SeriesDetail{}, err
		}
		if year.Valid {
			y := int(year.Int64)
			m.Work.Year = &y
		}
		if total.Valid {
			t := int(total.Int64)
			m.Work.Total = &t
		}
		if chapters.Valid {
			ch := int(chapters.Int64)
			m.Work.Chapters = &ch
		}
		d.Members = append(d.Members, m)
	}
	if err := rows.Err(); err != nil {
		return SeriesDetail{}, err
	}
	return d, nil
}

// CreateSeries tạo một nhóm Series mới.
func (s *Store) CreateSeries(name string) (SeriesDetail, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return SeriesDetail{}, fmt.Errorf("tên Series không được để trống")
	}

	id := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.sqlDB.Exec(`INSERT INTO series (uuid, name, updated_at) VALUES (?, ?, ?)`, id, trimmed, now); err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể tạo Series: %w", err)
	}
	return s.GetSeriesDetail(id)
}

// RenameSeries đổi tên một nhóm Series.
func (s *Store) RenameSeries(seriesUUID, newName string) (SeriesDetail, error) {
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return SeriesDetail{}, fmt.Errorf("tên Series không được để trống")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.sqlDB.Exec(`UPDATE series SET name = ?, updated_at = ? WHERE uuid = ?`, trimmed, now, seriesUUID)
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể đổi tên Series: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return SeriesDetail{}, fmt.Errorf("không tìm thấy nhóm Series")
	}
	return s.GetSeriesDetail(seriesUUID)
}

// DeleteSeries xóa nhóm Series (chỉ xóa liên kết series_members, KHÔNG bao giờ xóa tác phẩm).
func (s *Store) DeleteSeries(seriesUUID string) error {
	res, err := s.sqlDB.Exec(`DELETE FROM series WHERE uuid = ?`, seriesUUID)
	if err != nil {
		return fmt.Errorf("không thể xóa Series: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("không tìm thấy nhóm Series để xóa")
	}
	return nil
}

// AddWorkToSeries gắn tác phẩm vào nhóm Series (mỗi tác phẩm tối đa 1 Series; nếu đang ở Series khác sẽ chuyển sang).
func (s *Store) AddWorkToSeries(seriesUUID, workUUID, role string) (SeriesDetail, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	role = strings.TrimSpace(role)

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return SeriesDetail{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM series WHERE uuid = ?`, seriesUUID).Scan(&exists); err != nil || exists == 0 {
		return SeriesDetail{}, fmt.Errorf("không tìm thấy nhóm Series")
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM works WHERE uuid = ?`, workUUID).Scan(&exists); err != nil || exists == 0 {
		return SeriesDetail{}, fmt.Errorf("không tìm thấy tác phẩm")
	}

	// Gỡ khỏi Series cũ (nếu có) để bảo đảm ràng buộc 1 Series mỗi tác phẩm.
	if _, err := tx.Exec(`DELETE FROM series_members WHERE work_uuid = ?`, workUUID); err != nil {
		return SeriesDetail{}, err
	}
	if _, err := tx.Exec(`
		INSERT INTO series_members (series_uuid, work_uuid, role)
		VALUES (?, ?, ?)
	`, seriesUUID, workUUID, role); err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể thêm tác phẩm vào Series: %w", err)
	}
	if _, err := tx.Exec(`UPDATE series SET updated_at = ? WHERE uuid = ?`, now, seriesUUID); err != nil {
		return SeriesDetail{}, err
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return SeriesDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return SeriesDetail{}, err
	}
	return s.GetSeriesDetail(seriesUUID)
}

// UpdateSeriesMemberRole sửa nhãn vai trò ngắn của một tác phẩm trong Series.
func (s *Store) UpdateSeriesMemberRole(seriesUUID, workUUID, role string) (SeriesDetail, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.sqlDB.Exec(`
		UPDATE series_members SET role = ? WHERE series_uuid = ? AND work_uuid = ?
	`, strings.TrimSpace(role), seriesUUID, workUUID)
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể cập nhật vai trò: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return SeriesDetail{}, fmt.Errorf("tác phẩm không thuộc Series này")
	}
	_, _ = s.sqlDB.Exec(`UPDATE series SET updated_at = ? WHERE uuid = ?`, now, seriesUUID)
	_, _ = s.sqlDB.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID)
	return s.GetSeriesDetail(seriesUUID)
}

// RemoveWorkFromSeries gỡ một tác phẩm khỏi nhóm Series (không xóa tác phẩm hay Series).
func (s *Store) RemoveWorkFromSeries(seriesUUID, workUUID string) (SeriesDetail, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.sqlDB.Exec(`DELETE FROM series_members WHERE series_uuid = ? AND work_uuid = ?`, seriesUUID, workUUID); err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể gỡ tác phẩm khỏi Series: %w", err)
	}
	_, _ = s.sqlDB.Exec(`UPDATE series SET updated_at = ? WHERE uuid = ?`, now, seriesUUID)
	_, _ = s.sqlDB.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID)
	return s.GetSeriesDetail(seriesUUID)
}

// AcceptSeriesSuggestion xác nhận một gợi ý nối giữa workUUID và targetWorkUUID:
// - Nếu workUUID đã có Series -> đưa targetWorkUUID vào Series đó.
// - Nếu targetWorkUUID đã có Series -> đưa workUUID vào Series của targetWorkUUID.
// - Nếu cả hai chưa có Series -> tạo Series mới lấy tên từ tác phẩm hiện tại (hoặc gợi ý) và gắn cả hai vào.
func (s *Store) AcceptSeriesSuggestion(workUUID, targetWorkUUID, suggestedRole string) (SeriesDetail, error) {
	if workUUID == targetWorkUUID {
		return SeriesDetail{}, fmt.Errorf("không thể nối tác phẩm với chính nó")
	}

	w1, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return SeriesDetail{}, err
	}
	w2, err := s.GetWorkDetail(targetWorkUUID)
	if err != nil {
		return SeriesDetail{}, err
	}

	role := strings.TrimSpace(suggestedRole)
	if role == "Cùng series" {
		role = ""
	}
	selfRole := inverseSeriesRole(role)

	// Trường hợp 1: work hiện tại đã thuộc 1 Series -> thêm target vào Series đó.
	// Nếu work hiện tại chưa có nhãn vai trò và suy được vai trò đối xứng chắc chắn, tự điền bổ sung (không ghi đè vai trò cũ).
	if w1.Series != nil {
		if _, err := s.AddWorkToSeries(w1.Series.UUID, targetWorkUUID, role); err != nil {
			return SeriesDetail{}, err
		}
		if selfRole != "" && seriesMemberRole(w1.Series, workUUID) == "" {
			if _, err := s.UpdateSeriesMemberRole(w1.Series.UUID, workUUID, selfRole); err != nil {
				return SeriesDetail{}, err
			}
		}
		return s.GetSeriesDetail(w1.Series.UUID)
	}
	// Trường hợp 2: target đã thuộc 1 Series -> thêm work hiện tại vào Series của target với vai trò đối xứng (nếu chắc chắn).
	// Nếu target chưa có nhãn vai trò thì tự điền nhãn gợi ý (không ghi đè vai trò đã có sẵn).
	if w2.Series != nil {
		if _, err := s.AddWorkToSeries(w2.Series.UUID, workUUID, selfRole); err != nil {
			return SeriesDetail{}, err
		}
		if role != "" && seriesMemberRole(w2.Series, targetWorkUUID) == "" {
			if _, err := s.UpdateSeriesMemberRole(w2.Series.UUID, targetWorkUUID, role); err != nil {
				return SeriesDetail{}, err
			}
		}
		return s.GetSeriesDetail(w2.Series.UUID)
	}

	// Trường hợp 3: cả 2 đều chưa có Series -> tạo Series mới và thêm cả 2 thành viên trong 1 transaction duy nhất.
	seriesName := strings.TrimSpace(w1.Title)
	if strings.EqualFold(role, "Nguyên tác") || strings.EqualFold(role, "Bản gốc") {
		seriesName = strings.TrimSpace(w2.Title)
	}
	if seriesName == "" {
		return SeriesDetail{}, fmt.Errorf("tên Series không được để trống")
	}

	seriesID := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return SeriesDetail{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec(`INSERT INTO series (uuid, name, updated_at) VALUES (?, ?, ?)`, seriesID, seriesName, now); err != nil {
		return SeriesDetail{}, fmt.Errorf("không thể tạo Series: %w", err)
	}
	for _, member := range []struct {
		workUUID string
		role     string
	}{
		{workUUID: workUUID, role: selfRole},
		{workUUID: targetWorkUUID, role: role},
	} {
		if _, err := tx.Exec(`DELETE FROM series_members WHERE work_uuid = ?`, member.workUUID); err != nil {
			return SeriesDetail{}, err
		}
		if _, err := tx.Exec(`
			INSERT INTO series_members (series_uuid, work_uuid, role)
			VALUES (?, ?, ?)
		`, seriesID, member.workUUID, member.role); err != nil {
			return SeriesDetail{}, fmt.Errorf("không thể thêm tác phẩm vào Series: %w", err)
		}
		if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, member.workUUID); err != nil {
			return SeriesDetail{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SeriesDetail{}, err
	}
	return s.GetSeriesDetail(seriesID)
}

func (s *Store) getWorkSeriesDetail(workUUID string) (*SeriesDetail, error) {
	var seriesUUID string
	err := s.sqlDB.QueryRow(`SELECT series_uuid FROM series_members WHERE work_uuid = ?`, workUUID).Scan(&seriesUUID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("không đọc được Series của tác phẩm: %w", err)
	}
	detail, err := s.GetSeriesDetail(seriesUUID)
	if err != nil {
		return nil, err
	}
	return &detail, nil
}

// getSeriesSuggestions tìm các tác phẩm khác đã có sẵn trong thư viện mà dữ liệu relations của API
// (AniList / RAWG / RanobeDB) báo có liên quan tới workUUID nhưng chưa nằm chung Series.
// Hỗ trợ cả đối chiếu chéo offline giữa Light Novel RanobeDB và Anime/Manga AniList qua anilist_id trong raw_json.
func (s *Store) getSeriesSuggestions(workUUID string, currentSeriesUUID string) ([]SeriesSuggestion, error) {
	// Kiểm tra tác phẩm hiện tại có gắn nguồn không.
	var mySource, mySourceType, mySourceID, myRawJSON string
	err := s.sqlDB.QueryRow(`
		SELECT source, source_type, source_id, COALESCE(raw_json, '') FROM work_sources WHERE work_uuid = ?
	`, workUUID).Scan(&mySource, &mySourceType, &mySourceID, &myRawJSON)
	if err == sql.ErrNoRows {
		return []SeriesSuggestion{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("không kiểm tra được nguồn cho gợi ý Series: %w", err)
	}

	// Tìm 2 chiều:
	// - Chiều đi: workUUID -> target (sr.work_uuid = workUUID)
	// - Chiều về: target -> workUUID (sr.target = mySource/mySourceType/mySourceID)
	rows, err := s.sqlDB.Query(`
		SELECT
			cand.target_uuid,
			cand.rel_code,
			COALESCE(sm.series_uuid, '') AS target_series_uuid,
			COALESCE(ser.name, '') AS target_series_name,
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
		FROM (
			-- Chiều đi: tác phẩm hiện tại trỏ tới tác phẩm đích
			SELECT ws2.work_uuid AS target_uuid, sr.relation AS rel_code, 0 AS prio
			FROM source_relations sr
			JOIN work_sources ws2
			  ON ws2.source = sr.source
			 AND ws2.source_type = sr.target_source_type
			 AND ws2.source_id = sr.target_source_id
			WHERE sr.work_uuid = ?
			  AND ws2.work_uuid != ?

			UNION ALL

			-- Chiều về: tác phẩm khác trỏ ngược về tác phẩm hiện tại
			SELECT sr.work_uuid AS target_uuid,
			       CASE sr.relation
			           WHEN 'SOURCE'     THEN 'ADAPTATION'
			           WHEN 'ADAPTATION' THEN 'SOURCE'
			           WHEN 'PREQUEL'    THEN 'SEQUEL'
			           WHEN 'SEQUEL'     THEN 'PREQUEL'
			           WHEN 'PARENT'     THEN 'SIDE_STORY'
			           WHEN 'SIDE_STORY' THEN 'PARENT'
			           WHEN 'SPIN_OFF'   THEN 'PARENT'
			           ELSE sr.relation
			       END AS rel_code,
			       1 AS prio
			FROM source_relations sr
			WHERE sr.source = ?
			  AND sr.target_source_type = ?
			  AND sr.target_source_id = ?
			  AND sr.work_uuid != ?
		) cand
		JOIN works w ON w.uuid = cand.target_uuid
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		LEFT JOIN series_members sm ON sm.work_uuid = w.uuid
		LEFT JOIN series ser ON ser.uuid = sm.series_uuid
		ORDER BY cand.prio ASC, COALESCE(w.year, ws.year, 9999) ASC, eff_title COLLATE NOCASE ASC
	`, workUUID, workUUID, mySource, mySourceType, mySourceID, workUUID)
	if err != nil {
		return nil, fmt.Errorf("không thể tìm gợi ý nối Series: %w", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	out := []SeriesSuggestion{}
	for rows.Next() {
		var sg SeriesSuggestion
		var year, total, chapters sql.NullInt64
		if err := rows.Scan(
			&sg.TargetWork.UUID,
			&sg.RelationCode,
			&sg.TargetSeriesUUID,
			&sg.TargetSeriesName,
			&sg.TargetWork.Category,
			&sg.TargetWork.Status,
			&sg.TargetWork.Title,
			&year,
			&sg.TargetWork.CoverFile,
			&sg.TargetWork.Source,
			&sg.TargetWork.Creator,
			&total,
			&chapters,
			&sg.TargetWork.Unit,
			&sg.TargetWork.Progress,
			&sg.TargetWork.PartsTotal,
			&sg.TargetWork.PartsDone,
			&sg.TargetWork.CreatedAt,
			&sg.TargetWork.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if seen[sg.TargetWork.UUID] {
			continue
		}
		// Bỏ qua nếu đã nằm chung Series với tác phẩm hiện tại.
		if currentSeriesUUID != "" && sg.TargetSeriesUUID == currentSeriesUUID {
			continue
		}
		seen[sg.TargetWork.UUID] = true
		if year.Valid {
			y := int(year.Int64)
			sg.TargetWork.Year = &y
		}
		if total.Valid {
			t := int(total.Int64)
			sg.TargetWork.Total = &t
		}
		if chapters.Valid {
			ch := int(chapters.Int64)
			sg.TargetWork.Chapters = &ch
		}
		sg.RelationLabel = relationCodeToVietnamese(sg.RelationCode)
		out = append(out, sg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	// Đối chiếu chéo offline giữa Light Novel RanobeDB và Anime/Manga/Novel AniList thông qua anilist_id lưu sẵn trong raw_json.
	crossCands, err := s.findCrossSourceSeriesCandidates(workUUID, mySource, mySourceType, mySourceID, myRawJSON)
	if err != nil {
		return nil, err
	}
	crossAdded := []SeriesSuggestion{}
	for _, cand := range crossCands {
		if seen[cand.targetUUID] || cand.targetUUID == workUUID {
			continue
		}
		sg, ok, err := s.loadSeriesSuggestionByWorkUUID(cand.targetUUID, cand.relCode)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if currentSeriesUUID != "" && sg.TargetSeriesUUID == currentSeriesUUID {
			continue
		}
		seen[sg.TargetWork.UUID] = true
		crossAdded = append(crossAdded, sg)
	}
	if len(crossAdded) > 0 {
		sort.SliceStable(crossAdded, func(i, j int) bool {
			yi, yj := 9999, 9999
			if crossAdded[i].TargetWork.Year != nil {
				yi = *crossAdded[i].TargetWork.Year
			}
			if crossAdded[j].TargetWork.Year != nil {
				yj = *crossAdded[j].TargetWork.Year
			}
			if yi != yj {
				return yi < yj
			}
			return strings.ToLower(crossAdded[i].TargetWork.Title) < strings.ToLower(crossAdded[j].TargetWork.Title)
		})
		out = append(out, crossAdded...)
	}

	return out, nil
}

type crossSeriesCandidate struct {
	targetUUID string
	relCode    string
}

func (s *Store) findCrossSourceSeriesCandidates(workUUID, mySource, mySourceType, mySourceID, myRawJSON string) ([]crossSeriesCandidate, error) {
	cands := []crossSeriesCandidate{}

	if mySource == "ranobedb" && mySourceType == "novel" {
		// 1. Chiều về: Anime/Manga/Novel AniList trong thư viện có source_relations trỏ tới novel:<anilist_id> của bộ RanobeDB này.
		if myAniID := parseRanobeDBAniListID(myRawJSON); myAniID != "" {
			rows, err := s.sqlDB.Query(`
				SELECT sr.work_uuid, sr.relation
				FROM source_relations sr
				WHERE sr.source = 'anilist'
				  AND sr.target_source_type = 'novel'
				  AND sr.target_source_id = ?
				  AND sr.work_uuid != ?
			`, myAniID, workUUID)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var targetUUID, rel string
				if err := rows.Scan(&targetUUID, &rel); err != nil {
					_ = rows.Close()
					return nil, err
				}
				cands = append(cands, crossSeriesCandidate{
					targetUUID: targetUUID,
					relCode:    invertRelationCode(rel),
				})
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, err
			}
			_ = rows.Close()
		}

		// 2. Chiều đi: child_series trong raw_json của RanobeDB có anilist_id khớp với Novel AniList đang có trong thư viện.
		for _, child := range parseRanobeDBChildAniListRelations(myRawJSON) {
			rows, err := s.sqlDB.Query(`
				SELECT work_uuid FROM work_sources
				WHERE source = 'anilist' AND source_type = 'novel' AND source_id = ? AND work_uuid != ?
			`, child.aniListID, workUUID)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var targetUUID string
				if err := rows.Scan(&targetUUID); err != nil {
					_ = rows.Close()
					return nil, err
				}
				cands = append(cands, crossSeriesCandidate{
					targetUUID: targetUUID,
					relCode:    child.relCode,
				})
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, err
			}
			_ = rows.Close()
		}
		return cands, nil
	}

	if mySource == "anilist" {
		// Thu thập tất cả target novel trên AniList mà tác phẩm này trỏ tới.
		relRows, err := s.sqlDB.Query(`
			SELECT target_source_id, relation
			FROM source_relations
			WHERE work_uuid = ?
			  AND source = 'anilist'
			  AND target_source_type = 'novel'
		`, workUUID)
		if err != nil {
			return nil, err
		}
		targetRelByAniID := map[string]string{}
		for relRows.Next() {
			var tid, rel string
			if err := relRows.Scan(&tid, &rel); err != nil {
				_ = relRows.Close()
				return nil, err
			}
			if _, exists := targetRelByAniID[tid]; !exists {
				targetRelByAniID[tid] = rel
			}
		}
		if err := relRows.Err(); err != nil {
			_ = relRows.Close()
			return nil, err
		}
		_ = relRows.Close()

		needScanRDB := len(targetRelByAniID) > 0 || (mySourceType == "novel" && mySourceID != "")
		if !needScanRDB {
			return cands, nil
		}

		rdbRows, err := s.sqlDB.Query(`
			SELECT work_uuid, COALESCE(raw_json, '')
			FROM work_sources
			WHERE source = 'ranobedb'
			  AND source_type = 'novel'
			  AND COALESCE(raw_json, '') != ''
			  AND work_uuid != ?
		`, workUUID)
		if err != nil {
			return nil, err
		}
		for rdbRows.Next() {
			var rdbUUID, raw string
			if err := rdbRows.Scan(&rdbUUID, &raw); err != nil {
				_ = rdbRows.Close()
				return nil, err
			}
			if len(targetRelByAniID) > 0 {
				if aniID := parseRanobeDBAniListID(raw); aniID != "" {
					if rel, ok := targetRelByAniID[aniID]; ok {
						cands = append(cands, crossSeriesCandidate{
							targetUUID: rdbUUID,
							relCode:    rel,
						})
					}
				}
			}
			// Chiều về: bộ RanobeDB này có child_series trỏ tới Novel AniList hiện tại.
			if mySourceType == "novel" && mySourceID != "" {
				for _, child := range parseRanobeDBChildAniListRelations(raw) {
					if child.aniListID == mySourceID {
						cands = append(cands, crossSeriesCandidate{
							targetUUID: rdbUUID,
							relCode:    invertRelationCode(child.relCode),
						})
					}
				}
			}
		}
		if err := rdbRows.Err(); err != nil {
			_ = rdbRows.Close()
			return nil, err
		}
		_ = rdbRows.Close()
	}

	return cands, nil
}

func (s *Store) loadSeriesSuggestionByWorkUUID(targetUUID, relCode string) (SeriesSuggestion, bool, error) {
	var sg SeriesSuggestion
	var year, total, chapters sql.NullInt64
	err := s.sqlDB.QueryRow(`
		SELECT
			w.uuid,
			COALESCE(sm.series_uuid, '') AS target_series_uuid,
			COALESCE(ser.name, '') AS target_series_name,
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
		LEFT JOIN series_members sm ON sm.work_uuid = w.uuid
		LEFT JOIN series ser ON ser.uuid = sm.series_uuid
		WHERE w.uuid = ?
	`, targetUUID).Scan(
		&sg.TargetWork.UUID,
		&sg.TargetSeriesUUID,
		&sg.TargetSeriesName,
		&sg.TargetWork.Category,
		&sg.TargetWork.Status,
		&sg.TargetWork.Title,
		&year,
		&sg.TargetWork.CoverFile,
		&sg.TargetWork.Source,
		&sg.TargetWork.Creator,
		&total,
		&chapters,
		&sg.TargetWork.Unit,
		&sg.TargetWork.Progress,
		&sg.TargetWork.PartsTotal,
		&sg.TargetWork.PartsDone,
		&sg.TargetWork.CreatedAt,
		&sg.TargetWork.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return SeriesSuggestion{}, false, nil
	}
	if err != nil {
		return SeriesSuggestion{}, false, err
	}
	if year.Valid {
		y := int(year.Int64)
		sg.TargetWork.Year = &y
	}
	if total.Valid {
		t := int(total.Int64)
		sg.TargetWork.Total = &t
	}
	if chapters.Valid {
		ch := int(chapters.Int64)
		sg.TargetWork.Chapters = &ch
	}
	sg.RelationCode = relCode
	sg.RelationLabel = relationCodeToVietnamese(relCode)
	return sg, true, nil
}

type ranobeChildAniListRel struct {
	aniListID string
	relCode   string
}

func parseRanobeDBChildAniListRelations(rawJSON string) []ranobeChildAniListRel {
	if strings.TrimSpace(rawJSON) == "" {
		return nil
	}
	type childItem struct {
		RelationType string `json:"relation_type"`
		AniListID    *int   `json:"anilist_id"`
	}
	var parsed struct {
		ChildSeries []childItem `json:"child_series"`
		Series      *struct {
			ChildSeries []childItem `json:"child_series"`
		} `json:"series"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return nil
	}
	children := parsed.ChildSeries
	if len(children) == 0 && parsed.Series != nil {
		children = parsed.Series.ChildSeries
	}
	out := make([]ranobeChildAniListRel, 0, len(children))
	for _, cs := range children {
		if cs.AniListID == nil || *cs.AniListID <= 0 {
			continue
		}
		var code string
		switch strings.ToLower(strings.TrimSpace(cs.RelationType)) {
		case "prequel":
			code = "PREQUEL"
		case "sequel":
			code = "SEQUEL"
		case "side story":
			code = "SIDE_STORY"
		case "spin-off":
			code = "SPIN_OFF"
		case "parent story", "main story":
			code = "PARENT"
		default:
			continue
		}
		out = append(out, ranobeChildAniListRel{
			aniListID: strconv.Itoa(*cs.AniListID),
			relCode:   code,
		})
	}
	return out
}

func invertRelationCode(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "SOURCE":
		return "ADAPTATION"
	case "ADAPTATION":
		return "SOURCE"
	case "PREQUEL":
		return "SEQUEL"
	case "SEQUEL":
		return "PREQUEL"
	case "PARENT":
		return "SIDE_STORY"
	case "SIDE_STORY", "SPIN_OFF":
		return "PARENT"
	default:
		return strings.ToUpper(strings.TrimSpace(code))
	}
}

func inverseSeriesRole(targetRole string) string {
	switch strings.ToLower(strings.TrimSpace(targetRole)) {
	case "nguyên tác":
		return "Chuyển thể"
	case "bản gốc":
		return "Ngoại truyện"
	case "ngoại truyện":
		return "Bản gốc"
	case "phần trước":
		return "Phần tiếp theo"
	case "phần tiếp theo":
		return "Phần trước"
	default:
		return ""
	}
}

func seriesMemberRole(ser *SeriesDetail, workUUID string) string {
	if ser == nil {
		return ""
	}
	for _, m := range ser.Members {
		if m.Work.UUID == workUUID {
			return strings.TrimSpace(m.Role)
		}
	}
	return ""
}

func relationCodeToVietnamese(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "SOURCE":
		return "Nguyên tác"
	case "ADAPTATION":
		return "Chuyển thể"
	case "PARENT":
		return "Bản gốc"
	case "PREQUEL":
		return "Phần trước"
	case "SEQUEL":
		return "Phần tiếp theo"
	case "SIDE_STORY", "SPIN_OFF":
		return "Ngoại truyện"
	case "SERIES":
		return "Cùng series"
	default:
		return "Liên quan"
	}
}
