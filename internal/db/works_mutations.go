package db

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LinkItem lưu một link đọc/xem cá nhân của tác phẩm.
type LinkItem struct {
	UUID     string `json:"uuid"`
	Label    string `json:"label"`
	URL      string `json:"url"`
	Position int    `json:"position"`
}

// UpdateWorkInput chứa dữ liệu cập nhật khi người dùng chỉnh sửa tác phẩm.
type UpdateWorkInput struct {
	UUID        string   `json:"uuid"`
	Status      string   `json:"status"`
	Title       string   `json:"title"`
	Year        *int     `json:"year"`
	Total         *int     `json:"total"`
	Chapters      *int     `json:"chapters"`
	Unit          string   `json:"unit"` // "episode" | "volume" | "chapter" (rỗng -> giữ/mặc định)
	ReleaseStatus string   `json:"releaseStatus"`
	Description   string   `json:"description"`
	CoverAction string   `json:"coverAction"` // "keep" | "replace" | "clear"
	CoverFile   string   `json:"coverFile"`   // dùng khi CoverAction == "replace"
	Aliases     []string `json:"aliases"`     // chỉ thay phần origin='user'
	UserTags    []string `json:"userTags"`    // chỉ thay phần origin='user'
	Creators    []string `json:"creators"`
	Platforms   []string `json:"platforms"` // chỉ áp dụng cho Game
}

// ValidateHTTPURL kiểm tra chặt URL chỉ chấp nhận scheme http hoặc https có host hợp lệ.
func ValidateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("đường dẫn không được để trống")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return "", fmt.Errorf("đường dẫn không hợp lệ")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("chỉ chấp nhận link bắt đầu bằng http:// hoặc https://")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("đường dẫn thiếu tên miền hợp lệ")
	}
	return u.String(), nil
}

