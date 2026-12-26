package db

import (
	"path/filepath"
	"strings"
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

func TestChaptersLockUnlockFilterAttachAndIncrementCap(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chap50 := 50
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "77701",
		Title:      "Chapter Cap Manga",
		Chapters:   &chap50,
		Unit:       "chapter",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Khóa trường chapters qua UpdateWork -> phải xuất hiện trong LockedFields và HasLockedFields.
	chap120 := 120
	updated, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Chapter Cap Manga",
		Chapters:    &chap120,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	foundChapLock := false
	for _, lf := range updated.LockedFields {
		if lf.Field == "chapters" {
			foundChapLock = true
		}
	}
	if !foundChapLock {
		t.Fatalf("expected 'chapters' in LockedFields, got %+v", updated.LockedFields)
	}
	locked, err := store.QueryWorks(ListWorksFilter{HasLockedFields: true})
	if err != nil || len(locked) != 1 || locked[0].UUID != created.UUID {
		t.Fatalf("expected HasLockedFields to match chapters lock, got %+v (err=%v)", locked, err)
	}

	// UnlockWorkField("chapters") -> hoàn tác về 50 chương của nguồn.
	unlocked, _, err := store.UnlockWorkField(created.UUID, "chapters")
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.Chapters == nil || *unlocked.Chapters != 50 {
		t.Fatalf("expected chapters reverted to 50, got %v", unlocked.Chapters)
	}

	// IncrementWorkProgress ở chế độ chapter phải bị chặn khi đạt trần detail.Chapters (50).
	if _, err := store.SetWorkProgress(created.UUID, 50, "chapter"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IncrementWorkProgress(created.UUID); err == nil {
		t.Fatalf("expected IncrementWorkProgress to cap at detail.Chapters=50")
	}

	// AttachSourceToWork phải xóa works.chapters trừ khi keep["chapters"] = true.
	if _, err := store.SetWorkTotalChapters(created.UUID, 200); err != nil {
		t.Fatal(err)
	}
	chap80 := 80
	reattached, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "77702",
		Title:      "Chapter Cap Manga v2",
		Chapters:   &chap80,
		Unit:       "chapter",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reattached.Chapters == nil || *reattached.Chapters != 80 {
		t.Fatalf("expected AttachSourceToWork to clear works.chapters and use source chapters=80, got %v", reattached.Chapters)
	}
}

func TestUnlockTagsPreservesUserTagsAndUpdateWorkEdgeCases(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	vol5 := 5
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "88801",
		Title:      "Novel Edge",
		CoverFile:  "orig_src.jpg",
		Total:      &vol5,
		Unit:       "volume",
		Tags:       []string{"Fantasy"},
		Aliases:    []string{"Alt One"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Thêm user tag -> cập nhật updated_at.
	beforeTagUpd := created.UpdatedAt
	time.Sleep(1100 * time.Millisecond)
	if _, err := store.AddWorkUserTag(created.UUID, "Yêu thích"); err != nil {
		t.Fatal(err)
	}
	afterAddTag, _ := store.GetWorkDetail(created.UUID)
	if afterAddTag.UpdatedAt == beforeTagUpd {
		t.Fatalf("expected AddWorkUserTag to update works.updated_at")
	}

	// Khóa tags rồi mở khóa tags -> KHÔNG được xóa tag cá nhân "Yêu thích"!
	if _, err := store.DB().Exec(`UPDATE works SET tags_locked = 1 WHERE uuid = ?`, created.UUID); err != nil {
		t.Fatal(err)
	}
	unlocked, _, err := store.UnlockWorkField(created.UUID, "tags")
	if err != nil {
		t.Fatal(err)
	}
	foundUserTag := false
	for _, ut := range unlocked.UserTags {
		if ut == "Yêu thích" {
			foundUserTag = true
		}
	}
	if !foundUserTag {
		t.Fatalf("UnlockWorkField(tags) must preserve user tag 'Yêu thích', got %+v", unlocked.UserTags)
	}

	// UpdateWork với CoverAction="replace" và CoverFile rỗng -> phải báo lỗi và giữ nguyên ảnh bìa.
	if _, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Novel Edge",
		CoverAction: "replace",
		CoverFile:   "   ",
	}); err == nil {
		t.Fatalf("expected error when CoverAction=replace with empty CoverFile")
	}
	stillHasCover, _ := store.GetWorkDetail(created.UUID)
	if stillHasCover.CoverFile != "orig_src.jpg" {
		t.Fatalf("expected original cover preserved, got %q", stillHasCover.CoverFile)
	}

	// Chuyển works.unit sang 'chapter', rồi sửa Title mà vẫn truyền Total=5 (bằng nguồn) -> phải giữ works.unit='chapter'.
	if _, err := store.SetWorkProgress(created.UUID, 10, "chapter"); err != nil {
		t.Fatal(err)
	}
	edited, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Novel Edge Edited",
		Total:       &vol5,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Unit != "chapter" {
		t.Fatalf("expected works.unit='chapter' preserved after editing sourced novel without changing Total, got %q", edited.Unit)
	}
}

func TestWorkPlatformsCaseInsensitiveAndAttachKeepTotalCover(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Game platforms: "PC" và "pc" không bao giờ được tạo thành 2 dòng trùng.
	g, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:        "game",
		Status:          "active",
		Source:          "rawg",
		SourceType:      "game",
		SourceID:        "90123",
		Title:           "Case Platform Game",
		Platforms:       []string{"PC"},
		PlayedPlatforms: []string{"pc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Platforms) != 1 || !g.Platforms[0].Played || !g.Platforms[0].FromSource {
		t.Fatalf("expected single merged PC platform (played=true, fromSource=true), got %+v", g.Platforms)
	}
	if _, err := store.ToggleWorkPlatform(g.UUID, "pc", false); err != nil {
		t.Fatal(err)
	}
	afterToggle, _ := store.GetWorkDetail(g.UUID)
	if len(afterToggle.Platforms) != 1 || afterToggle.Platforms[0].Played {
		t.Fatalf("expected PC toggled off case-insensitively, got %+v", afterToggle.Platforms)
	}

	// 2. AttachSourceToWork: keep["total"] không ghi đè parts, keep["cover"] đưa newCoverFile vào oldCoversToRemove.
	vol3 := 3
	n, err := store.CreateManualWork(CreateManualWorkInput{
		Category:  "novel",
		Status:    "active",
		Title:     "Keep Total Novel",
		Total:     &vol3,
		CoverFile: "my_custom.jpg",
		Aliases:   []string{"Shared Alias"},
	})
	if err != nil {
		t.Fatal(err)
	}
	vol10 := 10
	attached, oldCovers, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   n.UUID,
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "90124",
		Title:      "Keep Total Novel",
		Total:      &vol10,
		Unit:       "volume",
		CoverFile:  "downloaded_unused.jpg",
		Aliases:    []string{"shared alias", "New Source Alias"},
		KeepFields: []string{"total", "cover"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(attached.Parts) != 3 {
		t.Fatalf("expected keep[total] to preserve 3 parts instead of overwriting with 10, got %d", len(attached.Parts))
	}
	foundCleanup := false
	for _, c := range oldCovers {
		if c == "downloaded_unused.jpg" {
			foundCleanup = true
		}
	}
	if !foundCleanup {
		t.Fatalf("expected downloaded_unused.jpg returned in oldCoversToRemove when keep[cover]=true, got %v", oldCovers)
	}
	// Alias "Shared Alias" (user) không được bị trùng với "shared alias" (source).
	aliasCount := 0
	for _, al := range attached.Aliases {
		if al.Name == "Shared Alias" || al.Name == "shared alias" {
			aliasCount++
		}
	}
	if aliasCount != 1 {
		t.Fatalf("expected no duplicate alias across user and source, got %+v", attached.Aliases)
	}
}

func TestRefreshWorkSourceDeduplicatesPartsAndAliases(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3344",
		Title:      "Dedup Novel",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Thêm alias user "My Alias".
	if _, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "Dedup Novel",
		CoverAction: "keep",
		Aliases:     []string{"My Alias"},
	}); err != nil {
		t.Fatal(err)
	}

	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: created.UUID,
		Title:    "Dedup Novel",
		Aliases:  []string{"my alias", "Official Alias"},
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-1", Label: "Vol 1"},
			{SourcePartID: "rdb-book-1", Label: "Vol 1 Duplicate"},
			{SourcePartID: "rdb-book-2", Label: "Vol 2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Parts) != 2 {
		t.Fatalf("expected duplicate SourcePartID skipped (2 parts), got %+v", refreshed.Parts)
	}
	if len(refreshed.Aliases) != 2 {
		t.Fatalf("expected 2 unique aliases (no dup across user/source), got %+v", refreshed.Aliases)
	}
}

