package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRAWGMissingKeyReturnsClearError(t *testing.T) {
	adapter := NewRAWGAdapter("")
	_, err := adapter.Search(context.Background(), "game", "Elden Ring")
	if !errors.Is(err, ErrMissingRAWGKey) {
		t.Fatalf("expected ErrMissingRAWGKey, got %v", err)
	}
	if err := adapter.TestConnection(context.Background()); !errors.Is(err, ErrMissingRAWGKey) {
		t.Fatalf("TestConnection expected ErrMissingRAWGKey, got %v", err)
	}
}

func TestRAWGSearchDetailAdditionsSeriesAndQuotaOptimization(t *testing.T) {
	calledAdditions := 0
	calledSeries := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret-test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/games":
			_, _ = w.Write([]byte(`{
				"results": [{
					"id": 3328,
					"slug": "the-witcher-3-wild-hunt",
					"name": "The Witcher 3: Wild Hunt",
					"released": "2015-05-18",
					"background_image": "https://cdn.example/w3.jpg",
					"platforms": [{"platform": {"name": "PC"}}, {"platform": {"name": "Nintendo Switch"}}]
				}]
			}`))
		case "/games/3328":
			_, _ = w.Write([]byte(`{
				"id": 3328,
				"slug": "the-witcher-3-wild-hunt",
				"name": "The Witcher 3: Wild Hunt",
				"alternative_names": ["Wiedźmin 3", "The Witcher 3: Wild Hunt"],
				"released": "2015-05-18",
				"description_raw": "Open world RPG.",
				"background_image": "https://cdn.example/w3.jpg",
				"additions_count": 2,
				"game_series_count": 1,
				"developers": [{"name": "CD PROJEKT RED"}],
				"genres": [{"name": "RPG"}, {"name": "Action"}],
				"tags": [
					{"name": "Open World", "language": "eng"},
					{"name": "rpg", "language": "eng"},
					{"name": "Русский тег", "language": "rus"}
				],
				"platforms": [{"platform": {"name": "PC"}}, {"platform": {"name": "PlayStation 5"}}]
			}`))
		case "/games/3328/additions":
			calledAdditions++
			_, _ = w.Write([]byte(`{"results": [{"id": 43050, "name": "Hearts of Stone"}, {"id": 43252, "name": "Blood and Wine"}]}`))
		case "/games/3328/game-series":
			calledSeries++
			_, _ = w.Write([]byte(`{"results": [{"id": 28454}, {"id": 3328}]}`))
		case "/games/999":
			// Game có 0 DLC và 0 series -> không được gọi thêm 2 endpoint phụ.
			_, _ = w.Write([]byte(`{
				"id": 999,
				"slug": "solo-game",
				"name": "Solo Game",
				"released": "2024-01-01",
				"description_raw": "Standalone.",
				"additions_count": 0,
				"game_series_count": 0,
				"developers": [{"name": "Indie Studio"}],
				"genres": [],
				"tags": [],
				"platforms": []
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := &RAWGAdapter{BaseURL: srv.URL, APIKey: "secret-test-key", Client: srv.Client()}

	// 1. TestConnection đạt.
	if err := adapter.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}

	// 2. Search trả về đúng thông tin + danh sách hệ máy.
	items, err := adapter.Search(context.Background(), "game", "Witcher")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(items) != 1 || items[0].SourceID != "3328" || items[0].SiteURL != "https://rawg.io/games/the-witcher-3-wild-hunt" || len(items[0].Platforms) != 2 {
		t.Fatalf("unexpected RAWG search result: %+v", items)
	}

	// 3. GetDetail lọc tag tiếng Nga, khử trùng RPG, lấy developer làm Studio, lấy DLC & series.
	detail, err := adapter.GetDetail(context.Background(), "game", "3328")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if len(detail.Creators) != 1 || detail.Creators[0] != "CD PROJEKT RED" {
		t.Fatalf("Creators = %+v", detail.Creators)
	}
	if len(detail.Tags) != 3 { // RPG, Action, Open World (bỏ 'rpg' trùng và tag 'rus')
		t.Fatalf("Tags = %+v, want 3 tags", detail.Tags)
	}
	if len(detail.Parts) != 2 || len(detail.Relations) != 1 || detail.Relations[0].TargetSourceID != "28454" {
		t.Fatalf("unexpected parts=%+v relations=%+v", detail.Parts, detail.Relations)
	}
	if calledAdditions != 1 || calledSeries != 1 {
		t.Fatalf("expected 1 additions & 1 series call, got %d / %d", calledAdditions, calledSeries)
	}

	// 4. Game không có additions/series không gọi thêm endpoint phụ.
	if _, err := adapter.GetDetail(context.Background(), "game", "999"); err != nil {
		t.Fatalf("GetDetail 999 failed: %v", err)
	}
	if calledAdditions != 1 || calledSeries != 1 {
		t.Fatalf("expected no extra calls for 0-count game, got %d / %d", calledAdditions, calledSeries)
	}
}

func TestRAWGInvalidKeyAndNoKeyLeak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	secret := "SUPER_SECRET_RAWG_KEY_999"
	adapter := &RAWGAdapter{BaseURL: srv.URL, APIKey: secret, Client: srv.Client()}
	err := adapter.TestConnection(context.Background())
	if err == nil {
		t.Fatalf("expected 401 error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("API key leaked into error message: %v", err)
	}
}

func TestRAWGPrefersSteamVerticalCoverWhenReachable(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/games/962676":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id": 962676,
				"slug": "persona-3-reload",
				"name": "Persona 3 Reload",
				"released": "2024-02-02",
				"background_image": "https://media.rawg.io/p3r-wide.jpg",
				"stores": [{"store": {"id": 1, "slug": "steam"}}]
			}`))
		case "/games/962676/stores":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results": [{"store_id": 1, "url": "https://store.steampowered.com/app/2161700/Persona_3_Reload/"}]}`))
		case "/store_item_assets/steam/apps/2161700/library_600x900_2x.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := &RAWGAdapter{
		BaseURL:      srv.URL,
		SteamCDNBase: srv.URL,
		APIKey:       "key",
		Client:       srv.Client(),
	}
	detail, err := adapter.GetDetail(context.Background(), "game", "962676")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	want := srv.URL + "/store_item_assets/steam/apps/2161700/library_600x900_2x.jpg"
	if detail.CoverURL != want {
		t.Fatalf("CoverURL = %q, want %q", detail.CoverURL, want)
	}
}

