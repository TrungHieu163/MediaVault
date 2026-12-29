package backup

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/sources"
)

const (
	MergeKeepLocal   = "keep_local"
	MergeUseNewer    = "use_newer"
	MergeUseIncoming = "use_incoming"
)

// MergeConflict mô tả một tác phẩm trùng (theo UUID hoặc nguồn+loại+ID) có dữ liệu khác nhau giữa máy và file nhập.
type MergeConflict struct {
	IncomingUUID     string   `json:"incomingUuid"`
	LocalUUID        string   `json:"localUuid"`
	MatchReason      string   `json:"matchReason"` // "uuid" | "source"
	Category         string   `json:"category"`
	LocalTitle       string   `json:"localTitle"`
	IncomingTitle    string   `json:"incomingTitle"`
	LocalStatus      string   `json:"localStatus"`
	IncomingStatus   string   `json:"incomingStatus"`
	LocalProgress    string   `json:"localProgress"`
	IncomingProgress string   `json:"incomingProgress"`
	LocalUpdatedAt   string   `json:"localUpdatedAt"`
	IncomingUpdatedAt string  `json:"incomingUpdatedAt"`
	NewerSide        string   `json:"newerSide"` // "local" | "incoming" | "equal"
	Differences      []string `json:"differences"`
}

// MergeDeletedItem là tác phẩm có trong file nhập nhưng từng bị người dùng xóa trên máy hiện tại.
type MergeDeletedItem struct {
	UUID      string `json:"uuid"`
	Title     string `json:"title"`
	Category  string `json:"category"`
	DeletedAt string `json:"deletedAt"`
}

// MergePlan tóm tắt kết quả phân tích trước khi người dùng xác nhận Gộp (Merge).
type MergePlan struct {
	NewCount           int                `json:"newCount"`
	UnchangedCount     int                `json:"unchangedCount"`
	SeriesNewCount     int                `json:"seriesNewCount"`
	SeriesUpdatedCount int                `json:"seriesUpdatedCount"`
	Conflicts          []MergeConflict    `json:"conflicts"`
	DeletedItems       []MergeDeletedItem `json:"deletedItems"`
}

// MergeOptions chứa lựa chọn xử lý xung đột và tùy chọn khôi phục mục đã xóa của người dùng.
type MergeOptions struct {
	DefaultStrategy string            `json:"defaultStrategy"` // "keep_local" | "use_newer" | "use_incoming"
	PerConflict     map[string]string `json:"perConflict"`     // incomingUuid -> strategy
	RestoreDeleted  bool              `json:"restoreDeleted"`
}

// MergeResult tóm tắt kết quả sau khi thực hiện Gộp dữ liệu.
type MergeResult struct {
	Added            int    `json:"added"`
	Updated          int    `json:"updated"`
	KeptLocal        int    `json:"keptLocal"`
	Unchanged        int    `json:"unchanged"`
	SkippedDeleted   int    `json:"skippedDeleted"`
	RestoredDeleted  int    `json:"restoredDeleted"`
	SeriesAdded      int    `json:"seriesAdded"`
	SeriesUpdated    int    `json:"seriesUpdated"`
	CoversRestored   int    `json:"coversRestored"`
	CoversFailed     int    `json:"coversFailed"`
	SafetyBackupPath string `json:"safetyBackupPath"`
}

// LoadSnapshotFromBackupFile đọc LibrarySnapshot từ file .json hoặc .zip.
// Với file .zip, hàm trả về staged != nil (chứa thư mục covers tạm) và người gọi PHẢI defer os.RemoveAll(staged.RootDir).
func LoadSnapshotFromBackupFile(filePath string) (LibrarySnapshot, string, *StagedRestore, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filePath)))
	switch ext {
	case ".json":
		snap, _, err := LoadJSONSnapshot(filePath)
		if err != nil {
			return LibrarySnapshot{}, "", nil, err
		}
		return snap, "json", nil, nil
	case ".zip":
		staged, err := ExtractAndVerifyZIP(filePath)
		if err != nil {
			return LibrarySnapshot{}, "", nil, err
		}
		tmpStore, err := db.Open(staged.DBPath, "")
		if err != nil {
			_ = os.RemoveAll(staged.RootDir)
			return LibrarySnapshot{}, "", nil, fmt.Errorf("không mở được database trong file ZIP: %w", err)
		}
		snap, readErr := ReadLibrarySnapshot(tmpStore, "")
		_ = tmpStore.Close()
		if readErr != nil {
			_ = os.RemoveAll(staged.RootDir)
			return LibrarySnapshot{}, "", nil, fmt.Errorf("không đọc được dữ liệu trong file ZIP: %w", readErr)
		}
		return snap, "zip", staged, nil
	default:
		return LibrarySnapshot{}, "", nil, fmt.Errorf("chỉ hỗ trợ file sao lưu định dạng .zip hoặc .json")
	}
}

