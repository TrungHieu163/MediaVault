package sources

import "testing"

func fuzzyDate(y, m, d int) aniListFuzzyDate {
	var out aniListFuzzyDate
	if y > 0 {
		out.Year = &y
	}
	if m > 0 {
		out.Month = &m
	}
	if d > 0 {
		out.Day = &d
	}
	return out
}

func TestResolveAniListAdaptationRoles_AllCases(t *testing.T) {
	t.Run("LIGHT_NOVEL_NOVEL_WEB_NOVEL_MANGA_ANIME_with_ORIGINAL_target", func(t *testing.T) {
		cases := []struct {
			name      string
			curSource string
			targetCat string
			targetSrc string
		}{
			{"Anime from LIGHT_NOVEL -> Novel ORIGINAL", "LIGHT_NOVEL", "novel", "ORIGINAL"},
			{"Anime from NOVEL -> Novel ORIGINAL", "NOVEL", "novel", "ORIGINAL"},
			{"Anime from WEB_NOVEL -> Novel ORIGINAL", "WEB_NOVEL", "novel", "ORIGINAL"},
			{"Anime from LIGHT_NOVEL -> Novel WEB_NOVEL", "LIGHT_NOVEL", "novel", "WEB_NOVEL"},
			{"Anime from MANGA -> Manga ORIGINAL", "MANGA", "manga", "ORIGINAL"},
			{"Novel from ANIME -> Anime ORIGINAL", "ANIME", "anime", "ORIGINAL"},
		}
		for _, tc := range cases {
			got := resolveAniListAdaptationRoles(tc.curSource, []aniListAdaptationCandidate{
				{index: 0, targetCategory: tc.targetCat, targetSource: tc.targetSrc, startDate: fuzzyDate(2019, 6, 15)},
			})
			if got[0] != "SOURCE" {
				t.Errorf("%s: got %q, want SOURCE", tc.name, got[0])
			}
		}
	})

	t.Run("Prioritize_source_over_release_date_Kimi_no_Na_wa", func(t *testing.T) {
		// Kimi no Na wa.: Novel (2016-06-18) ra trước phim (2016-08-26), nhưng Anime mới là ORIGINAL.
		// 1. Từ phía Anime (ORIGINAL) nhìn sang Novel (ANIME) -> phải giữ Chuyển thể (không có SOURCE).
		fromAnime := resolveAniListAdaptationRoles("ORIGINAL", []aniListAdaptationCandidate{
			{index: 0, targetCategory: "novel", targetSource: "ANIME", startDate: fuzzyDate(2016, 6, 18)},
		})
		if len(fromAnime) != 0 {
			t.Fatalf("Original anime -> earlier novel must stay ADAPTATION, got %+v", fromAnime)
		}

		// 2. Từ phía Novel (ANIME, 2016-06-18) nhìn sang Anime (ORIGINAL, 2016-08-26) -> Anime là Nguyên tác.
		fromNovel := resolveAniListAdaptationRoles("ANIME", []aniListAdaptationCandidate{
			{index: 0, targetCategory: "anime", targetSource: "ORIGINAL", startDate: fuzzyDate(2016, 8, 26)},
		})
		if fromNovel[0] != "SOURCE" {
			t.Fatalf("Novel (source=ANIME) -> later Original Anime must be SOURCE, got %+v", fromNovel)
		}
	})

	t.Run("Multiple_matching_candidates_only_earliest_is_SOURCE", func(t *testing.T) {
		got := resolveAniListAdaptationRoles("MANGA", []aniListAdaptationCandidate{
			{index: 0, targetCategory: "manga", targetSource: "ORIGINAL", startDate: fuzzyDate(2020, 5, 1)},
			{index: 1, targetCategory: "manga", targetSource: "ORIGINAL", startDate: fuzzyDate(2018, 3, 10)},
			{index: 2, targetCategory: "manga", targetSource: "ORIGINAL", startDate: fuzzyDate(2018, 9, 20)},
		})
		if len(got) != 1 || got[1] != "SOURCE" {
			t.Fatalf("expected only earliest index=1 (2018-03-10) to be SOURCE, got %+v", got)
		}
	})

	t.Run("Multiple_matching_candidates_missing_or_tied_date_stays_ADAPTATION", func(t *testing.T) {
		// Thiếu ngày ở 1 trong các ứng viên khớp -> không đủ dữ liệu phân xử -> Chuyển thể hết.
		missingDate := resolveAniListAdaptationRoles("LIGHT_NOVEL", []aniListAdaptationCandidate{
			{index: 0, targetCategory: "novel", targetSource: "ORIGINAL", startDate: fuzzyDate(2019, 1, 1)},
			{index: 1, targetCategory: "novel", targetSource: "ORIGINAL", startDate: aniListFuzzyDate{}},
		})
		if len(missingDate) != 0 {
			t.Fatalf("missing date among multiple candidates must stay ADAPTATION, got %+v", missingDate)
		}

		// Trùng ngày phát hành -> không phân định được -> Chuyển thể hết.
		tiedDate := resolveAniListAdaptationRoles("MANGA", []aniListAdaptationCandidate{
			{index: 0, targetCategory: "manga", targetSource: "ORIGINAL", startDate: fuzzyDate(2019, 4, 1)},
			{index: 1, targetCategory: "manga", targetSource: "ORIGINAL", startDate: fuzzyDate(2019, 4, 1)},
		})
		if len(tiedDate) != 0 {
			t.Fatalf("tied earliest dates must stay ADAPTATION, got %+v", tiedDate)
		}
	})

	t.Run("Missing_source_or_contradiction_stays_ADAPTATION", func(t *testing.T) {
		cases := []struct {
			name      string
			curSource string
			targetCat string
			targetSrc string
		}{
			{"Missing curSource", "", "novel", "ORIGINAL"},
			{"Missing targetSource", "LIGHT_NOVEL", "novel", ""},
			{"Contradiction: Anime says LIGHT_NOVEL, Novel says ANIME", "LIGHT_NOVEL", "novel", "ANIME"},
			{"Contradiction: Anime says MANGA, target is Novel ORIGINAL", "MANGA", "novel", "ORIGINAL"},
			{"Both adaptations of LIGHT_NOVEL (Anime -> Manga)", "LIGHT_NOVEL", "manga", "LIGHT_NOVEL"},
			{"Uncertain curSource OTHER -> Anime ORIGINAL", "OTHER", "anime", "ORIGINAL"},
			{"Both ORIGINAL", "ORIGINAL", "manga", "ORIGINAL"},
		}
		for _, tc := range cases {
			got := resolveAniListAdaptationRoles(tc.curSource, []aniListAdaptationCandidate{
				{index: 0, targetCategory: tc.targetCat, targetSource: tc.targetSrc, startDate: fuzzyDate(2019, 1, 1)},
			})
			if len(got) != 0 {
				t.Errorf("%s: expected empty (ADAPTATION), got %+v", tc.name, got)
			}
		}
	})
}
