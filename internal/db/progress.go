package db

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// PartItem biểu diễn 1 Vol (Manga/Novel) hoặc 1 DLC/bản mở rộng (Game) đang hiển thị trong checklist.
type PartItem struct {
	UUID         string `json:"uuid"`
	Position     int    `json:"position"`
	Label        string `json:"label"`
	Tooltip      string `json:"tooltip"`
	SourcePartID string `json:"sourcePartId"`
	Done         bool   `json:"done"`
}

// UnmatchedPartInfo mô tả 1 mục đã đánh dấu (done=1) không khớp được với danh sách tập của nguồn mới khi đổi nguồn.
type UnmatchedPartInfo struct {
	UUID         string `json:"uuid"`
	Label        string `json:"label"`
	SourcePartID string `json:"sourcePartId"`
}

// PartMigrationPlan tóm tắt kết quả đối chiếu tiến độ checklist Vol khi đổi nguồn.
type PartMigrationPlan struct {
	MatchedDoneCount int                 `json:"matchedDoneCount"`
	UnmatchedDone    []UnmatchedPartInfo `json:"unmatchedDone"`
	MatchedIncoming  map[int]bool        `json:"-"` // index của phần mới -> sẽ giữ trạng thái done=1
}

var reVolLabel = regexp.MustCompile(`(?i)^vol(?:\.|ume)?\s*(\d+)$`)

