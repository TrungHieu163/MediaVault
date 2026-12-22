package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
