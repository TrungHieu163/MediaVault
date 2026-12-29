package backup

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mediavault/internal/db"
)

func TestExportAndRestoreJSONOverwrite(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2024 := 2024
	ep12 := 12
	w1, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:    "anime",
		Status:      "active",
		Source:      "anilist",
		SourceType:  "anime",
		SourceID:    "1001",
		Title:       "Frieren",
		Year:        &y2024,
		Description: "Fantasy journey",
		CoverFile:   "frieren_source.jpg",
		CoverURL:    "https://example.com/frieren.jpg",
		SiteURL:     "https://anilist.co/anime/1001",
		Total:       &ep12,
		Unit:        "episode",
		Aliases:     []string{"Sousou no Frieren"},
		Tags:        []string{"Fantasy", "Drama"},
		Creators:    []string{"Madhouse"},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource failed: %v", err)
	}
	if _, err := store.UpdateWorkNotes(w1.UUID, "Rất hay!"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkLink(w1.UUID, "Xem", "https://example.com/watch"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IncrementWorkProgress(w1.UUID); err != nil {
		t.Fatal(err)
	}

	ser, err := store.CreateSeries("Frieren Franchise")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(ser.UUID, w1.UUID, "Chuyển thể"); err != nil {
		t.Fatal(err)
	}

	// Thêm 1 bộ rồi xóa để sinh bản ghi trong deleted_works.
	delWork, err := store.CreateManualWork(db.CreateManualWorkInput{
		Category: "game",
		Status:   "planned",
		Title:    "Deleted Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteWork(delWork.UUID); err != nil {
		t.Fatal(err)
	}

	// Xuất JSON.
	jsonPath := filepath.Join(dir, "backup.json")
	exp, err := ExportJSON(store, jsonPath, "0.1.0")
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	if exp.WorkCount != 1 {
		t.Fatalf("expected 1 exported work, got %d", exp.WorkCount)
	}
	rawBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawBytes), "rawg_api_key") {
		t.Fatalf("JSON backup must never contain config/API key fields")
	}

	// Khôi phục ghi đè vào 1 DB trống hoàn toàn.
	dir2 := t.TempDir()
	coversDir2 := filepath.Join(dir2, "covers")
	_ = os.MkdirAll(coversDir2, 0o755)
	_ = os.WriteFile(filepath.Join(coversDir2, "stale.jpg"), []byte("old"), 0o644)

	store2, err := db.Open(filepath.Join(dir2, "library.db"), filepath.Join(dir2, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()

	snap, _, err := LoadJSONSnapshot(jsonPath)
	if err != nil {
		t.Fatalf("LoadJSONSnapshot failed: %v", err)
	}
	if len(snap.DeletedWorks) != 1 || snap.DeletedWorks[0].UUID != delWork.UUID {
		t.Fatalf("expected deleted_works preserved in JSON, got %+v", snap.DeletedWorks)
	}

	restoredCount, err := RestoreJSONOverwrite(store2, coversDir2, snap)
	if err != nil {
		t.Fatalf("RestoreJSONOverwrite failed: %v", err)
	}
	if restoredCount != 1 {
		t.Fatalf("expected 1 restored work, got %d", restoredCount)
	}

	got, err := store2.GetWorkDetail(w1.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail after restore failed: %v", err)
	}
	if got.Title != "Frieren" || got.Notes != "Rất hay!" || got.Progress != 1 {
		t.Fatalf("unexpected restored detail: %+v", got)
	}
	if len(got.Links) != 1 || got.Series == nil || got.Series.Name != "Frieren Franchise" {
		t.Fatalf("expected links & series restored, got links=%+v series=%+v", got.Links, got.Series)
	}
	// Ảnh bìa cũ phải được dọn sạch vì JSON không mang ảnh cục bộ.
	if fileExists(filepath.Join(coversDir2, "stale.jpg")) {
		t.Fatalf("expected stale cover removed on JSON overwrite")
	}
}

func TestRejectNewerJSONVersion(t *testing.T) {
	dir := t.TempDir()
	newerFormat := filepath.Join(dir, "newer-format.json")
	_ = os.WriteFile(newerFormat, []byte(`{"format_version": 99, "schema_version": 2, "works": []}`), 0o644)
	if _, _, err := LoadJSONSnapshot(newerFormat); err == nil {
		t.Fatalf("expected error for newer format_version")
	}

	newerSchema := filepath.Join(dir, "newer-schema.json")
	_ = os.WriteFile(newerSchema, []byte(`{"format_version": 1, "schema_version": 999, "works": []}`), 0o644)
	if _, _, err := LoadJSONSnapshot(newerSchema); err == nil {
		t.Fatalf("expected error for newer schema_version")
	}
}

func TestMergeConflictsStrategiesSourceMatchAndDeletedWorks(t *testing.T) {
	dirA := t.TempDir()
	storeA, err := db.Open(filepath.Join(dirA, "a.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()

	dirB := t.TempDir()
	storeB, err := db.Open(filepath.Join(dirB, "b.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	// 1. Tác phẩm trùng theo UUID: máy A cũ hơn, máy B mới hơn.
	wSharedA, err := storeA.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-shared-1",
		Category: "anime",
		Status:   "active",
		Title:    "Shared Anime",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeA.UpdateWorkNotes(wSharedA.UUID, "Old note A")

	time.Sleep(1100 * time.Millisecond)

	wSharedB, err := storeB.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-shared-1",
		Category: "anime",
		Status:   "completed",
		Title:    "Shared Anime",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeB.UpdateWorkNotes(wSharedB.UUID, "Newer note B")

	// 2. Tác phẩm trùng theo (source + source_type + source_id) dù khác UUID!
	wSrcA, err := storeA.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-src-local",
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "7777",
		Title:      "Berserk",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeA.UpdateWorkNotes(wSrcA.UUID, "Local Berserk note")

	wSrcB, err := storeB.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-src-incoming",
		Category:   "manga",
		Status:     "dropped",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "7777",
		Title:      "Berserk",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeB.UpdateWorkNotes(wSrcB.UUID, "Incoming Berserk note")

	// 3. Tác phẩm mới chỉ có trên máy B.
	if _, err := storeB.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-new-only-b",
		Category: "novel",
		Status:   "planned",
		Title:    "New Light Novel",
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Tác phẩm có trên máy B nhưng đã bị xóa trên máy A (nằm trong deleted_works của A).
	wDelA, err := storeA.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-deleted-on-a",
		Category: "game",
		Status:   "active",
		Title:    "Removed Game",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.DeleteWork(wDelA.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-deleted-on-a",
		Category: "game",
		Status:   "active",
		Title:    "Removed Game",
	}); err != nil {
		t.Fatal(err)
	}

	snapB, err := ReadLibrarySnapshot(storeB, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}

	// Kiểm tra PlanMerge nhận diện chính xác 1 mới, 2 xung đột (1 theo UUID, 1 theo Source), 1 đã xóa.
	plan, err := PlanMerge(storeA, snapB)
	if err != nil {
		t.Fatalf("PlanMerge failed: %v", err)
	}
	if plan.NewCount != 1 {
		t.Fatalf("expected 1 new work, got %d", plan.NewCount)
	}
	if len(plan.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %+v", plan.Conflicts)
	}
	if len(plan.DeletedItems) != 1 || plan.DeletedItems[0].UUID != "uuid-deleted-on-a" {
		t.Fatalf("expected 1 deleted item, got %+v", plan.DeletedItems)
	}

	foundUUIDMatch := false
	foundSourceMatch := false
	for _, c := range plan.Conflicts {
		if c.IncomingUUID == "uuid-shared-1" && c.MatchReason == "uuid" && c.NewerSide == "incoming" {
			foundUUIDMatch = true
		}
		if c.IncomingUUID == "uuid-src-incoming" && c.LocalUUID == "uuid-src-local" && c.MatchReason == "source" {
			foundSourceMatch = true
		}
	}
	if !foundUUIDMatch || !foundSourceMatch {
		t.Fatalf("conflicts did not match expected reasons: %+v", plan.Conflicts)
	}

	// Áp dụng Gộp: mặc định "use_newer" (uuid-shared-1 lấy bản B), ghi đè riêng uuid-src-incoming thành "keep_local",
	// và RestoreDeleted = false (bỏ qua tác phẩm đã xóa).
	res, err := ApplyMerge(storeA, "", snapB, "", MergeOptions{
		DefaultStrategy: MergeUseNewer,
		PerConflict: map[string]string{
			"uuid-src-incoming": MergeKeepLocal,
		},
		RestoreDeleted: false,
	})
	if err != nil {
		t.Fatalf("ApplyMerge failed: %v", err)
	}
	if res.Added != 1 || res.Updated != 1 || res.KeptLocal != 1 || res.SkippedDeleted != 1 {
		t.Fatalf("unexpected MergeResult: %+v", res)
	}

	gotShared, err := storeA.GetWorkDetail("uuid-shared-1")
	if err != nil {
		t.Fatal(err)
	}
	if gotShared.Status != "completed" || gotShared.Notes != "Newer note B" {
		t.Fatalf("expected newer incoming applied to uuid-shared-1, got %+v", gotShared)
	}

	gotSrc, err := storeA.GetWorkDetail("uuid-src-local")
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc.Status != "active" || gotSrc.Notes != "Local Berserk note" {
		t.Fatalf("expected keep_local preserved on uuid-src-local, got %+v", gotSrc)
	}

	if _, err := storeA.GetWorkDetail("uuid-new-only-b"); err != nil {
		t.Fatalf("expected new work imported, err=%v", err)
	}
	if _, err := storeA.GetWorkDetail("uuid-deleted-on-a"); err == nil {
		t.Fatalf("deleted work must NOT be restored when RestoreDeleted=false")
	}

	// Lần gộp tiếp theo với RestoreDeleted=true + UseIncoming cho uuid-src-incoming -> khôi phục mục đã xóa & ghi đè Berserk.
	res2, err := ApplyMerge(storeA, "", snapB, "", MergeOptions{
		DefaultStrategy: MergeUseIncoming,
		RestoreDeleted:  true,
	})
	if err != nil {
		t.Fatalf("second ApplyMerge failed: %v", err)
	}
	if res2.RestoredDeleted != 1 || res2.Updated != 1 {
		t.Fatalf("unexpected second MergeResult: %+v", res2)
	}
	if _, err := storeA.GetWorkDetail("uuid-deleted-on-a"); err != nil {
		t.Fatalf("expected deleted work restored when RestoreDeleted=true: %v", err)
	}
	gotSrc2, err := storeA.GetWorkDetail("uuid-src-local")
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc2.Status != "dropped" || gotSrc2.Notes != "Incoming Berserk note" {
		t.Fatalf("expected use_incoming applied to uuid-src-local, got %+v", gotSrc2)
	}
}

func TestMergeFromZIPCopiesCovers(t *testing.T) {
	dirSrc := t.TempDir()
	coversSrc := filepath.Join(dirSrc, "covers")
	_ = os.MkdirAll(coversSrc, 0o755)
	_ = os.WriteFile(filepath.Join(coversSrc, "wzip_user.png"), []byte("fake-png-bytes"), 0o644)

	storeSrc, err := db.Open(filepath.Join(dirSrc, "src.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = storeSrc.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "wzip-1",
		Category:  "game",
		Status:    "completed",
		Title:     "ZIP Game",
		CoverFile: "wzip_user.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(dirSrc, "src-backup.zip")
	if _, err := ExportZIP(storeSrc, coversSrc, zipPath, "0.1.0"); err != nil {
		t.Fatal(err)
	}
	_ = storeSrc.Close()

	dirDst := t.TempDir()
	coversDst := filepath.Join(dirDst, "covers")
	_ = os.MkdirAll(coversDst, 0o755)
	storeDst, err := db.Open(filepath.Join(dirDst, "dst.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeDst.Close()

	snap, format, staged, err := LoadSnapshotFromBackupFile(zipPath)
	if err != nil {
		t.Fatalf("LoadSnapshotFromBackupFile failed: %v", err)
	}
	defer os.RemoveAll(staged.RootDir)
	if format != "zip" {
		t.Fatalf("expected zip format, got %q", format)
	}

	res, err := ApplyMerge(storeDst, coversDst, snap, staged.CoversDir, MergeOptions{
		DefaultStrategy: MergeUseNewer,
	})
	if err != nil {
		t.Fatalf("ApplyMerge from ZIP failed: %v", err)
	}
	if res.Added != 1 || res.CoversRestored != 1 {
		t.Fatalf("expected 1 added + 1 cover restored, got %+v", res)
	}
	if !fileExists(filepath.Join(coversDst, "wzip_user.png")) {
		t.Fatalf("expected cover file copied into destination covers dir")
	}
}

func TestChaptersExportRestoreMergeAndLegacyBackupCompatibility(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Tạo Manga từ nguồn có sẵn chapters trên work_sources + Manga nhập tay có chapters trên works.
	vol3 := 3
	chap18 := 18
	srcManga, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-src-manga",
		Category:   "manga",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "97553",
		Title:      "Jumyou wo Kaitotte Moratta",
		Total:      &vol3,
		Chapters:   &chap18,
		Unit:       "volume",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource failed: %v", err)
	}

	chap263 := 263
	manualNovel, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "uuid-manual-novel",
		Category: "novel",
		Status:   "active",
		Title:    "Manual Novel",
		Chapters: &chap263,
		UserTags: []string{"Yêu thích"},
	})
	if err != nil {
		t.Fatalf("CreateManualWork failed: %v", err)
	}

	// 2. Xuất JSON rồi khôi phục ghi đè sang DB mới -> số chương của cả 2 bộ phải còn nguyên!
	jsonPath := filepath.Join(dir, "v3-backup.json")
	if _, err := ExportJSON(store, jsonPath, "1.0.7"); err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}

	snap, _, err := LoadJSONSnapshot(jsonPath)
	if err != nil {
		t.Fatalf("LoadJSONSnapshot failed: %v", err)
	}
	if snap.SchemaVersion != db.LatestSchemaVersion {
		t.Fatalf("expected snapshot schema_version=%d, got %d", db.LatestSchemaVersion, snap.SchemaVersion)
	}

	dir2 := t.TempDir()
	store2, err := db.Open(filepath.Join(dir2, "restored.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()

	if _, err := RestoreJSONOverwrite(store2, "", snap); err != nil {
		t.Fatalf("RestoreJSONOverwrite failed: %v", err)
	}

	gotSrc, err := store2.GetWorkDetail(srcManga.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc.Chapters == nil || *gotSrc.Chapters != 18 {
		t.Fatalf("expected source manga chapters=18 after restore, got %v", gotSrc.Chapters)
	}

	gotManual, err := store2.GetWorkDetail(manualNovel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if gotManual.Chapters == nil || *gotManual.Chapters != 263 {
		t.Fatalf("expected manual novel chapters=263 after restore, got %v", gotManual.Chapters)
	}
	if len(gotManual.UserTags) != 1 || gotManual.UserTags[0] != "Yêu thích" {
		t.Fatalf("expected userTags preserved after restore, got %+v", gotManual.UserTags)
	}

	// 3. Kiểm tra so sánh xung đột giữa 2 bản v3 chỉ khác số chương.
	if _, err := store2.SetWorkTotalChapters(manualNovel.UUID, 300); err != nil {
		t.Fatal(err)
	}
	snapUpdated, err := ReadLibrarySnapshot(store2, "1.0.7")
	if err != nil {
		t.Fatal(err)
	}
	planDiff, err := PlanMerge(store, snapUpdated)
	if err != nil {
		t.Fatalf("PlanMerge failed: %v", err)
	}
	if len(planDiff.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict on chapters change, got %+v", planDiff.Conflicts)
	}
	hasChapDiff := false
	for _, d := range planDiff.Conflicts[0].Differences {
		if d == "Số chương" {
			hasChapDiff = true
		}
	}
	if !hasChapDiff {
		t.Fatalf("expected conflict differences to include 'Số chương', got %+v", planDiff.Conflicts[0].Differences)
	}

	// 4. Kiểm tra file sao lưu cũ (schema v2, không có trường chapters):
	//    - Vẫn nhập được bình thường.
	//    - Khi gộp (kể cả chọn MergeUseIncoming vì có thay đổi ghi chú) KHÔNG được xóa số chương đang có ở máy local!
	legacyJSON := `{
		"format_version": 1,
		"schema_version": 2,
		"app_version": "1.0.3",
		"created_at": "2026-12-23T10:00:00Z",
		"works": [
			{
				"uuid": "uuid-src-manga",
				"category": "manga",
				"status": "completed",
				"progress": 0,
				"notes": "Ghi chú mới từ bản sao lưu cũ v2",
				"tags_locked": false,
				"creators_locked": false,
				"created_at": "2026-12-23T09:00:00Z",
				"updated_at": "2026-12-24T10:00:00Z",
				"source": {
					"source": "anilist",
					"source_type": "manga",
					"source_id": "97553",
					"title": "Jumyou wo Kaitotte Moratta",
					"total": 3,
					"unit": "volume",
					"synced_at": "2026-12-23T09:00:00Z"
				}
			},
			{
				"uuid": "uuid-manual-novel",
				"category": "novel",
				"status": "active",
				"title": "Manual Novel",
				"progress": 0,
				"notes": "Cập nhật từ bản v2",
				"tags_locked": false,
				"creators_locked": false,
				"created_at": "2026-12-23T09:00:00Z",
				"updated_at": "2026-12-24T10:00:00Z"
			}
		],
		"series": [],
		"deleted_works": []
	}`
	legacyPath := filepath.Join(dir, "legacy-v2.json")
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	legacySnap, _, err := LoadJSONSnapshot(legacyPath)
	if err != nil {
		t.Fatalf("legacy v2 JSON must load cleanly: %v", err)
	}

	if _, err := ApplyMerge(store, "", legacySnap, "", MergeOptions{
		DefaultStrategy: MergeUseIncoming,
	}); err != nil {
		t.Fatalf("ApplyMerge with legacy v2 JSON failed: %v", err)
	}

	afterSrc, err := store.GetWorkDetail(srcManga.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if afterSrc.Notes != "Ghi chú mới từ bản sao lưu cũ v2" {
		t.Fatalf("expected notes updated from legacy backup, got %q", afterSrc.Notes)
	}
	if afterSrc.Chapters == nil || *afterSrc.Chapters != 18 {
		t.Fatalf("legacy v2 merge MUST NOT wipe existing work_sources.chapters (18), got %v", afterSrc.Chapters)
	}

	afterManual, err := store.GetWorkDetail(manualNovel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if afterManual.Notes != "Cập nhật từ bản v2" {
		t.Fatalf("expected notes updated from legacy backup, got %q", afterManual.Notes)
	}
	if afterManual.Chapters == nil || *afterManual.Chapters != 263 {
		t.Fatalf("legacy v2 merge MUST NOT wipe existing works.chapters (263), got %v", afterManual.Chapters)
	}
}

func TestRedownloadMissingCovers_SkipsWorksWithUserCover(t *testing.T) {
	// 1x1 PNG hợp lệ.
	pngBytes, err := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
	)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	requested := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Tác phẩm A: đã có ảnh riêng (works.cover_file != ''), ws.cover_file = NULL -> KHÔNG được tải lại ảnh nguồn thừa!
	wA, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category: "anime",
		Status:   "active",
		Source:   "anilist",
		SourceID: "7001",
		Title:    "Has User Cover",
		CoverURL: srv.URL + "/a.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`UPDATE works SET cover_file = 'a_user.jpg' WHERE uuid = ?`, wA.UUID); err != nil {
		t.Fatal(err)
	}

	// Tác phẩm B: không có ảnh riêng (works.cover_file = NULL), ws.cover_file = NULL -> PHẢI được tải lại!
	wB, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category: "anime",
		Status:   "active",
		Source:   "anilist",
		SourceID: "7002",
		Title:    "Needs Source Cover",
		CoverURL: srv.URL + "/b.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	dl, failed := RedownloadMissingCoversWithClient(context.Background(), store, coversDir, srv.Client())
	if dl != 1 || failed != 0 {
		t.Fatalf("got downloaded=%d failed=%d, want 1/0", dl, failed)
	}

	mu.Lock()
	reqA := requested["/a.png"]
	reqB := requested["/b.png"]
	mu.Unlock()

	if reqA != 0 {
		t.Errorf("expected /a.png NOT to be requested (work already has user cover), got %d requests", reqA)
	}
	if reqB != 1 {
		t.Errorf("expected /b.png requested once, got %d requests", reqB)
	}

	gotB, err := store.GetWorkDetail(wB.UUID)
	if err != nil || gotB.CoverFile == "" {
		t.Fatalf("expected work B cover restored, got %q (err=%v)", gotB.CoverFile, err)
	}
}

func TestRestoreJSONOverwrite_KeepsReferencedCoversAndDeletesOrphans(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Tạo sẵn ảnh tự dán, ảnh từ nguồn và file thừa không còn dùng.
	if err := os.WriteFile(filepath.Join(coversDir, "pasted_user.jpg"), []byte("user-cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "src_cover.jpg"), []byte("source-cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coversDir, "orphan_old.jpg"), []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Tác phẩm dùng ảnh tự dán (works.cover_file) có sẵn trên đĩa.
	wUser, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "uuid-user-cover",
		Category:  "game",
		Status:    "completed",
		Title:     "Manual With Pasted Cover",
		CoverFile: "pasted_user.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Tác phẩm dùng ảnh từ nguồn (work_sources.cover_file) có sẵn trên đĩa.
	wSrc, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-src-cover",
		Category:   "anime",
		Status:     "active",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "8881",
		Title:      "Source With Local Cover",
		CoverFile:  "src_cover.jpg",
		CoverURL:   "https://example.com/src.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Tác phẩm trỏ tới ảnh không còn trên đĩa -> con trỏ phải được dọn về rỗng.
	wMissing, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-missing-cover",
		Category:   "manga",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "8882",
		Title:      "Source Missing Local Cover",
		CoverFile:  "does_not_exist.jpg",
		CoverURL:   "https://example.com/missing.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}

	jsonPath := filepath.Join(dir, "snap.json")
	if _, err := ExportJSON(store, jsonPath, "1.0.15"); err != nil {
		t.Fatal(err)
	}

	// Thêm một file thừa nữa sau khi xuất JSON để chắc chắn file này sẽ bị xóa khi khôi phục.
	if err := os.WriteFile(filepath.Join(coversDir, "extra_unused.png"), []byte("unused"), 0o644); err != nil {
		t.Fatal(err)
	}

	snap, _, err := LoadJSONSnapshot(jsonPath)
	if err != nil {
		t.Fatal(err)
	}

	count, err := RestoreJSONOverwrite(store, coversDir, snap)
	if err != nil {
		t.Fatalf("RestoreJSONOverwrite failed: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 restored works, got %d", count)
	}

	// Ảnh còn tham chiếu phải được giữ nguyên cả trên đĩa lẫn trong DB.
	if !fileExists(filepath.Join(coversDir, "pasted_user.jpg")) {
		t.Errorf("expected referenced user cover pasted_user.jpg kept on disk")
	}
	if !fileExists(filepath.Join(coversDir, "src_cover.jpg")) {
		t.Errorf("expected referenced source cover src_cover.jpg kept on disk")
	}
	// File thừa phải bị xóa sạch.
	if fileExists(filepath.Join(coversDir, "orphan_old.jpg")) {
		t.Errorf("expected unreferenced orphan_old.jpg deleted")
	}
	if fileExists(filepath.Join(coversDir, "extra_unused.png")) {
		t.Errorf("expected unreferenced extra_unused.png deleted")
	}

	gotUser, err := store.GetWorkDetail(wUser.UUID)
	if err != nil || gotUser.CoverFile != "pasted_user.jpg" {
		t.Fatalf("expected user cover pointer preserved, got %q (err=%v)", gotUser.CoverFile, err)
	}
	gotSrc, err := store.GetWorkDetail(wSrc.UUID)
	if err != nil || gotSrc.CoverFile != "src_cover.jpg" {
		t.Fatalf("expected source cover pointer preserved, got %q (err=%v)", gotSrc.CoverFile, err)
	}
	gotMissing, err := store.GetWorkDetail(wMissing.UUID)
	if err != nil || gotMissing.CoverFile != "" {
		t.Fatalf("expected missing cover pointer cleared, got %q (err=%v)", gotMissing.CoverFile, err)
	}
}

func TestPlanAndApplyMerge_CoverDifferenceIsConflict(t *testing.T) {
	dirA := t.TempDir()
	coversA := filepath.Join(dirA, "covers")
	_ = os.MkdirAll(coversA, 0o755)
	_ = os.WriteFile(filepath.Join(coversA, "w1_user_a.jpg"), []byte("cover-a"), 0o644)

	storeA, err := db.Open(filepath.Join(dirA, "a.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()

	dirB := t.TempDir()
	coversB := filepath.Join(dirB, "covers")
	_ = os.MkdirAll(coversB, 0o755)
	_ = os.WriteFile(filepath.Join(coversB, "w1_user_b.jpg"), []byte("cover-b"), 0o644)

	storeB, err := db.Open(filepath.Join(dirB, "b.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	// Cùng tác phẩm, mọi trường khác giống hệt nhau — chỉ khác ảnh bìa!
	if _, err := storeA.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "uuid-cover-diff",
		Category:  "game",
		Status:    "completed",
		Title:     "Love Plus",
		CoverFile: "w1_user_a.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "uuid-cover-diff",
		Category:  "game",
		Status:    "completed",
		Title:     "Love Plus",
		CoverFile: "w1_user_b.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	// Thêm cặp tác phẩm từ nguồn khớp khác UUID nhưng cùng cover_url -> KHÔNG được báo khác biệt giả!
	if _, err := storeA.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-same-src-a",
		Category:   "anime",
		Status:     "active",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "5555",
		Title:      "Same Source Anime",
		CoverFile:  "uuid-same-src-a_source.jpg",
		CoverURL:   "https://example.com/5555.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeB.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "uuid-same-src-b",
		Category:   "anime",
		Status:     "active",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "5555",
		Title:      "Same Source Anime",
		CoverFile:  "uuid-same-src-b_source.jpg",
		CoverURL:   "https://example.com/5555.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	snapB, err := ReadLibrarySnapshot(storeB, "1.0.15")
	if err != nil {
		t.Fatal(err)
	}

	plan, err := PlanMerge(storeA, snapB)
	if err != nil {
		t.Fatalf("PlanMerge failed: %v", err)
	}
	if plan.UnchangedCount != 1 {
		t.Fatalf("expected 1 unchanged work (same source cover URL), got %d (conflicts=%+v)", plan.UnchangedCount, plan.Conflicts)
	}
	if len(plan.Conflicts) != 1 {
		t.Fatalf("expected 1 cover conflict, got %+v", plan.Conflicts)
	}
	c := plan.Conflicts[0]
	if c.LocalUUID != "uuid-cover-diff" {
		t.Fatalf("unexpected conflict target: %+v", c)
	}
	hasCoverDiff := false
	for _, d := range c.Differences {
		if d == "Ảnh bìa" {
			hasCoverDiff = true
			break
		}
	}
	if !hasCoverDiff {
		t.Fatalf("expected 'Ảnh bìa' in conflict differences, got %+v", c.Differences)
	}

	// Áp dụng MergeUseIncoming từ nguồn có thư mục ảnh coversB -> ảnh bìa mới được cập nhật và chép sang coversA.
	res, err := ApplyMerge(storeA, coversA, snapB, coversB, MergeOptions{
		DefaultStrategy: MergeUseIncoming,
	})
	if err != nil {
		t.Fatalf("ApplyMerge failed: %v", err)
	}
	if res.Updated != 1 || res.CoversRestored != 1 {
		t.Fatalf("expected updated=1 coversRestored=1, got %+v", res)
	}
	got, err := storeA.GetWorkDetail("uuid-cover-diff")
	if err != nil || got.CoverFile != "w1_user_b.jpg" {
		t.Fatalf("expected cover updated to w1_user_b.jpg, got %q (err=%v)", got.CoverFile, err)
	}
	if !fileExists(filepath.Join(coversA, "w1_user_b.jpg")) {
		t.Fatalf("expected w1_user_b.jpg copied into coversA")
	}
	if fileExists(filepath.Join(coversA, "w1_user_a.jpg")) {
		t.Fatalf("expected unreferenced old cover w1_user_a.jpg pruned from coversA")
	}
}

func TestMergeDiffsSameSecondSourceConflictAndNoEmptySeries(t *testing.T) {
	dirA := t.TempDir()
	storeA, err := db.Open(filepath.Join(dirA, "a.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()

	// 1. Tạo tác phẩm W1 và W2 ở local; W2 thuộc Series LocalSer và sở hữu nguồn anilist#555.
	w1, err := storeA.CreateManualWork(db.CreateManualWorkInput{
		UUID:     "w-1",
		Category: "manga",
		Status:   "active",
		Title:    "Work One",
		Creators: []string{"Author A"},
		Aliases:  []string{"Alias A"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w2, err := storeA.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "w-2",
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "555",
		Title:      "Work Two",
	})
	if err != nil {
		t.Fatal(err)
	}
	serLocal, err := storeA.CreateSeries("Local Series")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AddWorkToSeries(serLocal.UUID, w2.UUID, ""); err != nil {
		t.Fatal(err)
	}

	// 2. diffSnapshotWorks phát hiện khác Creators, Aliases, Unit, Part.Tooltip ngay cả khi CÙNG UpdatedAt.
	snapBase, err := ReadLibrarySnapshot(storeA, "1.0.15")
	if err != nil {
		t.Fatal(err)
	}
	incDiff := snapBase
	incDiff.Works = append([]SnapshotWork(nil), snapBase.Works...)
	for i := range incDiff.Works {
		if incDiff.Works[i].UUID == w1.UUID {
			incDiff.Works[i].Creators = []SnapshotCreator{{Name: "Author B", Origin: "user"}}
			incDiff.Works[i].Aliases = []SnapshotAlias{{Name: "Alias B", Origin: "user"}}
			unitChap := "chapter"
			incDiff.Works[i].Unit = &unitChap
			incDiff.Works[i].Parts = []SnapshotPart{{UUID: "p1", Position: 1, Label: "Vol 1", Tooltip: "Subtitle"}}
		}
	}
	plan, err := PlanMerge(storeA, incDiff)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict for same-second creators/aliases/unit/parts changes, got %+v", plan.Conflicts)
	}

	// 3. ApplyMerge không tạo Series rỗng nếu mọi member (w2) đã thuộc Series khác.
	emptySerSnap := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
		Works:         []SnapshotWork{},
		Series: []SnapshotSeries{
			{
				UUID: "incoming-empty-ser",
				Name: "Should Not Be Created",
				Members: []SnapshotSeriesMember{
					{WorkUUID: w2.UUID, Role: "Chính"},
				},
			},
		},
	}
	if _, err := ApplyMerge(storeA, "", emptySerSnap, "", MergeOptions{DefaultStrategy: MergeKeepLocal}); err != nil {
		t.Fatalf("ApplyMerge empty series check failed: %v", err)
	}
	allSeries, err := storeA.ListSeries()
	if err != nil {
		t.Fatal(err)
	}
	if len(allSeries) != 1 || allSeries[0].UUID != serLocal.UUID {
		t.Fatalf("expected no empty incoming series created, got %+v", allSeries)
	}

	// 4. Match theo UUID (w-1) nhưng incoming gán nguồn anilist#555 đang thuộc w-2 -> báo lỗi xung đột rõ ràng.
	conflictSnap := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
		Works: []SnapshotWork{
			{
				UUID:      w1.UUID,
				Category:  "manga",
				Status:    "completed",
				Title:     strPtr("Work One"),
				UpdatedAt: "2099-01-01T00:00:00Z",
				Source: &SnapshotSource{
					Source:     "anilist",
					SourceType: "manga",
					SourceID:   "555",
				},
			},
		},
	}
	if _, err := ApplyMerge(storeA, "", conflictSnap, "", MergeOptions{DefaultStrategy: MergeUseIncoming}); err == nil || !strings.Contains(err.Error(), "xung đột nguồn") {
		t.Fatalf("expected descriptive source conflict error, got %v", err)
	}
}

func TestMergePreservesLockedSourceTagsCaseInsensitivePlatformsAndChecksSourceConflictsOnInsert(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "lib.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Tạo novel có locked_source tags + user tag -> xuất JSON -> khôi phục JSON -> xác nhận giữ tách biệt hoàn toàn.
	created, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "w-locked-tags",
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "3001",
		Title:      "Locked Tag Export Novel",
		Tags:       []string{"Drama", "Mecha"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkUserTag(created.UUID, "FavTag"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AttachSourceToWork(db.AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "4001",
		Title:      "Locked Tag Export Novel",
		Tags:       []string{"Sci-Fi"},
		KeepFields: []string{"tags"},
	}); err != nil {
		t.Fatal(err)
	}

	jsonPath := filepath.Join(dir, "locked_tags.json")
	if _, err := ExportJSON(store, jsonPath, "1.0.20"); err != nil {
		t.Fatal(err)
	}
	snap, _, err := LoadJSONSnapshot(jsonPath)
	if err != nil {
		t.Fatal(err)
	}

	// Khôi phục sang DB mới (từ snapshot có locked_source + thêm 1 game có platform trùng hoa/thường v1-v4).
	store2, err := db.Open(filepath.Join(t.TempDir(), "lib2.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()

	snap.Works = append(snap.Works, SnapshotWork{
		UUID:     "w-plat-nocase",
		Category: "game",
		Status:   "completed",
		Title:    strPtr("Platform Merge Game"),
		Platforms: []SnapshotPlatform{
			{Name: "PC", FromSource: true, Played: false},
			{Name: "pc", FromSource: false, Played: true},
		},
	})
	if _, err := RestoreJSONOverwrite(store2, "", snap); err != nil {
		t.Fatalf("RestoreJSONOverwrite failed: %v", err)
	}

	gotNovel, err := store2.GetWorkDetail("w-locked-tags")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotNovel.Tags) != 2 || len(gotNovel.UserTags) != 1 || gotNovel.UserTags[0] != "FavTag" {
		t.Fatalf("expected locked_source Tags=[Drama Mecha] and UserTags=[FavTag] restored, got Tags=%v UserTags=%v", gotNovel.Tags, gotNovel.UserTags)
	}
	unlocked, _, err := store2.UnlockWorkField("w-locked-tags", "tags")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Tags) != 1 || unlocked.Tags[0] != "Sci-Fi" || len(unlocked.UserTags) != 1 || unlocked.UserTags[0] != "FavTag" {
		t.Fatalf("after unlock expected Tags=[Sci-Fi] and UserTags=[FavTag], got Tags=%v UserTags=%v", unlocked.Tags, unlocked.UserTags)
	}

	gotGame, err := store2.GetWorkDetail("w-plat-nocase")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotGame.Platforms) != 1 || !gotGame.Platforms[0].FromSource || !gotGame.Platforms[0].Played {
		t.Fatalf("expected PC/pc merged with FromSource=true & Played=true, got %+v", gotGame.Platforms)
	}

	// 2. diffSnapshotWorks: phát hiện khác Source, Category và sameAliases không bị đánh lừa bởi duplicate.
	if sameAliases(
		[]SnapshotAlias{{Name: "A", Origin: "user"}, {Name: "a", Origin: "user"}},
		[]SnapshotAlias{{Name: "A", Origin: "user"}, {Name: "B", Origin: "user"}},
	) {
		t.Fatalf("sameAliases must not treat duplicate ['A','a'] equal to ['A','B']")
	}
	d := diffSnapshotWorks(
		SnapshotWork{Category: "manga", Status: "active", Title: strPtr("X"), Source: &SnapshotSource{Source: "anilist", SourceID: "1"}},
		SnapshotWork{Category: "novel", Status: "active", Title: strPtr("X"), Source: &SnapshotSource{Source: "ranobedb", SourceID: "2"}},
		true,
		true,
	)
	hasCat, hasSrc := false, false
	for _, x := range d {
		if x == "Mục" {
			hasCat = true
		}
		if x == "Nguồn" {
			hasSrc = true
		}
	}
	if !hasCat || !hasSrc {
		t.Fatalf("expected diffSnapshotWorks to report Category and Source diffs, got %v", d)
	}

	// 3. ApplyMerge cập nhật localBySource trong tx & kiểm tra xung đột UNIQUE cho nhánh chèn mới / RestoreDeleted.
	// Hai tác phẩm incoming khác UUID nhưng dùng cùng nguồn anilist#9999 -> item 1 chèn vào localBySource,
	// item 2 phải match theo localBySource (không đụng lỗi UNIQUE SQLite) và không gây crash.
	dupIncomingSnap := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
		Works: []SnapshotWork{
			{
				UUID:     "inc-new-1",
				Category: "anime",
				Status:   "active",
				Title:    strPtr("Same Source A"),
				Source:   &SnapshotSource{Source: "anilist", SourceID: "9999"},
			},
			{
				UUID:     "inc-new-2",
				Category: "anime",
				Status:   "completed",
				Title:    strPtr("Same Source A"),
				Source:   &SnapshotSource{Source: "anilist", SourceID: "9999"},
			},
		},
	}
	resDup, err := ApplyMerge(store2, "", dupIncomingSnap, "", MergeOptions{DefaultStrategy: MergeKeepLocal})
	if err != nil {
		t.Fatalf("ApplyMerge updating localBySource mid-tx failed: %v", err)
	}
	if resDup.Added != 1 || resDup.KeptLocal != 1 {
		t.Fatalf("expected Added=1 KeptLocal=1 when second item matches newly inserted source, got %+v", resDup)
	}
}

func TestJSONMerge_CoverUnlockAndSourceChangeAndPrune(t *testing.T) {
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	_ = os.MkdirAll(coversDir, 0o755)

	// Ảnh tự dán cũ và ảnh nguồn cũ có sẵn trên ổ đĩa.
	_ = os.WriteFile(filepath.Join(coversDir, "w_unlock_user.jpg"), []byte("user-cover"), 0o644)
	_ = os.WriteFile(filepath.Join(coversDir, "w_unlock_src.jpg"), []byte("src-cover"), 0o644)
	_ = os.WriteFile(filepath.Join(coversDir, "w_switch_old.jpg"), []byte("old-anilist-cover"), 0o644)

	storeLocal, err := db.Open(filepath.Join(dir, "local.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer storeLocal.Close()

	// Tác phẩm 1: local đang khóa ảnh tự dán w_unlock_user.jpg (và có sẵn ảnh nguồn w_unlock_src.jpg).
	if _, err := storeLocal.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "w-unlock",
		Category:   "anime",
		Status:     "active",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "101",
		Title:      "Unlock Cover Anime",
		CoverFile:  "w_unlock_src.jpg",
		CoverURL:   "https://img.test/101.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeLocal.DB().Exec(`UPDATE works SET cover_file = ? WHERE uuid = ?`, "w_unlock_user.jpg", "w-unlock"); err != nil {
		t.Fatal(err)
	}

	// Tác phẩm 2: local đang gắn nguồn AniList với ảnh cũ w_switch_old.jpg.
	if _, err := storeLocal.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "w-switch",
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "202",
		Title:      "Switched Source Novel",
		CoverFile:  "w_switch_old.jpg",
		CoverURL:   "https://img.test/old-202.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	// Server giả lập để test RedownloadMissingCovers tải ảnh mới sau khi gộp JSON.
	pngBytes, err := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
	)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/new-rdb.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// Bản sao lưu JSON (incomingCoversDir == ""):
	// - w-unlock đã mở khóa ảnh tự dán (CoverFile: nil) để quay về ảnh nguồn 101.jpg.
	// - w-switch đã đổi nguồn sang RanobeDB với CoverURL mới.
	snapIncoming := LibrarySnapshot{
		FormatVersion: CurrentJSONFormatVersion,
		SchemaVersion: db.LatestSchemaVersion,
		Works: []SnapshotWork{
			{
				UUID:      "w-unlock",
				Category:  "anime",
				Status:    "completed",
				CoverFile: nil,
				UpdatedAt: "2099-01-01T00:00:00Z",
				Source: &SnapshotSource{
					Source:     "anilist",
					SourceType: "anime",
					SourceID:   "101",
					Title:      strPtr("Unlock Cover Anime"),
					CoverFile:  strPtr("remote_src_101.jpg"),
					CoverURL:   strPtr("https://img.test/101.jpg"),
				},
			},
			{
				UUID:      "w-switch",
				Category:  "novel",
				Status:    "active",
				CoverFile: nil,
				UpdatedAt: "2099-01-01T00:00:00Z",
				Source: &SnapshotSource{
					Source:     "ranobedb",
					SourceType: "novel",
					SourceID:   "909",
					Title:      strPtr("Switched Source Novel"),
					CoverFile:  strPtr("remote_rdb_909.png"),
					CoverURL:   strPtr(srv.URL + "/new-rdb.png"),
				},
			},
		},
	}

	res, err := ApplyMerge(storeLocal, coversDir, snapIncoming, "", MergeOptions{
		DefaultStrategy: MergeUseIncoming,
	})
	if err != nil {
		t.Fatalf("ApplyMerge JSON failed: %v", err)
	}
	if res.Updated != 2 {
		t.Fatalf("expected Updated=2, got %+v", res)
	}

	// 1. w-unlock KHÔNG bị khóa lại ảnh tự dán cũ, giữ được ảnh nguồn w_unlock_src.jpg (vì cùng CoverURL),
	//    và file w_unlock_user.jpg không còn tham chiếu đã được dọn khỏi coversDir.
	dUnlock, err := storeLocal.GetWorkDetail("w-unlock")
	if err != nil {
		t.Fatal(err)
	}
	var userCoverCol string
	if err := storeLocal.DB().QueryRow(`SELECT COALESCE(cover_file, '') FROM works WHERE uuid = 'w-unlock'`).Scan(&userCoverCol); err != nil {
		t.Fatal(err)
	}
	if userCoverCol != "" {
		t.Fatalf("expected w-unlock works.cover_file unlocked (NULL) after JSON merge, got %q", userCoverCol)
	}
	if dUnlock.CoverFile != "w_unlock_src.jpg" {
		t.Fatalf("expected w-unlock to keep matching local source cover w_unlock_src.jpg, got %q", dUnlock.CoverFile)
	}
	if fileExists(filepath.Join(coversDir, "w_unlock_user.jpg")) {
		t.Fatalf("expected unlocked user cover file w_unlock_user.jpg pruned")
	}

	// 2. w-switch đổi CoverURL nên không giữ nhầm w_switch_old.jpg, file cũ được dọn sạch,
	//    và RedownloadMissingCoversWithClient tải ảnh mới từ RanobeDB URL.
	dSwitchBeforeDL, err := storeLocal.GetWorkDetail("w-switch")
	if err != nil {
		t.Fatal(err)
	}
	if dSwitchBeforeDL.CoverFile != "" {
		t.Fatalf("expected w-switch stale source cover cleared before redownload, got %q", dSwitchBeforeDL.CoverFile)
	}
	if fileExists(filepath.Join(coversDir, "w_switch_old.jpg")) {
		t.Fatalf("expected stale source cover w_switch_old.jpg pruned")
	}

	okDL, failDL := RedownloadMissingCoversWithClient(context.Background(), storeLocal, coversDir, srv.Client())
	if okDL != 1 || failDL != 0 {
		t.Fatalf("expected RedownloadMissingCovers ok=1 fail=0, got ok=%d fail=%d", okDL, failDL)
	}
	dSwitchAfterDL, err := storeLocal.GetWorkDetail("w-switch")
	if err != nil {
		t.Fatal(err)
	}
	if dSwitchAfterDL.CoverFile == "" || !fileExists(filepath.Join(coversDir, dSwitchAfterDL.CoverFile)) {
		t.Fatalf("expected new cover downloaded for w-switch, got CoverFile=%q", dSwitchAfterDL.CoverFile)
	}
}

func TestMergeExistingSeries_UpdatesNameRolesAndKeepsLocalMembers(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "series_merge.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	for _, id := range []string{"w-1", "w-2", "w-3"} {
		if _, err := store.CreateManualWork(db.CreateManualWorkInput{
			UUID:     id,
			Category: "novel",
			Status:   "active",
			Title:    "Work " + id,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ser, err := store.CreateSeries("Tên Series Cũ")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(ser.UUID, "w-1", "Bản gốc"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(ser.UUID, "w-2", "Ngoại truyện"); err != nil {
		t.Fatal(err)
	}
	// Đặt updated_at của Series local cũ hơn bản nhập.
	if _, err := store.DB().Exec(`UPDATE series SET updated_at = '2025-01-01T00:00:00Z' WHERE uuid = ?`, ser.UUID); err != nil {
		t.Fatal(err)
	}

	baseSnap, err := ReadLibrarySnapshot(store, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}

	// Bản nhập có cùng Series UUID nhưng đổi tên mới hơn, đổi vai trò w-1 -> "Nguyên tác",
	// thêm thành viên mới w-3 ("Phần tiếp theo"), và KHÔNG chứa w-2.
	incSnap := baseSnap
	incSnap.Series = []SnapshotSeries{
		{
			UUID:      ser.UUID,
			Name:      "Tên Series Mới",
			UpdatedAt: "2026-06-01T00:00:00Z",
			Members: []SnapshotSeriesMember{
				{WorkUUID: "w-1", Role: "Nguyên tác"},
				{WorkUUID: "w-3", Role: "Phần tiếp theo"},
			},
		},
	}

	plan, err := PlanMerge(store, incSnap)
	if err != nil {
		t.Fatalf("PlanMerge failed: %v", err)
	}
	if plan.SeriesUpdatedCount != 1 || plan.SeriesNewCount != 0 {
		t.Fatalf("expected SeriesUpdatedCount=1 SeriesNewCount=0, got %+v", plan)
	}

	// 1. Với MergeKeepLocal: giữ nguyên tên Series cũ & vai trò cũ của w-1, giữ w-2, nhưng vẫn gộp thêm thành viên mới w-3.
	resKeep, err := ApplyMerge(store, "", incSnap, "", MergeOptions{
		DefaultStrategy: MergeKeepLocal,
	})
	if err != nil {
		t.Fatalf("ApplyMerge MergeKeepLocal failed: %v", err)
	}
	if resKeep.SeriesUpdated != 1 {
		t.Fatalf("expected SeriesUpdated=1 when new member w-3 joined, got %+v", resKeep)
	}
	d1Keep, err := store.GetWorkDetail("w-1")
	if err != nil || d1Keep.Series == nil {
		t.Fatalf("expected series on w-1, err=%v", err)
	}
	if d1Keep.Series.Name != "Tên Series Cũ" {
		t.Fatalf("expected MergeKeepLocal to keep old series name, got %q", d1Keep.Series.Name)
	}
	roleMapKeep := map[string]string{}
	for _, m := range d1Keep.Series.Members {
		roleMapKeep[m.Work.UUID] = m.Role
	}
	if len(roleMapKeep) != 3 || roleMapKeep["w-1"] != "Bản gốc" || roleMapKeep["w-2"] != "Ngoại truyện" || roleMapKeep["w-3"] != "Phần tiếp theo" {
		t.Fatalf("unexpected members after MergeKeepLocal: %+v", roleMapKeep)
	}

	// 2. Với MergeUseNewer: incoming có series.updated_at mới hơn -> cập nhật tên Series mới & vai trò w-1,
	//    nhưng tuyệt đối KHÔNG xóa thành viên w-2 đang có ở local.
	resNewer, err := ApplyMerge(store, "", incSnap, "", MergeOptions{
		DefaultStrategy: MergeUseNewer,
	})
	if err != nil {
		t.Fatalf("ApplyMerge MergeUseNewer failed: %v", err)
	}
	if resNewer.SeriesUpdated != 1 {
		t.Fatalf("expected SeriesUpdated=1 on MergeUseNewer, got %+v", resNewer)
	}
	d1Newer, err := store.GetWorkDetail("w-1")
	if err != nil || d1Newer.Series == nil {
		t.Fatalf("expected series on w-1 after MergeUseNewer, err=%v", err)
	}
	if d1Newer.Series.Name != "Tên Series Mới" {
		t.Fatalf("expected series name updated to 'Tên Series Mới', got %q", d1Newer.Series.Name)
	}
	roleMapNewer := map[string]string{}
	for _, m := range d1Newer.Series.Members {
		roleMapNewer[m.Work.UUID] = m.Role
	}
	if len(roleMapNewer) != 3 || roleMapNewer["w-1"] != "Nguyên tác" || roleMapNewer["w-2"] != "Ngoại truyện" || roleMapNewer["w-3"] != "Phần tiếp theo" {
		t.Fatalf("unexpected members after MergeUseNewer: %+v", roleMapNewer)
	}
}
