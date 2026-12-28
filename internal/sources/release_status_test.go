package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMapAniListStatus(t *testing.T) {
	cases := map[string]string{
		"RELEASING":        "releasing",
		"FINISHED":         "finished",
		"NOT_YET_RELEASED": "upcoming",
		"HIATUS":           "hiatus",
		"CANCELLED":        "cancelled",
		"":                 "",
		"UNKNOWN":          "",
	}
	for in, want := range cases {
		if got := mapAniListStatus(in); got != want {
			t.Errorf("mapAniListStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMapRanobeDBStatus(t *testing.T) {
	cases := map[string]string{
		"ongoing":   "releasing",
		"completed": "finished",
		"hiatus":    "hiatus",
		"stalled":   "hiatus",
		"cancelled": "cancelled",
		"canceled":  "cancelled",
		"unknown":   "",
		"":          "",
	}
	for in, want := range cases {
		if got := mapRanobeDBStatus(in); got != want {
			t.Errorf("mapRanobeDBStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRanobeDBGetDetailReleaseStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/series/10":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":                 10,
					"title":              "Ongoing LN",
					"publication_status": "ongoing",
				},
			})
		case "/series/11":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":                 11,
					"title":              "Unknown LN",
					"publication_status": "unknown",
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
		Now:          func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) },
	}

	d1, err := adapter.GetDetail(context.Background(), "novel", "10")
	if err != nil {
		t.Fatalf("GetDetail 10 failed: %v", err)
	}
	if d1.ReleaseStatus != "releasing" {
		t.Fatalf("d1.ReleaseStatus = %q, want releasing", d1.ReleaseStatus)
	}

	d2, err := adapter.GetDetail(context.Background(), "novel", "11")
	if err != nil {
		t.Fatalf("GetDetail 11 failed: %v", err)
	}
	if d2.ReleaseStatus != "" {
		t.Fatalf("d2.ReleaseStatus = %q, want empty for unknown", d2.ReleaseStatus)
	}
}
