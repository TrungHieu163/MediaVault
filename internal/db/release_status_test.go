package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrationV6ToV7AddsReleaseStatusAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	// Tạo database thủ công ở schema v6 (chưa có cột release_status).
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	if err := migrateWithSteps(rawDB, dbPath, backupsDir, defaultMigrations[:6]); err != nil {
		_ = rawDB.Close()
		t.Fatalf("migrate to v6 failed: %v", err)
	}
	now := "2026-12-20T10:00:00Z"
	if _, err := rawDB.Exec(`
		INSERT INTO works (uuid, category, status, created_at, updated_at)
		VALUES ('old-anime-1', 'anime', 'active', ?, ?)
	`, now, now); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v6 work failed: %v", err)
	}
	if _, err := rawDB.Exec(`
		INSERT INTO work_sources (work_uuid, source, source_type, source_id, title, title_search, synced_at)
		VALUES ('old-anime-1', 'anilist', 'anime', '154587', 'Frieren', 'frieren', ?)
	`, now); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v6 work_source failed: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close v6 db failed: %v", err)
	}

	// Mở bằng Open() -> tự sao lưu v6 và nâng cấp lên v7.
	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open (migrate v6->v7) failed: %v", err)
	}
	defer store.Close()

	ver, err := store.SchemaVersion()
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if ver != LatestSchemaVersion {
		t.Fatalf("schema version = %d, want %d", ver, LatestSchemaVersion)
	}

	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		t.Fatalf("ReadDir backups failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 pre-migrate backup file, got %d", len(entries))
	}

	// Bộ cũ chưa có release_status -> để trống.
	detail, err := store.GetWorkDetail("old-anime-1")
	if err != nil {
		t.Fatalf("GetWorkDetail failed: %v", err)
	}
	if detail.ReleaseStatus != "" {
		t.Fatalf("expected empty releaseStatus on migrated old work, got %q", detail.ReleaseStatus)
	}

	// Khi Làm mới -> bộ cũ được điền release_status mà không đổi updated_at.
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID:      "old-anime-1",
		Title:         "Frieren",
		ReleaseStatus: "finished",
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource failed: %v", err)
	}
	if refreshed.ReleaseStatus != "finished" {
		t.Fatalf("expected releaseStatus='finished' after refresh, got %q", refreshed.ReleaseStatus)
	}
	if refreshed.UpdatedAt != now {
		t.Fatalf("refresh must not change updated_at: got %q, want %q", refreshed.UpdatedAt, now)
	}
}

