package db

import (
	"path/filepath"
	"testing"
)

func TestNormalizeSearch(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Pháp sư tiễn táng", "phap su tien tang"},
		{"Đảo Hải Tặc   2025", "dao hai tac 2025"},
		{"  Chuyển Sinh   Thất Nghiệp  ", "chuyen sinh that nghiep"},
		{"Sousou no Frieren", "sousou no frieren"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeSearch(tc.in); got != tc.want {
			t.Fatalf("NormalizeSearch(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCreateManualWorksCreatorsAndPersistAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	backupsDir := filepath.Join(dir, "backups")

	store, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	y2022 := 2022
	y2023 := 2023
	ep28 := 28
	vol26 := 26

	// Thêm đủ 4 mục và 4 trạng thái, có Hãng phát triển / Studio / Tác giả và tổng tập/vol.
	game, err := store.CreateManualWork(CreateManualWorkInput{
		Category:    "game",
		Status:      "active",
		Title:       "Elden Ring",
		Year:        &y2022,
		Description: "Action RPG thế giới mở.",
		CoverFile:   "game-cover.png",
		Aliases:     []string{"Nhẫn Cổ", "Elden Ring"},
		Creators:    []string{"FromSoftware"},
		Platforms:   []string{"PC", "Nintendo Switch"},
	})
	if err != nil {
		t.Fatalf("create game failed: %v", err)
	}

	// Thêm game thứ 2 cùng hãng FromSoftware để kiểm tra "Cùng hãng phát triển".
	game2, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "game",
		Status:   "completed",
		Title:    "Dark Souls III",
		Creators: []string{"fromsoftware"}, // khác hoa thường phải gom vào cùng 1 creator
	})
	if err != nil {
		t.Fatalf("create game2 failed: %v", err)
	}

	anime, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "anime",
		Status:   "completed",
		Title:    "Pháp sư tiễn táng",
		Year:     &y2023,
		Total:    &ep28,
		Aliases:  []string{"Sousou no Frieren"},
		Creators: []string{"Madhouse"},
	})
	if err != nil {
		t.Fatalf("create anime failed: %v", err)
	}

	if _, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "manga",
		Status:   "planned",
		Title:    "Berserk",
		Creators: []string{"Kentaro Miura"},
	}); err != nil {
		t.Fatalf("create manga failed: %v", err)
	}

	novel, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "novel",
		Status:   "dropped",
		Title:    "Mushoku Tensei",
		Total:    &vol26,
		Creators: []string{"Rifujin na Magonote"},
	})
	if err != nil {
		t.Fatalf("create novel failed: %v", err)
	}

	// Kiểm tra đơn vị tiến độ theo từng mục.
	if anime.Unit != "episode" || anime.Total == nil || *anime.Total != 28 {
		t.Fatalf("anime total/unit = %v/%q, want 28/episode", anime.Total, anime.Unit)
	}
	if novel.Unit != "volume" || novel.Total == nil || *novel.Total != 26 {
		t.Fatalf("novel total/unit = %v/%q, want 26/volume", novel.Total, novel.Unit)
	}

	// Kiểm tra cảnh báo trùng tên (không phân biệt dấu) trong cùng mục.
	dups, err := store.FindWorksByNormalizedTitle("anime", "Phap su tien tang")
	if err != nil {
		t.Fatalf("FindWorksByNormalizedTitle failed: %v", err)
	}
	if len(dups) != 1 || dups[0].UUID != anime.UUID {
		t.Fatalf("expected 1 duplicate for anime, got %+v", dups)
	}
	otherCatDups, err := store.FindWorksByNormalizedTitle("manga", "Phap su tien tang")
	if err != nil || len(otherCatDups) != 0 {
		t.Fatalf("expected 0 duplicates in manga category, got %+v err=%v", otherCatDups, err)
	}

	// Đóng và mở lại DB để kiểm tra lưu bền vững.
	if err := store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	reopened, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer reopened.Close()

	all, err := reopened.ListWorks("all", "all", "")
	if err != nil {
		t.Fatalf("ListWorks failed: %v", err)
	}
	if len(all) != 5 {
		t.Fatalf("expected 5 persisted works, got %d", len(all))
	}

	// Lọc theo Hãng phát triển / Studio / Tác giả.
	byFrom, err := reopened.ListWorks("all", "all", "FromSoftware")
	if err != nil {
		t.Fatalf("ListWorks by creator failed: %v", err)
	}
	if len(byFrom) != 2 {
		t.Fatalf("expected 2 works by FromSoftware, got %d", len(byFrom))
	}

	gotGame, err := reopened.GetWorkDetail(game.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail failed: %v", err)
	}
	if gotGame.Title != "Elden Ring" || gotGame.CoverFile != "game-cover.png" || len(gotGame.Platforms) != 2 {
		t.Fatalf("unexpected persisted game detail: %+v", gotGame)
	}
	if len(gotGame.Creators) != 1 || gotGame.Creators[0] != "FromSoftware" {
		t.Fatalf("unexpected game creators: %+v", gotGame.Creators)
	}
	if len(gotGame.SameCreatorWorks) != 1 || gotGame.SameCreatorWorks[0].UUID != game2.UUID {
		t.Fatalf("expected Dark Souls III in SameCreatorWorks, got %+v", gotGame.SameCreatorWorks)
	}
}

