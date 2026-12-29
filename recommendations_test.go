package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/paths"
	"mediavault/internal/sources"
)

func newRecTestApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	app := NewApp(paths.AppPaths{
		BaseDir:    dir,
		DataDir:    dir,
		DBPath:     filepath.Join(dir, "library.db"),
		ConfigPath: filepath.Join(dir, "config.json"),
		CoversDir:  coversDir,
		BackupsDir: filepath.Join(dir, "backups"),
	}, store, "test", db.LatestSchemaVersion)
	return app, coversDir
}

func TestGetWorkRecommendations_AniListRelatedFilterPaginationAndNoCoversDownloaded(t *testing.T) {
	app, coversDir := newRecTestApp(t)

	// Tạo 2 tác phẩm đã có trong kho:
	// - Manga chính (#100) có tác giả "Author A"
	// - Sequel (#102) đã có trong thư viện -> phải bị lọc khỏi Liên quan
	// - Manga khác cùng tác giả (#201) đã có trong thư viện -> phải bị lọc khỏi Cùng tác giả
	mainWork, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "100",
		Title:      "Main Manga",
		Creators:   []string{"Author A"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "manga",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "102",
		Title:      "Already Owned Sequel",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "manga",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "201",
		Title:      "Already Owned Author Work",
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(body.Query, "relations") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Media": map[string]any{
						"id": 100,
						"relations": map[string]any{
							"edges": []map[string]any{
								{
									"relationType": "ADAPTATION",
									"node": map[string]any{
										"id":         101,
										"type":       "ANIME",
										"format":     "TV",
										"status":     "FINISHED",
										"siteUrl":    "https://anilist.co/anime/101",
										"title":      map[string]any{"romaji": "Main Anime"},
										"startDate":  map[string]any{"year": 2024},
										"coverImage": map[string]any{"large": "https://cdn.example/101.jpg"},
									},
								},
								{
									"relationType": "SEQUEL",
									"node": map[string]any{
										"id":     102, // đã có trong thư viện -> phải loại
										"type":   "MANGA",
										"format": "MANGA",
										"title":  map[string]any{"romaji": "Already Owned Sequel"},
									},
								},
								{
									"relationType": "SPIN_OFF",
									"node": map[string]any{
										"id":         103,
										"type":       "MANGA",
										"format":     "NOVEL",
										"status":     "RELEASING",
										"siteUrl":    "https://anilist.co/manga/103",
										"title":      map[string]any{"romaji": "Spin-off Novel"},
										"startDate":  map[string]any{"year": 2025},
										"coverImage": map[string]any{"large": "https://cdn.example/103.jpg"},
									},
								},
								{
									"relationType": "CHARACTER",
									"node": map[string]any{
										"id":     104, // CHARACTER -> phải loại
										"type":   "ANIME",
										"format": "MUSIC",
										"title":  map[string]any{"romaji": "Character PV"},
									},
								},
								{
									"relationType": "OTHER",
									"node": map[string]any{
										"id":     105, // OTHER -> phải loại
										"type":   "ANIME",
										"format": "SPECIAL",
										"title":  map[string]any{"romaji": "Other CM"},
									},
								},
							},
						},
					},
				},
			})
			return
		}

		// Staff newest query (page 1 & page 2)
		page := int(body.Variables["page"].(float64))
		nodes := []map[string]any{}
		hasNext := false
		if page == 1 {
			hasNext = true
			// Gồm: #103 (trùng với Liên quan -> phải loại), #201 (đã có trong kho -> phải loại),
			// và 14 bộ mới (ID 202..215, năm 2026 giảm dần).
			nodes = append(nodes,
				map[string]any{
					"id": 103, "type": "MANGA", "format": "NOVEL", "status": "RELEASING",
					"title": map[string]any{"romaji": "Spin-off Novel"}, "startDate": map[string]any{"year": 2025},
				},
				map[string]any{
					"id": 201, "type": "MANGA", "format": "MANGA", "status": "FINISHED",
					"title": map[string]any{"romaji": "Already Owned Author Work"}, "startDate": map[string]any{"year": 2025},
				},
			)
			for i := 0; i < 14; i++ {
				id := 202 + i
				nodes = append(nodes, map[string]any{
					"id":         id,
					"type":       "MANGA",
					"format":     "MANGA",
					"status":     "RELEASING",
					"title":      map[string]any{"romaji": fmt.Sprintf("Author Work %d", id)},
					"startDate":  map[string]any{"year": 2026 - i},
					"coverImage": map[string]any{"large": fmt.Sprintf("https://cdn.example/%d.jpg", id)},
				})
			}
		} else if page == 2 {
			hasNext = false
			for i := 0; i < 3; i++ {
				id := 300 + i
				nodes = append(nodes, map[string]any{
					"id":         id,
					"type":       "MANGA",
					"format":     "MANGA",
					"status":     "FINISHED",
					"title":      map[string]any{"romaji": fmt.Sprintf("Older Work %d", id)},
					"startDate":  map[string]any{"year": 2010 - i},
					"coverImage": map[string]any{"large": fmt.Sprintf("https://cdn.example/%d.jpg", id)},
				})
			}
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Page": map[string]any{
					"staff": []map[string]any{
						{
							"id":   900,
							"name": map[string]any{"full": "Author A"},
							"staffMedia": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": hasNext},
								"nodes":    nodes,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	res, err := app.GetWorkRecommendations(mainWork.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations failed: %v", err)
	}
	if res.Notice != "" {
		t.Fatalf("unexpected notice: %q", res.Notice)
	}

	// Nhóm Liên quan chỉ gồm #101 (ADAPTATION) và #103 (SPIN_OFF), bỏ #102 (đã có), #104 (CHARACTER), #105 (OTHER).
	if len(res.Related) != 2 {
		t.Fatalf("Related count = %d, want 2 (%+v)", len(res.Related), res.Related)
	}
	if res.Related[0].SourceID != "101" || res.Related[0].RelationLabel != "Chuyển thể" || res.Related[0].ReleaseStatus != "finished" {
		t.Fatalf("unexpected Related[0]: %+v", res.Related[0])
	}
	if res.Related[1].SourceID != "103" || res.Related[1].Category != "novel" || res.Related[1].RelationLabel != "Ngoại truyện" {
		t.Fatalf("unexpected Related[1]: %+v", res.Related[1])
	}

	// Nhóm Cùng tác giả: đúng 12 bộ, mới nhất trước, không lặp #103, không có #201, có HasMore = true.
	if len(res.CreatorWorks) != 12 {
		t.Fatalf("CreatorWorks batch 1 count = %d, want 12", len(res.CreatorWorks))
	}
	if !res.CreatorHasMore {
		t.Fatalf("expected CreatorHasMore = true")
	}
	for i, it := range res.CreatorWorks {
		if it.SourceID == "103" || it.SourceID == "201" {
			t.Fatalf("CreatorWorks must not contain related/owned item %s", it.SourceID)
		}
		if i > 0 && res.CreatorWorks[i-1].Year != nil && it.Year != nil && *res.CreatorWorks[i-1].Year < *it.Year {
			t.Fatalf("CreatorWorks not sorted newest first at index %d", i)
		}
	}

	// Không tải bất kỳ file ảnh nào vào data/covers/ khi chưa thêm!
	entries, err := os.ReadDir(coversDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("recommendations must not download covers into data/covers/, found %d files", len(entries))
	}

	// Bấm "Xem thêm" -> lấy 2 bộ còn lại từ buffer + 3 bộ từ trang 2 = 5 bộ, HasMore = false.
	more, err := app.LoadMoreCreatorRecommendations(mainWork.UUID)
	if err != nil {
		t.Fatalf("LoadMoreCreatorRecommendations failed: %v", err)
	}
	if len(more.Items) != 5 {
		t.Fatalf("LoadMore count = %d, want 5", len(more.Items))
	}
	if more.HasMore {
		t.Fatalf("expected HasMore = false after last page")
	}
}

func TestGetWorkRecommendations_RanobeDBCrossAniListFilter(t *testing.T) {
	app, _ := newRecTestApp(t)

	// Đã có sẵn 1 Novel từ AniList (#85737) trong thư viện.
	if _, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "85737",
		Title:      "Re:Zero (AniList)",
	}); err != nil {
		t.Fatal(err)
	}

	// Bộ đang xem từ RanobeDB (#3343).
	novel, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Current LN",
		Creators:   []string{"Author X"},
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/series/3343":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":    3343,
					"title": "Current LN",
					"child_series": []map[string]any{
						{"id": 9001, "title": "Already On AniList", "relation_type": "side story", "anilist_id": 85737},
						{"id": 9002, "title": "New Spin-off", "relation_type": "spin-off", "publication_status": "ongoing", "c_start_date": 20240501},
					},
				},
			})
		case "/staff":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"staff": []map[string]any{{"id": 55, "name": "Author X", "romaji": "Author X"}},
			})
		case "/series":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": []map[string]any{
					{"id": 9002, "title": "New Spin-off", "c_start_date": 20240501}, // trùng Liên quan -> loại
					{"id": 9003, "title": "Another Novel", "publication_status": "completed", "c_start_date": 20230101},
				},
				"totalPages":  1,
				"currentPage": 1,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	app.ranobedb = &sources.RanobeDBAdapter{
		BaseURL:      srv.URL,
		SiteBaseURL:  "https://ranobedb.org",
		ImageBaseURL: "https://images.ranobedb.org",
		Client:       srv.Client(),
		MinInterval:  0,
		Now:          func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) },
	}

	res, err := app.GetWorkRecommendations(novel.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations RanobeDB failed: %v", err)
	}
	if len(res.Related) != 1 || res.Related[0].SourceID != "9002" || res.Related[0].ReleaseStatus != "releasing" {
		t.Fatalf("expected only #9002 in Related, got %+v", res.Related)
	}
	if len(res.CreatorWorks) != 1 || res.CreatorWorks[0].SourceID != "9003" || res.CreatorWorks[0].ReleaseStatus != "finished" {
		t.Fatalf("expected only #9003 in CreatorWorks, got %+v", res.CreatorWorks)
	}
}