// UpdateWork cập nhật thông tin tác phẩm và trả về chi tiết mới cùng danh sách file ảnh cũ cần dọn.
func (s *Store) UpdateWork(in UpdateWorkInput) (WorkDetail, []string, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return WorkDetail{}, nil, fmt.Errorf("tên tác phẩm không được để trống")
	}
	if !validStatuses[in.Status] {
		return WorkDetail{}, nil, fmt.Errorf("trạng thái không hợp lệ: %q", in.Status)
	}
	if in.Year != nil && (*in.Year < 1900 || *in.Year > 2100) {
		return WorkDetail{}, nil, fmt.Errorf("năm phải nằm trong khoảng 1900–2100")
	}
	if in.Total != nil && *in.Total <= 0 {
		return WorkDetail{}, nil, fmt.Errorf("số tập/vol phải lớn hơn 0")
	}
	if in.Chapters != nil && *in.Chapters <= 0 {
		return WorkDetail{}, nil, fmt.Errorf("số chương phải lớn hơn 0")
	}
	releaseStatus, err := NormalizeReleaseStatus(in.ReleaseStatus)
	if err != nil {
		return WorkDetail{}, nil, err
	}
	trimmedCoverFile := strings.TrimSpace(in.CoverFile)
	if in.CoverAction == "replace" && trimmedCoverFile == "" {
		return WorkDetail{}, nil, fmt.Errorf("chưa có ảnh bìa mới để thay thế")
	}

	var category string
	var oldWTitle, oldWDesc, oldUserCover, oldWUnit, oldWReleaseStatus sql.NullString
	var oldWYear, oldWTotal, oldWChapters sql.NullInt64
	var oldCreatorsLocked int
	var hasSource int
	var srcTitle, srcDesc, srcCover, srcUnit, srcReleaseStatus, srcSource sql.NullString
	var srcYear, srcTotal, srcChapters sql.NullInt64

	err = s.sqlDB.QueryRow(`
		SELECT
			w.category,
			w.title,
			w.year,
			w.description,
			w.cover_file,
			w.total,
			w.chapters,
			w.unit,
			w.release_status,
			w.creators_locked,
			CASE WHEN ws.work_uuid IS NOT NULL THEN 1 ELSE 0 END,
			ws.source,
			ws.title,
			ws.year,
			ws.description,
			ws.cover_file,
			ws.total,
			ws.chapters,
			ws.unit,
			ws.release_status
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, in.UUID).Scan(
		&category,
		&oldWTitle,
		&oldWYear,
		&oldWDesc,
		&oldUserCover,
		&oldWTotal,
		&oldWChapters,
		&oldWUnit,
		&oldWReleaseStatus,
		&oldCreatorsLocked,
		&hasSource,
		&srcSource,
		&srcTitle,
		&srcYear,
		&srcDesc,
		&srcCover,
		&srcTotal,
		&srcChapters,
		&srcUnit,
		&srcReleaseStatus,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return WorkDetail{}, nil, fmt.Errorf("không tìm thấy tác phẩm để sửa")
		}
		return WorkDetail{}, nil, fmt.Errorf("không đọc được tác phẩm: %w", err)
	}

	// Nếu tác phẩm có gắn nguồn, đọc thêm danh sách Studio/Tác giả gốc để chỉ khóa khi người dùng thực sự đổi.
	var srcCreators []string
	if hasSource == 1 {
		cRows, err := s.sqlDB.Query(`
			SELECT cr.name
			FROM work_creators wc
			JOIN creators cr ON cr.id = wc.creator_id
			WHERE wc.work_uuid = ? AND wc.origin = 'source'
		`, in.UUID)
		if err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không đọc được studio/tác giả gốc từ nguồn: %w", err)
		}
		defer cRows.Close()
		for cRows.Next() {
			var cname string
			if err := cRows.Scan(&cname); err != nil {
				return WorkDetail{}, nil, fmt.Errorf("lỗi đọc studio/tác giả gốc từ nguồn: %w", err)
			}
			srcCreators = append(srcCreators, cname)
		}
		if err := cRows.Err(); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("lỗi duyệt studio/tác giả gốc từ nguồn: %w", err)
		}
		_ = cRows.Close()
	}

	now := time.Now().UTC().Format(time.RFC3339)
	trimmedDesc := strings.TrimSpace(in.Description)

	// Tính các cột lưu ở bảng works:
	// Với tác phẩm có nguồn, chỉ ghi đè (khóa) những trường đã khóa từ trước hoặc người dùng thực sự thay đổi.
	var titleVal, titleSearchVal, yearVal, descVal, totalVal, chaptersVal, unitVal, releaseStatusVal any
	if hasSource == 0 || oldWTitle.Valid || title != strings.TrimSpace(srcTitle.String) {
		titleVal = title
		titleSearchVal = NormalizeSearch(title)
	}

	if in.Year != nil {
		if hasSource == 0 || oldWYear.Valid || !srcYear.Valid || *in.Year != int(srcYear.Int64) {
			yearVal = *in.Year
		}
	}

	if hasSource == 0 {
		if trimmedDesc != "" {
			descVal = trimmedDesc
		}
	} else {
		if oldWDesc.Valid || trimmedDesc != strings.TrimSpace(srcDesc.String) {
			descVal = trimmedDesc
		}
	}

	if category != "game" {
		if hasSource == 0 {
			if releaseStatus != "" {
				releaseStatusVal = releaseStatus
			}
		} else {
			if oldWReleaseStatus.Valid || releaseStatus != strings.TrimSpace(srcReleaseStatus.String) {
				releaseStatusVal = releaseStatus
			}
		}
	}

	switch category {
	case "anime":
		if hasSource == 0 {
			unitVal = "episode"
			if in.Total != nil {
				totalVal = *in.Total
			}
		} else if in.Total != nil {
			if oldWTotal.Valid || !srcTotal.Valid || *in.Total != int(srcTotal.Int64) {
				totalVal = *in.Total
				unitVal = "episode"
			}
		}
	case "manga", "novel":
		if hasSource == 0 {
			if in.Total != nil {
				totalVal = *in.Total
				unitVal = "volume"
			} else if oldWUnit.Valid && oldWUnit.String == "chapter" {
				unitVal = "chapter"
			}
			if in.Chapters != nil {
				chaptersVal = *in.Chapters
			}
		} else {
			if in.Total != nil {
				if oldWTotal.Valid || !srcTotal.Valid || *in.Total != int(srcTotal.Int64) || strings.TrimSpace(srcUnit.String) != "volume" {
					totalVal = *in.Total
					unitVal = "volume"
				}
			}
			if totalVal == nil && oldWUnit.Valid && oldWUnit.String == "chapter" {
				unitVal = "chapter"
			}
			if in.Chapters != nil {
				if oldWChapters.Valid || !srcChapters.Valid || *in.Chapters != int(srcChapters.Int64) {
					chaptersVal = *in.Chapters
				}
			}
		}
	}

	// Xử lý ảnh bìa sửa tay (giữ nguyên, thay mới, hoặc xóa bản sửa tay).
	// Khi người dùng chủ động thay ảnh bìa mới: xóa luôn file ảnh cũ từ nguồn để không giữ ảnh thừa trên ổ đĩa.
	var coverVal any
	var oldCoversToRemove []string
	clearSourceCoverFile := false
	switch in.CoverAction {
	case "replace":
		coverVal = trimmedCoverFile
		if oldUserCover.Valid && oldUserCover.String != "" && oldUserCover.String != trimmedCoverFile {
			oldCoversToRemove = append(oldCoversToRemove, oldUserCover.String)
		}
		if hasSource == 1 && srcCover.Valid && srcCover.String != "" && srcCover.String != trimmedCoverFile {
			oldCoversToRemove = append(oldCoversToRemove, srcCover.String)
			clearSourceCoverFile = true
		}
	case "clear":
		coverVal = nil
		if oldUserCover.Valid && oldUserCover.String != "" {
			oldCoversToRemove = append(oldCoversToRemove, oldUserCover.String)
		}
	default: // "keep"
		if oldUserCover.Valid && oldUserCover.String != "" {
			coverVal = oldUserCover.String
		}
	}

	creatorsLocked := 0
	writeUserCreators := true
	if hasSource == 1 {
		if oldCreatorsLocked == 1 || !equalNormalizedStringSet(in.Creators, srcCreators) {
			creatorsLocked = 1
		} else {
			writeUserCreators = false
		}
	}

	tx, err := s.sqlDB.Begin()
	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể bắt đầu giao dịch cập nhật: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec(`
		UPDATE works
		SET status = ?,
		    title = ?,
		    title_search = ?,
		    year = ?,
		    description = ?,
		    cover_file = ?,
		    total = ?,
		    chapters = ?,
		    unit = ?,
		    release_status = ?,
		    creators_locked = ?,
		    updated_at = ?
		WHERE uuid = ?
	`, in.Status, titleVal, titleSearchVal, yearVal, descVal, coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal, creatorsLocked, now, in.UUID)
	if err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật tác phẩm: %w", err)
	}
	if clearSourceCoverFile {
		if _, err := tx.Exec(`UPDATE work_sources SET cover_file = NULL WHERE work_uuid = ?`, in.UUID); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không thể dọn tham chiếu ảnh nguồn cũ: %w", err)
		}
	}

	// Cập nhật tên phụ do người dùng tự thêm (giữ nguyên tên phụ từ nguồn nếu có).
	if _, err := tx.Exec(`DELETE FROM aliases WHERE work_uuid = ? AND origin = 'user'`, in.UUID); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật tên phụ: %w", err)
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
			VALUES (?, ?, ?, 'user')
		`, in.UUID, alias, NormalizeSearch(alias)); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không thể lưu tên phụ %q: %w", alias, err)
		}
	}

	// Cập nhật Studio / Tác giả (origin='user', giữ nguyên origin='source' để hoàn tác offline sau này).
	if _, err := tx.Exec(`DELETE FROM work_creators WHERE work_uuid = ? AND origin = 'user'`, in.UUID); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật studio/tác giả: %w", err)
	}
	if writeUserCreators {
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
				return WorkDetail{}, nil, fmt.Errorf("không thể lưu studio/tác giả %q: %w", name, err)
			}
			if _, err := tx.Exec(`
				INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin)
				VALUES (?, ?, 'user')
			`, in.UUID, creatorID); err != nil {
				return WorkDetail{}, nil, fmt.Errorf("không thể gắn studio/tác giả %q: %w", name, err)
			}
		}
	}

	// Cập nhật Hệ máy đã chơi (chỉ Game): giữ nguyên máy from_source=1 (chỉ đổi played), cập nhật máy nhập tay.
	if category == "game" {
		if _, err := tx.Exec(`UPDATE work_platforms SET played = 0 WHERE work_uuid = ?`, in.UUID); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật hệ máy: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM work_platforms WHERE work_uuid = ? AND from_source = 0`, in.UUID); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không thể dọn hệ máy cũ: %w", err)
		}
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

			if _, err := tx.Exec(`
				INSERT INTO work_platforms (work_uuid, name, from_source, played)
				VALUES (?, ?, 0, 1)
				ON CONFLICT(work_uuid, name) DO UPDATE SET played = 1
			`, in.UUID, plat); err != nil {
				return WorkDetail{}, nil, fmt.Errorf("không thể lưu hệ máy %q: %w", plat, err)
			}
		}
	}

	// Cập nhật tag tự thêm của người dùng (origin='user', giữ nguyên tag từ nguồn).
	if in.UserTags != nil {
		if err := replaceUserTagsTx(tx, in.UUID, in.UserTags); err != nil {
			return WorkDetail{}, nil, fmt.Errorf("không thể cập nhật tag tự thêm: %w", err)
		}
	}

	// Chỉ đồng bộ checklist Vol 1..N khi là tác phẩm nhập tay hoặc khi người dùng thực sự sửa/khóa tổng số vol.
	// Tránh trường hợp bộ RanobeDB có tập ngoại truyện (sub) làm ws.total > số tập chính bị tự chèn thêm Vol giả khi lưu Chỉnh sửa;
	// nếu tổng đang khớp nguồn (totalVal == nil) thì chỉ dọn các vol-* thừa (done = 0) nếu có.
	// Nếu người dùng xóa trắng Số vol (in.Total == nil), dọn sạch các ô vol-* chưa tick (hoặc quay lại số Vol gốc của nguồn).
	if category == "manga" || category == "novel" {
		if in.Total != nil && *in.Total > 0 {
			if hasSource == 0 || totalVal != nil {
				if err := syncVolumeChecklistTx(tx, in.UUID, *in.Total); err != nil {
					return WorkDetail{}, nil, fmt.Errorf("không thể đồng bộ checklist Vol: %w", err)
				}
			} else {
				if err := pruneExcessUncheckedManualVolsTx(tx, in.UUID, *in.Total); err != nil {
					return WorkDetail{}, nil, fmt.Errorf("không thể dọn các Vol thừa: %w", err)
				}
			}
		} else {
			if hasSource == 1 && srcUnit.String == "volume" && srcTotal.Valid && srcTotal.Int64 > 0 {
				var hasExplicitSourceParts int
				_ = tx.QueryRow(`SELECT COUNT(*) FROM parts WHERE work_uuid = ? AND source_part_id LIKE 'rdb-book-%'`, in.UUID).Scan(&hasExplicitSourceParts)
				if strings.EqualFold(strings.TrimSpace(srcSource.String), "ranobedb") || hasExplicitSourceParts > 0 {
					if err := pruneExcessUncheckedManualVolsTx(tx, in.UUID, 0); err != nil {
						return WorkDetail{}, nil, fmt.Errorf("không thể dọn các Vol thừa: %w", err)
					}
				} else if err := syncVolumeChecklistTx(tx, in.UUID, int(srcTotal.Int64)); err != nil {
					return WorkDetail{}, nil, fmt.Errorf("không thể đồng bộ checklist Vol về nguồn: %w", err)
				}
			} else {
				if err := pruneExcessUncheckedManualVolsTx(tx, in.UUID, 0); err != nil {
					return WorkDetail{}, nil, fmt.Errorf("không thể dọn các Vol thừa: %w", err)
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return WorkDetail{}, nil, fmt.Errorf("không thể hoàn tất cập nhật tác phẩm: %w", err)
	}

	detail, err := s.GetWorkDetail(in.UUID)
	if err != nil {
		return WorkDetail{}, oldCoversToRemove, err
	}
	return detail, oldCoversToRemove, nil
}

// UpdateWorkStatus đổi nhanh trạng thái tác phẩm và cập nhật updated_at.
func (s *Store) UpdateWorkStatus(workUUID, status string) (WorkDetail, error) {
	if !validStatuses[status] {
		return WorkDetail{}, fmt.Errorf("trạng thái không hợp lệ: %q", status)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.sqlDB.Exec(`UPDATE works SET status = ?, updated_at = ? WHERE uuid = ?`, status, now, workUUID)
	if err != nil {
		return WorkDetail{}, fmt.Errorf("không thể đổi trạng thái: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return WorkDetail{}, fmt.Errorf("không tìm thấy tác phẩm")
	}
	return s.GetWorkDetail(workUUID)
}

// UpdateWorkNotes tự lưu ghi chú cá nhân và trả về updated_at mới.
func (s *Store) UpdateWorkNotes(workUUID, notes string) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.sqlDB.Exec(`UPDATE works SET notes = ?, updated_at = ? WHERE uuid = ?`, notes, now, workUUID)
	if err != nil {
		return "", fmt.Errorf("không thể lưu ghi chú: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", fmt.Errorf("không tìm thấy tác phẩm")
	}
	return now, nil
}

// ToggleWorkPlatform tick/bỏ tick hoặc thêm mới hệ máy đã chơi trực tiếp ở Detail Pane (chỉ Game).
func (s *Store) ToggleWorkPlatform(workUUID, name string, played bool) ([]PlatformItem, error) {
	plat := strings.TrimSpace(name)
	if plat == "" {
		return nil, fmt.Errorf("tên hệ máy không được để trống")
	}

	var category string
	if err := s.sqlDB.QueryRow(`SELECT category FROM works WHERE uuid = ?`, workUUID).Scan(&category); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("không tìm thấy tác phẩm")
		}
		return nil, err
	}
	if category != "game" {
		return nil, fmt.Errorf("hệ máy đã chơi chỉ áp dụng cho mục Game")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if played {
		_, err = tx.Exec(`
			INSERT INTO work_platforms (work_uuid, name, from_source, played)
			VALUES (?, ?, 0, 1)
			ON CONFLICT(work_uuid, name) DO UPDATE SET played = 1
		`, workUUID, plat)
	} else {
		// Nếu là hệ máy từ nguồn thì giữ dòng với played=0; nếu nhập tay thì xóa gọn.
		_, err = tx.Exec(`
			UPDATE work_platforms SET played = 0
			WHERE work_uuid = ? AND name = ? AND from_source = 1
		`, workUUID, plat)
		if err == nil {
			_, err = tx.Exec(`
				DELETE FROM work_platforms
				WHERE work_uuid = ? AND name = ? AND from_source = 0
			`, workUUID, plat)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("không thể cập nhật hệ máy: %w", err)
	}

	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	detail, err := s.GetWorkDetail(workUUID)
	if err != nil {
		return nil, err
	}
	return detail.Platforms, nil
}

// AddWorkLink thêm một link cá nhân (chỉ nhận http/https) vào tác phẩm.
func (s *Store) AddWorkLink(workUUID, label, rawURL string) ([]LinkItem, error) {
	validURL, err := ValidateHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var nextPos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), 0) + 1 FROM links WHERE work_uuid = ?`, workUUID).Scan(&nextPos); err != nil {
		return nil, err
	}

	linkUUID := uuid.NewString()
	if _, err := tx.Exec(`
		INSERT INTO links (uuid, work_uuid, label, url, position)
		VALUES (?, ?, ?, ?, ?)
	`, linkUUID, workUUID, strings.TrimSpace(label), validURL, nextPos); err != nil {
		return nil, fmt.Errorf("không thể lưu link cá nhân: %w", err)
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.listWorkLinks(workUUID)
}