// ExtractVolumeNumber trích số thứ tự tập từ source_part_id ("vol-3") hoặc nhãn ("Vol 3").
// Trả về (0, false) đối với tập ngoại truyện ("sub") hoặc nhãn thủ công không phải số Vol.
func ExtractVolumeNumber(sourcePartID, label string) (int, bool) {
	spid := strings.ToLower(strings.TrimSpace(sourcePartID))
	if strings.HasPrefix(spid, "vol-") {
		if n, err := strconv.Atoi(strings.TrimPrefix(spid, "vol-")); err == nil && n > 0 {
			return n, true
		}
	}
	if m := reVolLabel.FindStringSubmatch(strings.TrimSpace(label)); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

// NormalizeIncomingParts chuẩn hóa danh sách phần con từ nguồn mới (ưu tiên Parts tường minh, fallback Vol 1..N).
func NormalizeIncomingParts(category string, incomingParts []SourcePartInput, total *int, unit string) []SourcePartInput {
	if len(incomingParts) > 0 {
		out := make([]SourcePartInput, 0, len(incomingParts))
		for _, p := range incomingParts {
			lbl := strings.TrimSpace(p.Label)
			if lbl == "" {
				continue
			}
			out = append(out, SourcePartInput{
				SourcePartID: strings.TrimSpace(p.SourcePartID),
				Label:        lbl,
				Tooltip:      strings.TrimSpace(p.Tooltip),
			})
		}
		return out
	}
	if (category == "manga" || category == "novel") && unit == "volume" && total != nil && *total > 0 {
		out := make([]SourcePartInput, 0, *total)
		for i := 1; i <= *total; i++ {
			out = append(out, SourcePartInput{
				SourcePartID: fmt.Sprintf("vol-%d", i),
				Label:        fmt.Sprintf("Vol %d", i),
			})
		}
		return out
	}
	return nil
}

// PlanPartMigration đối chiếu danh sách Vol đã đánh dấu hiện tại với danh sách tập của nguồn mới.
// Khớp ưu tiên theo: (1) source_part_id giống nhau, (2) số tập Vol N, (3) nhãn trùng khớp chính xác.
// Mọi mục đã đánh dấu (done=1) không khớp được sẽ nằm trong UnmatchedDone để hỏi người dùng, tuyệt đối không tự bỏ.
func PlanPartMigration(
	currentParts []PartItem,
	category string,
	incomingParts []SourcePartInput,
	incomingTotal *int,
	incomingUnit string,
) PartMigrationPlan {
	plan := PartMigrationPlan{
		UnmatchedDone:   []UnmatchedPartInfo{},
		MatchedIncoming: map[int]bool{},
	}

	if category != "manga" && category != "novel" {
		return plan
	}

	normalized := NormalizeIncomingParts(category, incomingParts, incomingTotal, incomingUnit)
	if len(normalized) == 0 {
		// Nguồn mới không có danh sách tập -> giữ nguyên checklist hiện có, không làm mất tiến độ.
		return plan
	}

	bySourceID := map[string]int{}
	byVolNum := map[int]int{}
	byLabel := map[string]int{}
	for idx, np := range normalized {
		if np.SourcePartID != "" {
			bySourceID[np.SourcePartID] = idx
		}
		if vn, ok := ExtractVolumeNumber(np.SourcePartID, np.Label); ok {
			if _, exists := byVolNum[vn]; !exists {
				byVolNum[vn] = idx
			}
		}
		lk := strings.ToLower(strings.TrimSpace(np.Label))
		if lk != "" {
			if _, exists := byLabel[lk]; !exists {
				byLabel[lk] = idx
			}
		}
	}

	for _, ep := range currentParts {
		if !ep.Done {
			continue
		}
		matchedIdx := -1
		if ep.SourcePartID != "" {
			if idx, ok := bySourceID[ep.SourcePartID]; ok {
				matchedIdx = idx
			}
		}
		if matchedIdx < 0 {
			if vn, ok := ExtractVolumeNumber(ep.SourcePartID, ep.Label); ok {
				if idx, ok := byVolNum[vn]; ok {
					matchedIdx = idx
				}
			}
		}
		if matchedIdx < 0 {
			lk := strings.ToLower(strings.TrimSpace(ep.Label))
			if idx, ok := byLabel[lk]; ok {
				matchedIdx = idx
			}
		}

		if matchedIdx >= 0 {
			if !plan.MatchedIncoming[matchedIdx] {
				plan.MatchedIncoming[matchedIdx] = true
				plan.MatchedDoneCount++
			}
		} else {
			plan.UnmatchedDone = append(plan.UnmatchedDone, UnmatchedPartInfo{
				UUID:         ep.UUID,
				Label:        ep.Label,
				SourcePartID: ep.SourcePartID,
			})
		}
	}

	return plan
}

// ProgressActionResult trả về chi tiết mới và cờ gợi ý chuyển sang Đã hoàn thành (KHÔNG tự chuyển).
type ProgressActionResult struct {
	Detail          WorkDetail `json:"detail"`
	SuggestComplete bool       `json:"suggestComplete"`
}

// listVisibleParts đọc danh sách Vol/DLC chưa bị ẩn của tác phẩm.
func (s *Store) listVisibleParts(workUUID string) ([]PartItem, error) {
	rows, err := s.sqlDB.Query(`
		SELECT uuid, position, label, COALESCE(tooltip, ''), COALESCE(source_part_id, ''), done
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
		if err := rows.Scan(&p.UUID, &p.Position, &p.Label, &p.Tooltip, &p.SourcePartID, &done); err != nil {
			return nil, err
		}
		p.Done = done == 1
		items = append(items, p)
	}
	return items, rows.Err()
}

// syncVolumeChecklistTx bảo đảm các mục Vol 1..totalVol tồn tại trong bảng parts
// và KHÔNG BAO GIỜ tạo trùng với Vol đã có từ nguồn khác (vd RanobeDB dùng 'rdb-book-<id>')
// hoặc xóa bất kỳ Vol nào đã đánh dấu hoàn thành (done = 1).
func syncVolumeChecklistTx(tx *sql.Tx, workUUID string, totalVol int) error {
	if totalVol <= 0 {
		return nil
	}

	type existingVolRow struct {
		uuid   string
		spid   string
		pos    int
		hidden int
	}
	existingBySPID := map[string]existingVolRow{}
	existingByVolNum := map[int]existingVolRow{}
	maxPos := 0

	rows, err := tx.Query(`
		SELECT uuid, label, COALESCE(source_part_id, ''), position, hidden
		FROM parts
		WHERE work_uuid = ?
		ORDER BY position ASC, uuid ASC
	`, workUUID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var u, lbl, spid string
		var pos, hidden int
		if err := rows.Scan(&u, &lbl, &spid, &pos, &hidden); err != nil {
			_ = rows.Close()
			return err
		}
		row := existingVolRow{uuid: u, spid: spid, pos: pos, hidden: hidden}
		if spid != "" {
			existingBySPID[spid] = row
		}
		if vn, ok := ExtractVolumeNumber(spid, lbl); ok {
			prev, exists := existingByVolNum[vn]
			if !exists || (prev.hidden == 1 && hidden == 0) {
				existingByVolNum[vn] = row
			}
		}
		if pos > maxPos {
			maxPos = pos
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for i := 1; i <= totalVol; i++ {
		spid := fmt.Sprintf("vol-%d", i)
		if old, ok := existingBySPID[spid]; ok {
			// Bỏ ẩn nếu trước đó từng bị ẩn; KHÔNG ghi đè position = i vì có thể đụng
			// vị trí của tập nguồn khác (vd RanobeDB có tập phụ xen giữa làm lệch position).
			if old.hidden == 1 {
				if _, err := tx.Exec(`UPDATE parts SET hidden = 0 WHERE uuid = ? AND work_uuid = ?`, old.uuid, workUUID); err != nil {
					return err
				}
			}
			continue
		}
		// Nếu đã có tập số i từ nguồn khác (vd RanobeDB 'rdb-book-<id>') hoặc nhập tay, giữ nguyên và không chèn bản trùng.
		if old, ok := existingByVolNum[i]; ok {
			if old.hidden == 1 {
				if _, err := tx.Exec(`UPDATE parts SET hidden = 0 WHERE uuid = ? AND work_uuid = ?`, old.uuid, workUUID); err != nil {
					return err
				}
			}
			continue
		}
		nextPos := i
		if maxPos >= nextPos {
			nextPos = maxPos + 1
		}
		maxPos = nextPos
		if _, err := tx.Exec(`
			INSERT INTO parts (uuid, work_uuid, position, label, source_part_id, done, hidden)
			VALUES (?, ?, ?, ?, ?, 0, 0)
		`, uuid.NewString(), workUUID, nextPos, fmt.Sprintf("Vol %d", i), spid); err != nil {
			return err
		}
	}

	return pruneExcessUncheckedManualVolsTx(tx, workUUID, totalVol)
}

// pruneExcessUncheckedManualVolsTx xóa các mục Vol tự sinh ('vol-*') có số tập > totalVol
// và chưa từng được đánh dấu (done = 0), tuyệt đối không đụng các tập từ nguồn khác hay tập đã tick.
func pruneExcessUncheckedManualVolsTx(tx *sql.Tx, workUUID string, totalVol int) error {
	delRows, err := tx.Query(`
		SELECT uuid, label, COALESCE(source_part_id, '')
		FROM parts
		WHERE work_uuid = ?
		  AND source_part_id LIKE 'vol-%'
		  AND done = 0
	`, workUUID)
	if err != nil {
		return err
	}
	var toDelete []string
	for delRows.Next() {
		var u, lbl, spid string
		if err := delRows.Scan(&u, &lbl, &spid); err != nil {
			_ = delRows.Close()
			return err
		}
		if vn, ok := ExtractVolumeNumber(spid, lbl); ok && vn > totalVol {
			toDelete = append(toDelete, u)
		}
	}
	if err := delRows.Err(); err != nil {
		_ = delRows.Close()
		return err
	}
	_ = delRows.Close()
	for _, u := range toDelete {
		if _, err := tx.Exec(`DELETE FROM parts WHERE uuid = ? AND work_uuid = ?`, u, workUUID); err != nil {
			return err
		}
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
		if unit == "chapter" || (unit == "" && (detail.Unit != "volume" || detail.Total == nil)) {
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
// Với tác phẩm có nguồn, nếu totalChapters trùng với work_sources.chapters thì ghi NULL để không tự khóa giả "chapters".
func (s *Store) SetWorkTotalChapters(workUUID string, totalChapters int) (ProgressActionResult, error) {
	if totalChapters < 0 || totalChapters > 99999 {
		return ProgressActionResult{}, fmt.Errorf("tổng số chap phải nằm trong khoảng 0–99999")
	}
	var (
		category    string
		hasSource   int
		srcChapters sql.NullInt64
	)
	if err := s.sqlDB.QueryRow(`
		SELECT w.category,
		       CASE WHEN ws.work_uuid IS NOT NULL THEN 1 ELSE 0 END,
		       ws.chapters
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(&category, &hasSource, &srcChapters); err != nil {
		if err == sql.ErrNoRows {
			return ProgressActionResult{}, fmt.Errorf("không tìm thấy tác phẩm")
		}
		return ProgressActionResult{}, fmt.Errorf("không đọc được tác phẩm: %w", err)
	}
	if category != "manga" && category != "novel" {
		return ProgressActionResult{}, fmt.Errorf("tổng số chap chỉ áp dụng cho Manga và Novel")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var chapVal any
	if totalChapters > 0 {
		if !(hasSource == 1 && srcChapters.Valid && int(srcChapters.Int64) == totalChapters) {
			chapVal = totalChapters
		}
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
// hoặc xóa mục thủ công. Chặn xóa mục đang được đánh dấu hoàn thành (done = 1) ngay trong transaction.
func (s *Store) RemoveWorkPart(workUUID, partUUID string) (WorkDetail, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var sourcePartID sql.NullString
	var done int
	err = tx.QueryRow(`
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

	var res sql.Result
	if sourcePartID.Valid && strings.TrimSpace(sourcePartID.String) != "" {
		res, err = tx.Exec(`UPDATE parts SET hidden = 1 WHERE uuid = ? AND work_uuid = ? AND hidden = 0 AND done = 0`, partUUID, workUUID)
	} else {
		res, err = tx.Exec(`DELETE FROM parts WHERE uuid = ? AND work_uuid = ? AND hidden = 0 AND done = 0`, partUUID, workUUID)
	}
	if err != nil {
		return WorkDetail{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WorkDetail{}, fmt.Errorf("không thể xóa/ẩn mục này vì trạng thái đã thay đổi")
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
	nextUnit := detail.Unit
	if detail.Category == "anime" {
		nextUnit = "episode"
	} else if detail.Category == "manga" || detail.Category == "novel" {
		if !(detail.Unit == "volume" && detail.Total != nil && *detail.Total > 0) {
			nextUnit = "chapter"
		}
	} else if nextUnit == "" {
		nextUnit = "chapter"
	}

	if (detail.Category == "manga" || detail.Category == "novel") && nextUnit == "chapter" {
		if detail.Chapters != nil && *detail.Chapters > 0 && detail.Progress >= *detail.Chapters {
			return ProgressActionResult{}, fmt.Errorf("đã đạt đủ tổng số chương (%d/%d)", detail.Progress, *detail.Chapters)
		}
	} else if detail.Total != nil && *detail.Total > 0 && detail.Progress >= *detail.Total {
		return ProgressActionResult{}, fmt.Errorf("đã đạt đủ tổng tiến độ (%d/%d)", detail.Progress, *detail.Total)
	}

	return s.SetWorkProgress(workUUID, detail.Progress+1, nextUnit)
}

// IsMainVolumePart kiểm tra một mục trong checklist có phải tập chính (Vol N) của Manga/Novel hay không.
// Ngoại truyện ("sub" của RanobeDB), nhãn thủ công không phải Vol N và DLC của Game đều trả về false.
func IsMainVolumePart(category, sourcePartID, label string) bool {
	if category != "manga" && category != "novel" {
		return false
	}
	_, ok := ExtractVolumeNumber(sourcePartID, label)
	return ok
}

// SetAllMainVolumesDone đánh dấu toàn bộ tập chính (done=true, bỏ qua ngoại truyện và DLC)
// hoặc bỏ đánh dấu toàn bộ checklist Vol (done=false) của Manga/Novel.
func (s *Store) SetAllMainVolumesDone(workUUID string, done bool) (ProgressActionResult, error) {
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	if detail.Category != "manga" && detail.Category != "novel" {
		return ProgressActionResult{}, fmt.Errorf("chỉ hỗ trợ Tick tất cả / Bỏ tick tất cả cho checklist Vol của Manga và Novel")
	}
	if len(detail.Parts) == 0 {
		return ProgressActionResult{}, fmt.Errorf("tác phẩm này chưa có checklist Vol")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return ProgressActionResult{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	changed := false
	if done {
		for _, p := range detail.Parts {
			if !IsMainVolumePart(detail.Category, p.SourcePartID, p.Label) {
				continue
			}
			if !p.Done {
				if _, err := tx.Exec(`UPDATE parts SET done = 1 WHERE uuid = ? AND work_uuid = ? AND hidden = 0`, p.UUID, workUUID); err != nil {
					return ProgressActionResult{}, fmt.Errorf("không thể đánh dấu %s: %w", p.Label, err)
				}
				changed = true
			}
		}
	} else {
		res, err := tx.Exec(`UPDATE parts SET done = 0 WHERE work_uuid = ? AND hidden = 0 AND done = 1`, workUUID)
		if err != nil {
			return ProgressActionResult{}, fmt.Errorf("không thể bỏ đánh dấu checklist Vol: %w", err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			changed = true
		}
	}

	if changed {
		if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
			return ProgressActionResult{}, err
		}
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

// MarkVolumesUpTo đánh dấu mục Vol được chọn và toàn bộ các tập chính đứng trước nó trong checklist (không bỏ tick mục sau).
func (s *Store) MarkVolumesUpTo(workUUID, targetPartUUID string) (ProgressActionResult, error) {
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return ProgressActionResult{}, err
	}
	if detail.Category != "manga" && detail.Category != "novel" {
		return ProgressActionResult{}, fmt.Errorf("chỉ hỗ trợ Đánh dấu đến đây cho checklist Vol của Manga và Novel")
	}

	targetIdx := -1
	for i, p := range detail.Parts {
		if p.UUID == targetPartUUID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return ProgressActionResult{}, fmt.Errorf("không tìm thấy Vol được chọn trong checklist")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return ProgressActionResult{}, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	changed := false
	for i := 0; i <= targetIdx; i++ {
		p := detail.Parts[i]
		if i < targetIdx && !IsMainVolumePart(detail.Category, p.SourcePartID, p.Label) {
			continue
		}
		if !p.Done {
			if _, err := tx.Exec(`UPDATE parts SET done = 1 WHERE uuid = ? AND work_uuid = ? AND hidden = 0`, p.UUID, workUUID); err != nil {
				return ProgressActionResult{}, fmt.Errorf("không thể đánh dấu %s: %w", p.Label, err)
			}
			changed = true
		}
	}

	if changed {
		if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
			return ProgressActionResult{}, err
		}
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

// MarkWorkProgressComplete đánh dấu hết tiến độ chính hiện có của tác phẩm (Anime: tổng số tập;
// Manga/Novel: toàn bộ tập chính Vol + tổng số chương nếu có). Không đụng ngoại truyện và DLC Game.
func (s *Store) MarkWorkProgressComplete(workUUID string) (WorkDetail, error) {
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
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

	changed, err := markMainProgressCompleteTx(tx, detail, now)
	if err != nil {
		return WorkDetail{}, err
	}
	if changed {
		if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
			return WorkDetail{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return WorkDetail{}, err
	}
	return s.GetWorkDetail(workUUID)
}

// CompleteWorkWithOption chuyển trạng thái tác phẩm sang Đã hoàn thành ("completed"),
// kèm tùy chọn đánh dấu đã xem/đọc hết (markAllProgress=true) hoặc giữ nguyên tiến độ hiện có (false).
func (s *Store) CompleteWorkWithOption(workUUID string, markAllProgress bool) (WorkDetail, error) {
	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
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

	if _, err := tx.Exec(`UPDATE works SET status = 'completed', updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return WorkDetail{}, fmt.Errorf("không thể chuyển trạng thái sang Đã hoàn thành: %w", err)
	}
	if markAllProgress {
		if _, err := markMainProgressCompleteTx(tx, detail, now); err != nil {
			return WorkDetail{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return WorkDetail{}, err
	}
	return s.GetWorkDetail(workUUID)
}

func markMainProgressCompleteTx(tx *sql.Tx, detail WorkDetail, now string) (bool, error) {
	changed := false
	switch detail.Category {
	case "game":
		// Không tự đánh dấu DLC của Game.
		return false, nil

	case "anime":
		if detail.Total != nil && *detail.Total > 0 && detail.Progress < *detail.Total {
			if _, err := tx.Exec(`UPDATE works SET progress = ?, unit = 'episode', updated_at = ? WHERE uuid = ?`, *detail.Total, now, detail.UUID); err != nil {
				return false, fmt.Errorf("không thể đánh dấu đã xem hết tập: %w", err)
			}
			changed = true
		}

	case "manga", "novel":
		for _, p := range detail.Parts {
			if !IsMainVolumePart(detail.Category, p.SourcePartID, p.Label) {
				continue
			}
			if !p.Done {
				if _, err := tx.Exec(`UPDATE parts SET done = 1 WHERE uuid = ? AND work_uuid = ? AND hidden = 0`, p.UUID, detail.UUID); err != nil {
					return false, fmt.Errorf("không thể đánh dấu %s: %w", p.Label, err)
				}
				changed = true
			}
		}
		if detail.Chapters != nil && *detail.Chapters > 0 && detail.Progress < *detail.Chapters {
			if _, err := tx.Exec(`UPDATE works SET progress = ?, updated_at = ? WHERE uuid = ?`, *detail.Chapters, now, detail.UUID); err != nil {
				return false, fmt.Errorf("không thể đánh dấu đã đọc hết chương: %w", err)
			}
			changed = true
		}
	}
	return changed, nil
}

func shouldSuggestComplete(d WorkDetail) bool {
	if d.Status == "completed" {
		return false
	}
	if len(d.Parts) > 0 {
		if d.Category == "manga" || d.Category == "novel" {
			hasMain := false
			for _, p := range d.Parts {
				if IsMainVolumePart(d.Category, p.SourcePartID, p.Label) {
					hasMain = true
					if !p.Done {
						return false
					}
				}
			}
			if !hasMain {
				for _, p := range d.Parts {
					if !p.Done {
						return false
					}
				}
			}
			if d.Chapters != nil && *d.Chapters > 0 && d.Progress < *d.Chapters {
				return false
			}
			return true
		}
		for _, p := range d.Parts {
			if !p.Done {
				return false
			}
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