func TestGetWorkRecommendations_RAWGAndGentleErrors(t *testing.T) {
	app, _ := newRecTestApp(t)

	// 1. Tác phẩm nhập tay không có nguồn và không có tác giả -> báo nhẹ.
	manual, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "anime",
		Status:   "planned",
		Title:    "Manual Only",
	})
	if err != nil {
		t.Fatal(err)
	}
	mRes, err := app.GetWorkRecommendations(manual.UUID)
	if err != nil {
		t.Fatalf("unexpected error for manual work: %v", err)
	}
	if mRes.Notice == "" {
		t.Fatalf("expected gentle notice for manual work without source/creator")
	}

	// 2. Game chưa có RAWG API key -> báo nhẹ, không lỗi cứng.
	game, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "game",
		Status:     "active",
		Source:     "rawg",
		SourceType: "game",
		SourceID:   "3328",
		Title:      "The Witcher 3",
		Creators:   []string{"CD PROJEKT RED"},
	})
	if err != nil {
		t.Fatal(err)
	}
	noKeyRes, err := app.GetWorkRecommendations(game.UUID)
	if err != nil {
		t.Fatalf("unexpected error for missing RAWG key: %v", err)
	}
	if !strings.Contains(strings.ToLower(noKeyRes.Notice), "rawg api key") {
		t.Fatalf("expected gentle RAWG key notice, got %q", noKeyRes.Notice)
	}

	// 3. Game với mock RAWG -> lấy Cùng series + Cùng hãng phát triển không trùng.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/games/3328/game-series":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 3328, "slug": "w3", "name": "The Witcher 3", "released": "2015-05-18"},
					{"id": 1001, "slug": "w2", "name": "The Witcher 2", "released": "2011-05-17", "background_image": "https://cdn.example/w2.jpg"},
				},
			})
		case "/developers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{"id": 905, "name": "CD PROJEKT RED"}},
			})
		case "/games":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 1001, "slug": "w2", "name": "The Witcher 2", "released": "2011-05-17"}, // trùng Liên quan -> loại
					{"id": 41494, "slug": "cp2077", "name": "Cyberpunk 2077", "released": "2020-12-10", "background_image": "https://cdn.example/cp.jpg"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	app.rawgTestAdapter = &sources.RAWGAdapter{
		BaseURL: srv.URL,
		APIKey:  "test-key",
		Client:  srv.Client(),
	}

	gRes, err := app.GetWorkRecommendations(game.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations RAWG failed: %v", err)
	}
	if len(gRes.Related) != 1 || gRes.Related[0].SourceID != "1001" || gRes.Related[0].RelationLabel != "Cùng series" {
		t.Fatalf("unexpected RAWG Related: %+v", gRes.Related)
	}
	if len(gRes.CreatorWorks) != 1 || gRes.CreatorWorks[0].SourceID != "41494" {
		t.Fatalf("unexpected RAWG CreatorWorks: %+v", gRes.CreatorWorks)
	}
}

