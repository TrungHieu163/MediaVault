package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/sources"
)

func TestRanobeDB_AniListDuplicateWarningAndAttachPromoteToTop(t *testing.T) {
	var mu sync.Mutex
	var queriesReceived []string

	rdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/series":
			q := r.URL.Query().Get("q")
			mu.Lock()
			queriesReceived = append(queriesReceived, q)
			mu.Unlock()
			// Trả về 2 kết quả: kết quả sai (9001) đứng trước, kết quả khớp anilist_id=85737 (3343) đứng thứ 2!
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": []map[string]any{
					{
						"id":          9001,
						"title":       "Re:ZERO EX",
						"romaji_orig": "Re:Zero EX",
						"c_num_books": 5,
					},
					{
						"id":          3343,
						"title":       "Re:ZERO -Starting Life in Another World-",
						"title_orig":  "Re:ゼロから始める異世界生活",
						"romaji_orig": "Re:Zero kara Hajimeru Isekai Seikatsu",
						"c_num_books": 3,
					},
				},
			})
		case "/series/9001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":          9001,
					"title":       "Re:ZERO EX",
					"romaji_orig": "Re:Zero EX",
					"anilist_id":  99999,
					"books":       []map[string]any{},
				},
			})
		case "/series/3343":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":          3343,
					"title":       "Re:ZERO -Starting Life in Another World-",
					"title_orig":  "Re:ゼロから始める異世界生活",
					"romaji_orig": "Re:Zero kara Hajimeru Isekai Seikatsu",
					"anilist_id":  85737,
					"books": []map[string]any{
						{"id": 12040, "title": "Re:ZERO Vol 1", "sort_order": 1, "book_type": "main", "c_release_date": 20140124},
						{"id": 12041, "title": "Re:ZERO Vol 2", "sort_order": 2, "book_type": "main", "c_release_date": 20140225},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer rdbSrv.Close()

	app := newBatchTestApp(t, "")
	app.ranobedb = &sources.RanobeDBAdapter{
		BaseURL:     rdbSrv.URL,
		SiteBaseURL: "https://ranobedb.org",
		Client:      rdbSrv.Client(),
		MinInterval: 0,
		Now:         func() time.Time { return time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC) },
	}

	// Seed 1 bộ Novel từ AniList với anilist_id = 85737, có đủ tên Romaji / Nhật / Anh và đã tick Vol 1 & Vol 5.
	total5 := 5
	seeded, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "85737",
		Title:      "Completely Different Local Title",
		Total:      &total5,
		Unit:       "volume",
		Aliases:    []string{"Re:ゼロから始める異世界生活", "Re:ZERO -Starting Life in Another World-"},
	})
	if err != nil {
		t.Fatalf("seed anilist novel: %v", err)
	}
	if _, err := app.store.ToggleWorkPart(seeded.UUID, seeded.Parts[0].UUID, true); err != nil {
		t.Fatalf("tick Vol 1: %v", err)
	}
	if _, err := app.store.ToggleWorkPart(seeded.UUID, seeded.Parts[4].UUID, true); err != nil {
		t.Fatalf("tick Vol 5: %v", err)
	}

	// 1. Yêu cầu 4 (Cảnh báo trùng qua anilist_id khi tìm RanobeDB): dù tên khác nhau hoàn toàn, #3343 vẫn bị gắn DuplicateSource="anilist".
	searchItems, err := app.SearchSource("novel", "Re:Zero", "ranobedb")
	if err != nil {
		t.Fatalf("SearchSource ranobedb: %v", err)
	}
	var found3343 *sources.SearchItem
	for i := range searchItems {
		if searchItems[i].SourceID == "3343" {
			found3343 = &searchItems[i]
		}
	}
	if found3343 == nil {
		t.Fatalf("expected series #3343 in results")
	}
	if found3343.DuplicateSource != "anilist" || found3343.DuplicateOf != "Completely Different Local Title" {
		t.Errorf("expected AniList duplicate warning via anilist_id, got %+v", *found3343)
	}

	// 2. Yêu cầu 4 + tự tìm nhiều ngôn ngữ khi Đổi nguồn:
	// - Tự tìm theo Nhật + Romaji/Anh có sẵn.
	// - Đẩy đúng #3343 (khớp anilist_id=85737) lên vị trí #0 với MatchedAniList=true!
	mu.Lock()
	queriesReceived = nil
	mu.Unlock()

	attachItems, err := app.SearchSourceForAttach(seeded.UUID, "ranobedb", "")
	if err != nil {
		t.Fatalf("SearchSourceForAttach: %v", err)
	}
	if len(attachItems) < 2 {
		t.Fatalf("expected >= 2 attach candidates, got %d", len(attachItems))
	}
	if attachItems[0].SourceID != "3343" || !attachItems[0].MatchedAniList {
		t.Errorf("expected #3343 promoted to index 0 with MatchedAniList=true, got %+v", attachItems[0])
	}
	mu.Lock()
	gotQueries := append([]string(nil), queriesReceived...)
	mu.Unlock()
	if len(gotQueries) < 2 {
		t.Errorf("expected auto-search to query multiple language titles (JP/Romaji/EN), got %v", gotQueries)
	}

	// 3. PreviewAttachSource phải báo khớp 1 Vol (Vol 1) và 1 Vol không khớp (Vol 5) để hỏi người dùng!
	pv, err := app.PreviewAttachSource(seeded.UUID, "ranobedb", "3343")
	if err != nil {
		t.Fatalf("PreviewAttachSource: %v", err)
	}
	if pv.MatchedDoneVols != 1 {
		t.Errorf("MatchedDoneVols = %d, want 1", pv.MatchedDoneVols)
	}
	if len(pv.UnmatchedDoneParts) != 1 || pv.UnmatchedDoneParts[0].Label != "Vol 5" {
		t.Errorf("UnmatchedDoneParts = %+v, want [Vol 5]", pv.UnmatchedDoneParts)
	}
}
