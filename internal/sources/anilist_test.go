package sources

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStripHTML(t *testing.T) {
	in := "Line 1.<br><br><i>Italic &amp; clean</i><br/>  Line 3  \n\n\n\nLine 4"
	want := "Line 1.\n\nItalic & clean\nLine 3\n\nLine 4"
	if got := StripHTML(in); got != want {
		t.Fatalf("StripHTML = %q, want %q", got, want)
	}

	// Không cắt nhầm biểu thức chứa '<' và '>' không phải thẻ HTML thật.
	mathIn := "Score: 1 < 2 and 5 > 3, heart <3, <b>bold</b>, <a href=\"https://x.test\">link</a>"
	mathWant := "Score: 1 < 2 and 5 > 3, heart <3, bold, link"
	if got := StripHTML(mathIn); got != mathWant {
		t.Fatalf("StripHTML math = %q, want %q", got, mathWant)
	}
}

func TestParseRetryAfter(t *testing.T) {
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	if d := parseRetryAfter("30", base); d != 30*time.Second {
		t.Errorf("seconds: got %v, want 30s", d)
	}
	httpDate := base.Add(42 * time.Second).Format(http.TimeFormat)
	if d := parseRetryAfter(httpDate, base); d != 42*time.Second {
		t.Errorf("http-date: got %v, want 42s", d)
	}
	for _, bad := range []string{"", "0", "-5", "not-a-date", base.Add(-10 * time.Second).Format(http.TimeFormat)} {
		if d := parseRetryAfter(bad, base); d != 15*time.Second {
			t.Errorf("fallback for %q: got %v, want 15s", bad, d)
		}
	}
}

func TestAniListSearchAndDetailOfflineMock(t *testing.T) {
	var lastVars map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		lastVars = body.Variables

		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(body.Query, "Page(perPage: 20)") {
			_, _ = w.Write([]byte(`{
				"data": {
					"Page": {
						"media": [{
							"id": 85470,
							"type": "MANGA",
							"format": "NOVEL",
							"siteUrl": "https://anilist.co/manga/85470",
							"title": {"romaji": "Mushoku Tensei", "english": "Jobless Reincarnation", "native": "無職転生"},
							"startDate": {"year": 2014},
							"volumes": 26,
							"chapters": 334,
							"coverImage": {"extraLarge": "https://cdn.example/cover.jpg"}
						}]
					}
				}
			}`))
			return
		}

		// Detail query response
		_, _ = w.Write([]byte(`{
			"data": {
				"Media": {
					"id": 85470,
					"type": "MANGA",
					"format": "NOVEL",
					"status": "FINISHED",
					"siteUrl": "https://anilist.co/manga/85470",
					"title": {"romaji": "Mushoku Tensei", "english": "Jobless Reincarnation", "native": "無職転生"},
					"synonyms": ["Chuyển sinh thất nghiệp", "Mushoku Tensei"],
					"startDate": {"year": 2014},
					"volumes": 26,
					"chapters": 334,
					"description": "<b>Intro</b><br><br>Story &amp; magic.",
					"coverImage": {"extraLarge": "https://cdn.example/cover.jpg"},
					"genres": ["Fantasy", "Drama"],
					"tags": [{"name": "Magic"}, {"name": "fantasy"}],
					"studios": {"nodes": []},
					"staff": {"edges": [
						{"role": "Story", "node": {"name": {"full": "Rifujin na Magonote"}}},
						{"role": "Illustration", "node": {"name": {"full": "Shirotaka"}}}
					]},
					"relations": {"edges": [
						{"relationType": "ADAPTATION", "node": {"id": 108465, "type": "ANIME", "format": "TV"}},
						{"relationType": "SIDE_STORY", "node": {"id": 165131, "type": "MANGA", "format": "NOVEL"}},
						{"relationType": "CHARACTER", "node": {"id": 999, "type": "ANIME", "format": "MUSIC"}}
					]}
				}
			}
		}`))
	}))
	defer srv.Close()

	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	// 1. Tìm Light Novel phải truyền type=MANGA và format=NOVEL.
	items, err := adapter.Search(context.Background(), "novel", "Mushoku")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if lastVars["type"] != "MANGA" || lastVars["format"] != "NOVEL" {
		t.Fatalf("unexpected novel variables: %+v", lastVars)
	}
	if len(items) != 1 || items[0].SourceID != "85470" || items[0].Total == nil || *items[0].Total != 26 || items[0].Unit != "volume" {
		t.Fatalf("unexpected search item: %+v", items)
	}

	// 2. Lấy chi tiết: kiểm tra lọc HTML, khử trùng tag/alias, tách tác giả và lọc relations.
	detail, err := adapter.GetDetail(context.Background(), "novel", "85470")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if detail.Description != "Intro\n\nStory & magic." {
		t.Fatalf("Description = %q", detail.Description)
	}
	if len(detail.Creators) != 1 || detail.Creators[0] != "Rifujin na Magonote" {
		t.Fatalf("Creators = %+v, want [Rifujin na Magonote]", detail.Creators)
	}
	if len(detail.Tags) != 3 { // Fantasy, Drama, Magic (bỏ trùng 'fantasy')
		t.Fatalf("Tags = %+v, want 3 unique tags", detail.Tags)
	}
	if len(detail.Relations) != 2 { // ADAPTATION + SIDE_STORY, bỏ CHARACTER
		t.Fatalf("Relations = %+v, want 2 kept relations", detail.Relations)
	}
	if detail.Relations[0].TargetSourceType != "anime" || detail.Relations[1].TargetSourceType != "novel" {
		t.Fatalf("unexpected relation target types: %+v", detail.Relations)
	}
}