func TestSetWorkTotalChaptersDoesNotFalseLockWhenMatchingSource(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ch100 := 100
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "77701",
		Title:      "Chapter Lock Test",
		Chapters:   &ch100,
		Unit:       "chapter",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Đặt tổng số chap trùng giá trị nguồn (100) -> không được khóa "chapters".
	res, err := store.SetWorkTotalChapters(created.UUID, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, lf := range res.Detail.LockedFields {
		if lf.Field == "chapters" {
			t.Fatalf("SetWorkTotalChapters matching source chapters should not lock chapters, got %+v", res.Detail.LockedFields)
		}
	}

	// Đặt khác nguồn (120) -> phải khóa "chapters".
	res, err = store.SetWorkTotalChapters(created.UUID, 120)
	if err != nil {
		t.Fatal(err)
	}
	lockedChap := false
	for _, lf := range res.Detail.LockedFields {
		if lf.Field == "chapters" {
			lockedChap = true
		}
	}
	if !lockedChap || res.Detail.Chapters == nil || *res.Detail.Chapters != 120 {
		t.Fatalf("expected chapters locked at 120, got chapters=%v locked=%+v", res.Detail.Chapters, res.Detail.LockedFields)
	}

	// Đặt lại bằng giá trị nguồn (100) -> phải tự mở khóa "chapters" (ghi NULL).
	res, err = store.SetWorkTotalChapters(created.UUID, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, lf := range res.Detail.LockedFields {
		if lf.Field == "chapters" {
			t.Fatalf("setting chapters back to source value should unlock chapters, got %+v", res.Detail.LockedFields)
		}
	}
}

func TestAttachSourceSwitchKeepTotalClearsOldSourcePartIDThenUnlockAndRefresh(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	vol2 := 2
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "88801",
		Title:      "Switch Keep Total Novel",
		Total:      &vol2,
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-101", Label: "Vol 1"},
			{SourcePartID: "rdb-book-102", Label: "Vol 2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatal(err)
	}

	// Đổi từ RanobeDB -> AniList (4 vol) nhưng tick giữ "total" (keep["total"]=true).
	vol4 := 4
	switched, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "99901",
		Title:      "Switch Keep Total Novel",
		Total:      &vol4,
		Unit:       "volume",
		KeepFields: []string{"total"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(switched.Parts) != 2 {
		t.Fatalf("expected 2 preserved parts when keep[total]=true, got %d", len(switched.Parts))
	}
	for _, p := range switched.Parts {
		if p.SourcePartID != "" {
			t.Fatalf("expected old rdb-book-* source_part_id cleared to empty on source switch, got %+v", p)
		}
	}

	// Mở khóa "total" -> phải sinh đủ Vol 1..4 mà không bị kẹt bởi rdb-book-* cũ và giữ nguyên Vol 1 đã tick.
	unlocked, _, err := store.UnlockWorkField(created.UUID, "total")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Parts) != 4 {
		t.Fatalf("expected 4 vols after UnlockWorkField(total), got %+v", unlocked.Parts)
	}
	if !unlocked.Parts[0].Done {
		t.Fatalf("expected Vol 1 done state preserved after unlock")
	}

	// Refresh AniList lên 5 vol -> phải khớp đúng Vol 1..4 và thêm Vol 5, không tạo trùng!
	vol5 := 5
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: created.UUID,
		Title:    "Switch Keep Total Novel",
		Total:    &vol5,
		Unit:     "volume",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Parts) != 5 {
		t.Fatalf("expected 5 unique vols after refresh without duplicates, got %+v", refreshed.Parts)
	}
	if !refreshed.Parts[0].Done {
		t.Fatalf("expected Vol 1 still done after refresh")
	}
}

func TestLockedSourceTagsSeparatedFromUserTagsInQueryAndUnlock(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "77702",
		Title:      "Locked Tags Novel",
		Tags:       []string{"Fantasy", "Mystery"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkUserTag(created.UUID, "MyPersonalTag"); err != nil {
		t.Fatal(err)
	}

	switched, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "77703",
		Title:      "Locked Tags Novel",
		Tags:       []string{"Action", "Sci-Fi"},
		KeepFields: []string{"tags"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(switched.Tags) != 2 || len(switched.UserTags) != 1 || switched.UserTags[0] != "MyPersonalTag" {
		t.Fatalf("expected Tags=[Fantasy Mystery] and UserTags=[MyPersonalTag], got Tags=%v UserTags=%v", switched.Tags, switched.UserTags)
	}

	// Bộ lọc theo tag vẫn tìm thấy tag nguồn bị khóa ("Mystery") và FilterOptions cũng có.
	found, err := store.QueryWorks(ListWorksFilter{Category: "all", Status: "all", Tags: []string{"Mystery"}})
	if err != nil || len(found) != 1 {
		t.Fatalf("expected QueryWorks to match locked_source tag Mystery, got len=%d err=%v", len(found), err)
	}

	// UnlockWorkField("tags") phải khôi phục tag nguồn mới và giữ nguyên UserTags, không sót tag nguồn cũ.
	unlocked, _, err := store.UnlockWorkField(created.UUID, "tags")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Tags) != 2 || unlocked.Tags[0] != "Action" || unlocked.Tags[1] != "Sci-Fi" {
		t.Fatalf("expected unlocked Tags=[Action Sci-Fi], got %v", unlocked.Tags)
	}
	if len(unlocked.UserTags) != 1 || unlocked.UserTags[0] != "MyPersonalTag" {
		t.Fatalf("expected UserTags strictly [MyPersonalTag] after unlock, got %v", unlocked.UserTags)
	}
}

func TestAttachManualAndSameSourceSwitchToRanobeDBKeepTotalNoDuplicateVols(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Case 1: Tác phẩm thủ công (có vol-1..vol-2) -> gắn RanobeDB với keep["total"] -> Unlock -> Refresh không nhân đôi Vol.
	vol2 := 2
	manual, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "novel",
		Status:   "active",
		Title:    "Manual To RanobeDB",
		Total:    &vol2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ToggleWorkPart(manual.UUID, manual.Parts[0].UUID, true); err != nil {
		t.Fatal(err)
	}

	vol4 := 4
	attached, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   manual.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "88001",
		Title:      "Manual To RanobeDB",
		Total:      &vol4,
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-1", Label: "Vol 1"},
			{SourcePartID: "rdb-book-2", Label: "Vol 2"},
			{SourcePartID: "rdb-book-3", Label: "Vol 3"},
			{SourcePartID: "rdb-book-4", Label: "Side Story"},
		},
		KeepFields: []string{"total"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range attached.Parts {
		if p.SourcePartID != "" {
			t.Fatalf("expected manual vol-* source_part_id cleared on attach to ranobedb, got %+v", p)
		}
	}

	// UnlockWorkField("total") trên RanobeDB KHÔNG được tự sinh vol-3/vol-4 giả.
	unlocked, _, err := store.UnlockWorkField(manual.UUID, "total")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Parts) != 2 {
		t.Fatalf("expected UnlockWorkField(total) on ranobedb not to synthesize fake vol-* parts, got %+v", unlocked.Parts)
	}

	// Refresh RanobeDB -> phải khớp Vol 1..2 đã có và thêm Vol 3 + Side Story, tổng đúng 4 mục không trùng.
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: manual.UUID,
		Title:    "Manual To RanobeDB",
		Total:    &vol4,
		Unit:     "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-1", Label: "Vol 1"},
			{SourcePartID: "rdb-book-2", Label: "Vol 2"},
			{SourcePartID: "rdb-book-3", Label: "Vol 3"},
			{SourcePartID: "rdb-book-4", Label: "Side Story"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Parts) != 4 {
		t.Fatalf("expected 4 unique parts after refresh, got %+v", refreshed.Parts)
	}
	if !refreshed.Parts[0].Done {
		t.Fatalf("expected Vol 1 done preserved")
	}

	// Case 2: Đổi giữa 2 series cùng nguồn RanobeDB (#88001 -> #88002) với keep["total"] -> xóa rdb-book-* cũ.
	switchedSame, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   manual.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "88002",
		Title:      "Other RanobeDB Series",
		Total:      &vol2,
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-901", Label: "Vol 1"},
			{SourcePartID: "rdb-book-902", Label: "Vol 2"},
		},
		KeepFields: []string{"total"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range switchedSame.Parts {
		if p.SourcePartID != "" {
			t.Fatalf("expected old rdb-book-* cleared when switching to different RanobeDB SourceID, got %+v", p)
		}
	}
}