func TestGetWorkRecommendations_AniListAdaptationVsSourceDirection(t *testing.T) {
	app, _ := newRecTestApp(t)

	anime, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "143338",
		Title:      "Otonari no Tenshi-sama (Anime)",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":     143338,
					"source": "LIGHT_NOVEL",
					"relations": map[string]any{
						"edges": []map[string]any{
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":        113533,
									"type":      "MANGA",
									"format":    "NOVEL",
									"status":    "RELEASING",
									"source":    "ORIGINAL",
									"title":     map[string]any{"romaji": "Otonari no Tenshi-sama (Novel)"},
									"startDate": map[string]any{"year": 2019},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	res, err := app.GetWorkRecommendations(anime.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations failed: %v", err)
	}
	if len(res.Related) != 1 {
		t.Fatalf("expected 1 related item, got %d", len(res.Related))
	}
	if res.Related[0].RelationCode != "SOURCE" || res.Related[0].RelationLabel != "Nguyên tác" {
		t.Fatalf("Anime (source=LIGHT_NOVEL) -> Novel must be 'Nguyên tác' (SOURCE), got %+v", res.Related[0])
	}

	// Trường hợp Anime gốc (vd phim Shinkai Makoto: source=ORIGINAL) -> Novel/Manga phải là "Chuyển thể" (ADAPTATION),
	// còn chiều ngược lại (Novel/Manga source=OTHER -> Anime source=ORIGINAL) phải là "Nguyên tác" (SOURCE).
	origAnime, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "21519",
		Title:      "Kimi no Na wa. (Anime)",
	})
	if err != nil {
		t.Fatal(err)
	}
	mangaAdapt, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "manga",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "97337",
		Title:      "Kimi no Na wa. (Manga)",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := int(body.Variables["id"].(float64))
		w.Header().Set("Content-Type", "application/json")
		if id == 21519 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Media": map[string]any{
						"id":     21519,
						"source": "ORIGINAL",
						"relations": map[string]any{
							"edges": []map[string]any{
								{
									"relationType": "ADAPTATION",
									"node": map[string]any{
										"id":     97338,
										"type":   "MANGA",
										"format": "NOVEL",
										"source": "OTHER",
										"title":  map[string]any{"romaji": "Kimi no Na wa. (Novel)"},
									},
								},
							},
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":     97337,
					"source": "ANIME",
					"relations": map[string]any{
						"edges": []map[string]any{
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":     21520,
									"type":   "ANIME",
									"format": "MOVIE",
									"source": "ORIGINAL",
									"title":  map[string]any{"romaji": "Original Anime Movie"},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv2.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv2.URL, Client: srv2.Client()}

	resOrig, err := app.GetWorkRecommendations(origAnime.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(resOrig.Related) != 1 || resOrig.Related[0].RelationLabel != "Chuyển thể" {
		t.Fatalf("Original Anime -> Novel must be 'Chuyển thể', got %+v", resOrig.Related)
	}

	resBack, err := app.GetWorkRecommendations(mangaAdapt.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(resBack.Related) != 1 || resBack.Related[0].RelationLabel != "Nguyên tác" {
		t.Fatalf("Manga adaptation -> Original Anime must be 'Nguyên tác', got %+v", resBack.Related)
	}
}

func TestGetWorkRecommendations_RanobeDBMergesAniListAndFallsBackOnAniListError(t *testing.T) {
	app, _ := newRecTestApp(t)

	// Đã có sẵn Anime #21355 trong kho -> phải bị lọc khỏi phần gộp AniList.
	if _, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "21355",
		Title:      "Re:Zero S1 (Already Owned)",
	}); err != nil {
		t.Fatal(err)
	}

	novel, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero LN",
		Creators:   []string{"Tappei Nagatsuki"},
	})
	if err != nil {
		t.Fatal(err)
	}

	rdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/series/3343":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":         3343,
					"title":      "Re:Zero LN",
					"anilist_id": 85737,
					"child_series": []map[string]any{
						{"id": 4628, "title": "Re:ZERO Ex", "relation_type": "spin-off"},
					},
				},
			})
		case "/staff":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"staff": []map[string]any{{"id": 1, "name": "Tappei Nagatsuki", "romaji": "Tappei Nagatsuki"}},
			})
		case "/series":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": []map[string]any{
					{"id": 5001, "title": "Other LN by Author", "c_start_date": 20230101},
				},
				"totalPages":  1,
				"currentPage": 1,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer rdbSrv.Close()

	app.ranobedb = &sources.RanobeDBAdapter{
		BaseURL:      rdbSrv.URL,
		SiteBaseURL:  "https://ranobedb.org",
		ImageBaseURL: "https://images.ranobedb.org",
		Client:       rdbSrv.Client(),
		MinInterval:  0,
		Now:          func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) },
	}

	// 1. AniList hoạt động bình thường: gộp thêm Anime S2 (#108632) + Manga (#85738),
	// bỏ Anime S1 (#21355 đã có trong kho) và bỏ Novel AniList (#99999 để không trùng RanobeDB).
	aniOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":     85737,
					"source": "ORIGINAL",
					"relations": map[string]any{
						"edges": []map[string]any{
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":     21355, // đã có trong kho -> phải bỏ
									"type":   "ANIME",
									"format": "TV",
									"source": "LIGHT_NOVEL",
									"title":  map[string]any{"romaji": "Re:Zero S1"},
								},
							},
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":        108632,
									"type":      "ANIME",
									"format":    "TV",
									"status":    "FINISHED",
									"source":    "LIGHT_NOVEL",
									"title":     map[string]any{"romaji": "Re:Zero S2"},
									"startDate": map[string]any{"year": 2020},
								},
							},
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":        85738,
									"type":      "MANGA",
									"format":    "MANGA",
									"status":    "RELEASING",
									"source":    "LIGHT_NOVEL",
									"title":     map[string]any{"romaji": "Re:Zero Manga"},
									"startDate": map[string]any{"year": 2014},
								},
							},
							{
								"relationType": "SIDE_STORY",
								"node": map[string]any{
									"id":     99999, // Novel trên AniList -> bỏ để không trùng với RanobeDB
									"type":   "MANGA",
									"format": "NOVEL",
									"title":  map[string]any{"romaji": "Re:ZERO Ex (AniList)"},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer aniOK.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: aniOK.URL, Client: aniOK.Client()}

	res, err := app.GetWorkRecommendations(novel.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations failed: %v", err)
	}
	if res.Notice != "" {
		t.Fatalf("unexpected notice: %q", res.Notice)
	}
	if len(res.Related) != 3 {
		t.Fatalf("expected 3 related items (1 RanobeDB + 1 Anime + 1 Manga), got %d: %+v", len(res.Related), res.Related)
	}
	if res.Related[0].Source != "ranobedb" || res.Related[0].SourceID != "4628" {
		t.Fatalf("Related[0] = %+v, want RanobeDB #4628", res.Related[0])
	}
	if res.Related[1].Source != "anilist" || res.Related[1].Category != "anime" || res.Related[1].SourceID != "108632" || res.Related[1].RelationLabel != "Chuyển thể" {
		t.Fatalf("Related[1] = %+v, want AniList Anime #108632 Chuyển thể", res.Related[1])
	}
	if res.Related[2].Source != "anilist" || res.Related[2].Category != "manga" || res.Related[2].SourceID != "85738" || res.Related[2].RelationLabel != "Chuyển thể" {
		t.Fatalf("Related[2] = %+v, want AniList Manga #85738 Chuyển thể", res.Related[2])
	}

	// 2. AniList trả lỗi HTTP 500 -> vẫn hiện đủ phần RanobeDB (Related + CreatorWorks) và có Notice nhẹ.
	aniFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "anilist down", http.StatusInternalServerError)
	}))
	defer aniFail.Close()
	app.anilist = &sources.AniListAdapter{Endpoint: aniFail.URL, Client: aniFail.Client()}

	resFallback, err := app.GetWorkRecommendations(novel.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations fallback failed: %v", err)
	}
	if len(resFallback.Related) != 1 || resFallback.Related[0].SourceID != "4628" {
		t.Fatalf("expected RanobeDB related #4628 preserved when AniList fails, got %+v", resFallback.Related)
	}
	if len(resFallback.CreatorWorks) != 1 || resFallback.CreatorWorks[0].SourceID != "5001" {
		t.Fatalf("expected RanobeDB creator #5001 preserved when AniList fails, got %+v", resFallback.CreatorWorks)
	}
	if resFallback.Notice == "" {
		t.Fatalf("expected gentle notice when AniList fails")
	}
}