func TestReleaseStatusLockRefreshUnlockFilterAndGameExclusion(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// 1. Tạo Anime từ nguồn với release_status = "releasing".
	anime, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:      "anime",
		Status:        "active",
		Source:        "anilist",
		SourceType:    "anime",
		SourceID:      "1001",
		Title:         "Ongoing Anime",
		ReleaseStatus: "releasing",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource anime failed: %v", err)
	}
	if anime.ReleaseStatus != "releasing" {
		t.Fatalf("anime.ReleaseStatus = %q, want releasing", anime.ReleaseStatus)
	}

	// 2. Tạo Manga chưa có tình trạng phát hành (rỗng).
	mangaEmpty, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "Unknown Status Manga",
	})
	if err != nil {
		t.Fatalf("CreateManualWork manga failed: %v", err)
	}
	if mangaEmpty.ReleaseStatus != "" {
		t.Fatalf("expected empty releaseStatus for manual manga, got %q", mangaEmpty.ReleaseStatus)
	}

	// 3. Tạo Game có truyền ReleaseStatus -> phải bị bỏ qua (không áp dụng cho Game).
	game, err := store.CreateManualWork(CreateManualWorkInput{
		Category:      "game",
		Status:        "active",
		Title:         "Some Game",
		ReleaseStatus: "finished",
	})
	if err != nil {
		t.Fatalf("CreateManualWork game failed: %v", err)
	}
	if game.ReleaseStatus != "" {
		t.Fatalf("Game must not store releaseStatus, got %q", game.ReleaseStatus)
	}

	// 4. Sửa tay tình trạng phát hành của Anime -> bị khóa, làm mới không ghi đè.
	edited, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:          anime.UUID,
		Status:        anime.Status,
		Title:         anime.Title,
		ReleaseStatus: "hiatus",
		CoverAction:   "keep",
	})
	if err != nil {
		t.Fatalf("UpdateWork failed: %v", err)
	}
	if edited.ReleaseStatus != "hiatus" {
		t.Fatalf("edited.ReleaseStatus = %q, want hiatus", edited.ReleaseStatus)
	}
	hasLockedRS := false
	for _, lf := range edited.LockedFields {
		if lf.Field == "release_status" && lf.SourcePreview == "Đang ra" {
			hasLockedRS = true
		}
	}
	if !hasLockedRS {
		t.Fatalf("expected release_status in LockedFields with preview 'Đang ra', got %+v", edited.LockedFields)
	}

	// Làm mới từ nguồn với "finished" -> vẫn giữ "hiatus" do người dùng đã sửa tay.
	afterRefresh, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID:      anime.UUID,
		Title:         anime.Title,
		ReleaseStatus: "finished",
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource failed: %v", err)
	}
	if afterRefresh.ReleaseStatus != "hiatus" {
		t.Fatalf("refresh overwrote manual release_status: got %q, want hiatus", afterRefresh.ReleaseStatus)
	}

	// Lọc HasLockedFields phải thấy anime này.
	lockedList, err := store.QueryWorks(ListWorksFilter{HasLockedFields: true})
	if err != nil {
		t.Fatalf("QueryWorks HasLockedFields failed: %v", err)
	}
	if len(lockedList) != 1 || lockedList[0].UUID != anime.UUID {
		t.Fatalf("expected anime in HasLockedFields, got %+v", lockedList)
	}

	// Lọc theo ReleaseStatus = "hiatus": chỉ thấy anime, KHÔNG thấy mangaEmpty hay game.
	hiatusList, err := store.QueryWorks(ListWorksFilter{ReleaseStatus: "hiatus"})
	if err != nil {
		t.Fatalf("QueryWorks ReleaseStatus=hiatus failed: %v", err)
	}
	if len(hiatusList) != 1 || hiatusList[0].UUID != anime.UUID {
		t.Fatalf("expected only anime for ReleaseStatus=hiatus, got %+v", hiatusList)
	}

	// Lọc theo ReleaseStatus = "finished": không có bộ nào (vì anime đang khóa "hiatus", mangaEmpty rỗng).
	finList, err := store.QueryWorks(ListWorksFilter{ReleaseStatus: "finished"})
	if err != nil {
		t.Fatalf("QueryWorks ReleaseStatus=finished failed: %v", err)
	}
	if len(finList) != 0 {
		t.Fatalf("expected 0 works for ReleaseStatus=finished, got %d", len(finList))
	}

	// Hoàn tác (UnlockWorkField) -> quay về "finished" mới nhất từ nguồn.
	unlocked, _, err := store.UnlockWorkField(anime.UUID, "release_status")
	if err != nil {
		t.Fatalf("UnlockWorkField failed: %v", err)
	}
	if unlocked.ReleaseStatus != "finished" {
		t.Fatalf("unlocked.ReleaseStatus = %q, want finished", unlocked.ReleaseStatus)
	}

	// Người dùng sửa tay xóa trống ("") trên bộ có nguồn -> vẫn khóa là rỗng, làm mới không ghi đè.
	cleared, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:          anime.UUID,
		Status:        anime.Status,
		Title:         anime.Title,
		ReleaseStatus: "",
		CoverAction:   "keep",
	})
	if err != nil {
		t.Fatalf("UpdateWork clear release_status failed: %v", err)
	}
	if cleared.ReleaseStatus != "" {
		t.Fatalf("expected cleared releaseStatus to be empty, got %q", cleared.ReleaseStatus)
	}
	afterRefresh2, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID:      anime.UUID,
		Title:         anime.Title,
		ReleaseStatus: "releasing",
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource 2 failed: %v", err)
	}
	if afterRefresh2.ReleaseStatus != "" {
		t.Fatalf("refresh overwrote user-cleared release_status: got %q, want empty", afterRefresh2.ReleaseStatus)
	}
}
