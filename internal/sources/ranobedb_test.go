package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func strPtr(s string) *string { return &s }
func intPtr(v int) *int       { return &v }

func TestRanobeDBAdapter_ContinuousMainNumberingSubLabelsAndTooltips(t *testing.T) {
	// Yêu cầu 1: Đánh số Vol liên tục cho tập "main" bất chấp sort_order nhảy số;
	// tập "sub" hiện tên riêng; mọi tập có Tooltip là tên đầy đủ.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/series/3343" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"series": map[string]any{
				"id":           3343,
				"title":        "Re:ZERO -Starting Life in Another World-",
				"title_orig":   "Re:ゼロから始める異世界生活",
				"romaji_orig":  "Re:Zero kara Hajimeru Isekai Seikatsu",
				"start_date":   20140124,
				"end_date":     99999999,
				"anilist_id":   85737,
				"description":  "",
				"aliases":      "ReZero\nRe:Zero",
				"book_description": map[string]any{
					"description": "Subaru gets summoned.\n\n[From [Yen Press](https://yenpress.com)]",
				},
				"staff": []map[string]any{
					{"id": 1, "name": "長月達平", "romaji": "Tappei Nagatsuki", "role_type": "author"},
					{"id": 2, "name": "大塚真一郎", "romaji": "Shinichirou Otsuka", "role_type": "artist"},
				},
				"tags": []map[string]any{
					{"id": 10, "name": "fantasy", "ttype": "genre"},
					{"id": 11, "name": "isekai", "ttype": "tag"},
				},
				"books": []map[string]any{
					{
						"id":             12040,
						"title":          "Re:ZERO -Starting Life in Another World-, Vol. 1",
						"title_orig":     "Re:ゼロから始める異世界生活 1",
						"romaji_orig":    "Re: Zero kara Hajimeru Isekai Seikatsu 1",
						"sort_order":     1,
						"book_type":      "main",
						"c_release_date": 20140124,
						"image":          map[string]any{"filename": "cover1.jpg", "width": 240, "height": 339},
					},
					{
						"id":             12041,
						"title":          "Re:ZERO -Starting Life in Another World-, Vol. 2",
						"title_orig":     "Re:ゼロから始める異世界生活 2",
						"romaji_orig":    "Re: Zero kara Hajimeru Isekai Seikatsu 2",
						"sort_order":     5, // nhảy số sort_order
						"book_type":      "main",
						"c_release_date": 20140225,
					},
					{
						"id":             20001,
						"title":          "Re:ZERO Tanpenshuu 1",
						"title_orig":     "Re:ゼロから始める異世界生活 短編集 1",
						"romaji_orig":    "Re:Zero Tanpenshuu 1",
						"sort_order":     6,
						"book_type":      "sub",
						"c_release_date": 20141225,
					},
					{
						"id":             56154,
						"title":          "Re:ゼロから始める異世界生活 3",
						"title_orig":     "Re:ゼロから始める異世界生活 3",
						"romaji_orig":    "Re: Zero kara Hajimeru Isekai Seikatsu 3",
						"sort_order":     49, // nhảy số lớn
						"book_type":      "main",
						"c_release_date": 20150325,
					},
				},
				"child_series": []map[string]any{
					{"id": 9999, "title": "Re:ZERO EX", "relation_type": "side story"},
				},
			},
		})
	}))
	defer srv.Close()

	adapter := &RanobeDBAdapter{
		BaseURL:      srv.URL,
		SiteBaseURL:  "https://ranobedb.org",
		ImageBaseURL: "https://images.ranobedb.org",
		Client:       srv.Client(),
		MinInterval:  0,
		Now:          func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) },
	}

	got, err := adapter.GetDetail(context.Background(), "novel", "3343")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}

	// Tên chính ưu tiên Romaji.
	if got.Title != "Re:Zero kara Hajimeru Isekai Seikatsu" {
		t.Errorf("Title = %q, want Romaji title", got.Title)
	}
	if got.AniListID != "85737" {
		t.Errorf("AniListID = %q, want 85737", got.AniListID)
	}
	if got.Year == nil || *got.Year != 2014 {
		t.Errorf("Year = %v, want 2014", got.Year)
	}
	if got.CoverURL != "https://images.ranobedb.org/cover1.jpg" {
		t.Errorf("CoverURL = %q", got.CoverURL)
	}
	if got.SiteURL != "https://ranobedb.org/series/3343" {
		t.Errorf("SiteURL = %q", got.SiteURL)
	}
	if !strings.Contains(got.Description, "Subaru gets summoned.") || strings.Contains(got.Description, "https://yenpress.com") {
		t.Errorf("Description not cleaned properly: %q", got.Description)
	}
	if len(got.Creators) != 1 || got.Creators[0] != "Tappei Nagatsuki" {
		t.Errorf("Creators = %v, want [Tappei Nagatsuki] (author only)", got.Creators)
	}

	// Kiểm tra đánh số liên tục main (Vol 1, Vol 2, Vol 3) + sub giữ tên riêng + tooltip đầy đủ.
	if len(got.Parts) != 4 {
		t.Fatalf("got %d parts, want 4: %+v", len(got.Parts), got.Parts)
	}
	wantLabels := []string{"Vol 1", "Vol 2", "Re:Zero Tanpenshuu 1", "Vol 3"}
	wantIDs := []string{"rdb-book-12040", "rdb-book-12041", "rdb-book-20001", "rdb-book-56154"}
	for i := range wantLabels {
		if got.Parts[i].Label != wantLabels[i] {
			t.Errorf("part[%d].Label = %q, want %q", i, got.Parts[i].Label, wantLabels[i])
		}
		if got.Parts[i].SourcePartID != wantIDs[i] {
			t.Errorf("part[%d].SourcePartID = %q, want %q", i, got.Parts[i].SourcePartID, wantIDs[i])
		}
		if strings.TrimSpace(got.Parts[i].Tooltip) == "" {
			t.Errorf("part[%d].Tooltip should not be empty", i)
		}
	}
	if !strings.Contains(got.Parts[0].Tooltip, "Re: Zero kara Hajimeru Isekai Seikatsu 1") {
		t.Errorf("part[0].Tooltip = %q, expected full book title", got.Parts[0].Tooltip)
	}
	if got.Total == nil || *got.Total != 4 || got.Unit != "volume" {
		t.Errorf("Total/Unit = %v/%q, want 4/volume", got.Total, got.Unit)
	}
	if len(got.Relations) != 1 || got.Relations[0].Relation != "SIDE_STORY" || got.Relations[0].TargetSourceID != "9999" {
		t.Errorf("Relations = %+v, want 1 SIDE_STORY to 9999", got.Relations)
	}
}

