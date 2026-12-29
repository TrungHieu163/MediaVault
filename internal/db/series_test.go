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

func TestSeriesCrossSourceRanobeDBAniListSuggestions(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// 1. Light Novel từ RanobeDB có anilist_id = 85737 và 1 child_series side story có anilist_id = 99900.
	rdbNovel, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero (RanobeDB)",
		RawJSON:    `{"id":3343,"title":"Re:Zero","anilist_id":85737,"child_series":[{"id":4628,"relation_type":"side story","anilist_id":99900}]}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Anime & Manga từ AniList có relation SOURCE trỏ về novel #85737.
	aniAnime, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "21355",
		Title:      "Re:Zero Anime",
		Relations: []SourceRelationInput{
			{Source: "anilist", TargetSourceType: "novel", TargetSourceID: "85737", Relation: "SOURCE"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	aniManga, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "85738",
		Title:      "Re:Zero Manga",
		Relations: []SourceRelationInput{
			{Source: "anilist", TargetSourceType: "novel", TargetSourceID: "85737", Relation: "SOURCE"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 3. Spin-off Novel từ AniList (#99900) khớp child_series trong raw_json của RanobeDB.
	aniSideNovel, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "99900",
		Title:      "Re:Zero Ex (AniList)",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Chiều RanobeDB Novel -> gợi ý cả Anime (Chuyển thể), Manga (Chuyển thể) và Side Novel (Ngoại truyện).
	rdbDetail, err := store.GetWorkDetail(rdbNovel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	rdbSuggestMap := map[string]string{}
	for _, sg := range rdbDetail.SeriesSuggestions {
		rdbSuggestMap[sg.TargetWork.UUID] = sg.RelationLabel
	}
	if len(rdbSuggestMap) != 3 ||
		rdbSuggestMap[aniAnime.UUID] != "Chuyển thể" ||
		rdbSuggestMap[aniManga.UUID] != "Chuyển thể" ||
		rdbSuggestMap[aniSideNovel.UUID] != "Ngoại truyện" {
		t.Fatalf("unexpected RanobeDB cross-source suggestions: %+v", rdbSuggestMap)
	}

	// Chiều AniList Anime -> gợi ý RanobeDB Novel với nhãn "Nguyên tác".
	animeDetail, err := store.GetWorkDetail(aniAnime.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(animeDetail.SeriesSuggestions) != 1 ||
		animeDetail.SeriesSuggestions[0].TargetWork.UUID != rdbNovel.UUID ||
		animeDetail.SeriesSuggestions[0].RelationLabel != "Nguyên tác" {
		t.Fatalf("expected AniList Anime to suggest RanobeDB Novel as Nguyên tác, got %+v", animeDetail.SeriesSuggestions)
	}

	// Chiều AniList Side Novel -> gợi ý ngược lại RanobeDB Novel với nhãn "Bản gốc".
	sideDetail, err := store.GetWorkDetail(aniSideNovel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sideDetail.SeriesSuggestions) != 1 ||
		sideDetail.SeriesSuggestions[0].TargetWork.UUID != rdbNovel.UUID ||
		sideDetail.SeriesSuggestions[0].RelationLabel != "Bản gốc" {
		t.Fatalf("expected AniList Side Novel to suggest RanobeDB Novel as Bản gốc, got %+v", sideDetail.SeriesSuggestions)
	}

	// Nối Anime với RanobeDB Novel -> cả 2 vào chung Series và không còn gợi ý cho nhau nữa.
	ser, err := store.AcceptSeriesSuggestion(aniAnime.UUID, rdbNovel.UUID, "Nguyên tác")
	if err != nil {
		t.Fatalf("AcceptSeriesSuggestion cross-source failed: %v", err)
	}
	roles := map[string]string{}
	for _, m := range ser.Members {
		roles[m.Work.UUID] = m.Role
	}
	if roles[aniAnime.UUID] != "Chuyển thể" || roles[rdbNovel.UUID] != "Nguyên tác" {
		t.Fatalf("unexpected roles after cross-source accept: %+v", roles)
	}
	afterAnime, err := store.GetWorkDetail(aniAnime.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterAnime.SeriesSuggestions) != 0 {
		t.Fatalf("expected 0 remaining suggestions for anime after linking, got %+v", afterAnime.SeriesSuggestions)
	}
}

func TestAcceptSeriesSuggestionSymmetricRolesAndNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	makeWork := func(cat, title string) WorkDetail {
		w, err := store.CreateManualWork(CreateManualWorkInput{Category: cat, Status: "active", Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}

	roleMap := func(ser SeriesDetail) map[string]string {
		m := map[string]string{}
		for _, mem := range ser.Members {
			m[mem.Work.UUID] = mem.Role
		}
		return m
	}

	// 1. Tạo mới Series: Phần tiếp theo -> bộ đang xem được tự điền "Phần trước".
	s1 := makeWork("anime", "Season 1")
	s2 := makeWork("anime", "Season 2")
	serSeq, err := store.AcceptSeriesSuggestion(s1.UUID, s2.UUID, "Phần tiếp theo")
	if err != nil {
		t.Fatal(err)
	}
	if r := roleMap(serSeq); r[s1.UUID] != "Phần trước" || r[s2.UUID] != "Phần tiếp theo" {
		t.Fatalf("expected Phần trước / Phần tiếp theo, got %+v", r)
	}

	// 2. Tạo mới Series: Ngoại truyện -> bộ đang xem được tự điền "Bản gốc".
	mainW := makeWork("novel", "Main Story")
	spinW := makeWork("novel", "Spin-off")
	serSpin, err := store.AcceptSeriesSuggestion(mainW.UUID, spinW.UUID, "Ngoại truyện")
	if err != nil {
		t.Fatal(err)
	}
	if r := roleMap(serSpin); r[mainW.UUID] != "Bản gốc" || r[spinW.UUID] != "Ngoại truyện" {
		t.Fatalf("expected Bản gốc / Ngoại truyện, got %+v", r)
	}

	// 3. Tạo mới Series: đích chỉ là "Chuyển thể" -> KHÔNG suy ngược thành "Nguyên tác", để trống vai trò bộ đang xem.
	mangaW := makeWork("manga", "Manga Adapt")
	animeW := makeWork("anime", "Anime Adapt")
	serAdapt, err := store.AcceptSeriesSuggestion(mangaW.UUID, animeW.UUID, "Chuyển thể")
	if err != nil {
		t.Fatal(err)
	}
	if r := roleMap(serAdapt); r[mangaW.UUID] != "" || r[animeW.UUID] != "Chuyển thể" {
		t.Fatalf("expected empty role for mangaW and Chuyển thể for animeW, got %+v", r)
	}

	// 4. Case 1: bộ đang xem ĐÃ có Series & vai trò sẵn ("Mùa 1") -> không ghi đè vai trò cũ khi nối thêm "Phần tiếp theo".
	existingA := makeWork("anime", "Part 1")
	existingB := makeWork("anime", "Part 2")
	serKeep, err := store.CreateSeries("Keep Role Series")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(serKeep.UUID, existingA.UUID, "Mùa 1"); err != nil {
		t.Fatal(err)
	}
	serKeepAfter, err := store.AcceptSeriesSuggestion(existingA.UUID, existingB.UUID, "Phần tiếp theo")
	if err != nil {
		t.Fatal(err)
	}
	if r := roleMap(serKeepAfter); r[existingA.UUID] != "Mùa 1" || r[existingB.UUID] != "Phần tiếp theo" {
		t.Fatalf("must not overwrite existing role 'Mùa 1', got %+v", r)
	}

	// 5. Case 2: đích ĐÃ có Series (với vai trò rỗng) -> bộ đang xem được điền "Chuyển thể", đích được bổ sung "Nguyên tác".
	lnTarget := makeWork("novel", "Origin LN")
	animeJoin := makeWork("anime", "Joined Anime")
	serTarget, err := store.CreateSeries("Origin Series")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkToSeries(serTarget.UUID, lnTarget.UUID, ""); err != nil {
		t.Fatal(err)
	}
	serTargetAfter, err := store.AcceptSeriesSuggestion(animeJoin.UUID, lnTarget.UUID, "Nguyên tác")
	if err != nil {
		t.Fatal(err)
	}
	if r := roleMap(serTargetAfter); r[animeJoin.UUID] != "Chuyển thể" || r[lnTarget.UUID] != "Nguyên tác" {
		t.Fatalf("expected Chuyển thể / Nguyên tác when joining target series, got %+v", r)
	}
}