// PlanMerge đối chiếu thư viện hiện tại với bản sao lưu để liệt kê mục thêm mới, trùng xung đột và mục đã xóa trước đó.
func PlanMerge(store *db.Store, incoming LibrarySnapshot) (MergePlan, error) {
	local, err := ReadLibrarySnapshot(store, "")
	if err != nil {
		return MergePlan{}, err
	}

	localByUUID := make(map[string]SnapshotWork, len(local.Works))
	localBySource := make(map[string]SnapshotWork, len(local.Works))
	for _, w := range local.Works {
		localByUUID[w.UUID] = w
		if k := snapshotSourceKey(w.Source, w.Category); k != "" {
			localBySource[k] = w
		}
	}

	localDeleted := make(map[string]string, len(local.DeletedWorks))
	for _, d := range local.DeletedWorks {
		localDeleted[d.UUID] = d.DeletedAt
	}

	plan := MergePlan{
		Conflicts:    []MergeConflict{},
		DeletedItems: []MergeDeletedItem{},
	}

	// File sao lưu cũ (schema < 3) không có cột chapters, (schema < 7) không có cột release_status -> bỏ qua so sánh trường chưa tồn tại để tránh báo xung đột giả.
	hasChaptersField := incoming.SchemaVersion >= 3
	hasReleaseStatusField := incoming.SchemaVersion >= 7

	uuidRemap := map[string]string{}
	candidateActive := map[string]bool{}
	for _, w := range local.Works {
		candidateActive[w.UUID] = true
	}

	for _, inc := range incoming.Works {
		localWork, reason, matched := matchIncomingWork(inc, localByUUID, localBySource)
		if matched {
			uuidRemap[inc.UUID] = localWork.UUID
			diffs := diffSnapshotWorks(localWork, inc, hasChaptersField, hasReleaseStatusField)
			if len(diffs) == 0 {
				plan.UnchangedCount++
				continue
			}
			plan.Conflicts = append(plan.Conflicts, MergeConflict{
				IncomingUUID:      inc.UUID,
				LocalUUID:         localWork.UUID,
				MatchReason:       reason,
				Category:          localWork.Category,
				LocalTitle:        localWork.EffectiveTitle(),
				IncomingTitle:     inc.EffectiveTitle(),
				LocalStatus:       localWork.Status,
				IncomingStatus:    inc.Status,
				LocalProgress:     localWork.ProgressSummary(),
				IncomingProgress:  inc.ProgressSummary(),
				LocalUpdatedAt:    localWork.UpdatedAt,
				IncomingUpdatedAt: inc.UpdatedAt,
				NewerSide:         compareTimestamps(localWork.UpdatedAt, inc.UpdatedAt),
				Differences:       diffs,
			})
			continue
		}

		if delAt, wasDeleted := localDeleted[inc.UUID]; wasDeleted {
			plan.DeletedItems = append(plan.DeletedItems, MergeDeletedItem{
				UUID:      inc.UUID,
				Title:     inc.EffectiveTitle(),
				Category:  inc.Category,
				DeletedAt: delAt,
			})
			continue
		}

		uuidRemap[inc.UUID] = inc.UUID
		candidateActive[inc.UUID] = true
		plan.NewCount++
	}

	// Phân tích trước số nhóm Series thêm mới hoặc có thay đổi (tên Series, vai trò, hoặc thành viên mới).
	localSeriesByUUID := make(map[string]SnapshotSeries, len(local.Series))
	localWorkToSeries := map[string]string{}
	for _, ls := range local.Series {
		localSeriesByUUID[ls.UUID] = ls
		for _, lm := range ls.Members {
			localWorkToSeries[lm.WorkUUID] = ls.UUID
		}
	}
	for _, ser := range incoming.Series {
		serUUID := strings.TrimSpace(ser.UUID)
		serName := strings.TrimSpace(ser.Name)
		if serUUID == "" || serName == "" {
			continue
		}
		eligible := []SnapshotSeriesMember{}
		seenM := map[string]bool{}
		for _, m := range ser.Members {
			mapped := m.WorkUUID
			if r, ok := uuidRemap[m.WorkUUID]; ok {
				mapped = r
			}
			if !candidateActive[mapped] || seenM[mapped] {
				continue
			}
			if ownerSer := localWorkToSeries[mapped]; ownerSer != "" && ownerSer != serUUID {
				continue
			}
			seenM[mapped] = true
			eligible = append(eligible, SnapshotSeriesMember{
				WorkUUID: mapped,
				Role:     strings.TrimSpace(m.Role),
			})
		}
		localSer, exists := localSeriesByUUID[serUUID]
		if !exists {
			if len(eligible) > 0 {
				plan.SeriesNewCount++
				for _, m := range eligible {
					if localWorkToSeries[m.WorkUUID] == "" {
						localWorkToSeries[m.WorkUUID] = serUUID
					}
				}
			}
			continue
		}
		localRoles := make(map[string]string, len(localSer.Members))
		for _, lm := range localSer.Members {
			localRoles[lm.WorkUUID] = strings.TrimSpace(lm.Role)
		}
		changed := strings.TrimSpace(localSer.Name) != serName
		for _, m := range eligible {
			curRole, hasMember := localRoles[m.WorkUUID]
			if !hasMember || curRole != m.Role {
				changed = true
			}
		}
		if changed {
			plan.SeriesUpdatedCount++
		}
	}

	return plan, nil
}