func TestRanobeDBAdapter_OnlyReleasedBooksIncludedAndRefreshAddsNewlyReleased(t *testing.T) {
	// Yêu cầu 2: Chỉ đưa vào checklist các tập đã phát hành; khi sang ngày phát hành thì làm mới thêm tập mới.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"series": map[string]any{
				"id":          3343,
				"title":       "Re:ZERO",
				"romaji_orig": "Re:Zero",
				"books": []map[string]any{
					{"id": 101, "title": "Vol 1", "sort_order": 1, "book_type": "main", "c_release_date": 20260925},
					{"id": 102, "title": "Vol 2 (Future)", "sort_order": 2, "book_type": "main", "c_release_date": 20261225},
					{"id": 103, "title": "Vol 3 (TBD)", "sort_order": 3, "book_type": "main", "c_release_date": 99999999},
					{"id": 104, "title": "Vol 4 (No Date)", "sort_order": 4, "book_type": "main", "c_release_date": 0},
				},
			},
		})
	}))
	defer srv.Close()

	currentDay := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	adapter := &RanobeDBAdapter{
		BaseURL:     srv.URL,
		Client:      srv.Client(),
		MinInterval: 0,
		Now:         func() time.Time { return currentDay },
	}

	// Ngày 2026-12-24: chỉ có tập 101 (2026-09-25) đã phát hành.
	before, err := adapter.GetDetailFresh(context.Background(), "novel", "3343")
	if err != nil {
		t.Fatalf("GetDetailFresh (2026-12-24) failed: %v", err)
	}
	if len(before.Parts) != 1 || before.Parts[0].SourcePartID != "rdb-book-101" || before.Parts[0].Label != "Vol 1" {
		t.Fatalf("expected only 1 released part on 2026-12-24, got %+v", before.Parts)
	}

	// Sang ngày 2026-12-25: tập 102 đến ngày phát hành -> xuất hiện thành Vol 2; tập TBD/No Date vẫn bị loại.
	currentDay = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	after, err := adapter.GetDetailFresh(context.Background(), "novel", "3343")
	if err != nil {
		t.Fatalf("GetDetailFresh (2026-12-25) failed: %v", err)
	}
	if len(after.Parts) != 2 {
		t.Fatalf("expected 2 released parts on 2026-12-25, got %+v", after.Parts)
	}
	if after.Parts[1].SourcePartID != "rdb-book-102" || after.Parts[1].Label != "Vol 2" {
		t.Errorf("expected part[1] to be rdb-book-102 / Vol 2, got %+v", after.Parts[1])
	}
}

