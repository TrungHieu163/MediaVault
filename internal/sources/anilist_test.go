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
)

func TestStripHTML(t *testing.T) {
	in := "Line 1.<br><br><i>Italic &amp; clean</i><br/>  Line 3  \n\n\n\nLine 4"
	want := "Line 1.\n\nItalic & clean\nLine 3\n\nLine 4"
	if got := StripHTML(in); got != want {
		t.Fatalf("StripHTML = %q, want %q", got, want)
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
