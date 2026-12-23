package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// PartItem biểu diễn 1 Vol (Manga/Novel) hoặc 1 DLC/bản mở rộng (Game) đang hiển thị trong checklist.
type PartItem struct {
	UUID         string `json:"uuid"`
	Position     int    `json:"position"`
	Label        string `json:"label"`
	SourcePartID string `json:"sourcePartId"`
	Done         bool   `json:"done"`
}

// ProgressActionResult trả về chi tiết mới và cờ gợi ý chuyển sang Đã hoàn thành (KHÔNG tự chuyển).
type ProgressActionResult struct {
	Detail          WorkDetail `json:"detail"`
	SuggestComplete bool       `json:"suggestComplete"`
}

// listVisibleParts đọc danh sách Vol/DLC chưa bị ẩn của tác phẩm.
func (s *Store) listVisibleParts(workUUID string) ([]PartItem, error) {
	rows, err := s.sqlDB.Query(`
		SELECT uuid, position, label, COALESCE(source_part_id, ''), done
		FROM parts
		WHERE work_uuid = ? AND hidden = 0
		ORDER BY position ASC, uuid ASC
	`, workUUID)
	if err != nil {
		return nil, fmt.Errorf("không đọc được danh sách tiến độ: %w", err)
	}
	defer rows.Close()

	items := []PartItem{}
	for rows.Next() {
		var p PartItem
		var done int
		if err := rows.Scan(&p.UUID, &p.Position, &p.Label, &p.SourcePartID, &done); err != nil {
			return nil, err
		}
		p.Done = done == 1
		items = append(items, p)
	}
	return items, rows.Err()
}