func TestGetWorkRecommendations_AniListHidesNovelOwnedInRanobeDB(t *testing.T) {
	app, _ := newRecTestApp(t)

	// Đã có sẵn Novel từ RanobeDB với anilist_id = 85737 lưu trong raw_json.
	if _, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero (RanobeDB)",
		RawJSON:    `{"id":3343,"title":"Re:Zero","anilist_id":85737}`,
	}); err != nil {
		t.Fatal(err)
	}

	anime, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "21355",
		Title:      "Re:Zero Anime",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":     21355,
					"source": "LIGHT_NOVEL",
					"relations": map[string]any{
						"edges": []map[string]any{
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":     85737, // đã có qua RanobeDB -> phải ẩn!
									"type":   "MANGA",
									"format": "NOVEL",
									"source": "ORIGINAL",
									"title":  map[string]any{"romaji": "Re:Zero LN"},
								},
							},
							{
								"relationType": "SIDE_STORY",
								"node": map[string]any{
									"id":     99999, // chưa có -> vẫn hiện
									"type":   "MANGA",
									"format": "NOVEL",
									"source": "ORIGINAL",
									"title":  map[string]any{"romaji": "Re:Zero Ex LN"},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	res, err := app.GetWorkRecommendations(anime.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations failed: %v", err)
	}
	if len(res.Related) != 1 || res.Related[0].SourceID != "99999" {
		t.Fatalf("expected AniList novel #85737 (owned via RanobeDB) to be hidden, leaving only #99999; got %+v", res.Related)
	}
}

func TestGetWorkRecommendations_PossibleDuplicateByTitleOrAliasSameCategory(t *testing.T) {
	app, _ := newRecTestApp(t)

	// Bộ nhập tay Anime có tên chính tiếng Việt và tên phụ Romaji.
	if _, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "anime",
		Status:   "completed",
		Title:    "Pháp Sư Tiễn Táng",
		Aliases:  []string{"Sousou no Frieren"},
	}); err != nil {
		t.Fatal(err)
	}
	// Bộ nhập tay Manga có tên "Other Title" (khác mục -> không được đánh dấu trùng cho Anime).
	if _, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "planned",
		Title:    "Different Category Work",
	}); err != nil {
		t.Fatal(err)
	}

	manga, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "118586",
		Title:      "Frieren Manga",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":     118586,
					"source": "ORIGINAL",
					"relations": map[string]any{
						"edges": []map[string]any{
							{
								"relationType": "ADAPTATION",
								"node": map[string]any{
									"id":     154587,
									"type":   "ANIME",
									"format": "TV",
									"title":  map[string]any{"romaji": "sousou no frieren"}, // khớp tên phụ (không phân biệt hoa thường)
								},
							},
							{
								"relationType": "SIDE_STORY",
								"node": map[string]any{
									"id":     154588,
									"type":   "ANIME",
									"format": "OVA",
									"title":  map[string]any{"romaji": "phap su tien tang"}, // khớp tên chính (không dấu)
								},
							},
							{
								"relationType": "SPIN_OFF",
								"node": map[string]any{
									"id":     154589,
									"type":   "ANIME",
									"format": "TV",
									"title":  map[string]any{"romaji": "Different Category Work"}, // chỉ có ở Manga, không phải Anime
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	res, err := app.GetWorkRecommendations(manga.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations failed: %v", err)
	}
	if len(res.Related) != 3 {
		t.Fatalf("possible duplicates must NOT be hidden; got %d items: %+v", len(res.Related), res.Related)
	}
	if res.Related[0].PossibleDuplicateOf != "Pháp Sư Tiễn Táng" {
		t.Fatalf("Related[0] should be marked PossibleDuplicateOf='Pháp Sư Tiễn Táng', got %q", res.Related[0].PossibleDuplicateOf)
	}
	if res.Related[1].PossibleDuplicateOf != "Pháp Sư Tiễn Táng" {
		t.Fatalf("Related[1] should be marked PossibleDuplicateOf='Pháp Sư Tiễn Táng', got %q", res.Related[1].PossibleDuplicateOf)
	}
	if res.Related[2].PossibleDuplicateOf != "" {
		t.Fatalf("Related[2] (different category) must not be marked duplicate, got %q", res.Related[2].PossibleDuplicateOf)
	}
}

func TestGetWorkRecommendations_CreatorExactMatchSwappedNameAndNotFound(t *testing.T) {
	app, _ := newRecTestApp(t)

	// 1. Đảo thứ tự họ tên: "Nagatsuki Tappei" phải khớp "Tappei Nagatsuki" (dù đứng thứ 2 sau kết quả khác).
	wSwapped, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "Work With Swapped Author",
		Creators: []string{"Nagatsuki Tappei"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Không có kết quả khớp tên -> không lấy đại kết quả đầu, báo "Không tìm thấy đúng tác giả".
	wMissing, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "Work With Unmatched Author",
		Creators: []string{"Unknown Author XYZ"},
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		q, _ := body.Variables["q"].(string)
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(q, "Nagatsuki") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{
						"staff": []map[string]any{
							{
								"id":   1,
								"name": map[string]any{"full": "Wrong First Result"},
								"staffMedia": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false},
									"nodes": []map[string]any{
										{"id": 111, "type": "MANGA", "format": "MANGA", "title": map[string]any{"romaji": "Wrong Work"}},
									},
								},
							},
							{
								"id":   2,
								"name": map[string]any{"full": "Tappei Nagatsuki"},
								"staffMedia": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false},
									"nodes": []map[string]any{
										{"id": 222, "type": "MANGA", "format": "NOVEL", "title": map[string]any{"romaji": "Right Work"}},
									},
								},
							},
						},
					},
				},
			})
			return
		}

		// Trả về 1 tác giả khác tên hoàn toàn
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Page": map[string]any{
					"staff": []map[string]any{
						{
							"id":   9,
							"name": map[string]any{"full": "Completely Different Person"},
							"staffMedia": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": false},
								"nodes": []map[string]any{
									{"id": 999, "type": "MANGA", "format": "MANGA", "title": map[string]any{"romaji": "Should Not Appear"}},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	resSwapped, err := app.GetWorkRecommendations(wSwapped.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations swapped failed: %v", err)
	}
	if len(resSwapped.CreatorWorks) != 1 || resSwapped.CreatorWorks[0].SourceID != "222" {
		t.Fatalf("swapped name should match 'Tappei Nagatsuki' (#222), got %+v (notice=%q)", resSwapped.CreatorWorks, resSwapped.Notice)
	}

	resMissing, err := app.GetWorkRecommendations(wMissing.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations missing creator failed: %v", err)
	}
	if len(resMissing.CreatorWorks) != 0 {
		t.Fatalf("unmatched creator must NOT fall back to first result, got %+v", resMissing.CreatorWorks)
	}
	if !strings.Contains(resMissing.Notice, "Không tìm thấy đúng tác giả") {
		t.Fatalf("expected notice containing 'Không tìm thấy đúng tác giả', got %q", resMissing.Notice)
	}
}

func TestGetWorkRecommendations_FallbackToNextCoCreator(t *testing.T) {
	app, _ := newRecTestApp(t)

	// Tác phẩm có 2 đồng tác giả (sắp theo bảng chữ cái: "Alpha Missing..." đứng đầu, "Zeta Known..." đứng sau):
	// người đầu tiên không khớp trên AniList, người thứ hai có dữ liệu.
	wCo, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "Co-Authored Manga",
		Creators: []string{"Alpha Missing Co-Author", "Zeta Known Co-Author"},
	})
	if err != nil {
		t.Fatal(err)
	}

	wAllMissing, err := app.store.CreateManualWork(db.CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "All Missing Authors",
		Creators: []string{"Missing A", "Missing B"},
	})
	if err != nil {
		t.Fatal(err)
	}

	var queriedCreators []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		q, _ := body.Variables["q"].(string)
		queriedCreators = append(queriedCreators, q)
		w.Header().Set("Content-Type", "application/json")

		if q == "Zeta Known Co-Author" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{
						"staff": []map[string]any{
							{
								"id":   77,
								"name": map[string]any{"full": "Zeta Known Co-Author"},
								"staffMedia": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false},
									"nodes": []map[string]any{
										{"id": 7701, "type": "MANGA", "format": "MANGA", "status": "FINISHED", "title": map[string]any{"romaji": "Second Author Work"}},
									},
								},
							},
						},
					},
				},
			})
			return
		}

		// Không khớp tác giả
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Page": map[string]any{
					"staff": []map[string]any{},
				},
			},
		})
	}))
	defer srv.Close()

	app.anilist = &sources.AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	res, err := app.GetWorkRecommendations(wCo.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations co-creator fallback failed: %v", err)
	}
	if res.Notice != "" {
		t.Fatalf("expected empty notice when second co-creator succeeds, got %q", res.Notice)
	}
	if res.CreatorName != "Zeta Known Co-Author" {
		t.Fatalf("expected CreatorName='Zeta Known Co-Author', got %q", res.CreatorName)
	}
	if len(res.CreatorWorks) != 1 || res.CreatorWorks[0].SourceID != "7701" {
		t.Fatalf("expected #7701 from second co-creator, got %+v", res.CreatorWorks)
	}
	if len(queriedCreators) != 2 || queriedCreators[0] != "Alpha Missing Co-Author" || queriedCreators[1] != "Zeta Known Co-Author" {
		t.Fatalf("expected both co-creators queried in order, got %v", queriedCreators)
	}

	// Khi tất cả đồng tác giả đều không tìm thấy -> trả Notice nhẹ như cũ.
	resAllMissing, err := app.GetWorkRecommendations(wAllMissing.UUID)
	if err != nil {
		t.Fatalf("GetWorkRecommendations all-missing failed: %v", err)
	}
	if len(resAllMissing.CreatorWorks) != 0 || !strings.Contains(resAllMissing.Notice, "Không tìm thấy đúng tác giả") {
		t.Fatalf("expected ErrCreatorNotFound notice when all co-creators missing, got works=%+v notice=%q", resAllMissing.CreatorWorks, resAllMissing.Notice)
	}
}