func TestWorkMutationsStatusNotesLinksPlatformsAndDelete(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2016 := 2016
	work, err := store.CreateManualWork(CreateManualWorkInput{
		Category:  "game",
		Status:    "planned",
		Title:     "Persona 5",
		Year:      &y2016,
		Creators:  []string{"Atlus"},
		Platforms: []string{"PC"},
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	// 1. Đổi trạng thái nhanh.
	updated, err := store.UpdateWorkStatus(work.UUID, "active")
	if err != nil || updated.Status != "active" {
		t.Fatalf("UpdateWorkStatus failed: status=%q err=%v", updated.Status, err)
	}

	// 2. Lưu ghi chú cá nhân.
	if _, err := store.UpdateWorkNotes(work.UUID, "Đang chơi cung điện thứ 3."); err != nil {
		t.Fatalf("UpdateWorkNotes failed: %v", err)
	}

	// 3. Tick / bỏ tick hệ máy trực tiếp.
	plats, err := store.ToggleWorkPlatform(work.UUID, "Nintendo Switch", true)
	if err != nil || len(plats) != 2 {
		t.Fatalf("ToggleWorkPlatform add failed: plats=%+v err=%v", plats, err)
	}
	plats, err = store.ToggleWorkPlatform(work.UUID, "PC", false)
	if err != nil || len(plats) != 1 || plats[0].Name != "Nintendo Switch" {
		t.Fatalf("ToggleWorkPlatform remove failed: plats=%+v err=%v", plats, err)
	}

	// 4. Thêm/xóa link & chặn scheme nguy hiểm.
	if _, err := store.AddWorkLink(work.UUID, "Xấu", "javascript:alert(1)"); err == nil {
		t.Fatalf("expected javascript: URL to be rejected")
	}
	if _, err := store.AddWorkLink(work.UUID, "File", "file:///C:/Windows/win.ini"); err == nil {
		t.Fatalf("expected file: URL to be rejected")
	}
	links, err := store.AddWorkLink(work.UUID, "Wiki", "https://megamitensei.fandom.com/wiki/Persona_5")
	if err != nil || len(links) != 1 {
		t.Fatalf("AddWorkLink failed: links=%+v err=%v", links, err)
	}

	// 5. Chỉnh sửa thông tin đầy đủ.
	y2019 := 2019
	edited, oldCovers, err := store.UpdateWork(UpdateWorkInput{
		UUID:        work.UUID,
		Status:      "completed",
		Title:       "Persona 5 Royal",
		Year:        &y2019,
		Description: "Bản mở rộng Royal.",
		CoverAction: "replace",
		CoverFile:   "p5r_user.png",
		Aliases:     []string{"P5R"},
		Creators:    []string{"Atlus"},
		Platforms:   []string{"PC", "Nintendo Switch"},
	})
	if err != nil {
		t.Fatalf("UpdateWork failed: %v", err)
	}
	if len(oldCovers) != 0 || edited.Title != "Persona 5 Royal" || edited.Status != "completed" || edited.CoverFile != "p5r_user.png" {
		t.Fatalf("unexpected edited detail: %+v", edited)
	}
	if edited.Notes != "Đang chơi cung điện thứ 3." || len(edited.Links) != 1 {
		t.Fatalf("notes or links lost after UpdateWork: notes=%q links=%+v", edited.Notes, edited.Links)
	}

	// Xóa link.
	links, err = store.DeleteWorkLink(work.UUID, edited.Links[0].UUID)
	if err != nil || len(links) != 0 {
		t.Fatalf("DeleteWorkLink failed: links=%+v err=%v", links, err)
	}

	// Gắn thử vào 1 Series để kiểm tra xóa tác phẩm tự động gỡ khỏi Series và ghi deleted_works.
	now := "2026-12-22T16:00:00Z"
	if _, err := store.DB().Exec(`INSERT INTO series (uuid, name, updated_at) VALUES ('s-p5', 'Persona', ?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`INSERT INTO series_members (series_uuid, work_uuid, role) VALUES ('s-p5', ?, 'Chính')`, work.UUID); err != nil {
		t.Fatal(err)
	}

	covers, err := store.DeleteWork(work.UUID)
	if err != nil {
		t.Fatalf("DeleteWork failed: %v", err)
	}
	if len(covers) != 1 || covers[0] != "p5r_user.png" {
		t.Fatalf("expected cover p5r_user.png to be returned for cleanup, got %+v", covers)
	}

	var delCount, memberCount int
	_ = store.DB().QueryRow(`SELECT COUNT(*) FROM deleted_works WHERE uuid = ?`, work.UUID).Scan(&delCount)
	_ = store.DB().QueryRow(`SELECT COUNT(*) FROM series_members WHERE work_uuid = ?`, work.UUID).Scan(&memberCount)
	if delCount != 1 {
		t.Fatalf("expected work UUID in deleted_works, got %d", delCount)
	}
	if memberCount != 0 {
		t.Fatalf("expected series_members to be removed on delete, got %d", memberCount)
	}
}
