package db

import (
	"path/filepath"
	"testing"
)

func TestSeriesCRUDDeletePreservesWorksAndOneSeriesLimit(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	w1, err := store.CreateManualWork(CreateManualWorkInput{Category: "anime", Status: "completed", Title: "Frieren S1"})
	if err != nil {
		t.Fatal(err)
	}
	w2, err := store.CreateManualWork(CreateManualWorkInput{Category: "manga", Status: "active", Title: "Frieren Manga"})
	if err != nil {
		t.Fatal(err)
	}

	// Tạo, đổi tên, thêm thành viên.
	s1, err := store.CreateSeries("Frieren")
	if err != nil {
		t.Fatal(err)
	}
	s1, err = store.RenameSeries(s1.UUID, "Sousou no Frieren")
	if err != nil || s1.Name != "Sousou no Frieren" {
		t.Fatalf("RenameSeries failed: %+v err=%v", s1, err)
	}
	if _, err := store.AddWorkToSeries(s1.UUID, w2.UUID, "Nguyên tác"); err != nil {
		t.Fatal(err)
	}
	s1, err = store.AddWorkToSeries(s1.UUID, w1.UUID, "Chuyển thể")
	if err != nil || len(s1.Members) != 2 {
		t.Fatalf("expected 2 members in series, got %+v err=%v", s1.Members, err)
	}

	// Chuyển w1 sang Series khác phải tự gỡ khỏi s1 (mỗi tác phẩm tối đa 1 Series).
	s2, err := store.CreateSeries("Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(s2.UUID, w1.UUID, "Phần chính"); err != nil {
		t.Fatal(err)
	}
	s1After, err := store.GetSeriesDetail(s1.UUID)
	if err != nil || len(s1After.Members) != 1 || s1After.Members[0].Work.UUID != w2.UUID {
		t.Fatalf("expected w1 moved out of s1, got %+v", s1After.Members)
	}

	// Xóa Series KHÔNG được xóa tác phẩm bên trong.
	if err := store.DeleteSeries(s1.UUID); err != nil {
		t.Fatalf("DeleteSeries failed: %v", err)
	}
	if err := store.DeleteSeries(s2.UUID); err != nil {
		t.Fatalf("DeleteSeries s2 failed: %v", err)
	}
	works, err := store.ListWorks("all", "all", "")
	if err != nil || len(works) != 2 {
		t.Fatalf("deleting series must keep all works, got %d err=%v", len(works), err)
	}
}

func TestSeriesBidirectionalRelationSuggestionsAndAccept(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// Anime Frieren có relation ADAPTATION trỏ sang Manga #118586.
	anime, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "154587",
		Title:      "Sousou no Frieren (Anime)",
		Relations: []SourceRelationInput{
			{Source: "anilist", TargetSourceType: "manga", TargetSourceID: "118586", Relation: "ADAPTATION"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Thêm Manga #118586 (giả sử không có relations chiều ngược để kiểm tra gợi ý 2 chiều!).
	manga, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "118586",
		Title:      "Sousou no Frieren (Manga)",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Xem chi tiết Anime phải gợi ý nối với Manga (chiều đi), và CHƯA tự tạo Series.
	animeDetail, err := store.GetWorkDetail(anime.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if animeDetail.Series != nil {
		t.Fatalf("suggestion must NOT auto-connect before user confirmation")
	}
	if len(animeDetail.SeriesSuggestions) != 1 || animeDetail.SeriesSuggestions[0].TargetWork.UUID != manga.UUID {
		t.Fatalf("expected 1 suggestion pointing to manga, got %+v", animeDetail.SeriesSuggestions)
	}

	// Xem chi tiết Manga cũng phải gợi ý ngược lại Anime (chiều về).
	mangaDetail, err := store.GetWorkDetail(manga.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(mangaDetail.SeriesSuggestions) != 1 || mangaDetail.SeriesSuggestions[0].TargetWork.UUID != anime.UUID {
		t.Fatalf("expected reverse suggestion pointing to anime, got %+v", mangaDetail.SeriesSuggestions)
	}

	// Người dùng xác nhận nối -> cả 2 vào chung 1 Series, gợi ý biến mất.
	ser, err := store.AcceptSeriesSuggestion(anime.UUID, manga.UUID, animeDetail.SeriesSuggestions[0].RelationLabel)
	if err != nil {
		t.Fatalf("AcceptSeriesSuggestion failed: %v", err)
	}
	if len(ser.Members) != 2 {
		t.Fatalf("expected 2 members in accepted series, got %+v", ser.Members)
	}

	afterAnime, err := store.GetWorkDetail(anime.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if afterAnime.Series == nil || afterAnime.Series.UUID != ser.UUID || len(afterAnime.SeriesSuggestions) != 0 {
		t.Fatalf("after accept: series=%+v suggestions=%+v", afterAnime.Series, afterAnime.SeriesSuggestions)
	}
}