func TestAniListHandles429RateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}
	_, err := adapter.Search(context.Background(), "anime", "Frieren")
	if err == nil || !strings.Contains(err.Error(), "45") {
		t.Fatalf("expected 429 error mentioning 45 seconds, got %v", err)
	}
}

func TestDownloadCover(t *testing.T) {
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		_, _ = w.Write([]byte("not-an-image"))
	}))
	defer srv.Close()

	coversDir := filepath.Join(t.TempDir(), "covers")
	name, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/ok.png", coversDir, "u-1", "source")
	if err != nil {
		t.Fatalf("DownloadCover valid failed: %v", err)
	}
	if name != "u-1_source.png" {
		t.Fatalf("filename = %q, want u-1_source.png", name)
	}
	if _, err := os.Stat(filepath.Join(coversDir, name)); err != nil {
		t.Fatalf("expected local cover file: %v", err)
	}

	if _, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/bad", coversDir, "u-2", "source"); err == nil {
		t.Fatalf("expected non-image download to fail")
	}
}

func TestAniListRejectsInvalidZeroIDInDetailResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"Media":{"id":0,"title":{"romaji":"Bad"}}}}`))
	}))
	defer srv.Close()

	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}
	if _, err := adapter.GetDetail(context.Background(), "anime", "123"); err == nil {
		t.Fatalf("expected error when AniList response has id <= 0")
	}
}

func TestStripHTMLRemovesCommentsAndPreservesMathOperators(t *testing.T) {
	in := `<!-- hidden comment -->Hello <b>World</b><br/>a < b and c > d<!-- multi
