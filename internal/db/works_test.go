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