func TestRanobeDBAdapter_SearchAndRateLimitError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 2 {
			w.Header().Set("Retry-After", "5")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"series": []map[string]any{
				{
					"id":           3336,
					"title":        "Mushoku Tensei: Jobless Reincarnation",
					"title_orig":   "無職転生 ~異世界行ったら本気だす~",
					"romaji_orig":  "Mushoku Tensei ~Isekai Ittara Honki Dasu~",
					"c_start_date": 20140124,
					"c_num_books":  26,
					"book":         map[string]any{"id": 12020, "image": map[string]any{"filename": "abc.jpg"}},
				},
			},
		})
	}))
	defer srv.Close()

	adapter := &RanobeDBAdapter{
		BaseURL:     srv.URL,
		Client:      srv.Client(),
		MinInterval: 0,
	}

	items, err := adapter.Search(context.Background(), "novel", "Mushoku Tensei")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0].Title != "Mushoku Tensei ~Isekai Ittara Honki Dasu~" {
		t.Errorf("Search item Title = %q, want Romaji", items[0].Title)
	}
	if items[0].Source != "ranobedb" || items[0].SourceID != "3336" {
		t.Errorf("unexpected source/id: %+v", items[0])
	}
	if items[0].Total == nil || *items[0].Total != 26 {
		t.Errorf("Total = %v, want 26", items[0].Total)
	}

	// Lượt 2: trả HTTP 429 -> phải bọc thành *RateLimitError.
	_, err = adapter.Search(context.Background(), "novel", "RateLimited")
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) {
		t.Fatalf("expected *RateLimitError, got %v", err)
	}
	if rlErr.RetryAfter != 5*time.Second {
		t.Errorf("RetryAfter = %v, want 5s", rlErr.RetryAfter)
	}
}

