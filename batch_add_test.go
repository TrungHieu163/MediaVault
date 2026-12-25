package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/paths"
	"mediavault/internal/sources"
)

// 1x1 PNG hợp lệ dùng làm ảnh bìa giả trong unit test.
const testTinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func newBatchTestApp(t *testing.T, anilistEndpoint string) *App {
	t.Helper()

	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	coversDir := filepath.Join(dataDir, "covers")
	backupsDir := filepath.Join(dataDir, "backups")
	for _, dir := range []string{dataDir, coversDir, backupsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	appPaths := paths.AppPaths{
		BaseDir:    base,
		DataDir:    dataDir,
		DBPath:     filepath.Join(dataDir, "library.db"),
		ConfigPath: filepath.Join(dataDir, "config.json"),
		CoversDir:  coversDir,
		BackupsDir: backupsDir,
	}

	store, err := db.Open(appPaths.DBPath, appPaths.BackupsDir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	app := NewApp(appPaths, store, "test", 2)
	app.coverClient = &http.Client{Timeout: 5 * time.Second}
	if anilistEndpoint != "" {
		app.anilist = &sources.AniListAdapter{
			Endpoint: anilistEndpoint,
			Client:   &http.Client{Timeout: 5 * time.Second},
		}
	}
	return app
}

func withZeroBatchGaps(t *testing.T) {
	t.Helper()
	origAni := batchAniListGap
	origAniLow := batchAniListLowGap
	origRDB := batchRanobeDBGap
	origRAWG := batchRAWGGap
	batchAniListGap = 0
	batchAniListLowGap = 0
	batchRanobeDBGap = 0
	batchRAWGGap = 0
	t.Cleanup(func() {
		batchAniListGap = origAni
		batchAniListLowGap = origAniLow
		batchRanobeDBGap = origRDB
		batchRAWGGap = origRAWG
	})
}

func TestParseBatchLines(t *testing.T) {
	// Lọc bỏ dòng trống, cắt chuỗi có newline bên trong.
	lines, err := ParseBatchLines([]string{"  Chainsaw Man \r\n\n  Frieren  ", "", "   ", "Dungeon Meshi"})
	if err != nil {
		t.Fatalf("ParseBatchLines unexpected error: %v", err)
	}
	want := []string{"Chainsaw Man", "Frieren", "Dungeon Meshi"}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines (%v), want %d", len(lines), lines, len(want))
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line[%d] = %q, want %q", i, lines[i], want[i])
		}
	}

	// Trống hoàn toàn -> lỗi.
	if _, err := ParseBatchLines([]string{"", "   \n\t "}); err == nil {
		t.Fatalf("expected error for empty input")
	}

	// Vượt quá 50 dòng -> lỗi.
	over := make([]string, MaxBatchAddLines+1)
	for i := range over {
		over[i] = fmt.Sprintf("Work %d", i+1)
	}
	if _, err := ParseBatchLines(over); err == nil {
		t.Fatalf("expected error for %d lines (max %d)", len(over), MaxBatchAddLines)
	}

	// Đúng 50 dòng -> hợp lệ.
	exact := over[:MaxBatchAddLines]
	got, err := ParseBatchLines(exact)
	if err != nil {
		t.Fatalf("expected 50 lines to succeed, got error: %v", err)
	}
	if len(got) != MaxBatchAddLines {
		t.Fatalf("got %d lines, want %d", len(got), MaxBatchAddLines)
	}
}