line -->!`
	got := StripHTML(in)
	want := "Hello World\na < b and c > d!"
	if got != want {
		t.Fatalf("StripHTML() = %q, want %q", got, want)
	}
}

func TestParseRetryAfterOverflowAndSubSecondDate(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 500_000_000, time.UTC)

	// Số giây siêu lớn vượt int64 hoặc vượt trần -> giới hạn maxRetryAfter (1h), tuyệt đối không tràn thành số âm.
	if got := parseRetryAfter("99999999999999999999999999999", now); got != maxRetryAfter {
		t.Fatalf("expected maxRetryAfter (%v) for huge integer, got %v", maxRetryAfter, got)
	}
	if got := parseRetryAfter("9223372036854775807", now); got != maxRetryAfter {
		t.Fatalf("expected maxRetryAfter (%v) for MaxInt64, got %v", maxRetryAfter, got)
	}
	if got := parseRetryAfter("-999999999999999999999999", now); got != defaultRetryAfter {
		t.Fatalf("expected defaultRetryAfter for huge negative integer, got %v", defaultRetryAfter)
	}

	// HTTP-date cách hiện tại < 1s (500ms) -> retryAfterDisplaySeconds phải là 1, không in "0 giây".
	futureDate := time.Date(2026, 12, 25, 12, 0, 1, 0, time.UTC).Format(http.TimeFormat)
	d := parseRetryAfter(futureDate, now)
	if d != 500*time.Millisecond {
		t.Fatalf("expected 500ms duration, got %v", d)
	}
	if sec := retryAfterDisplaySeconds(d); sec != 1 {
		t.Fatalf("expected display seconds = 1 (never 0), got %d", sec)
	}

	// Kiểm tra thông báo 429 từ AniList không bao giờ in "sau 0 giây".
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", time.Now().UTC().Add(1*time.Second).Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}
	_, err := adapter.Search(context.Background(), "anime", "Test")
	if err == nil || strings.Contains(err.Error(), "sau 0 giây") {
		t.Fatalf("429 error must not say 'sau 0 giây', got %v", err)
	}
}

func TestAniListDetailSeparatesChaptersFromVolumeTotal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(body.Query, "Page(perPage: 20)") {
			_, _ = w.Write([]byte(`{
				"data": {
					"Page": {
						"media": [{
							"id": 99111,
							"type": "MANGA",
							"format": "MANGA",
							"title": {"romaji": "Chapter Only Manga"},
							"volumes": null,
							"chapters": 50
						}]
					}
				}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"data": {
				"Media": {
					"id": 99111,
					"type": "MANGA",
					"format": "MANGA",
					"status": "FINISHED",
					"title": {"romaji": "Chapter Only Manga"},
					"volumes": null,
					"chapters": 50
				}
			}
		}`))
	}))
	defer srv.Close()

	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	// Kết quả tìm kiếm (SearchItem) vẫn hiện 50 chương khi chưa có volumes.
	found, err := adapter.Search(context.Background(), "manga", "Chapter Only")
	if err != nil || len(found) != 1 || found[0].Total == nil || *found[0].Total != 50 || found[0].Unit != "chapter" {
		t.Fatalf("unexpected search item for chapter-only manga: %+v err=%v", found, err)
	}

	// Chi tiết (WorkData) lưu riêng ở Chapters=50, không nhồi trùng vào Total.
	detail, err := adapter.GetDetail(context.Background(), "manga", "99111")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if detail.Total != nil || detail.Unit != "" {
		t.Fatalf("expected Total=nil and Unit=\"\" for manga without volumes, got Total=%v Unit=%q", detail.Total, detail.Unit)
	}
	if detail.Chapters == nil || *detail.Chapters != 50 {
		t.Fatalf("expected Chapters=50, got %v", detail.Chapters)
	}
}

func TestAniListSearchByCreatorExactMatchFallbackAndReleaseStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		q, _ := body.Variables["q"].(string)
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(body.Query, "studios(search:") {
			if !strings.Contains(body.Query, "status") {
				t.Errorf("aniListStudioSearchQuery must request status field")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{
						"studios": []map[string]any{
							{
								"id":   1,
								"name": "Kyoto Animation Sub",
								"media": map[string]any{
									"nodes": []map[string]any{
										{"id": 1001, "type": "ANIME", "format": "TV", "status": "FINISHED", "title": map[string]any{"romaji": "Wrong Studio Anime"}},
									},
								},
							},
							{
								"id":   2,
								"name": "Kyoto Animation",
								"media": map[string]any{
									"nodes": []map[string]any{
										{"id": 1002, "type": "ANIME", "format": "TV", "status": "FINISHED", "title": map[string]any{"romaji": "Violet Evergarden"}},
									},
								},
							},
						},
					},
				},
			})
			return
		}

		// Staff query
		if !strings.Contains(body.Query, "status") {
			t.Errorf("aniListStaffSearchQuery must request status field")
		}
		if strings.Contains(q, "Nagatsuki") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{
						"staff": []map[string]any{
							{
								"id":   10,
								"name": map[string]any{"full": "Nagatsuki Someone Else"},
								"staffMedia": map[string]any{
									"nodes": []map[string]any{
										{"id": 2001, "type": "MANGA", "format": "NOVEL", "status": "FINISHED", "title": map[string]any{"romaji": "Wrong Author LN"}},
									},
								},
							},
							{
								"id":   11,
								"name": map[string]any{"full": "Tappei Nagatsuki"},
								"staffMedia": map[string]any{
									"nodes": []map[string]any{
										{"id": 2002, "type": "MANGA", "format": "NOVEL", "status": "RELEASING", "title": map[string]any{"romaji": "Re:Zero LN"}},
									},
								},
							},
						},
					},
				},
			})
			return
		}

		// Fuzzy fallback case: 4 unrelated staff -> chỉ gộp tối đa 3 người đầu tiên.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Page": map[string]any{
					"staff": []map[string]any{
						{"id": 21, "name": map[string]any{"full": "Fuzzy One"}, "staffMedia": map[string]any{"nodes": []map[string]any{{"id": 3001, "type": "MANGA", "format": "MANGA", "status": "RELEASING", "title": map[string]any{"romaji": "M1"}}}}},
						{"id": 22, "name": map[string]any{"full": "Fuzzy Two"}, "staffMedia": map[string]any{"nodes": []map[string]any{{"id": 3002, "type": "MANGA", "format": "MANGA", "status": "FINISHED", "title": map[string]any{"romaji": "M2"}}}}},
						{"id": 23, "name": map[string]any{"full": "Fuzzy Three"}, "staffMedia": map[string]any{"nodes": []map[string]any{{"id": 3003, "type": "MANGA", "format": "MANGA", "status": "HIATUS", "title": map[string]any{"romaji": "M3"}}}}},
						{"id": 24, "name": map[string]any{"full": "Fuzzy Four"}, "staffMedia": map[string]any{"nodes": []map[string]any{{"id": 3004, "type": "MANGA", "format": "MANGA", "status": "FINISHED", "title": map[string]any{"romaji": "M4"}}}}},
					},
				},
			},
		})
	}))
	defer srv.Close()

	adapter := &AniListAdapter{Endpoint: srv.URL, Client: srv.Client()}

	// 1. Exact Studio match + releaseStatus.
	animeItems, err := adapter.SearchByCreator(context.Background(), "anime", "Kyoto Animation")
	if err != nil {
		t.Fatalf("SearchByCreator anime failed: %v", err)
	}
	if len(animeItems) != 1 || animeItems[0].SourceID != "1002" || animeItems[0].ReleaseStatus != "finished" {
		t.Fatalf("expected only exact studio #1002 (finished), got %+v", animeItems)
	}

	// 2. Exact Staff match (reversed name order) + releaseStatus.
	novelItems, err := adapter.SearchByCreator(context.Background(), "novel", "Nagatsuki Tappei")
	if err != nil {
		t.Fatalf("SearchByCreator novel failed: %v", err)
	}
	if len(novelItems) != 1 || novelItems[0].SourceID != "2002" || novelItems[0].ReleaseStatus != "releasing" {
		t.Fatalf("expected only exact staff #2002 (releasing), got %+v", novelItems)
	}

	// 3. Fuzzy fallback: không ai khớp đúng -> gộp tối đa 3 staff đầu (#3001..#3003, bỏ #3004).
	fuzzyItems, err := adapter.SearchByCreator(context.Background(), "manga", "Fuz")
	if err != nil {
		t.Fatalf("SearchByCreator fuzzy failed: %v", err)
	}
	if len(fuzzyItems) != 3 {
		t.Fatalf("expected 3 items from top-3 fuzzy fallback, got %d (%+v)", len(fuzzyItems), fuzzyItems)
	}
	if fuzzyItems[2].ReleaseStatus != "hiatus" {
		t.Fatalf("expected releaseStatus='hiatus' on fuzzyItems[2], got %+v", fuzzyItems[2])
	}
}
