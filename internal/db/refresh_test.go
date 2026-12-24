package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSmartLockingAndUnlockOffline(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2022 := 2022
	ep12 := 12
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:    "anime",
		Status:      "active",
		Source:      "anilist",
		SourceType:  "anime",
		SourceID:    "9001",
		Title:       "Source Anime Title",
		Year:        &y2022,
		Description: "Original description",
		CoverFile:   "w1_source.jpg",
		CoverURL:    "https://example.com/cover1.jpg",
		Total:       &ep12,
		Unit:        "episode",
		Aliases:     []string{"Genbun"},
		Tags:        []string{"Action", "Drama"},
		Creators:    []string{"MAPPA"},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource failed: %v", err)
	}
	if len(created.LockedFields) != 0 {
		t.Fatalf("expected 0 locked fields initially, got %v", created.LockedFields)
	}

	// Chỉ đổi Title và thêm tên phụ tay -> chỉ có duy nhất Title bị khóa; Year/Total/Desc/Creators/Cover vẫn mở.
	updated, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Tên Việt tự đặt",
		Year:        &y2022,
		Total:       &ep12,
		Description: "Original description",
		CoverAction: "keep",
		Aliases:     []string{"Tên phụ riêng"},
		Creators:    []string{"MAPPA"},
	})
	if err != nil {
		t.Fatalf("UpdateWork failed: %v", err)
	}
	if len(updated.LockedFields) != 1 || updated.LockedFields[0].Field != "title" {
		t.Fatalf("expected only 'title' locked, got %+v", updated.LockedFields)
	}
	if updated.LockedFields[0].SourcePreview != "Source Anime Title" {
		t.Fatalf("unexpected source preview: %q", updated.LockedFields[0].SourcePreview)
	}

	// Kiểm tra bộ lọc HasLockedFields tìm thấy tác phẩm này.
	lockedList, err := store.QueryWorks(ListWorksFilter{HasLockedFields: true})
	if err != nil || len(lockedList) != 1 || lockedList[0].UUID != created.UUID {
		t.Fatalf("expected HasLockedFields filter to match work, got %+v (err=%v)", lockedList, err)
	}

	// Đổi thêm bìa và Studio -> khóa thêm cover và creators, đồng thời trả về ảnh nguồn cũ để xóa khỏi ổ đĩa.
	updated, removedOnReplace, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Tên Việt tự đặt",
		Year:        &y2022,
		Total:       &ep12,
		Description: "Original description",
		CoverAction: "replace",
		CoverFile:   "w1_user_1.png",
		Aliases:     []string{"Tên phụ riêng"},
		Creators:    []string{"Studio Khác"},
	})
	if err != nil {
		t.Fatalf("second UpdateWork failed: %v", err)
	}
	if len(updated.LockedFields) != 3 {
		t.Fatalf("expected 3 locked fields (title, cover, creators), got %+v", updated.LockedFields)
	}
	if len(removedOnReplace) != 1 || removedOnReplace[0] != "w1_source.jpg" {
		t.Fatalf("expected old source cover w1_source.jpg returned for deletion, got %v", removedOnReplace)
	}

	// Khi ws.cover_file đã bị xóa (NULL) mà vẫn có ws.cover_url: UnlockWorkField PHẢI từ chối và giữ nguyên ảnh riêng của người dùng.
	if _, _, err := store.UnlockWorkField(created.UUID, "cover"); err == nil {
		t.Fatalf("expected UnlockWorkField(cover) to fail when source cover file is missing while cover_url exists")
	}
	stillUser, err := store.GetWorkDetail(created.UUID)
	if err != nil || stillUser.CoverFile != "w1_user_1.png" {
		t.Fatalf("expected user cover w1_user_1.png preserved on failed unlock, got %q (err=%v)", stillUser.CoverFile, err)
	}

	// Khi đã tải lại được file ảnh nguồn và gán qua SetSourceCoverFile -> hoàn tác thành công, trả file user cũ để xóa và hiện ảnh nguồn.
	if err := store.SetSourceCoverFile(created.UUID, "w1_source_restored.jpg"); err != nil {
		t.Fatalf("SetSourceCoverFile failed: %v", err)
	}
	reverted, oldCovers, err := store.UnlockWorkField(created.UUID, "cover")
	if err != nil {
		t.Fatalf("UnlockWorkField cover failed: %v", err)
	}
	if len(oldCovers) != 1 || oldCovers[0] != "w1_user_1.png" {
		t.Fatalf("expected old user cover returned for cleanup, got %v", oldCovers)
	}
	if reverted.CoverFile != "w1_source_restored.jpg" {
		t.Fatalf("expected restored source cover, got %q", reverted.CoverFile)
	}

	// Hoàn tác title và creators -> trở về dữ liệu nguồn và không còn trường khóa nào.
	reverted, _, err = store.UnlockWorkField(created.UUID, "title")
	if err != nil {
		t.Fatalf("UnlockWorkField title failed: %v", err)
	}
	if reverted.Title != "Source Anime Title" {
		t.Fatalf("expected source title restored, got %q", reverted.Title)
	}
	reverted, _, err = store.UnlockWorkField(created.UUID, "creators")
	if err != nil {
		t.Fatalf("UnlockWorkField creators failed: %v", err)
	}
	if len(reverted.Creators) != 1 || reverted.Creators[0] != "MAPPA" {
		t.Fatalf("expected source creator restored, got %v", reverted.Creators)
	}
	if len(reverted.LockedFields) != 0 {
		t.Fatalf("expected 0 locked fields after unlocking all, got %+v", reverted.LockedFields)
	}

	lockedList, err = store.QueryWorks(ListWorksFilter{HasLockedFields: true})
	if err != nil || len(lockedList) != 0 {
		t.Fatalf("expected 0 locked works after unlock, got %d (err=%v)", len(lockedList), err)
	}
}