func TestBatchSearchNames_FindsMarksExistingAndIsolatesErrors(t *testing.T) {
	withZeroBatchGaps(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		q, _ := body.Variables["q"].(string)
		switch q {
		case "Frieren":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{
						"media": []map[string]any{
							{
								"id":       154587,
								"type":     "ANIME",
								"format":   "TV",
								"siteUrl":  "https://anilist.co/anime/154587",
								"title":    map[string]any{"romaji": "Sousou no Frieren", "english": "Frieren", "native": "葬送のフリーレン"},
								"startDate": map[string]any{"year": 2023},
								"episodes": 28,
							},
							{
								"id":       182255,
								"type":     "ANIME",
								"format":   "TV",
								"siteUrl":  "https://anilist.co/anime/182255",
								"title":    map[string]any{"romaji": "Sousou no Frieren 2nd Season"},
								"startDate": map[string]any{"year": 2026},
							},
						},
					},
				},
			})
		case "NonExistentXYZ":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{"media": []any{}},
				},
			})
		case "BrokenTitle":
			http.Error(w, "upstream failure", http.StatusInternalServerError)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"Page": map[string]any{"media": []any{}},
				},
			})
		}
	}))
	defer srv.Close()

	app := newBatchTestApp(t, srv.URL)

	// Thêm sẵn Frieren (#154587) vào thư viện để kiểm tra gắn cờ AlreadyInDB.
	_, err := app.store.CreateWorkFromSource(db.CreateFromSourceInput{
		Category: "anime",
		Status:   "completed",
		Source:   "anilist",
		SourceID: "154587",
		Title:    "Sousou no Frieren",
	})
	if err != nil {
		t.Fatalf("seed existing work: %v", err)
	}

	res, err := app.BatchSearchNames("anime", "", []string{"Frieren", "BrokenTitle", "NonExistentXYZ"})
	if err != nil {
		t.Fatalf("BatchSearchNames failed: %v", err)
	}
	if res.Canceled {
		t.Fatalf("expected Canceled=false")
	}
	if len(res.Rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(res.Rows))
	}

	// Dòng 0: Frieren có 2 kết quả, kết quả đầu tiên AlreadyInDB=true, kết quả 2 AlreadyInDB=false.
	r0 := res.Rows[0]
	if r0.SearchError != "" || len(r0.Results) != 2 {
		t.Fatalf("row 0 unexpected: err=%q len=%d", r0.SearchError, len(r0.Results))
	}
	if !r0.Results[0].AlreadyInDB {
		t.Errorf("expected row 0 result[0] AlreadyInDB=true")
	}
	if r0.Results[1].AlreadyInDB {
		t.Errorf("expected row 0 result[1] AlreadyInDB=false")
	}

	// Dòng 1: lỗi API nhưng không làm hỏng dòng 0 và dòng 2.
	r1 := res.Rows[1]
	if r1.SearchError == "" {
		t.Errorf("expected row 1 SearchError to be non-empty")
	}

	// Dòng 2: không tìm thấy -> Results rỗng, không lỗi.
	r2 := res.Rows[2]
	if r2.SearchError != "" || len(r2.Results) != 0 {
		t.Errorf("row 2 unexpected: err=%q len=%d", r2.SearchError, len(r2.Results))
	}

	// Kiểm tra bước tìm kiếm không tự thêm gì vào database (chỉ còn 1 bộ seed ban đầu).
	counts, err := app.store.GetCounts("all")
	if err != nil {
		t.Fatalf("GetCounts: %v", err)
	}
	if counts.Total != 1 {
		t.Errorf("search must not write to DB: got total=%d, want 1", counts.Total)
	}
}

func TestBatchSearchNames_MissingRAWGKeyFailsUpfront(t *testing.T) {
	withZeroBatchGaps(t)
	app := newBatchTestApp(t, "")
	if _, err := app.BatchSearchNames("game", "", []string{"Persona 3 Reload"}); err == nil {
		t.Fatalf("expected upfront error when RAWG API key is missing")
	}
}