func TestRAWGPaginationForAdditionsAndSeriesAndRedactsKeyInStoredData(t *testing.T) {
	secret := "SECRET_RAWG_KEY+999"
	additionPages := []string{}
	seriesPages := []string{}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		page := r.URL.Query().Get("page")

		switch r.URL.Path {
		case "/games/777":
			// Cố tình chèn chuỗi có chứa ?key=... trong JSON phản hồi để kiểm tra RawJSON không bao giờ lưu API key.
			_, _ = w.Write([]byte(`{
				"id": 777,
				"slug": "mega-rpg",
				"name": "Mega RPG",
				"released": "2023-06-01",
				"description_raw": "RPG with many DLCs.",
				"additions_count": 5,
				"game_series_count": 3,
				"debug_url": "https://api.rawg.io/api/games/777?key=SECRET_RAWG_KEY%2B999&extra=1",
				"developers": [{"name": "Dev Studio"}],
				"genres": [{"name": "RPG"}],
				"tags": [],
				"platforms": [{"platform": {"name": "PC"}}]
			}`))
		case "/games/777/additions":
			additionPages = append(additionPages, page)
			switch page {
			case "1":
				_, _ = w.Write([]byte(`{
					"count": 5,
					"next": "` + srv.URL + `/games/777/additions?key=SECRET_RAWG_KEY%2B999&page=2&page_size=40",
					"results": [{"id": 101, "name": "DLC 1"}, {"id": 102, "name": "DLC 2"}]
				}`))
			case "2":
				_, _ = w.Write([]byte(`{
					"count": 5,
					"next": "` + srv.URL + `/games/777/additions?key=SECRET_RAWG_KEY%2B999&page=3&page_size=40",
					"results": [{"id": 102, "name": "DLC 2 Duplicate"}, {"id": 103, "name": "DLC 3"}, {"id": 104, "name": "DLC 4"}]
				}`))
			case "3":
				_, _ = w.Write([]byte(`{
					"count": 5,
					"next": null,
					"results": [{"id": 105, "name": "DLC 5"}]
				}`))
			default:
				t.Errorf("unexpected additions page %q", page)
				w.WriteHeader(http.StatusNotFound)
			}
		case "/games/777/game-series":
			seriesPages = append(seriesPages, page)
			switch page {
			case "1":
				_, _ = w.Write([]byte(`{
					"count": 4,
					"next": "` + srv.URL + `/games/777/game-series?key=SECRET_RAWG_KEY%2B999&page=2&page_size=40",
					"results": [{"id": 777}, {"id": 801}, {"id": 802}]
				}`))
			case "2":
				_, _ = w.Write([]byte(`{
					"count": 4,
					"next": null,
					"results": [{"id": 802}, {"id": 803}]
				}`))
			default:
				t.Errorf("unexpected game-series page %q", page)
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := &RAWGAdapter{
		BaseURL: srv.URL,
		APIKey:  secret,
		Client:  srv.Client(),
	}

	detail, err := adapter.GetDetail(context.Background(), "game", "777")
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}

	// Kiểm tra đã duyệt đủ 3 trang additions và khử trùng DLC ID 102 -> tổng 5 DLC.
	if strings.Join(additionPages, ",") != "1,2,3" {
		t.Fatalf("expected additions pages 1,2,3, got %v", additionPages)
	}
	if len(detail.Parts) != 5 {
		t.Fatalf("expected 5 unique DLC parts across 3 pages, got %d: %+v", len(detail.Parts), detail.Parts)
	}
	if detail.Parts[0].Label != "DLC 1" || detail.Parts[4].Label != "DLC 5" {
		t.Fatalf("unexpected DLC order: %+v", detail.Parts)
	}

	// Kiểm tra đã duyệt đủ 2 trang game-series, bỏ chính game 777 và khử trùng 802 -> tổng 3 game cùng series.
	if strings.Join(seriesPages, ",") != "1,2" {
		t.Fatalf("expected game-series pages 1,2, got %v", seriesPages)
	}
	if len(detail.Relations) != 3 {
		t.Fatalf("expected 3 unique series relations across 2 pages, got %d: %+v", len(detail.Relations), detail.Relations)
	}
	wantRelIDs := []string{"801", "802", "803"}
	for i, wantID := range wantRelIDs {
		if detail.Relations[i].TargetSourceID != wantID {
			t.Fatalf("relation[%d] = %q, want %q", i, detail.Relations[i].TargetSourceID, wantID)
		}
	}

	// Tuyệt đối không để lọt API key (cả dạng thường lẫn URL-encoded) vào dữ liệu RawJSON lưu trong DB.
	if strings.Contains(detail.RawJSON, secret) || strings.Contains(detail.RawJSON, "SECRET_RAWG_KEY") {
		t.Fatalf("RAWG API key leaked into stored RawJSON: %s", detail.RawJSON)
	}

	// Kiểm tra lỗi mạng (kết nối vào server đã đóng) cũng không làm lộ API key.
	srv.Close()
	_, netErr := adapter.GetDetail(context.Background(), "game", "777")
	if netErr == nil {
		t.Fatalf("expected network error after server closed")
	}
	if strings.Contains(netErr.Error(), secret) || strings.Contains(netErr.Error(), "SECRET_RAWG_KEY") {
		t.Fatalf("RAWG API key leaked into network error: %v", netErr)
	}
}

func TestRAWG429RateLimitContextErrorsAndIDValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/games":
			w.Header().Set("Retry-After", "25")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/games/10":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":0,"name":"Invalid Zero ID"}`))
		default:
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	secret := "MY_RAWG_SECRET_429"
	adapter := &RAWGAdapter{BaseURL: srv.URL, APIKey: secret, Client: srv.Client()}

	// 1. HTTP 429 trả *RateLimitError với RetryAfter = 25s.
	_, err := adapter.Search(context.Background(), "game", "Elden")
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) || rlErr.RetryAfter != 25*time.Second {
		t.Fatalf("expected *RateLimitError(25s), got %v", err)
	}

	// 2. Context canceled phải được giữ nguyên qua errors.Is và không lộ API key.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = adapter.Search(cctx, "game", "Elden")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled preserved, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("API key leaked on cancel error: %v", err)
	}

	// 3. GetDetail với ID <= 0 trong JSON trả lỗi.
	if _, err := adapter.GetDetail(context.Background(), "game", "10"); err == nil {
		t.Fatalf("expected error when RAWG detail response has id <= 0")
	}

	// 4. rawgSiteURL escape các ký tự đặc biệt trong slug.
	if got := rawgSiteURL("game name/foo", 1); got != "https://rawg.io/games/game%20name%2Ffoo" {
		t.Fatalf("unexpected escaped rawgSiteURL: %q", got)
	}
}

func TestRAWGReadBodyCancelPreservesContextErrorWithoutKeyLeak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results": [`))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// Giữ kết nối mở tới khi client hủy context giữa lúc đọc body.
		<-r.Context().Done()
	}))
	defer srv.Close()

	secret := "MY_RAWG_SECRET_BODY_CANCEL"
	adapter := &RAWGAdapter{BaseURL: srv.URL, APIKey: secret, Client: srv.Client()}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	_, err := adapter.Search(ctx, "game", "SlowBody")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded preserved on body read error, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("API key leaked on body read error: %v", err)
	}
}