func TestRefreshWorkSourcePreservesLocksUpdatedAtDonePartsAndPlayedPlatforms(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2023 := 2023
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:        "game",
		Status:          "active",
		Source:          "rawg",
		SourceType:      "game",
		SourceID:        "555",
		Title:           "Base Game",
		Year:            &y2023,
		Description:     "Old desc",
		CoverFile:       "g1_source.jpg",
		CoverURL:        "https://example.com/old.jpg",
		Aliases:         []string{"Old Source Alias"},
		Tags:            []string{"RPG"},
		Creators:        []string{"Old Studio"},
		Platforms:       []string{"PC", "PlayStation 5"},
		PlayedPlatforms: []string{"PC"},
		Parts: []SourcePartInput{
			{SourcePartID: "dlc-1", Label: "DLC One"},
			{SourcePartID: "goty-1", Label: "GOTY Edition"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource failed: %v", err)
	}

	// Người dùng khóa Title, thêm tên phụ tay, tick DLC One là done=1, ẩn GOTY Edition (hidden=1).
	updated, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "My Custom Game Title",
		Year:        &y2023,
		Description: "Old desc",
		CoverAction: "keep",
		Aliases:     []string{"Custom Alias"},
		Creators:    []string{"Old Studio"},
		Platforms:   []string{"PC"},
	})
	if err != nil {
		t.Fatalf("UpdateWork failed: %v", err)
	}

	var dlc1UUID, gotyUUID string
	for _, p := range updated.Parts {
		if p.SourcePartID == "dlc-1" {
			dlc1UUID = p.UUID
		}
		if p.SourcePartID == "goty-1" {
			gotyUUID = p.UUID
		}
	}
	if _, err := store.ToggleWorkPart(created.UUID, dlc1UUID, true); err != nil {
		t.Fatalf("ToggleWorkPart failed: %v", err)
	}
	if _, err := store.RemoveWorkPart(created.UUID, gotyUUID); err != nil {
		t.Fatalf("RemoveWorkPart failed: %v", err)
	}

	// Đọc updated_at và synced_at trước khi làm mới (chờ 1.1s để chắc chắn RFC3339 giây khác nhau).
	before, err := store.GetWorkDetail(created.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)

	y2024 := 2024
	refreshed, oldCovers, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID:    created.UUID,
		Title:       "Updated Source Title",
		Year:        &y2024,
		Description: "New source desc",
		CoverFile:   "g1_source_new.jpg",
		CoverURL:    "https://example.com/new.jpg",
		SiteURL:     "https://rawg.io/games/base-game",
		Aliases:     []string{"New Source Alias"},
		Tags:        []string{"RPG", "JRPG"},
		Creators:    []string{"New Studio"},
		Platforms:   []string{"PlayStation 5", "Nintendo Switch"}, // bỏ PC khỏi danh sách nguồn -> PC vẫn phải giữ played=1!
		Parts: []SourcePartInput{
			{SourcePartID: "dlc-1", Label: "DLC One"},
			{SourcePartID: "goty-1", Label: "GOTY Edition"}, // đã bị ẩn -> không được thêm lại!
			{SourcePartID: "dlc-2", Label: "DLC Two"},       // DLC mới -> phải được thêm!
		},
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource failed: %v", err)
	}

	// 1. updated_at KHÔNG được đổi; synced_at PHẢI đổi.
	if refreshed.UpdatedAt != before.UpdatedAt {
		t.Fatalf("expected updated_at unchanged (%s), got %s", before.UpdatedAt, refreshed.UpdatedAt)
	}
	if refreshed.SyncedAt == before.SyncedAt {
		t.Fatalf("expected synced_at updated, still %s", refreshed.SyncedAt)
	}

	// 2. Trường đã khóa (Title) giữ nguyên; các trường mở khóa (Year, Description, Cover, Creators, Tags) nhận bản mới.
	if refreshed.Title != "My Custom Game Title" {
		t.Fatalf("locked title was overwritten: %q", refreshed.Title)
	}
	if refreshed.Year == nil || *refreshed.Year != 2024 {
		t.Fatalf("unlocked year did not refresh: %v", refreshed.Year)
	}
	if refreshed.Description != "New source desc" {
		t.Fatalf("unlocked description did not refresh: %q", refreshed.Description)
	}
	if refreshed.CoverFile != "g1_source_new.jpg" {
		t.Fatalf("unlocked cover did not refresh: %q", refreshed.CoverFile)
	}
	if len(oldCovers) != 1 || oldCovers[0] != "g1_source.jpg" {
		t.Fatalf("expected old source cover queued for cleanup, got %v", oldCovers)
	}
	if len(refreshed.Creators) != 1 || refreshed.Creators[0] != "New Studio" {
		t.Fatalf("unlocked creators did not refresh: %v", refreshed.Creators)
	}
	if len(refreshed.Tags) != 2 {
		t.Fatalf("unlocked tags did not refresh: %v", refreshed.Tags)
	}
	// Preview của trường title bị khóa đã cập nhật theo bản nguồn mới nhất!
	if len(refreshed.LockedFields) != 1 || refreshed.LockedFields[0].SourcePreview != "Updated Source Title" {
		t.Fatalf("expected locked title preview updated to new source title, got %+v", refreshed.LockedFields)
	}

	// 3. Tên phụ tay vẫn còn nguyên, tên phụ nguồn đã đổi mới.
	hasUserAlias := false
	hasNewSrcAlias := false
	for _, a := range refreshed.Aliases {
		if a.Origin == "user" && a.Name == "Custom Alias" {
			hasUserAlias = true
		}
		if a.Origin == "source" && a.Name == "New Source Alias" {
			hasNewSrcAlias = true
		}
	}
	if !hasUserAlias || !hasNewSrcAlias {
		t.Fatalf("aliases mismatch after refresh: %+v", refreshed.Aliases)
	}

	// 4. Hệ máy PC đã tick vẫn played=1, và thêm được Nintendo Switch từ nguồn.
	pcPlayed := false
	hasSwitch := false
	for _, p := range refreshed.Platforms {
		if p.Name == "PC" && p.Played {
			pcPlayed = true
		}
		if p.Name == "Nintendo Switch" && p.FromSource && !p.Played {
			hasSwitch = true
		}
	}
	if !pcPlayed || !hasSwitch {
		t.Fatalf("platforms mismatch after refresh: %+v", refreshed.Platforms)
	}

	// 5. DLC One giữ done=1, GOTY Edition (hidden=1) không bị thêm lại, DLC Two được thêm mới.
	if len(refreshed.Parts) != 2 {
		t.Fatalf("expected 2 visible parts (DLC One + DLC Two), got %+v", refreshed.Parts)
	}
	dlc1Done := false
	hasDLC2 := false
	for _, p := range refreshed.Parts {
		if p.SourcePartID == "dlc-1" && p.Done {
			dlc1Done = true
		}
		if p.SourcePartID == "dlc-2" && !p.Done {
			hasDLC2 = true
		}
		if p.SourcePartID == "goty-1" {
			t.Fatalf("hidden part goty-1 was re-added by refresh!")
		}
	}
	if !dlc1Done || !hasDLC2 {
		t.Fatalf("parts state mismatch after refresh: %+v", refreshed.Parts)
	}
}