// DeleteWorkLink xóa một link cá nhân khỏi tác phẩm.
func (s *Store) DeleteWorkLink(workUUID, linkUUID string) ([]LinkItem, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec(`DELETE FROM links WHERE uuid = ? AND work_uuid = ?`, linkUUID, workUUID); err != nil {
		return nil, fmt.Errorf("không thể xóa link cá nhân: %w", err)
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.listWorkLinks(workUUID)
}

func (s *Store) listWorkLinks(workUUID string) ([]LinkItem, error) {
	rows, err := s.sqlDB.Query(`
		SELECT uuid, label, url, position
		FROM links
		WHERE work_uuid = ?
		ORDER BY position ASC, uuid ASC
	`, workUUID)
	if err != nil {
		return nil, fmt.Errorf("không thể đọc link cá nhân: %w", err)
	}
	defer rows.Close()

	items := []LinkItem{}
	for rows.Next() {
		var l LinkItem
		if err := rows.Scan(&l.UUID, &l.Label, &l.URL, &l.Position); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

// DeleteWork xóa tác phẩm, tự động gỡ khỏi Series (CASCADE), ghi nhận vào deleted_works
// và trả về danh sách file ảnh bìa cần xóa khỏi data/covers/.
func (s *Store) DeleteWork(workUUID string) ([]string, error) {
	var userCover, sourceCover sql.NullString
	err := s.sqlDB.QueryRow(`
		SELECT w.cover_file, ws.cover_file
		FROM works w
		LEFT JOIN work_sources ws ON ws.work_uuid = w.uuid
		WHERE w.uuid = ?
	`, workUUID).Scan(&userCover, &sourceCover)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("không tìm thấy tác phẩm để xóa")
		}
		return nil, fmt.Errorf("không đọc được tác phẩm để xóa: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, fmt.Errorf("không thể bắt đầu giao dịch xóa: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec(`
		INSERT INTO deleted_works (uuid, deleted_at)
		VALUES (?, ?)
		ON CONFLICT(uuid) DO UPDATE SET deleted_at = excluded.deleted_at
	`, workUUID, now); err != nil {
		return nil, fmt.Errorf("không thể ghi nhận mục đã xóa: %w", err)
	}

	if _, err := tx.Exec(`DELETE FROM works WHERE uuid = ?`, workUUID); err != nil {
		return nil, fmt.Errorf("không thể xóa tác phẩm: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("không thể hoàn tất xóa tác phẩm: %w", err)
	}

	var covers []string
	if userCover.Valid && userCover.String != "" {
		covers = append(covers, userCover.String)
	}
	if sourceCover.Valid && sourceCover.String != "" && sourceCover.String != userCover.String {
		covers = append(covers, sourceCover.String)
	}
	return covers, nil
}

func replaceUserTagsTx(tx *sql.Tx, workUUID string, rawTags []string) error {
	if _, err := tx.Exec(`DELETE FROM work_tags WHERE work_uuid = ? AND origin = 'user'`, workUUID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, raw := range rawTags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		tagID, err := upsertTagTx(tx, name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin)
			VALUES (?, ?, 'user')
		`, workUUID, tagID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) listUserTags(workUUID string) ([]string, error) {
	rows, err := s.sqlDB.Query(`
		SELECT t.name
		FROM work_tags wt
		JOIN tags t ON t.id = wt.tag_id
		WHERE wt.work_uuid = ? AND wt.origin = 'user'
		ORDER BY t.name COLLATE NOCASE ASC
	`, workUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// AddWorkUserTag thêm một tag tự đặt (origin='user') cho tác phẩm (không đụng tag từ nguồn).
func (s *Store) AddWorkUserTag(workUUID, tagName string) ([]string, error) {
	name := strings.TrimSpace(tagName)
	if name == "" {
		return nil, fmt.Errorf("tên tag không được để trống")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tagID, err := upsertTagTx(tx, name)
	if err != nil {
		return nil, fmt.Errorf("không thể lưu tag %q: %w", name, err)
	}
	if _, err := tx.Exec(`
		INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin)
		VALUES (?, ?, 'user')
	`, workUUID, tagID); err != nil {
		return nil, fmt.Errorf("không thể gắn tag %q: %w", name, err)
	}
	if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.listUserTags(workUUID)
}

// RemoveWorkUserTag xóa một tag tự đặt (origin='user') khỏi tác phẩm.
func (s *Store) RemoveWorkUserTag(workUUID, tagName string) ([]string, error) {
	name := strings.TrimSpace(tagName)
	if name == "" {
		return s.listUserTags(workUUID)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`
		DELETE FROM work_tags
		WHERE work_uuid = ? AND origin = 'user'
		  AND tag_id IN (SELECT id FROM tags WHERE name = ? COLLATE NOCASE)
	`, workUUID, name)
	if err != nil {
		return nil, fmt.Errorf("không thể xóa tag %q: %w", name, err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if _, err := tx.Exec(`UPDATE works SET updated_at = ? WHERE uuid = ?`, now, workUUID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.listUserTags(workUUID)
}
