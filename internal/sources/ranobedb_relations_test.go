package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRanobeDBGetRelatedWorks_BothDirections(t *testing.T) {
	// Khớp chính xác dữ liệu thật từ RanobeDB API v0:
	// - Index OT (#490) -> Index NT (#1839): sequel ("Phần tiếp theo")
	// - Index NT (#1839) -> Index OT (#490): prequel ("Phần trước")
	// - Re:Zero (#3343) -> Short Story (#4120): side story ("Ngoại truyện")
	// - Short Story (#4120) -> Re:Zero (#3343): main story ("Bản gốc")
	// - Re:Zero (#3343) -> Re:ZERO Ex (#4628): spin-off ("Ngoại truyện")
	// - Re:ZERO Ex (#4628) -> Re:Zero (#3343): parent story ("Bản gốc")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/series/490":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":    490,
					"title": "A Certain Magical Index",
					"child_series": []map[string]any{
						{"id": 1839, "title": "A Certain Magical Index NT", "relation_type": "sequel"},
					},
				},
			})
		case "/series/1839":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":    1839,
					"title": "A Certain Magical Index NT",
					"child_series": []map[string]any{
						{"id": 490, "title": "A Certain Magical Index", "relation_type": "prequel"},
					},
				},
			})
		case "/series/3343":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":         3343,
					"title":      "Re:ZERO -Starting Life in Another World-",
					"anilist_id": 85737,
					"child_series": []map[string]any{
						{"id": 4120, "title": "Re:ZERO Short Story Collection", "relation_type": "side story"},
						{"id": 4628, "title": "Re:ZERO Ex", "relation_type": "spin-off"},
					},
				},
			})
		case "/series/4120":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":    4120,
					"title": "Re:ZERO Short Story Collection",
					"child_series": []map[string]any{
						{"id": 3343, "title": "Re:ZERO -Starting Life in Another World-", "relation_type": "main story"},
					},
				},
			})
		case "/series/4628":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"series": map[string]any{
					"id":    4628,
					"title": "Re:ZERO Ex",
					"child_series": []map[string]any{
						{"id": 3343, "title": "Re:ZERO -Starting Life in Another World-", "relation_type": "parent story"},
					},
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
		Now:          func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) },
	}

	// 1. Prequel <-> Sequel (cả hai chiều)
	otRel, _, err := adapter.GetRelatedWorksWithAniListID(context.Background(), "novel", "490")
	if err != nil || len(otRel) != 1 || otRel[0].RelationCode != "SEQUEL" || otRel[0].RelationLabel != "Phần tiếp theo" {
		t.Fatalf("Index OT -> NT: got %+v, err=%v", otRel, err)
	}
	ntRel, _, err := adapter.GetRelatedWorksWithAniListID(context.Background(), "novel", "1839")
	if err != nil || len(ntRel) != 1 || ntRel[0].RelationCode != "PREQUEL" || ntRel[0].RelationLabel != "Phần trước" {
		t.Fatalf("Index NT -> OT: got %+v, err=%v", ntRel, err)
	}

	// 2. Main -> Side story / Spin-off (kèm anilist_id)
	rzRel, rzAniID, err := adapter.GetRelatedWorksWithAniListID(context.Background(), "novel", "3343")
	if err != nil || rzAniID != "85737" || len(rzRel) != 2 {
		t.Fatalf("Re:Zero -> children: got %+v, aniID=%q, err=%v", rzRel, rzAniID, err)
	}
	if rzRel[0].RelationCode != "SIDE_STORY" || rzRel[0].RelationLabel != "Ngoại truyện" {
		t.Fatalf("Re:Zero -> Short Story: got %+v", rzRel[0])
	}
	if rzRel[1].RelationCode != "SPIN_OFF" || rzRel[1].RelationLabel != "Ngoại truyện" {
		t.Fatalf("Re:Zero -> Ex: got %+v", rzRel[1])
	}

	// 3. Side story -> Main story & Spin-off -> Parent story (chiều ngược lại)
	ssRel, _, err := adapter.GetRelatedWorksWithAniListID(context.Background(), "novel", "4120")
	if err != nil || len(ssRel) != 1 || ssRel[0].RelationCode != "PARENT" || ssRel[0].RelationLabel != "Bản gốc" {
		t.Fatalf("Short Story -> Re:Zero: got %+v, err=%v", ssRel, err)
	}
	exRel, _, err := adapter.GetRelatedWorksWithAniListID(context.Background(), "novel", "4628")
	if err != nil || len(exRel) != 1 || exRel[0].RelationCode != "PARENT" || exRel[0].RelationLabel != "Bản gốc" {
		t.Fatalf("Ex -> Re:Zero: got %+v, err=%v", exRel, err)
	}
}