func TestBatchSearchNames_CancelMidSearch(t *testing.T) {
	withZeroBatchGaps(t)

	var calls int32
	var app *App

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			// Sau khi hoàn tất dòng đầu, hủy tiến trình trước dòng thứ 2.
			app.CancelBatchAdd()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Page": map[string]any{
					"media": []map[string]any{
						{
							"id":      1000 + int(n),
							"type":    "ANIME",
							"format":  "TV",
							"siteUrl": "https://anilist.co/anime/1001",
							"title":   map[string]any{"romaji": fmt.Sprintf("Anime %d", n)},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	app = newBatchTestApp(t, srv.URL)

	res, err := app.BatchSearchNames("anime", "", []string{"First", "Second", "Third"})
	if err != nil {
		t.Fatalf("BatchSearchNames returned error on cancel: %v", err)
	}
	if !res.Canceled {
		t.Fatalf("expected res.Canceled=true")
	}
	if len(res.Rows) != 3 {
		t.Fatalf("got %d rows, want 3 (including remaining canceled rows)", len(res.Rows))
	}
	if gotCalls := atomic.LoadInt32(&calls); gotCalls != 1 {
		t.Errorf("expected exactly 1 API call before cancel, got %d", gotCalls)
	}
	if !res.Rows[2].Canceled {
		t.Errorf("expected remaining row[2].Canceled=true")
	}
}

func TestBatchCommitAdd_MixedActionsAndErrorIsolation(t *testing.T) {
	withZeroBatchGaps(t)

	pngBytes, err := base64.StdEncoding.DecodeString(testTinyPNG)
	if err != nil {
		t.Fatalf("decode tiny png: %v", err)
	}

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/cover/") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		idFloat, _ := body.Variables["id"].(float64)
		id := int(idFloat)
		if id == 999999 {
			http.Error(w, "not found", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":          id,
					"type":        "ANIME",
					"format":      "TV",
					"siteUrl":     fmt.Sprintf("https://anilist.co/anime/%d", id),
					"title":       map[string]any{"romaji": "Dungeon Meshi", "english": "Delicious in Dungeon"},
					"startDate":   map[string]any{"year": 2024},
					"episodes":    24,
					"description": "Cooking in a dungeon.",
					"coverImage":  map[string]any{"extraLarge": srvURL + "/cover/153518.png"},
					"genres":      []string{"Adventure", "Comedy"},
				},
			},
		})
	}))
	defer srv.Close()
	srvURL = srv.URL

	app := newBatchTestApp(t, srv.URL)

	commitRes, err := app.BatchCommitAdd(BatchCommitRequest{
		Category: "anime",
		Rows: []BatchCommitRow{
			{
				Index:    0,
				Query:    "Dungeon Meshi",
				Action:   "source",
				Category: "anime",
				Status:   "completed",
				Source:   "anilist",
				SourceID: "153518",
				Title:    "Dungeon Meshi",
			},
			{
				Index:    1,
				Query:    "Broken Entry",
				Action:   "source",
				Category: "anime",
				Status:   "planned",
				Source:   "anilist",
				SourceID: "999999", // server trả 500 -> phải lỗi riêng dòng này
				Title:    "Broken Entry",
			},
			{
				Index:    2,
				Query:    "Skipped Title",
				Action:   "skip",
				Category: "anime",
				Status:   "active",
			},
			{
				Index:           3,
				Query:           "My Indie Game",
				Action:          "manual",
				Category:        "game",
				Status:          "active",
				Title:           "My Indie Game",
				PlayedPlatforms: []string{"PC", "Nintendo Switch"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BatchCommitAdd failed: %v", err)
	}

	if commitRes.Added != 2 || commitRes.Skipped != 1 || commitRes.Failed != 1 {
		t.Fatalf("got Added=%d Skipped=%d Failed=%d, want 2/1/1 (items=%+v)",
			commitRes.Added, commitRes.Skipped, commitRes.Failed, commitRes.Items)
	}

	// Xác minh dòng 0 (source) đã lưu kèm ảnh bìa tải cục bộ.
	if commitRes.Items[0].Outcome != "added" || commitRes.Items[0].WorkUUID == "" {
		t.Fatalf("row 0 expected added with uuid, got %+v", commitRes.Items[0])
	}
	d0, err := app.store.GetWorkDetail(commitRes.Items[0].WorkUUID)
	if err != nil {
		t.Fatalf("GetWorkDetail row 0: %v", err)
	}
	if d0.CoverFile == "" {
		t.Errorf("expected row 0 cover file to be downloaded and saved")
	} else {
		coverPath := filepath.Join(app.paths.CoversDir, d0.CoverFile)
		if _, statErr := os.Stat(coverPath); statErr != nil {
			t.Errorf("expected cover file at %s: %v", coverPath, statErr)
		}
	}

	// Xác minh dòng 1 thất bại nhưng không chặn dòng 3.
	if commitRes.Items[1].Outcome != "failed" || commitRes.Items[1].Error == "" {
		t.Errorf("row 1 expected failed with error, got %+v", commitRes.Items[1])
	}

	// Xác minh dòng 2 bỏ qua.
	if commitRes.Items[2].Outcome != "skipped" {
		t.Errorf("row 2 expected skipped, got %+v", commitRes.Items[2])
	}

	// Xác minh dòng 3 (manual game) lưu đúng tên & hệ máy đã chơi.
	if commitRes.Items[3].Outcome != "added" || commitRes.Items[3].WorkUUID == "" {
		t.Fatalf("row 3 expected added with uuid, got %+v", commitRes.Items[3])
	}
	d3, err := app.store.GetWorkDetail(commitRes.Items[3].WorkUUID)
	if err != nil {
		t.Fatalf("GetWorkDetail row 3: %v", err)
	}
	if d3.Title != "My Indie Game" || d3.Category != "game" {
		t.Errorf("row 3 unexpected title/category: %q / %q", d3.Title, d3.Category)
	}
	if len(d3.Platforms) != 2 {
		t.Errorf("row 3 expected 2 played platforms, got %+v", d3.Platforms)
	}
}

func TestBatchCommitAdd_MarkCompletedFull(t *testing.T) {
	withZeroBatchGaps(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":       153518,
					"type":     "ANIME",
					"format":   "TV",
					"siteUrl":  "https://anilist.co/anime/153518",
					"title":    map[string]any{"romaji": "Dungeon Meshi"},
					"episodes": 24,
				},
			},
		})
	}))
	defer srv.Close()

	app := newBatchTestApp(t, srv.URL)

	res, err := app.BatchCommitAdd(BatchCommitRequest{
		Category:          "anime",
		MarkCompletedFull: true,
		Rows: []BatchCommitRow{
			{
				Index:    0,
				Query:    "Dungeon Meshi",
				Action:   "source",
				Category: "anime",
				Status:   "completed",
				Source:   "anilist",
				SourceID: "153518",
				Title:    "Dungeon Meshi",
			},
		},
	})
	if err != nil {
		t.Fatalf("BatchCommitAdd(MarkCompletedFull): %v", err)
	}
	if res.Added != 1 {
		t.Fatalf("got Added=%d, want 1", res.Added)
	}
	d, err := app.store.GetWorkDetail(res.Items[0].WorkUUID)
	if err != nil {
		t.Fatalf("GetWorkDetail: %v", err)
	}
	if d.Status != "completed" || d.Progress != 24 {
		t.Errorf("expected status=completed progress=24, got %q/%d", d.Status, d.Progress)
	}
}