func TestUnlockTotalOnRanobeDBPrunesExcessManualVolsAndPreservesOrder(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	srcTotal := 3
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "planned",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "99001",
		Title:      "Decimal Side Novel",
		Total:      &srcTotal,
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1"},
			{SourcePartID: "rdb-2", Label: "Vol 1.5"},
			{SourcePartID: "rdb-3", Label: "Vol 2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Người dùng lỡ đặt 10 vol -> sinh thêm vol-3..vol-10.
	if _, err := store.SetWorkTotalVolumes(created.UUID, 10); err != nil {
		t.Fatal(err)
	}

	// Hoàn tác "total" trên RanobeDB -> phải xóa sạch MỌI ô vol-* tạm chưa tick (gồm cả vol-3..vol-10)
	// và giữ nguyên đúng 3 tập thật từ nguồn (Vol 1, Vol 1.5, Vol 2).
	unlocked, _, err := store.UnlockWorkField(created.UUID, "total")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Parts) != 3 {
		t.Fatalf("expected exactly 3 real RanobeDB parts after unlock, got %+v", unlocked.Parts)
	}
	for _, p := range unlocked.Parts {
		if strings.HasPrefix(p.SourcePartID, "vol-") {
			t.Fatalf("expected all unchecked temporary vol-* parts removed on RanobeDB unlock, got %+v", p)
		}
	}

	// Nếu người dùng đặt lại 3 vol, vị trí của Vol 2 (rdb-3) KHÔNG được bị đẩy sau vol-3.
	res, err := store.SetWorkTotalVolumes(created.UUID, 3)
	if err != nil {
		t.Fatal(err)
	}
	last := res.Detail.Parts[len(res.Detail.Parts)-1]
	if last.Label != "Vol 3" {
		t.Fatalf("expected newly synced Vol 3 at the end after Vol 2, got parts=%+v", res.Detail.Parts)
	}
}

func TestUnlockTotalOnChapterOnlySourcePrunesUncheckedVolCheckboxes(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ch1 := 1
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "199999",
		Title:      "Odoriko Test",
		Total:      &ch1,
		Chapters:   &ch1,
		Unit:       "chapter",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Parts) != 0 {
		t.Fatalf("expected no vol checkboxes initially for chapter-only source, got %+v", created.Parts)
	}

	// Người dùng tạo tay 2 ô Vol rồi hoàn tác về nguồn (nguồn chỉ có chapter).
	if _, err := store.SetWorkTotalVolumes(created.UUID, 2); err != nil {
		t.Fatal(err)
	}
	unlocked, _, err := store.UnlockWorkField(created.UUID, "total")
	if err != nil {
		t.Fatal(err)
	}
	if len(unlocked.Parts) != 0 {
		t.Fatalf("expected unchecked temporary vol-* checkboxes cleared on unlock to chapter-only source, got %+v", unlocked.Parts)
	}
}
