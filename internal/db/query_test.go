package db

import (
	"path/filepath"
	"testing"
)

func TestQueryWorksSearchFilterAndSort(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2023 := 2023
	y2024 := 2024
	y2015 := 2015

	// 1. Anime từ AniList, có tên phụ tiếng Việt có dấu + tiếng Nhật.
	frieren, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "154587",
		Title:      "Sousou no Frieren",
		Year:       &y2023,
		Aliases:    []string{"Frieren - Pháp sư tiễn táng", "葬送のフリーレン"},
		Tags:       []string{"Adventure", "Fantasy", "Drama"},
		Creators:   []string{"Madhouse"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Game từ RAWG: phát hành trên PC + PS5, nhưng chỉ tick played=PC.
	p3r, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:        "game",
		Status:          "active",
		Source:          "rawg",
		SourceType:      "game",
		SourceID:        "962676",
		Title:           "Persona 3 Reload",
		Year:            &y2024,
		Tags:            []string{"RPG", "Drama"},
		Creators:        []string{"Atlus"},
		Platforms:       []string{"PC", "PlayStation 5"},
		PlayedPlatforms: []string{"PC"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Sửa tay tiêu đề của p3r để khóa 1 trường (phục vụ test HasLockedFields).
	if _, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        p3r.UUID,
		Status:      "active",
		Title:       "Persona 3 Reload (VH)",
		Year:        &y2024,
		CoverAction: "keep",
		Creators:    []string{"Atlus"},
		Platforms:   []string{"PC"},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Manga nhập tay.
	manual, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "manga",
		Status:   "planned",
		Title:    "Đảo Hải Tặc",
		Year:     &y2015,
		Aliases:  []string{"One Piece"},
		Creators: []string{"Eiichiro Oda"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Gắn frieren vào 1 Series để kiểm tra lọc Series.
	if _, err := store.DB().Exec(`INSERT INTO series (uuid, name, updated_at) VALUES ('ser-1', 'Frieren Series', '2026-12-23T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`INSERT INTO series_members (series_uuid, work_uuid, role) VALUES ('ser-1', ?, 'Anime')`, frieren.UUID); err != nil {
		t.Fatal(err)
	}

	// --- Test tìm kiếm không dấu & tên phụ & tiếng Nhật ---
	res, err := store.QueryWorks(ListWorksFilter{Query: "phap su tien tang"})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("accent-insensitive alias search failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Query: "dao hai tac"})
	if err != nil || len(res) != 1 || res[0].UUID != manual.UUID {
		t.Fatalf("accent-insensitive title search failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Query: "葬送"})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("Japanese alias search failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Query: "madhouse"})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("Studio search (Madhouse) failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Query: "atlus"})
	if err != nil || len(res) != 1 || res[0].UUID != p3r.UUID {
		t.Fatalf("Studio search (Atlus) failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Query: "eiichiro"})
	if err != nil || len(res) != 1 || res[0].UUID != manual.UUID {
		t.Fatalf("Author search (Eiichiro Oda) failed: got %+v err=%v", res, err)
	}

	// --- Test lọc Nguồn, Chỉ nhập tay, Có trường đã khóa ---
	res, err = store.QueryWorks(ListWorksFilter{ManualOnly: true})
	if err != nil || len(res) != 1 || res[0].UUID != manual.UUID {
		t.Fatalf("ManualOnly filter failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Source: "anilist"})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("Source=anilist filter failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{HasLockedFields: true})
	if err != nil || len(res) != 1 || res[0].UUID != p3r.UUID {
		t.Fatalf("HasLockedFields filter failed: got %+v err=%v", res, err)
	}

	// --- Test lọc Hệ máy đã chơi (PC phải khớp, PS5 chưa tick played không khớp) ---
	res, err = store.QueryWorks(ListWorksFilter{Platform: "PC"})
	if err != nil || len(res) != 1 || res[0].UUID != p3r.UUID {
		t.Fatalf("Platform=PC filter failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Platform: "PlayStation 5"})
	if err != nil || len(res) != 0 {
		t.Fatalf("unplayed Platform=PS5 should return 0, got %+v err=%v", res, err)
	}

	// --- Test lọc Năm, Series và nhiều Tags (AND) ---
	res, err = store.QueryWorks(ListWorksFilter{Year: &y2023})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("Year=2023 filter failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{SeriesUUID: "ser-1"})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("SeriesUUID filter failed: got %+v err=%v", res, err)
	}
	res, err = store.QueryWorks(ListWorksFilter{Tags: []string{"Drama"}})
	if err != nil || len(res) != 2 {
		t.Fatalf("Tag=Drama should match 2 works, got %d (%+v)", len(res), res)
	}
	res, err = store.QueryWorks(ListWorksFilter{Tags: []string{"Drama", "Fantasy"}})
	if err != nil || len(res) != 1 || res[0].UUID != frieren.UUID {
		t.Fatalf("Tags=[Drama,Fantasy] should match only Frieren, got %+v", res)
	}

	// --- Test sắp xếp Tên A-Z (hỗ trợ đúng thứ tự chữ Đ tiếng Việt) ---
	res, err = store.QueryWorks(ListWorksFilter{SortBy: "title_asc"})
	if err != nil || len(res) != 3 {
		t.Fatalf("SortBy=title_asc failed: %+v err=%v", res, err)
	}
	if res[0].UUID != manual.UUID || res[1].UUID != p3r.UUID || res[2].UUID != frieren.UUID {
		t.Fatalf("unexpected title_asc order: %s, %s, %s", res[0].Title, res[1].Title, res[2].Title)
	}

	// --- Test GetFilterOptions ---
	opts, err := store.GetFilterOptions()
	if err != nil {
		t.Fatalf("GetFilterOptions failed: %v", err)
	}
	if len(opts.Years) != 3 || opts.Years[0] != 2024 {
		t.Fatalf("unexpected Years: %+v", opts.Years)
	}
	if len(opts.Platforms) != 1 || opts.Platforms[0] != "PC" {
		t.Fatalf("unexpected Platforms: %+v", opts.Platforms)
	}
	if len(opts.Series) != 1 || opts.Series[0].UUID != "ser-1" {
		t.Fatalf("unexpected Series: %+v", opts.Series)
	}
	if len(opts.Tags) != 4 {
		t.Fatalf("unexpected Tags: %+v", opts.Tags)
	}
}

func TestQueryWorksSortByYearDescAndAscNullsLast(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	y2010 := 2010
	y2025 := 2025
	w2010, err := store.CreateManualWork(CreateManualWorkInput{Category: "anime", Status: "completed", Title: "Old", Year: &y2010})
	if err != nil {
		t.Fatal(err)
	}
	w2025, err := store.CreateManualWork(CreateManualWorkInput{Category: "anime", Status: "active", Title: "New", Year: &y2025})
	if err != nil {
		t.Fatal(err)
	}
	wNull, err := store.CreateManualWork(CreateManualWorkInput{Category: "anime", Status: "planned", Title: "NoYear", Year: nil})
	if err != nil {
		t.Fatal(err)
	}

	desc, err := store.QueryWorks(ListWorksFilter{SortBy: "year_desc"})
	if err != nil || len(desc) != 3 {
		t.Fatalf("year_desc failed: %+v err=%v", desc, err)
	}
	if desc[0].UUID != w2025.UUID || desc[1].UUID != w2010.UUID || desc[2].UUID != wNull.UUID {
		t.Fatalf("unexpected year_desc order: %s, %s, %s", desc[0].Title, desc[1].Title, desc[2].Title)
	}

	asc, err := store.QueryWorks(ListWorksFilter{SortBy: "year_asc"})
	if err != nil || len(asc) != 3 {
		t.Fatalf("year_asc failed: %+v err=%v", asc, err)
	}
	if asc[0].UUID != w2010.UUID || asc[1].UUID != w2025.UUID || asc[2].UUID != wNull.UUID {
		t.Fatalf("unexpected year_asc order: %s, %s, %s", asc[0].Title, asc[1].Title, asc[2].Title)
	}
}