func TestBatchCommitAdd_ReportsMarkWorkProgressCompleteError(t *testing.T) {
	withZeroBatchGaps(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":       153518,
					"type":     "ANIME",
					"format":   "TV",
					"siteUrl":  "https://anilist.co/anime/153518",
					"title":    map[string]any{"romaji": "Dungeon Meshi"},
					"episodes": 24,
				},
			},
		})
	}))
	defer srv.Close()

	app := newBatchTestApp(t, srv.URL)

	// Gây lỗi có chủ đích khi MarkWorkProgressComplete cập nhật works.progress.
	if _, err := app.store.DB().Exec(`
		CREATE TRIGGER fail_mark_progress
		BEFORE UPDATE OF progress ON works
		BEGIN
			SELECT RAISE(ABORT, 'simulated progress update error');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	res, err := app.BatchCommitAdd(BatchCommitRequest{
		Category:          "anime",
		MarkCompletedFull: true,
		Rows: []BatchCommitRow{
			{
				Index:    0,
				Query:    "Dungeon Meshi",
				Action:   "source",
				Category: "anime",
				Status:   "completed",
				Source:   "anilist",
				SourceID: "153518",
				Title:    "Dungeon Meshi",
			},
		},
	})
	if err != nil {
		t.Fatalf("BatchCommitAdd returned top-level error: %v", err)
	}
	// Tác phẩm ĐÃ được thêm vào DB -> phải tính là Added=1, Failed=0, kèm cảnh báo trong Error để không khiến người dùng thêm trùng.
	if res.Added != 1 || res.Failed != 0 {
		t.Fatalf("expected Added=1 Failed=0 with warning when MarkWorkProgressComplete fails, got Added=%d Failed=%d (items=%+v)",
			res.Added, res.Failed, res.Items)
	}
	if len(res.Items) != 1 || res.Items[0].Outcome != "added" || res.Items[0].WorkUUID == "" ||
		!strings.Contains(res.Items[0].Error, "Đã thêm nhưng không đánh dấu tiến độ hết được") ||
		!strings.Contains(res.Items[0].Error, "simulated progress update error") {
		t.Fatalf("expected added item with warning message, got %+v", res.Items)
	}
}

func TestBatchCommitAdd_CancelRightAfterDBInsertStillMarksCompleteAndRecords(t *testing.T) {
	withZeroBatchGaps(t)

	var app *App
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":       153518 + int(n),
					"type":     "ANIME",
					"format":   "TV",
					"siteUrl":  "https://anilist.co/anime/153519",
					"title":    map[string]any{"romaji": fmt.Sprintf("Anime %d", n)},
					"episodes": 12,
				},
			},
		})
	}))
	defer srv.Close()

	app = newBatchTestApp(t, srv.URL)
	// Gắn trigger SQLite để kích hoạt CancelBatchAdd ngay sau khi INSERT works dòng 1 hoàn tất -> mô phỏng hủy sát nút.
	// Cách đơn giản hơn: hủy ngay sau khi đọc response ở HTTP handler (vẫn kịp ghi DB vì CreateWorkFromSource không dùng ctx).
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"Media": map[string]any{
					"id":       200000 + int(n),
					"type":     "ANIME",
					"format":   "TV",
					"siteUrl":  "https://anilist.co/anime/200001",
					"title":    map[string]any{"romaji": "Race Cancel Anime"},
					"episodes": 12,
				},
			},
		})
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if n == 1 {
			// Gọi hủy ngay sau khi gửi xong HTTP response cho dòng 1.
			go func() {
				time.Sleep(1 * time.Millisecond)
				app.CancelBatchAdd()
			}()
		}
	}))
	defer srv2.Close()
	app.anilist = &sources.AniListAdapter{
		Endpoint: srv2.URL,
		Client:   srv2.Client(),
	}

	res, err := app.BatchCommitAdd(BatchCommitRequest{
		Category:          "anime",
		MarkCompletedFull: true,
		Rows: []BatchCommitRow{
			{Index: 0, Query: "First", Action: "source", Category: "anime", Status: "completed", Source: "anilist", SourceID: "200001"},
			{Index: 1, Query: "Second", Action: "source", Category: "anime", Status: "completed", Source: "anilist", SourceID: "200002"},
		},
	})
	if err != nil {
		t.Fatalf("BatchCommitAdd failed: %v", err)
	}

	// Nếu dòng 1 đã được ghi vào DB thì res.Added PHẢI ghi nhận nó và tiến độ PHẢI được đánh dấu 12/12!
	works, _ := app.store.ListWorks("anime", "all", "")
	if len(works) != res.Added {
		t.Fatalf("DB has %d works but BatchCommitResult reported Added=%d (items=%+v)", len(works), res.Added, res.Items)
	}
	for _, w := range works {
		if w.Progress != 12 {
			t.Errorf("expected work %q marked complete (12/12), got %d", w.Title, w.Progress)
		}
	}
}