func TestCleanRanobeDBDescription_StripsFromAttributionLine(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "bracketed_from_with_markdown_link",
			raw:  "Rudeus is reborn.\n\n[From [Seven Seas Entertainment](https://sevenseasentertainment.com/books/mt-1/)]",
			want: "Rudeus is reborn.",
		},
		{
			name: "unbracketed_from_with_markdown_link",
			raw:  "Rudeus is reborn.\n\nFrom [Seven Seas Entertainment](https://sevenseasentertainment.com/books/mt-1/)",
			want: "Rudeus is reborn.",
		},
		{
			name: "from_with_bracketed_publisher_no_link",
			raw:  "Rudeus is reborn.\n\nFrom [Seven Seas Entertainment]",
			want: "Rudeus is reborn.",
		},
		{
			name: "bracketed_from_with_bracketed_publisher_no_link",
			raw:  "Rudeus is reborn.\n\n[From [BookWalker]]",
			want: "Rudeus is reborn.",
		},
		{
			name: "preserves_bracketed_story_line_starting_with_from",
			raw:  "[From the creator of Sword Art Online comes a new story]\n\nA brand new adventure begins.",
			want: "[From the creator of Sword Art Online comes a new story]\n\nA brand new adventure begins.",
		},
		{
			name: "preserves_normal_sentence_starting_with_from",
			raw:  "From that day on, he trained hard.\n\n[From [BookWalker](https://bookwalker.jp/abc)]",
			want: "From that day on, he trained hard.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CleanRanobeDBDescription(tc.raw)
			if got != tc.want {
				t.Errorf("CleanRanobeDBDescription() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRanobeDBCacheDeepCloneUsesAdapterNowAndImageURLEscape(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"series": map[string]any{
				"id":          4444,
				"title":       "Cache Novel",
				"romaji_orig": "Cache Novel",
				"start_date":  20200101,
				"tags":        []map[string]any{{"id": 1, "name": "fantasy", "ttype": "genre"}},
				"books": []map[string]any{
					{
						"id":             1,
						"title":          "Vol 1",
						"sort_order":     1,
						"book_type":      "main",
						"c_release_date": 20200101,
						"image":          map[string]any{"filename": "dir/cover #1.jpg"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	cur := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	adapter := &RanobeDBAdapter{
		BaseURL:      srv.URL,
		ImageBaseURL: "https://images.ranobedb.org",
		Client:       srv.Client(),
		MinInterval:  0,
		Now:          func() time.Time { return cur },
	}

	d1, err := adapter.GetDetail(context.Background(), "novel", "4444")
	if err != nil {
		t.Fatal(err)
	}
	if d1.CoverURL != "https://images.ranobedb.org/dir/cover%20%231.jpg" {
		t.Fatalf("expected escaped CoverURL, got %q", d1.CoverURL)
	}
	// Sửa ngầm slice/pointer ở kết quả trả về -> cache bên trong KHÔNG được bị ảnh hưởng.
	d1.Tags[0] = "MUTATED"
	*d1.Year = 1999

	// Gọi lại trong TTL -> hit cache (vẫn 1 HTTP call) và nhận bản sạch không bị mutate.
	d2, err := adapter.GetDetail(context.Background(), "novel", "4444")
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected cache hit (1 call), got %d", calls)
	}
	if d2.Tags[0] != "Fantasy" || *d2.Year != 2020 {
		t.Fatalf("cache was mutated by caller: tags=%v year=%v", d2.Tags, *d2.Year)
	}

	// Tua đồng hồ a.Now() qua TTL (11 phút) -> cache hết hạn, phải gọi HTTP lần 2.
	cur = cur.Add(11 * time.Minute)
	if _, err := adapter.GetDetail(context.Background(), "novel", "4444"); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected cache expired via a.now() (2 calls), got %d", calls)
	}
}

func TestRanobeDBWaitRateLimitSerializesConcurrentCallers(t *testing.T) {
	adapter := &RanobeDBAdapter{
		MinInterval: 30 * time.Millisecond,
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := adapter.waitRateLimit(context.Background()); err != nil {
				t.Errorf("waitRateLimit err: %v", err)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	// 3 lượt gọi song song với MinInterval=30ms phải đặt chỗ t0, t0+30ms, t0+60ms -> tổng >= ~50ms.
	if elapsed < 50*time.Millisecond {
		t.Fatalf("expected concurrent waitRateLimit callers serialized (>=50ms), took %v", elapsed)
	}
}

func TestRanobeDBWaitRateLimitRespectsPreCanceledAndRestoresSlotOnMidWaitCancel(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	adapter := &RanobeDBAdapter{
		MinInterval: 200 * time.Millisecond,
		Now:         func() time.Time { return now },
	}

	// 1. Context đã bị hủy trước khi gọi -> trả lỗi ngay và KHÔNG đặt chỗ lastReqAt.
	preCtx, preCancel := context.WithCancel(context.Background())
	preCancel()
	if err := adapter.waitRateLimit(preCtx); err == nil {
		t.Fatalf("expected canceled error for pre-canceled ctx")
	}
	if !adapter.lastReqAt.IsZero() {
		t.Fatalf("pre-canceled ctx must not reserve lastReqAt, got %v", adapter.lastReqAt)
	}

	// 2. Request đầu tiên đặt slot tại now.
	if err := adapter.waitRateLimit(context.Background()); err != nil {
		t.Fatalf("first waitRateLimit failed: %v", err)
	}
	firstSlot := adapter.lastReqAt

	// 3. Request thứ hai bị hủy giữa chừng trong lúc chờ -> phải hoàn lại lastReqAt về firstSlot.
	midCtx, midCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer midCancel()
	if err := adapter.waitRateLimit(midCtx); err == nil {
		t.Fatalf("expected deadline exceeded on mid-wait cancel")
	}
	if !adapter.lastReqAt.Equal(firstSlot) {
		t.Fatalf("expected lastReqAt restored to %v after mid-wait cancel, got %v", firstSlot, adapter.lastReqAt)
	}
}

func TestRanobeDBDecimalVolumeNotNumberedAsNextMainVol(t *testing.T) {
	books := []rdbBook{
		{ID: 1, Title: "Series 7", RomajiOrig: strPtr("Class de 7"), BookType: "main", SortOrder: 7, CReleaseDate: 20240101},
		{ID: 2, Title: "Series 7.5", RomajiOrig: strPtr("Class de 7.5"), BookType: "sub", SortOrder: 8, CReleaseDate: 20240601},
		{ID: 3, Title: "Series 10", RomajiOrig: strPtr("Class de 10"), BookType: "main", SortOrder: 10, CReleaseDate: 20250101},
		{ID: 4, Title: "Series 10.5", RomajiOrig: strPtr("Class de 10.5"), BookType: "main", SortOrder: 11, CReleaseDate: 20250601},
		{ID: 5, Title: "Series 11", RomajiOrig: strPtr("Class de 11"), BookType: "main", SortOrder: 12, CReleaseDate: 20260101},
		{ID: 6, Title: "Project 2.0", RomajiOrig: strPtr("Project 2.0"), BookType: "main", SortOrder: 13, CReleaseDate: 20260201},
	}
	parts, _ := buildRanobeDBPartsAndCover(books, 20261225)
	if len(parts) != 6 {
		t.Fatalf("expected 6 parts, got %d", len(parts))
	}
	want := []string{"Vol 1", "Vol 7.5", "Vol 2", "Vol 10.5", "Vol 3", "Vol 4"}
	for i, w := range want {
		if parts[i].Label != w {
			t.Fatalf("parts[%d].Label = %q, want %q", i, parts[i].Label, w)
		}
	}
}

func TestRanobeDBSearchByCreatorExactMatchAndFallback(t *testing.T) {
	var requestedStaffIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/staff":
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "Nagatsuki") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"staff": []map[string]any{
						{"id": 10, "name": "Other Person", "romaji": "Nagatsuki Other"},
						{"id": 11, "name": "長月達平", "romaji": "Tappei Nagatsuki"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"staff": []map[string]any{
					{"id": 21, "name": "A", "romaji": "Fuzzy One"},
					{"id": 22, "name": "B", "romaji": "Fuzzy Two"},
					{"id": 23, "name": "C", "romaji": "Fuzzy Three"},
					{"id": 24, "name": "D", "romaji": "Fuzzy Four"},
				},
			})
		case "/series":
			sid := r.URL.Query().Get("staff")
			requestedStaffIDs = append(requestedStaffIDs, sid)
			idNum := 1000
			switch sid {
			case "10":
				idNum = 1010
			case "11":
				idNum = 1011
			case "21":
				idNum = 1021
			case "22":
				idNum = 1022
			case "23":
				idNum = 1023
			case "24":
				idNum = 1024
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": []map[string]any{
					{"id": idNum, "title": "Series " + sid, "publication_status": "ongoing"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	adapter := &RanobeDBAdapter{
		BaseURL:      srv.URL,
		SiteBaseURL:  "https://ranobedb.org",
		ImageBaseURL: "https://images.ranobedb.org",
		Client:       srv.Client(),
		MinInterval:  0,
	}

	// 1. Khớp đúng tên (đảo họ tên): chỉ gọi /series?staff=11, không gọi staff=10.
	items, err := adapter.SearchByCreator(context.Background(), "novel", "Nagatsuki Tappei")
	if err != nil {
		t.Fatalf("SearchByCreator exact failed: %v", err)
	}
	if len(items) != 1 || items[0].SourceID != "1011" {
		t.Fatalf("expected only exact staff #11 series (1011), got %+v", items)
	}
	if len(requestedStaffIDs) != 1 || requestedStaffIDs[0] != "11" {
		t.Fatalf("expected only staff=11 queried, got %v", requestedStaffIDs)
	}

	// 2. Không ai khớp đúng: mở rộng tối đa 3 tác giả đầu (21, 22, 23; không gọi 24).
	requestedStaffIDs = nil
	fuzzy, err := adapter.SearchByCreator(context.Background(), "novel", "Fuz")
	if err != nil {
		t.Fatalf("SearchByCreator fuzzy failed: %v", err)
	}
	if len(fuzzy) != 3 || len(requestedStaffIDs) != 3 {
		t.Fatalf("expected 3 fuzzy results and 3 staff queries, got items=%d queries=%v", len(fuzzy), requestedStaffIDs)
	}
}