// ApplyMerge gộp LibrarySnapshot vào thư viện SQLite hiện tại theo đúng chiến lược xung đột và tùy chọn deleted_works.
// Nếu incomingCoversDir != "" (gộp từ ZIP), hàm cũng chép các ảnh bìa tương ứng vào coversDir.
func ApplyMerge(
	store *db.Store,
	coversDir string,
	incoming LibrarySnapshot,
	incomingCoversDir string,
	opts MergeOptions,
) (MergeResult, error) {
	if store == nil {
		return MergeResult{}, fmt.Errorf("database chưa sẵn sàng")
	}
	if err := validateSnapshotVersion(incoming); err != nil {
		return MergeResult{}, err
	}
	if err := validateSnapshotData(incoming); err != nil {
		return MergeResult{}, err
	}

	defaultStrat := normalizeMergeStrategy(opts.DefaultStrategy)
	local, err := ReadLibrarySnapshot(store, "")
	if err != nil {
		return MergeResult{}, err
	}

	localByUUID := make(map[string]SnapshotWork, len(local.Works))
	localBySource := make(map[string]SnapshotWork, len(local.Works))
	for _, w := range local.Works {
		localByUUID[w.UUID] = w
		if k := snapshotSourceKey(w.Source, w.Category); k != "" {
			localBySource[k] = w
		}
	}

	localDeleted := make(map[string]bool, len(local.DeletedWorks))
	for _, d := range local.DeletedWorks {
		localDeleted[d.UUID] = true
	}

	res := MergeResult{}
	uuidRemap := map[string]string{}
	coversToCopy := map[string]bool{}
	activeUUIDs := map[string]bool{}
	for _, w := range local.Works {
		activeUUIDs[w.UUID] = true
	}

	// Chuẩn bị bản ghi công việc với con trỏ ảnh bìa hợp lệ (chỉ chấp nhận tên phẳng an toàn, nằm gọn trong incomingCoversDir).
	prepareCovers := func(w SnapshotWork) SnapshotWork {
		clean := w
		if clean.CoverFile != nil {
			if base, srcPath, ok := safeFlatCoverPath(incomingCoversDir, *clean.CoverFile); ok && fileExists(srcPath) {
				b := base
				clean.CoverFile = &b
				coversToCopy[base] = true
			} else {
				clean.CoverFile = nil
			}
		}
		if clean.Source != nil {
			srcCopy := *clean.Source
			if srcCopy.CoverFile != nil {
				if base, srcPath, ok := safeFlatCoverPath(incomingCoversDir, *srcCopy.CoverFile); ok && fileExists(srcPath) {
					b := base
					srcCopy.CoverFile = &b
					coversToCopy[base] = true
				} else {
					srcCopy.CoverFile = nil
				}
			}
			clean.Source = &srcCopy
		}
		return clean
	}

	tx, err := store.DB().Begin()
	if err != nil {
		return MergeResult{}, fmt.Errorf("không thể bắt đầu giao dịch gộp dữ liệu: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	hasChaptersField := incoming.SchemaVersion >= 3
	hasReleaseStatusField := incoming.SchemaVersion >= 7

	for _, inc := range incoming.Works {
		localWork, _, matched := matchIncomingWork(inc, localByUUID, localBySource)
		if matched {
			uuidRemap[inc.UUID] = localWork.UUID
			diffs := diffSnapshotWorks(localWork, inc, hasChaptersField, hasReleaseStatusField)
			if len(diffs) == 0 {
				res.Unchanged++
				continue
			}

			strat := defaultStrat
			if override, ok := opts.PerConflict[inc.UUID]; ok && strings.TrimSpace(override) != "" {
				strat = normalizeMergeStrategy(override)
			}

			takeIncoming := false
			switch strat {
			case MergeUseIncoming:
				takeIncoming = true
			case MergeUseNewer:
				takeIncoming = compareTimestamps(localWork.UpdatedAt, inc.UpdatedAt) == "incoming"
			default: // MergeKeepLocal
				takeIncoming = false
			}

			if !takeIncoming {
				res.KeptLocal++
				continue
			}

			prepared := prepareCovers(inc)
			// File sao lưu cũ (schema < 3) không có cột chapters: giữ nguyên số chương đang có ở máy local, tuyệt đối không xóa.
			if !hasChaptersField {
				if prepared.Chapters == nil && localWork.Chapters != nil {
					v := *localWork.Chapters
					prepared.Chapters = &v
				}
				if prepared.Source != nil && prepared.Source.Chapters == nil &&
					localWork.Source != nil && localWork.Source.Chapters != nil {
					v := *localWork.Source.Chapters
					prepared.Source.Chapters = &v
				}
			}
			// File sao lưu cũ (schema < 7) không có cột release_status: giữ nguyên tình trạng phát hành đang có ở máy local.
			if !hasReleaseStatusField {
				if prepared.ReleaseStatus == nil && localWork.ReleaseStatus != nil {
					v := *localWork.ReleaseStatus
					prepared.ReleaseStatus = &v
				}
				if prepared.Source != nil && prepared.Source.ReleaseStatus == nil &&
					localWork.Source != nil && localWork.Source.ReleaseStatus != nil {
					v := *localWork.Source.ReleaseStatus
					prepared.Source.ReleaseStatus = &v
				}
			}
			// Khi gộp từ JSON (không mang file ảnh):
			// - Ảnh tự dán (works.cover_file): chỉ giữ khi file nhập VẪN đang khóa ảnh đó (không tự khóa lại nếu file nhập đã mở khóa về nil).
			// - Ảnh nguồn (work_sources.cover_file): chỉ giữ file cũ trên máy khi không bị che bởi ảnh tự dán VÀ cùng cover_url
			//   (nếu đổi nguồn hoặc đổi cover_url thì để nil để bước RedownloadMissingCovers tải lại ảnh mới).
			if incomingCoversDir == "" {
				if inc.CoverFile != nil && ptrTrim(inc.CoverFile) != "" {
					if coversDir != "" {
						if kept, _ := resolveExistingCover(inc.CoverFile, coversDir); kept != nil {
							prepared.CoverFile = kept
						}
					} else if localWork.CoverFile != nil && strings.EqualFold(ptrTrim(inc.CoverFile), ptrTrim(localWork.CoverFile)) {
						v := ptrTrim(localWork.CoverFile)
						prepared.CoverFile = &v
					}
				}
				if prepared.CoverFile == nil && prepared.Source != nil && inc.Source != nil &&
					localWork.Source != nil && localWork.Source.CoverFile != nil && ptrTrim(localWork.Source.CoverFile) != "" &&
					ptrTrim(localWork.Source.CoverURL) == ptrTrim(inc.Source.CoverURL) {
					if coversDir != "" {
						if kept, _ := resolveExistingCover(localWork.Source.CoverFile, coversDir); kept != nil {
							prepared.Source.CoverFile = kept
						}
					} else {
						v := ptrTrim(localWork.Source.CoverFile)
						prepared.Source.CoverFile = &v
					}
				}
			}
			// Kiểm tra xung đột UNIQUE(source, source_type, source_id) trước khi cập nhật.
			if err := checkWorkSourceConflictTx(tx, prepared, localWork.UUID, inc.EffectiveTitle()); err != nil {
				return MergeResult{}, err
			}
			if err := replaceSnapshotWorkTx(tx, prepared, localWork.UUID); err != nil {
				return MergeResult{}, fmt.Errorf("không cập nhật được tác phẩm %q khi gộp: %w", inc.EffectiveTitle(), err)
			}
			// Đồng bộ lại localByUUID và localBySource sau khi cập nhật trong tx để tránh khớp nhầm vòng lặp sau.
			if oldKey := snapshotSourceKey(localWork.Source, localWork.Category); oldKey != "" {
				delete(localBySource, oldKey)
			}
			updatedLocal := prepared
			updatedLocal.UUID = localWork.UUID
			localByUUID[localWork.UUID] = updatedLocal
			if newKey := snapshotSourceKey(updatedLocal.Source, updatedLocal.Category); newKey != "" {
				localBySource[newKey] = updatedLocal
			}
			res.Updated++
			continue
		}

		// Tác phẩm chưa có trên máy hiện tại: kiểm tra bảng deleted_works.
		if localDeleted[inc.UUID] {
			if !opts.RestoreDeleted {
				res.SkippedDeleted++
				continue
			}
			if _, err := tx.Exec(`DELETE FROM deleted_works WHERE uuid = ?`, inc.UUID); err != nil {
				return MergeResult{}, err
			}
			prepared := prepareCovers(inc)
			if incomingCoversDir == "" && coversDir != "" && inc.CoverFile != nil {
				if kept, _ := resolveExistingCover(inc.CoverFile, coversDir); kept != nil {
					prepared.CoverFile = kept
				}
			}
			if err := checkWorkSourceConflictTx(tx, prepared, inc.UUID, inc.EffectiveTitle()); err != nil {
				return MergeResult{}, err
			}
			if err := insertSnapshotWorkTx(tx, prepared, inc.UUID); err != nil {
				return MergeResult{}, fmt.Errorf("không khôi phục được tác phẩm đã xóa %q: %w", inc.EffectiveTitle(), err)
			}
			uuidRemap[inc.UUID] = inc.UUID
			activeUUIDs[inc.UUID] = true
			localByUUID[inc.UUID] = prepared
			if newKey := snapshotSourceKey(prepared.Source, prepared.Category); newKey != "" {
				localBySource[newKey] = prepared
			}
			res.RestoredDeleted++
			res.Added++
			continue
		}

		// Tác phẩm mới hoàn toàn -> thêm vào thư viện.
		prepared := prepareCovers(inc)
		if incomingCoversDir == "" && coversDir != "" && inc.CoverFile != nil {
			if kept, _ := resolveExistingCover(inc.CoverFile, coversDir); kept != nil {
				prepared.CoverFile = kept
			}
		}
		if err := checkWorkSourceConflictTx(tx, prepared, inc.UUID, inc.EffectiveTitle()); err != nil {
			return MergeResult{}, err
		}
		if err := insertSnapshotWorkTx(tx, prepared, inc.UUID); err != nil {
			return MergeResult{}, fmt.Errorf("không thêm được tác phẩm %q khi gộp: %w", inc.EffectiveTitle(), err)
		}
		uuidRemap[inc.UUID] = inc.UUID
		activeUUIDs[inc.UUID] = true
		localByUUID[inc.UUID] = prepared
		if newKey := snapshotSourceKey(prepared.Source, prepared.Category); newKey != "" {
			localBySource[newKey] = prepared
		}
		res.Added++
	}

	// Gộp các nhóm Series:
	// - Series chưa tồn tại: chỉ tạo khi có ít nhất 1 thành viên hợp lệ chưa thuộc Series khác.
	// - Series đã tồn tại: cập nhật tên Series và vai trò thành viên theo chiến lược Gộp đang chọn
	//   (so sánh series.updated_at khi chọn Lấy bản mới hơn), luôn gộp thêm thành viên mới chưa thuộc Series khác
	//   và KHÔNG tự gỡ các thành viên đang có trên máy.
	localSeriesByUUID := make(map[string]SnapshotSeries, len(local.Series))
	for _, ls := range local.Series {
		localSeriesByUUID[ls.UUID] = ls
	}

	for _, ser := range incoming.Series {
		serUUID := strings.TrimSpace(ser.UUID)
		serName := strings.TrimSpace(ser.Name)
		if serUUID == "" || serName == "" {
			continue
		}
		eligibleMembers := []SnapshotSeriesMember{}
		seenEligible := map[string]bool{}
		for _, m := range ser.Members {
			mappedUUID := m.WorkUUID
			if remapped, ok := uuidRemap[m.WorkUUID]; ok {
				mappedUUID = remapped
			}
			if !activeUUIDs[mappedUUID] || seenEligible[mappedUUID] {
				continue
			}
			var existingSeries string
			qErr := tx.QueryRow(`SELECT series_uuid FROM series_members WHERE work_uuid = ?`, mappedUUID).Scan(&existingSeries)
			if qErr == nil && existingSeries != serUUID {
				// Tác phẩm này đã thuộc một Series khác -> bỏ qua để tránh tạo Series rỗng hoặc giành thành viên.
				continue
			}
			if qErr != nil && qErr != sql.ErrNoRows {
				return MergeResult{}, qErr
			}
			seenEligible[mappedUUID] = true
			eligibleMembers = append(eligibleMembers, SnapshotSeriesMember{
				WorkUUID: mappedUUID,
				Role:     strings.TrimSpace(m.Role),
			})
		}

		upd := strings.TrimSpace(ser.UpdatedAt)
		if upd == "" {
			upd = time.Now().UTC().Format(time.RFC3339)
		}

		localSer, existsLocal := localSeriesByUUID[serUUID]
		if !existsLocal {
			if len(eligibleMembers) == 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO series (uuid, name, updated_at) VALUES (?, ?, ?)`, serUUID, serName, upd); err != nil {
				return MergeResult{}, err
			}
			for _, m := range eligibleMembers {
				if _, err := tx.Exec(`
					INSERT OR IGNORE INTO series_members (series_uuid, work_uuid, role)
					VALUES (?, ?, ?)
				`, serUUID, m.WorkUUID, m.Role); err != nil {
					return MergeResult{}, err
				}
			}
			res.SeriesAdded++
			continue
		}

		takeIncomingSeries := false
		switch defaultStrat {
		case MergeUseIncoming:
			takeIncomingSeries = true
		case MergeUseNewer:
			takeIncomingSeries = compareTimestamps(localSer.UpdatedAt, ser.UpdatedAt) == "incoming"
		default: // MergeKeepLocal
			takeIncomingSeries = false
		}

		seriesChanged := false
		if takeIncomingSeries && strings.TrimSpace(localSer.Name) != serName {
			if _, err := tx.Exec(`UPDATE series SET name = ?, updated_at = ? WHERE uuid = ?`, serName, upd, serUUID); err != nil {
				return MergeResult{}, err
			}
			seriesChanged = true
		} else if takeIncomingSeries && compareTimestamps(localSer.UpdatedAt, upd) == "incoming" {
			if _, err := tx.Exec(`UPDATE series SET updated_at = ? WHERE uuid = ?`, upd, serUUID); err != nil {
				return MergeResult{}, err
			}
		}

		localMemberRoles := make(map[string]string, len(localSer.Members))
		for _, lm := range localSer.Members {
			localMemberRoles[lm.WorkUUID] = strings.TrimSpace(lm.Role)
		}

		for _, m := range eligibleMembers {
			curRole, alreadyMember := localMemberRoles[m.WorkUUID]
			if !alreadyMember {
				if _, err := tx.Exec(`
					INSERT OR IGNORE INTO series_members (series_uuid, work_uuid, role)
					VALUES (?, ?, ?)
				`, serUUID, m.WorkUUID, m.Role); err != nil {
					return MergeResult{}, err
				}
				localMemberRoles[m.WorkUUID] = m.Role
				seriesChanged = true
			} else if takeIncomingSeries && curRole != m.Role {
				if _, err := tx.Exec(`
					UPDATE series_members SET role = ? WHERE series_uuid = ? AND work_uuid = ?
				`, m.Role, serUUID, m.WorkUUID); err != nil {
					return MergeResult{}, err
				}
				localMemberRoles[m.WorkUUID] = m.Role
				seriesChanged = true
			}
		}

		if seriesChanged {
			res.SeriesUpdated++
		}
	}

	// Gộp thêm danh sách deleted_works từ file nhập cho các UUID hiện không có trong thư viện.
	for _, d := range incoming.DeletedWorks {
		if strings.TrimSpace(d.UUID) == "" || activeUUIDs[d.UUID] {
			continue
		}
		dt := d.DeletedAt
		if dt == "" {
			dt = time.Now().UTC().Format(time.RFC3339)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO deleted_works (uuid, deleted_at) VALUES (?, ?)`, d.UUID, dt); err != nil {
			return MergeResult{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return MergeResult{}, fmt.Errorf("không thể hoàn tất gộp dữ liệu: %w", err)
	}

	// Chép các file ảnh bìa từ file ZIP sang data/covers/ sau khi giao dịch SQLite đã thành công.
	if incomingCoversDir != "" && coversDir != "" && len(coversToCopy) > 0 {
		if err := os.MkdirAll(coversDir, 0o755); err == nil {
			for name := range coversToCopy {
				_, src, okSrc := safeFlatCoverPath(incomingCoversDir, name)
				_, dst, okDst := safeFlatCoverPath(coversDir, name)
				if !okSrc || !okDst {
					res.CoversFailed++
					continue
				}
				if err := copyFileAtomic(src, dst); err == nil {
					res.CoversRestored++
				} else {
					res.CoversFailed++
				}
			}
		}
	}

	// Dọn các file ảnh bìa cũ trong data/covers/ không còn được bất kỳ tác phẩm nào tham chiếu sau khi Gộp.
	pruneUnreferencedCovers(store, coversDir)

	return res, nil
}

// pruneUnreferencedCovers xóa an toàn các file phẳng trong coversDir không còn được tham chiếu
// bởi bất kỳ dòng nào trong works.cover_file hoặc work_sources.cover_file.
func pruneUnreferencedCovers(store *db.Store, coversDir string) {
	if store == nil || strings.TrimSpace(coversDir) == "" {
		return
	}
	rows, err := store.DB().Query(`
		SELECT cover_file FROM works WHERE COALESCE(cover_file, '') != ''
		UNION
		SELECT cover_file FROM work_sources WHERE COALESCE(cover_file, '') != ''
	`)
	if err != nil {
		return
	}
	referenced := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return
		}
		clean := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
		if clean != "" && clean != "." {
			referenced[clean] = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return
	}
	_ = rows.Close()

	files, err := listFlatFiles(coversDir)
	if err != nil {
		return
	}
	for _, name := range files {
		if !referenced[strings.ToLower(name)] {
			_ = os.Remove(filepath.Join(coversDir, name))
		}
	}
}

// RedownloadMissingCovers tải lại ảnh bìa từ work_sources.cover_url cho các tác phẩm chưa có file ảnh cục bộ
// (hữu ích ngay sau khi khôi phục/gộp từ file JSON khi máy có kết nối mạng). Không đổi works.updated_at.
func RedownloadMissingCovers(ctx context.Context, store *db.Store, coversDir string) (int, int) {
	return RedownloadMissingCoversWithClient(ctx, store, coversDir, nil)
}

// RedownloadMissingCoversWithClient cho phép truyền HTTP client tùy chọn (hữu ích cho unit test).
func RedownloadMissingCoversWithClient(ctx context.Context, store *db.Store, coversDir string, client *http.Client) (int, int) {
	if store == nil || coversDir == "" {
		return 0, 0
	}
	type item struct {
		workUUID  string
		coverFile string
		coverURL  string
	}
	rows, err := store.DB().Query(`
		SELECT ws.work_uuid, COALESCE(ws.cover_file, ''), COALESCE(ws.cover_url, '')
		FROM work_sources ws
		JOIN works w ON w.uuid = ws.work_uuid
		WHERE COALESCE(ws.cover_url, '') != ''
		  AND COALESCE(w.cover_file, '') = ''
	`)
	if err != nil {
		return 0, 0
	}
	list := []item{}
	for rows.Next() {
		var it item
		if rows.Scan(&it.workUUID, &it.coverFile, &it.coverURL) == nil {
			if it.coverFile == "" || !fileExists(filepath.Join(coversDir, it.coverFile)) {
				list = append(list, it)
			}
		}
	}
	rows.Close()

	downloaded := 0
	failed := 0
	for _, it := range list {
		if ctx.Err() != nil {
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		saved, err := sources.DownloadCover(itemCtx, client, it.coverURL, coversDir, it.workUUID, "source")
		cancel()
		if err != nil || saved == "" {
			failed++
			continue
		}
		if _, err := store.DB().Exec(`UPDATE work_sources SET cover_file = ? WHERE work_uuid = ?`, saved, it.workUUID); err != nil {
			_ = os.Remove(filepath.Join(coversDir, saved))
			failed++
			continue
		}
		downloaded++
	}
	return downloaded, failed
}

func normalizeMergeStrategy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case MergeUseIncoming:
		return MergeUseIncoming
	case MergeUseNewer:
		return MergeUseNewer
	default:
		return MergeKeepLocal
	}
}

func snapshotSourceKey(src *SnapshotSource, fallbackCategory string) string {
	if src == nil || strings.TrimSpace(src.Source) == "" || strings.TrimSpace(src.SourceID) == "" {
		return ""
	}
	srcType := strings.TrimSpace(src.SourceType)
	if srcType == "" {
		srcType = strings.TrimSpace(fallbackCategory)
	}
	return strings.ToLower(strings.TrimSpace(src.Source)) + "|" +
		strings.ToLower(srcType) + "|" +
		strings.TrimSpace(src.SourceID)
}

func checkWorkSourceConflictTx(tx *sql.Tx, w SnapshotWork, targetUUID, title string) error {
	if w.Source == nil || strings.TrimSpace(w.Source.Source) == "" || strings.TrimSpace(w.Source.SourceID) == "" {
		return nil
	}
	srcName := strings.TrimSpace(w.Source.Source)
	srcID := strings.TrimSpace(w.Source.SourceID)
	srcType := strings.TrimSpace(w.Source.SourceType)
	if srcType == "" {
		srcType = strings.TrimSpace(w.Category)
	}
	var existingOwner string
	err := tx.QueryRow(`
		SELECT work_uuid FROM work_sources
		WHERE source = ? AND source_type = ? AND source_id = ?
	`, srcName, srcType, srcID).Scan(&existingOwner)
	if err == nil && existingOwner != targetUUID {
		return fmt.Errorf(
			"xung đột nguồn khi gộp %q: nguồn %s #%s đã thuộc về một tác phẩm khác trong thư viện hiện tại",
			title, srcName, srcID,
		)
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	return nil
}

func matchIncomingWork(
	inc SnapshotWork,
	localByUUID map[string]SnapshotWork,
	localBySource map[string]SnapshotWork,
) (SnapshotWork, string, bool) {
	if lw, ok := localByUUID[inc.UUID]; ok {
		return lw, "uuid", true
	}
	if k := snapshotSourceKey(inc.Source, inc.Category); k != "" {
		if lw, ok := localBySource[k]; ok {
			return lw, "source", true
		}
	}
	return SnapshotWork{}, "", false
}

func compareTimestamps(localISO, incomingISO string) string {
	lt, errL := time.Parse(time.RFC3339, localISO)
	it, errI := time.Parse(time.RFC3339, incomingISO)
	if errL == nil && errI == nil {
		if it.After(lt) {
			return "incoming"
		}
		if lt.After(it) {
			return "local"
		}
		return "equal"
	}
	if incomingISO > localISO {
		return "incoming"
	}
	if localISO > incomingISO {
		return "local"
	}
	return "equal"
}

func diffSnapshotWorks(a, b SnapshotWork, compareChapters, compareReleaseStatus bool) []string {
	diffs := []string{}
	if a.Category != b.Category {
		diffs = append(diffs, "Mục")
	}
	if snapshotSourceKey(a.Source, a.Category) != snapshotSourceKey(b.Source, b.Category) {
		diffs = append(diffs, "Nguồn")
	}
	if a.Status != b.Status {
		diffs = append(diffs, "Trạng thái")
	}
	if compareReleaseStatus && a.EffectiveReleaseStatus() != b.EffectiveReleaseStatus() {
		diffs = append(diffs, "Tình trạng phát hành")
	}
	if a.EffectiveTitle() != b.EffectiveTitle() {
		diffs = append(diffs, "Tên")
	}
	if !equalIntPtrs(a.EffectiveYear(), b.EffectiveYear()) {
		diffs = append(diffs, "Năm")
	}
	if a.Progress != b.Progress || a.ProgressSummary() != b.ProgressSummary() || !equalIntPtrs(a.EffectiveTotal(), b.EffectiveTotal()) || a.EffectiveUnit() != b.EffectiveUnit() {
		diffs = append(diffs, "Tiến độ")
	}
	if compareChapters && !equalIntPtrs(a.EffectiveChapters(), b.EffectiveChapters()) {
		diffs = append(diffs, "Số chương")
	}
	if strings.TrimSpace(a.Notes) != strings.TrimSpace(b.Notes) {
		diffs = append(diffs, "Ghi chú")
	}
	if len(a.Links) != len(b.Links) || !sameLinks(a.Links, b.Links) {
		diffs = append(diffs, "Link cá nhân")
	}
	if !samePlayedPlatforms(a.Platforms, b.Platforms) {
		diffs = append(diffs, "Hệ máy")
	}
	if !sameTagsByOrigin(a.Tags, b.Tags, "user") {
		diffs = append(diffs, "Tag tự thêm")
	}
	if !sameCreators(a, b) {
		diffs = append(diffs, "Studio / Tác giả")
	}
	if !sameCover(a, b) {
		diffs = append(diffs, "Ảnh bìa")
	}
	if !sameStrPtrs(a.Description, b.Description) || a.TagsLocked != b.TagsLocked || a.CreatorsLocked != b.CreatorsLocked || !sameTagsByOrigin(a.Tags, b.Tags, "locked_source") {
		diffs = append(diffs, "Thông tin chi tiết")
	}
	if !sameAliases(a.Aliases, b.Aliases) {
		diffs = append(diffs, "Tên phụ")
	}
	if !sameParts(a.Parts, b.Parts) {
		diffs = append(diffs, "Danh sách phần/DLC")
	}
	return diffs
}

func effectiveCreators(w SnapshotWork) []string {
	origin := "user"
	if w.Source != nil && !w.CreatorsLocked {
		origin = "source"
	}
	out := []string{}
	for _, c := range w.Creators {
		if c.Origin == origin {
			if n := strings.ToLower(strings.TrimSpace(c.Name)); n != "" {
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}

func sameCreators(a, b SnapshotWork) bool {
	ca := effectiveCreators(a)
	cb := effectiveCreators(b)
	if len(ca) != len(cb) {
		return false
	}
	for i := range ca {
		if ca[i] != cb[i] {
			return false
		}
	}
	return true
}

func ptrTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// sameCover so sánh ảnh bìa hiệu lực giữa hai bản snapshot khi Gộp:
// phân biệt thay đổi ảnh tự đặt (works.cover_file), đổi ảnh nguồn (cover_file/cover_url),
// nhưng không báo khác biệt giả khi hai máy khác UUID tải cùng một cover_url từ nguồn.
func sameCover(a, b SnapshotWork) bool {
	aUser := ptrTrim(a.CoverFile)
	bUser := ptrTrim(b.CoverFile)
	if aUser != bUser {
		return false
	}
	if aUser != "" {
		return true
	}

	var aSrcFile, aSrcURL, bSrcFile, bSrcURL string
	if a.Source != nil {
		aSrcFile = ptrTrim(a.Source.CoverFile)
		aSrcURL = ptrTrim(a.Source.CoverURL)
	}
	if b.Source != nil {
		bSrcFile = ptrTrim(b.Source.CoverFile)
		bSrcURL = ptrTrim(b.Source.CoverURL)
	}
	if aSrcURL != bSrcURL {
		return false
	}
	if aSrcFile == bSrcFile {
		return true
	}
	if a.UUID != b.UUID && aSrcURL != "" && aSrcFile != "" && bSrcFile != "" {
		return true
	}
	return false
}

func sameTagsByOrigin(a, b []SnapshotTag, origin string) bool {
	setA := map[string]bool{}
	for _, t := range a {
		if t.Origin == origin {
			if n := strings.ToLower(strings.TrimSpace(t.Name)); n != "" {
				setA[n] = true
			}
		}
	}
	setB := map[string]bool{}
	for _, t := range b {
		if t.Origin == origin {
			if n := strings.ToLower(strings.TrimSpace(t.Name)); n != "" {
				setB[n] = true
			}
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

func equalIntPtrs(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func sameStrPtrs(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return strings.TrimSpace(*a) == strings.TrimSpace(*b)
}

func sameLinks(a, b []SnapshotLink) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].URL != b[i].URL || a[i].Label != b[i].Label {
			return false
		}
	}
	return true
}

func samePlayedPlatforms(a, b []SnapshotPlatform) bool {
	pa := []string{}
	for _, p := range a {
		if p.Played {
			pa = append(pa, strings.ToLower(p.Name))
		}
	}
	pb := []string{}
	for _, p := range b {
		if p.Played {
			pb = append(pb, strings.ToLower(p.Name))
		}
	}
	if len(pa) != len(pb) {
		return false
	}
	sort.Strings(pa)
	sort.Strings(pb)
	for i := range pa {
		if pa[i] != pb[i] {
			return false
		}
	}
	return true
}

func sameAliases(a, b []SnapshotAlias) bool {
	setA := map[string]bool{}
	for _, x := range a {
		if n := strings.ToLower(strings.TrimSpace(x.Name)); n != "" {
			setA[x.Origin+"|"+n] = true
		}
	}
	setB := map[string]bool{}
	for _, x := range b {
		if n := strings.ToLower(strings.TrimSpace(x.Name)); n != "" {
			setB[x.Origin+"|"+n] = true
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

func sameParts(a, b []SnapshotPart) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Label != b[i].Label || strings.TrimSpace(a[i].Tooltip) != strings.TrimSpace(b[i].Tooltip) || a[i].Done != b[i].Done || a[i].Hidden != b[i].Hidden {
			return false
		}
	}
	return true
}

func insertSnapshotWorkTx(tx *sql.Tx, w SnapshotWork, targetUUID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	createdAt := w.CreatedAt
	if createdAt == "" {
		createdAt = now
	}
	updatedAt := w.UpdatedAt
	if updatedAt == "" {
		updatedAt = now
	}

	var titleVal, titleSearchVal, yearVal, descVal, coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal any
	if w.Title != nil {
		titleVal = *w.Title
		titleSearchVal = db.NormalizeSearch(*w.Title)
	}
	if w.Year != nil {
		yearVal = *w.Year
	}
	if w.Description != nil {
		descVal = *w.Description
	}
	if w.CoverFile != nil && strings.TrimSpace(*w.CoverFile) != "" {
		coverVal = strings.TrimSpace(*w.CoverFile)
	}
	if w.Total != nil {
		totalVal = *w.Total
	}
	if w.Chapters != nil {
		chaptersVal = *w.Chapters
	}
	if w.Unit != nil && *w.Unit != "" {
		unitVal = *w.Unit
	}
	if w.Category != "game" && w.ReleaseStatus != nil {
		if norm, err := db.NormalizeReleaseStatus(*w.ReleaseStatus); err == nil {
			releaseStatusVal = norm
		}
	}

	tagsLocked := 0
	if w.TagsLocked {
		tagsLocked = 1
	}
	creatorsLocked := 0
	if w.CreatorsLocked {
		creatorsLocked = 1
	}

	if _, err := tx.Exec(`
		INSERT INTO works (
			uuid, category, status, title, title_search, year, description,
			cover_file, total, chapters, unit, release_status, progress, notes, tags_locked, creators_locked,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		targetUUID, w.Category, w.Status, titleVal, titleSearchVal, yearVal, descVal,
		coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal, w.Progress, w.Notes, tagsLocked, creatorsLocked,
		createdAt, updatedAt,
	); err != nil {
		return err
	}

	return insertSnapshotChildrenTx(tx, w, targetUUID)
}

// replaceSnapshotWorkTx cập nhật bảng works tại chỗ (giữ nguyên series_members) rồi thay toàn bộ bảng con.
func replaceSnapshotWorkTx(tx *sql.Tx, w SnapshotWork, targetUUID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	updatedAt := w.UpdatedAt
	if updatedAt == "" {
		updatedAt = now
	}

	var titleVal, titleSearchVal, yearVal, descVal, coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal any
	if w.Title != nil {
		titleVal = *w.Title
		titleSearchVal = db.NormalizeSearch(*w.Title)
	}
	if w.Year != nil {
		yearVal = *w.Year
	}
	if w.Description != nil {
		descVal = *w.Description
	}
	if w.CoverFile != nil && strings.TrimSpace(*w.CoverFile) != "" {
		coverVal = strings.TrimSpace(*w.CoverFile)
	}
	if w.Total != nil {
		totalVal = *w.Total
	}
	if w.Chapters != nil {
		chaptersVal = *w.Chapters
	}
	if w.Unit != nil && *w.Unit != "" {
		unitVal = *w.Unit
	}
	if w.Category != "game" && w.ReleaseStatus != nil {
		if norm, err := db.NormalizeReleaseStatus(*w.ReleaseStatus); err == nil {
			releaseStatusVal = norm
		}
	}

	tagsLocked := 0
	if w.TagsLocked {
		tagsLocked = 1
	}
	creatorsLocked := 0
	if w.CreatorsLocked {
		creatorsLocked = 1
	}

	if _, err := tx.Exec(`
		UPDATE works
		SET category = ?,
		    status = ?,
		    title = ?,
		    title_search = ?,
		    year = ?,
		    description = ?,
		    cover_file = ?,
		    total = ?,
		    chapters = ?,
		    unit = ?,
		    release_status = ?,
		    progress = ?,
		    notes = ?,
		    tags_locked = ?,
		    creators_locked = ?,
		    updated_at = ?
		WHERE uuid = ?
	`,
		w.Category, w.Status, titleVal, titleSearchVal, yearVal, descVal,
		coverVal, totalVal, chaptersVal, unitVal, releaseStatusVal, w.Progress, w.Notes, tagsLocked, creatorsLocked,
		updatedAt, targetUUID,
	); err != nil {
		return err
	}

	childTables := []string{
		"work_sources",
		"aliases",
		"work_tags",
		"work_creators",
		"parts",
		"work_platforms",
		"links",
		"source_relations",
	}
	for _, tbl := range childTables {
		if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE work_uuid = ?", targetUUID); err != nil {
			return err
		}
	}

	return insertSnapshotChildrenTx(tx, w, targetUUID)
}

func insertSnapshotChildrenTx(tx *sql.Tx, w SnapshotWork, targetUUID string) error {
	now := time.Now().UTC().Format(time.RFC3339)

	// 1. work_sources
	if w.Source != nil && strings.TrimSpace(w.Source.Source) != "" && strings.TrimSpace(w.Source.SourceID) != "" {
		s := w.Source
		var sTitle, sTitleSearch, sYear, sDesc, sCoverFile, sCoverURL, sTotal, sChapters, sUnit, sReleaseStatus, sSiteURL, sRaw any
		if s.Title != nil {
			sTitle = *s.Title
			sTitleSearch = db.NormalizeSearch(*s.Title)
		}
		if s.Year != nil {
			sYear = *s.Year
		}
		if s.Description != nil {
			sDesc = *s.Description
		}
		if s.CoverFile != nil && strings.TrimSpace(*s.CoverFile) != "" {
			sCoverFile = strings.TrimSpace(*s.CoverFile)
		}
		if s.CoverURL != nil {
			sCoverURL = *s.CoverURL
		}
		if s.Total != nil {
			sTotal = *s.Total
		}
		if s.Chapters != nil {
			sChapters = *s.Chapters
		}
		if s.Unit != nil && *s.Unit != "" {
			sUnit = *s.Unit
		}
		if w.Category != "game" && s.ReleaseStatus != nil {
			if norm, err := db.NormalizeReleaseStatus(*s.ReleaseStatus); err == nil && norm != "" {
				sReleaseStatus = norm
			}
		}
		if s.SiteURL != nil {
			sSiteURL = *s.SiteURL
		}
		if s.RawJSON != nil {
			sRaw = *s.RawJSON
		}
		syncedAt := s.SyncedAt
		if syncedAt == "" {
			syncedAt = now
		}
		srcType := strings.TrimSpace(s.SourceType)
		if srcType == "" {
			srcType = w.Category
		}
		if _, err := tx.Exec(`
			INSERT INTO work_sources (
				work_uuid, source, source_type, source_id, title, title_search,
				year, description, cover_file, cover_url, total, chapters, unit, release_status,
				site_url, raw_json, synced_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			targetUUID, strings.TrimSpace(s.Source), srcType, strings.TrimSpace(s.SourceID), sTitle, sTitleSearch,
			sYear, sDesc, sCoverFile, sCoverURL, sTotal, sChapters, sUnit, sReleaseStatus,
			sSiteURL, sRaw, syncedAt,
		); err != nil {
			return err
		}
	}

	// 2. aliases
	for _, a := range w.Aliases {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		origin := a.Origin
		if origin != "source" {
			origin = "user"
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO aliases (work_uuid, name, search, origin)
			VALUES (?, ?, ?, ?)
		`, targetUUID, name, db.NormalizeSearch(name), origin); err != nil {
			return err
		}
	}

	// 3. tags (hỗ trợ cả origin='source', 'locked_source' và 'user').
	for _, t := range w.Tags {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		origin := t.Origin
		if origin != "source" && origin != "locked_source" {
			origin = "user"
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO tags (name) VALUES (?)`, name); err != nil {
			return err
		}
		var tagID int64
		if err := tx.QueryRow(`SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, name).Scan(&tagID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO work_tags (work_uuid, tag_id, origin) VALUES (?, ?, ?)`, targetUUID, tagID, origin); err != nil {
			return err
		}
	}

	// 4. creators
	for _, c := range w.Creators {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		origin := c.Origin
		if origin != "source" {
			origin = "user"
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO creators (name, search) VALUES (?, ?)`, name, db.NormalizeSearch(name)); err != nil {
			return err
		}
		var cid int64
		if err := tx.QueryRow(`SELECT id FROM creators WHERE name = ? COLLATE NOCASE`, name).Scan(&cid); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO work_creators (work_uuid, creator_id, origin) VALUES (?, ?, ?)`, targetUUID, cid, origin); err != nil {
			return err
		}
	}

	// 5. parts
	for _, p := range w.Parts {
		if strings.TrimSpace(p.UUID) == "" || strings.TrimSpace(p.Label) == "" {
			continue
		}
		var spid any
		if p.SourcePartID != nil && strings.TrimSpace(*p.SourcePartID) != "" {
			spid = strings.TrimSpace(*p.SourcePartID)
		}
		done, hidden := 0, 0
		if p.Done {
			done = 1
		}
		if p.Hidden {
			hidden = 1
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, p.UUID, targetUUID, p.Position, p.Label, strings.TrimSpace(p.Tooltip), spid, done, hidden); err != nil {
			return err
		}
	}

	// 6. platforms
	for _, pl := range w.Platforms {
		name := strings.TrimSpace(pl.Name)
		if name == "" {
			continue
		}
		fs, played := 0, 0
		if pl.FromSource {
			fs = 1
		}
		if pl.Played {
			played = 1
		}
		if _, err := tx.Exec(`
			INSERT INTO work_platforms (work_uuid, name, from_source, played)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(work_uuid, name) DO UPDATE SET
				from_source = MAX(from_source, excluded.from_source),
				played = MAX(played, excluded.played)
		`, targetUUID, name, fs, played); err != nil {
			return err
		}
	}

	// 7. links (chỉ nhận http/https để đảm bảo an toàn khi nhập từ file JSON sửa ngoài)
	for _, l := range w.Links {
		validURL, err := db.ValidateHTTPURL(l.URL)
		if err != nil || strings.TrimSpace(l.UUID) == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO links (uuid, work_uuid, label, url, position)
			VALUES (?, ?, ?, ?, ?)
		`, l.UUID, targetUUID, l.Label, validURL, l.Position); err != nil {
			return err
		}
	}

	// 8. source_relations
	for _, rel := range w.Relations {
		if strings.TrimSpace(rel.Source) == "" || strings.TrimSpace(rel.TargetSourceID) == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO source_relations (work_uuid, source, target_source_type, target_source_id, relation)
			VALUES (?, ?, ?, ?, ?)
		`, targetUUID, rel.Source, rel.TargetSourceType, rel.TargetSourceID, rel.Relation); err != nil {
			return err
		}
	}

	return nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