// syncVolumeChecklistTx bảo đảm các mục Vol 1..totalVol tồn tại trong bảng parts
// và KHÔNG BAO GIỜ xóa bất kỳ Vol nào đã đánh dấu hoàn thành (done = 1).
func syncVolumeChecklistTx(tx *sql.Tx, workUUID string, totalVol int) error {
	if totalVol <= 0 {
		return nil
	}

	existing := map[string]bool{}
	rows, err := tx.Query(`SELECT COALESCE(source_part_id, '') FROM parts WHERE work_uuid = ?`, workUUID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var spid string
		if err := rows.Scan(&spid); err == nil && spid != "" {
			existing[spid] = true
		}
	}
	rows.Close()

	for i := 1; i <= totalVol; i++ {
		spid := fmt.Sprintf("vol-%d", i)
		if existing[spid] {
			// Bỏ ẩn nếu trước đó từng bị ẩn.
			if _, err := tx.Exec(`UPDATE parts SET hidden = 0, position = ? WHERE work_uuid = ? AND source_part_id = ?`, i, workUUID, spid); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO parts (uuid, work_uuid, position, label, source_part_id, done, hidden)
			VALUES (?, ?, ?, ?, ?, 0, 0)
		`, uuid.NewString(), workUUID, i, fmt.Sprintf("Vol %d", i), spid); err != nil {
			return err
		}
	}

	// Nếu người dùng giảm tổng số vol, chỉ xóa các vol > totalVol CHƯA từng đánh dấu (done = 0).
	if _, err := tx.Exec(`
		DELETE FROM parts
		WHERE work_uuid = ?
		  AND source_part_id LIKE 'vol-%'
		  AND position > ?
		  AND done = 0
	`, workUUID, totalVol); err != nil {
		return err
	}
	return nil
}

// SetWorkProgress cập nhật trực tiếp bộ đếm tiến độ (Anime hoặc Manga/Novel chưa có checklist Vol).
func (s *Store) SetWorkProgress(workUUID string, progress int, unit string) (ProgressActionResult, error) {
	if progress < 0 {
		progress = 0
	}

	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	if detail.Category == "game" {
		return ProgressActionResult{}, fmt.Errorf("mục Game dùng checklist DLC, không dùng bộ đếm")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	unit = strings.TrimSpace(unit)
	if unit != "" && unit != "episode" && unit != "volume" && unit != "chapter" {
		return ProgressActionResult{}, fmt.Errorf("đơn vị tiến độ không hợp lệ: %q", unit)
	}

	if detail.Category == "manga" || detail.Category == "novel" {
		if unit == "chapter" || (unit == "" && detail.Unit == "chapter") {
			if detail.Chapters != nil && *detail.Chapters > 0 && progress > *detail.Chapters {
				progress = *detail.Chapters
			}
		} else if detail.Total != nil && *detail.Total > 0 && progress > *detail.Total {
			progress = *detail.Total
		}
	} else if detail.Total != nil && *detail.Total > 0 && progress > *detail.Total {
		progress = *detail.Total
	}

	if unit != "" {
		_, err = s.sqlDB.Exec(`
			UPDATE works SET progress = ?, unit = ?, updated_at = ? WHERE uuid = ?
		`, progress, unit, now, workUUID)
	} else {
		_, err = s.sqlDB.Exec(`
			UPDATE works SET progress = ?, updated_at = ? WHERE uuid = ?
		`, progress, now, workUUID)
	}
	if err != nil {
		return ProgressActionResult{}, fmt.Errorf("không cập nhật được tiến độ: %w", err)
	}

	updated, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	return ProgressActionResult{
		Detail:          updated,
		SuggestComplete: shouldSuggestComplete(updated),
	}, nil
}

// SetWorkTotalChapters cập nhật trực tiếp tổng số chap cho Manga/Novel ngay từ vùng Tiến độ.
// Truyền <= 0 để xóa giới hạn tổng số chap.
func (s *Store) SetWorkTotalChapters(workUUID string, totalChapters int) (ProgressActionResult, error) {
	if totalChapters < 0 || totalChapters > 99999 {
		return ProgressActionResult{}, fmt.Errorf("tổng số chap phải nằm trong khoảng 0–99999")
	}
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	if detail.Category != "manga" && detail.Category != "novel" {
		return ProgressActionResult{}, fmt.Errorf("tổng số chap chỉ áp dụng cho Manga và Novel")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var chapVal any
	if totalChapters > 0 {
		chapVal = totalChapters
	}
	if _, err := s.sqlDB.Exec(`
		UPDATE works SET chapters = ?, updated_at = ? WHERE uuid = ?
	`, chapVal, now, workUUID); err != nil {
		return ProgressActionResult{}, fmt.Errorf("không cập nhật được tổng số chap: %w", err)
	}

	updated, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	return ProgressActionResult{
		Detail:          updated,
		SuggestComplete: shouldSuggestComplete(updated),
	}, nil
}

// SetWorkTotalVolumes thiết lập tổng số vol cho Manga/Novel và tự sinh checklist Vol 1..N.
func (s *Store) SetWorkTotalVolumes(workUUID string, totalVol int) (ProgressActionResult, error) {
	if totalVol <= 0 || totalVol > 5000 {
		return ProgressActionResult{}, fmt.Errorf("tổng số vol phải nằm trong khoảng 1–5000")
	}
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	if detail.Category != "manga" && detail.Category != "novel" {
		return ProgressActionResult{}, fmt.Errorf("checklist Vol chỉ áp dụng cho Manga và Novel")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return ProgressActionResult{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec(`
		UPDATE works SET total = ?, unit = 'volume', updated_at = ? WHERE uuid = ?
	`, totalVol, now, workUUID); err != nil {
		return ProgressActionResult{}, fmt.Errorf("không cập nhật được tổng số vol: %w", err)
	}
	if err := syncVolumeChecklistTx(tx, workUUID, totalVol); err != nil {
		return ProgressActionResult{}, fmt.Errorf("không tạo được checklist Vol: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ProgressActionResult{}, err
	}

	updated, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	return ProgressActionResult{
		Detail:          updated,
		SuggestComplete: shouldSuggestComplete(updated),
	}, nil
}

// ToggleWorkPart đánh dấu hoặc bỏ đánh dấu một mục Vol/DLC trong checklist.
func (s *Store) ToggleWorkPart(workUUID, partUUID string, done bool) (ProgressActionResult, error) {
	doneInt := 0
	if done {
		doneInt = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return ProgressActionResult{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	res, err := tx.Exec(`
		UPDATE parts SET done = ? WHERE uuid = ? AND work_uuid = ? AND hidden = 0
	`, doneInt, partUUID, workUUID)
	if err != nil {
		return ProgressActionResult{}, fmt.Errorf("không cập nhật được mục tiến độ: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ProgressActionResult{}, fmt.Errorf("không tìm thấy mục tiến độ")
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return ProgressActionResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProgressActionResult{}, err
	}

	updated, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	return ProgressActionResult{
		Detail:          updated,
		SuggestComplete: done && shouldSuggestComplete(updated),
	}, nil
}

// AddWorkPart thêm thủ công 1 mục DLC/bản mở rộng (Game) hoặc 1 phần bổ sung vào checklist.
func (s *Store) AddWorkPart(workUUID, label string) (WorkDetail, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return WorkDetail{}, fmt.Errorf("tên phần/DLC không được để trống")
	}
	if _, err := s.GetWorkDetail(workUUID); err != nil {
		return WorkDetail{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var nextPos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), 0) + 1 FROM parts WHERE work_uuid = ?`, workUUID).Scan(&nextPos); err != nil {
		return WorkDetail{}, err
	}
	if _, err := tx.Exec(`
		INSERT INTO parts (uuid, work_uuid, position, label, source_part_id, done, hidden)
		VALUES (?, ?, ?, ?, NULL, 0, 0)
	`, uuid.NewString(), workUUID, nextPos, label); err != nil {
		return WorkDetail{}, fmt.Errorf("không thêm được mục tiến độ: %w", err)
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return WorkDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkDetail{}, err
	}
	return s.GetWorkDetail(workUUID)
}

// RemoveWorkPart ẩn mục thừa từ nguồn (vd bản GOTY/Complete Edition từ RAWG để làm mới không tự thêm lại)
// hoặc xóa mục thủ công. Chặn xóa mục đang được đánh dấu hoàn thành (done = 1) để tránh mất tiến độ nhầm.
func (s *Store) RemoveWorkPart(workUUID, partUUID string) (WorkDetail, error) {
	var sourcePartID sql.NullString
	var done int
	err := s.sqlDB.QueryRow(`
		SELECT source_part_id, done FROM parts WHERE uuid = ? AND work_uuid = ? AND hidden = 0
	`, partUUID, workUUID).Scan(&sourcePartID, &done)
	if err != nil {
		if err == sql.ErrNoRows {
			return WorkDetail{}, fmt.Errorf("không tìm thấy mục cần xóa")
		}
		return WorkDetail{}, err
	}
	if done == 1 {
		return WorkDetail{}, fmt.Errorf("hãy bỏ đánh dấu mục này trước khi xóa/ẩn để tránh mất tiến độ nhầm")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if sourcePartID.Valid && strings.TrimSpace(sourcePartID.String) != "" {
		if _, err := tx.Exec(`UPDATE parts SET hidden = 1 WHERE uuid = ? AND work_uuid = ?`, partUUID, workUUID); err != nil {
			return WorkDetail{}, err
		}
	} else {
		if _, err := tx.Exec(`DELETE FROM parts WHERE uuid = ? AND work_uuid = ?`, partUUID, workUUID); err != nil {
			return WorkDetail{}, err
		}
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return WorkDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkDetail{}, err
	}
	return s.GetWorkDetail(workUUID)
}

// IncrementWorkProgress thực hiện thao tác nút "+1":
// - Nếu có checklist (Vol/DLC): đánh dấu mục đầu tiên chưa tick.
// - Nếu dùng bộ đếm (Anime, hoặc Manga/Novel chưa có checklist): tăng bộ đếm thêm 1.
func (s *Store) IncrementWorkProgress(workUUID string) (ProgressActionResult, error) {
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}

	// Chế độ checklist: tick mục đầu tiên chưa hoàn thành.
	if len(detail.Parts) > 0 {
		for _, p := range detail.Parts {
			if !p.Done {
				return s.ToggleWorkPart(workUUID, p.UUID, true)
			}
		}
		return ProgressActionResult{}, fmt.Errorf("toàn bộ các phần đã được đánh dấu hoàn thành")
	}

	// Game không có DLC -> không có gì để tăng.
	if detail.Category == "game" {
		return ProgressActionResult{}, fmt.Errorf("game này chưa có DLC nào để tăng tiến độ")
	}

	// Chế độ bộ đếm.
	if detail.Total != nil && *detail.Total > 0 && detail.Progress >= *detail.Total {
		return ProgressActionResult{}, fmt.Errorf("đã đạt đủ tổng tiến độ (%d/%d)", detail.Progress, *detail.Total)
	}

	nextUnit := detail.Unit
	if nextUnit == "" {
		if detail.Category == "anime" {
			nextUnit = "episode"
		} else {
			nextUnit = "chapter"
		}
	}
	return s.SetWorkProgress(workUUID, detail.Progress+1, nextUnit)
}

func shouldSuggestComplete(d WorkDetail) bool {
	if d.Status == "completed" {
		return false
	}
	if len(d.Parts) > 0 {
		for _, p := range d.Parts {
			if !p.Done {
				return false
			}
		}
		if (d.Category == "manga" || d.Category == "novel") && d.Chapters != nil && *d.Chapters > 0 && d.Progress < *d.Chapters {
			return false
		}
		return true
	}
	if d.Category == "manga" || d.Category == "novel" {
		if d.Chapters != nil && *d.Chapters > 0 {
			return d.Progress >= *d.Chapters
		}
	}
	return d.Total != nil && *d.Total > 0 && d.Progress >= *d.Total
}
