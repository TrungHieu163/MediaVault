package db

import (
	"path/filepath"
	"strings"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func intPtrVal(v int) *int { return &v }

// TestAttachSourceSwitch_AniListToRanobeDB_MatchesCheckedVolsAndPreservesUserData kiểm tra Yêu cầu 3:
// - Đổi nguồn từ AniList sang RanobeDB giữ nguyên các Vol đã đánh dấu (khớp theo số tập).
// - Giữ nguyên tên phụ cũ, ghi chú cá nhân, link cá nhân và tooltip của nguồn mới.
func TestAttachSourceSwitch_AniListToRanobeDB_MatchesCheckedVolsAndPreservesUserData(t *testing.T) {
	store := openTestStore(t)

	// 1. Tạo Novel ban đầu từ AniList có 4 vol, tên phụ Nhật + Anh, ghi chú & link.
	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:    "novel",
		Status:      "active",
		Source:      "anilist",
		SourceType:  "novel",
		SourceID:    "85737",
		Title:       "Re:Zero kara Hajimeru Isekai Seikatsu",
		Year:        intPtrVal(2014),
		Total:       intPtrVal(4),
		Unit:        "volume",
		Aliases:     []string{"Re:ゼロから始める異世界生活", "Re:ZERO -Starting Life in Another World-", "AniList Old Synonym"},
		Creators:    []string{"Tappei Nagatsuki"},
		Description: "AniList desc",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource anilist: %v", err)
	}

	// Đánh dấu Vol 1 và Vol 3 đã đọc; thêm ghi chú và link cá nhân.
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatalf("tick Vol 1: %v", err)
	}
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[2].UUID, true); err != nil {
		t.Fatalf("tick Vol 3: %v", err)
	}
	if _, err := store.UpdateWorkNotes(created.UUID, "Ghi chú cá nhân quý giá"); err != nil {
		t.Fatalf("UpdateWorkNotes: %v", err)
	}
	if _, err := store.AddWorkLink(created.UUID, "Đọc online", "https://example.com/rezero"); err != nil {
		t.Fatalf("AddWorkLink: %v", err)
	}

	// 2. Đổi sang nguồn RanobeDB (4 tập main + 1 tập sub, kèm tooltip tên đầy đủ).
	rdbParts := []SourcePartInput{
		{SourcePartID: "rdb-book-101", Label: "Vol 1", Tooltip: "Re: Zero kara Hajimeru Isekai Seikatsu 1"},
		{SourcePartID: "rdb-book-102", Label: "Vol 2", Tooltip: "Re: Zero kara Hajimeru Isekai Seikatsu 2"},
		{SourcePartID: "rdb-book-201", Label: "Re:Zero Tanpenshuu 1", Tooltip: "Re:Zero Tanpenshuu 1"},
		{SourcePartID: "rdb-book-103", Label: "Vol 3", Tooltip: "Re: Zero kara Hajimeru Isekai Seikatsu 3"},
		{SourcePartID: "rdb-book-104", Label: "Vol 4", Tooltip: "Re: Zero kara Hajimeru Isekai Seikatsu 4"},
	}

	updated, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero kara Hajimeru Isekai Seikatsu",
		Year:       intPtrVal(2014),
		Total:      intPtrVal(len(rdbParts)),
		Unit:       "volume",
		Aliases:    []string{"Re:ゼロから始める異世界生活", "Re:ZERO -Starting Life in Another World-"},
		Creators:   []string{"Tappei Nagatsuki"},
		Parts:      rdbParts,
		SiteURL:    "https://ranobedb.org/series/3343",
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork ranobedb: %v", err)
	}

	// Xác minh Vol 1 và Vol 3 vẫn được đánh dấu (khớp đúng sang rdb-book-101 & rdb-book-103), các tập khác chưa đánh dấu.
	if len(updated.Parts) != 5 {
		t.Fatalf("got %d parts, want 5: %+v", len(updated.Parts), updated.Parts)
	}
	wantDone := map[string]bool{
		"rdb-book-101": true,
		"rdb-book-102": false,
		"rdb-book-201": false,
		"rdb-book-103": true,
		"rdb-book-104": false,
	}
	for _, p := range updated.Parts {
		if p.Done != wantDone[p.SourcePartID] {
			t.Errorf("part %s (%s) done=%v, want %v", p.SourcePartID, p.Label, p.Done, wantDone[p.SourcePartID])
		}
		if p.Tooltip == "" {
			t.Errorf("part %s (%s) missing tooltip", p.SourcePartID, p.Label)
		}
	}

	// Xác minh tên phụ cũ từ AniList ("AniList Old Synonym") vẫn được giữ nguyên!
	foundOldAlias := false
	for _, a := range updated.Aliases {
		if a.Name == "AniList Old Synonym" {
			foundOldAlias = true
		}
	}
	if !foundOldAlias {
		t.Errorf("expected old alias 'AniList Old Synonym' to be preserved, got %+v", updated.Aliases)
	}

	// Xác minh ghi chú và link cá nhân vẫn còn nguyên.
	if updated.Notes != "Ghi chú cá nhân quý giá" {
		t.Errorf("Notes = %q, want preserved", updated.Notes)
	}
	if len(updated.Links) != 1 || updated.Links[0].URL != "https://example.com/rezero" {
		t.Errorf("Links = %+v, want preserved", updated.Links)
	}
}

// TestAttachSourceSwitch_UnmatchedCheckedVolsRequiresDecision kiểm tra Yêu cầu 3:
// Khi có Vol đã đánh dấu (done=1) không khớp được với nguồn mới, hệ thống KHÔNG tự bỏ:
// - Không truyền UnmatchedPartAction -> trả lỗi (bắt buộc hỏi người dùng).
// - Chọn "keep" -> giữ lại mục không khớp ở cuối checklist (done=1).
// - Chọn "drop" -> bỏ mục không khớp theo xác nhận người dùng.
func TestAttachSourceSwitch_UnmatchedCheckedVolsRequiresDecision(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "10001",
		Title:      "Test Novel",
		Total:      intPtrVal(5),
		Unit:       "volume",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Đánh dấu Vol 1 (khớp được) và Vol 5 (không khớp vì nguồn mới chỉ có 3 vol).
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatalf("tick Vol 1: %v", err)
	}
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[4].UUID, true); err != nil {
		t.Fatalf("tick Vol 5: %v", err)
	}

	incoming3Vols := []SourcePartInput{
		{SourcePartID: "rdb-book-1", Label: "Vol 1", Tooltip: "Test Novel 1"},
		{SourcePartID: "rdb-book-2", Label: "Vol 2", Tooltip: "Test Novel 2"},
		{SourcePartID: "rdb-book-3", Label: "Vol 3", Tooltip: "Test Novel 3"},
	}

	// 1. Kiểm tra PlanPartMigration báo đúng 1 mục khớp và 1 mục không khớp (Vol 5).
	currentDetail, err := store.GetWorkDetail(created.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail: %v", err)
	}
	plan := PlanPartMigration(currentDetail.Parts, "novel", incoming3Vols, intPtrVal(3), "volume")
	if plan.MatchedDoneCount != 1 {
		t.Fatalf("MatchedDoneCount = %d, want 1", plan.MatchedDoneCount)
	}
	if len(plan.UnmatchedDone) != 1 || plan.UnmatchedDone[0].Label != "Vol 5" {
		t.Fatalf("UnmatchedDone = %+v, want [Vol 5]", plan.UnmatchedDone)
	}

	// 2. Gọi AttachSourceToWork mà KHÔNG có quyết định (UnmatchedPartAction == "") -> PHẢI từ chối, không tự bỏ!
	_, _, err = store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "555",
		Title:      "Test Novel",
		Total:      intPtrVal(3),
		Unit:       "volume",
		Parts:      incoming3Vols,
	})
	if err == nil || !strings.Contains(err.Error(), "không khớp") {
		t.Fatalf("expected error requiring user decision on unmatched checked vols, got %v", err)
	}

	// 3. Người dùng chọn "keep" -> Vol 1 khớp (done=1) và Vol 5 được giữ lại (done=1, source_part_id trống).
	kept, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:            created.UUID,
		Source:              "ranobedb",
		SourceType:          "novel",
		SourceID:            "555",
		Title:               "Test Novel",
		Total:               intPtrVal(3),
		Unit:                "volume",
		Parts:               incoming3Vols,
		UnmatchedPartAction: "keep",
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork(keep): %v", err)
	}
	if len(kept.Parts) != 4 {
		t.Fatalf("got %d parts with keep, want 4: %+v", len(kept.Parts), kept.Parts)
	}
	if !kept.Parts[0].Done || kept.Parts[0].SourcePartID != "rdb-book-1" {
		t.Errorf("part[0] = %+v, want rdb-book-1 done=true", kept.Parts[0])
	}
	if !kept.Parts[3].Done || kept.Parts[3].Label != "Vol 5" || kept.Parts[3].SourcePartID != "" {
		t.Errorf("part[3] = %+v, want preserved Vol 5 done=true with empty source_part_id", kept.Parts[3])
	}

	// 4. Khi người dùng chủ động chọn "drop" sang nguồn khác chỉ có 2 vol -> bỏ Vol 5 theo xác nhận.
	incoming2Vols := incoming3Vols[:2]
	dropped, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:            created.UUID,
		Source:              "ranobedb",
		SourceType:          "novel",
		SourceID:            "556",
		Title:               "Test Novel",
		Total:               intPtrVal(2),
		Unit:                "volume",
		Parts:               incoming2Vols,
		UnmatchedPartAction: "drop",
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork(drop): %v", err)
	}
	if len(dropped.Parts) != 2 {
		t.Fatalf("got %d parts with drop, want 2: %+v", len(dropped.Parts), dropped.Parts)
	}
	if !dropped.Parts[0].Done || dropped.Parts[1].Done {
		t.Errorf("expected Vol 1 done=true, Vol 2 done=false, got %+v", dropped.Parts)
	}
}

// TestRefreshRanobeDB_AddsNewlyReleasedVolAndPreservesProgress kiểm tra Yêu cầu 2 ở tầng DB:
// Làm mới nguồn RanobeDB chỉ thêm tập mới phát hành, giữ nguyên tập đã tick và không hiện lại tập đã ẩn.
func TestRefreshRanobeDB_AddsNewlyReleasedVolAndPreservesProgress(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero",
		Total:      intPtrVal(2),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-101", Label: "Vol 1", Tooltip: "Re:Zero 1"},
			{SourcePartID: "rdb-book-102", Label: "Vol 2", Tooltip: "Re:Zero 2"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Tick Vol 1.
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatalf("tick Vol 1: %v", err)
	}

	// Làm mới khi tập 3 vừa phát hành -> thêm rdb-book-103 thành Vol 3, giữ Vol 1 done=true.
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: created.UUID,
		Title:    "Re:Zero",
		Total:    intPtrVal(3),
		Unit:     "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-101", Label: "Vol 1", Tooltip: "Re:Zero 1 (Updated)"},
			{SourcePartID: "rdb-book-102", Label: "Vol 2", Tooltip: "Re:Zero 2"},
			{SourcePartID: "rdb-book-103", Label: "Vol 3", Tooltip: "Re:Zero 3 (New)"},
		},
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource: %v", err)
	}
	if len(refreshed.Parts) != 3 {
		t.Fatalf("got %d parts after refresh, want 3: %+v", len(refreshed.Parts), refreshed.Parts)
	}
	if !refreshed.Parts[0].Done || refreshed.Parts[0].Tooltip != "Re:Zero 1 (Updated)" {
		t.Errorf("part[0] = %+v, want done=true and updated tooltip", refreshed.Parts[0])
	}
	if refreshed.Parts[2].SourcePartID != "rdb-book-103" || refreshed.Parts[2].Label != "Vol 3" || refreshed.Parts[2].Done {
		t.Errorf("part[2] = %+v, want newly added Vol 3 done=false", refreshed.Parts[2])
	}
}

// TestRefreshWorkSource_DeduplicatesNullSourcePartIDByVolAndSubLabel tái hiện Lỗi 1:
// - Trường hợp A: Giữ lại mục không khớp (Vol 3 done=1 và ngoại truyện "Side Story 1" done=1, source_part_id=NULL)
//   khi đổi nguồn sang RanobeDB; sau đó làm mới có Vol 3 và "Side Story 1" -> phải khớp lại vào mục cũ,
//   gán lại source_part_id, giữ nguyên done=1, không tạo bản trùng.
// - Trường hợp B: Đổi từ RanobeDB sang AniList đang ra (volumes=null -> source_part_id bị đặt NULL);
//   sau đó làm mới AniList có tổng 3 vol -> phải khớp lại Vol 1 (done=1), Vol 2 (done=0), gán lại vol-1/vol-2, không tạo trùng.
func TestRefreshWorkSource_DeduplicatesNullSourcePartIDByVolAndSubLabel(t *testing.T) {
	t.Run("keep_unmatched_then_refresh_ranobedb", func(t *testing.T) {
		store := openTestStore(t)

		created, err := store.CreateWorkFromSource(CreateFromSourceInput{
			Category:   "novel",
			Status:     "active",
			Source:     "anilist",
			SourceType: "novel",
			SourceID:   "20001",
			Title:      "Test Novel A",
			Total:      intPtrVal(3),
			Unit:       "volume",
		})
		if err != nil {
			t.Fatalf("CreateWorkFromSource: %v", err)
		}
		// Tick Vol 1 và Vol 3, thêm 1 ngoại truyện thủ công đã tick.
		if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ToggleWorkPart(created.UUID, created.Parts[2].UUID, true); err != nil {
			t.Fatal(err)
		}
		withSub, err := store.AddWorkPart(created.UUID, "Side Story 1")
		if err != nil {
			t.Fatal(err)
		}
		subUUID := withSub.Parts[len(withSub.Parts)-1].UUID
		if _, err := store.ToggleWorkPart(created.UUID, subUUID, true); err != nil {
			t.Fatal(err)
		}

		// Đổi sang RanobeDB khi mới có Vol 1, Vol 2 -> chọn "keep" giữ lại Vol 3 và Side Story 1 (source_part_id = NULL).
		_, _, err = store.AttachSourceToWork(AttachSourceInput{
			WorkUUID:   created.UUID,
			Source:     "ranobedb",
			SourceType: "novel",
			SourceID:   "5001",
			Title:      "Test Novel A",
			Total:      intPtrVal(2),
			Unit:       "volume",
			Parts: []SourcePartInput{
				{SourcePartID: "rdb-1", Label: "Vol 1", Tooltip: "Test A 1"},
				{SourcePartID: "rdb-2", Label: "Vol 2", Tooltip: "Test A 2"},
			},
			UnmatchedPartAction: "keep",
		})
		if err != nil {
			t.Fatalf("AttachSourceToWork: %v", err)
		}

		// Làm mới khi RanobeDB đã có đủ Vol 1, Vol 2, Vol 3 và Side Story 1.
		refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
			WorkUUID: created.UUID,
			Title:    "Test Novel A",
			Total:    intPtrVal(4),
			Unit:     "volume",
			Parts: []SourcePartInput{
				{SourcePartID: "rdb-1", Label: "Vol 1", Tooltip: "Test A 1"},
				{SourcePartID: "rdb-2", Label: "Vol 2", Tooltip: "Test A 2"},
				{SourcePartID: "rdb-3", Label: "Vol 3", Tooltip: "Test A 3"},
				{SourcePartID: "rdb-sub-1", Label: "Side Story 1", Tooltip: "Test A Side Story 1"},
			},
		})
		if err != nil {
			t.Fatalf("RefreshWorkSource: %v", err)
		}

		if len(refreshed.Parts) != 4 {
			t.Fatalf("got %d parts (duplicates created!), want 4: %+v", len(refreshed.Parts), refreshed.Parts)
		}

		bySPID := map[string]PartItem{}
		for _, p := range refreshed.Parts {
			bySPID[p.SourcePartID] = p
		}
		if p, ok := bySPID["rdb-3"]; !ok || !p.Done || p.Tooltip != "Test A 3" {
			t.Errorf("expected Vol 3 reclaimed with source_part_id=rdb-3 and done=true, got %+v (ok=%v)", p, ok)
		}
		if p, ok := bySPID["rdb-sub-1"]; !ok || !p.Done || p.Tooltip != "Test A Side Story 1" {
			t.Errorf("expected Side Story 1 reclaimed with source_part_id=rdb-sub-1 and done=true, got %+v (ok=%v)", p, ok)
		}
	})

	t.Run("switch_to_source_without_parts_then_refresh_anilist", func(t *testing.T) {
		store := openTestStore(t)

		created, err := store.CreateWorkFromSource(CreateFromSourceInput{
			Category:   "novel",
			Status:     "active",
			Source:     "ranobedb",
			SourceType: "novel",
			SourceID:   "6001",
			Title:      "Test Novel B",
			Total:      intPtrVal(2),
			Unit:       "volume",
			Parts: []SourcePartInput{
				{SourcePartID: "rdb-11", Label: "Vol 1"},
				{SourcePartID: "rdb-12", Label: "Vol 2"},
			},
		})
		if err != nil {
			t.Fatalf("CreateWorkFromSource: %v", err)
		}
		if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
			t.Fatal(err)
		}

		// Đổi sang AniList đang ra (Total=nil, Parts rỗng) -> source_part_id của Vol 1 & Vol 2 bị đặt NULL.
		_, _, err = store.AttachSourceToWork(AttachSourceInput{
			WorkUUID:   created.UUID,
			Source:     "anilist",
			SourceType: "novel",
			SourceID:   "30001",
			Title:      "Test Novel B",
		})
		if err != nil {
			t.Fatalf("AttachSourceToWork anilist: %v", err)
		}

		// Sau này AniList cập nhật đủ 3 vol -> làm mới không được tạo trùng Vol 1 & Vol 2.
		refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
			WorkUUID: created.UUID,
			Title:    "Test Novel B",
			Total:    intPtrVal(3),
			Unit:     "volume",
		})
		if err != nil {
			t.Fatalf("RefreshWorkSource anilist: %v", err)
		}

		if len(refreshed.Parts) != 3 {
			t.Fatalf("got %d parts (duplicates created!), want 3: %+v", len(refreshed.Parts), refreshed.Parts)
		}
		bySPID := map[string]PartItem{}
		for _, p := range refreshed.Parts {
			bySPID[p.SourcePartID] = p
		}
		if p, ok := bySPID["vol-1"]; !ok || !p.Done {
			t.Errorf("expected Vol 1 reclaimed as vol-1 with done=true, got %+v (ok=%v)", p, ok)
		}
		if p, ok := bySPID["vol-2"]; !ok || p.Done {
			t.Errorf("expected Vol 2 reclaimed as vol-2 with done=false, got %+v (ok=%v)", p, ok)
		}
		if p, ok := bySPID["vol-3"]; !ok || p.Done {
			t.Errorf("expected Vol 3 added as vol-3 with done=false, got %+v (ok=%v)", p, ok)
		}
	})
}

// TestRefreshWorkSource_OrdersPartsBySourceAndKeepsExtraAtEnd tái hiện Lỗi 2:
// Khi làm mới chèn thêm tập vào giữa (vd ngoại truyện giữa Vol 1 và Vol 2), position phải khớp đúng thứ tự
// của nguồn chứ không đẩy xuống cuối; mục người dùng giữ lại mà nguồn không có thì nằm ở cuối.
func TestRefreshWorkSource_OrdersPartsBySourceAndKeepsExtraAtEnd(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "7001",
		Title:      "Order Test LN",
		Total:      intPtrVal(2),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1", Tooltip: "Order Test 1"},
			{SourcePartID: "rdb-2", Label: "Vol 2", Tooltip: "Order Test 2"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatal(err)
	}
	// Thêm 1 mục người dùng tự giữ mà nguồn không có (done=1).
	withExtra, err := store.AddWorkPart(created.UUID, "Ngoại truyện tự thêm")
	if err != nil {
		t.Fatal(err)
	}
	extraUUID := withExtra.Parts[len(withExtra.Parts)-1].UUID
	if _, err := store.ToggleWorkPart(created.UUID, extraUUID, true); err != nil {
		t.Fatal(err)
	}

	// Làm mới: nguồn chèn "Side Story 1.5" vào giữa Vol 1 và Vol 2, đồng thời thêm Vol 3 ở sau Vol 2.
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: created.UUID,
		Title:    "Order Test LN",
		Total:    intPtrVal(4),
		Unit:     "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1", Tooltip: "Order Test 1"},
			{SourcePartID: "rdb-sub-15", Label: "Side Story 1.5", Tooltip: "Order Test 1.5"},
			{SourcePartID: "rdb-2", Label: "Vol 2", Tooltip: "Order Test 2"},
			{SourcePartID: "rdb-3", Label: "Vol 3", Tooltip: "Order Test 3"},
		},
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource: %v", err)
	}

	wantLabels := []string{"Vol 1", "Side Story 1.5", "Vol 2", "Vol 3", "Ngoại truyện tự thêm"}
	if len(refreshed.Parts) != len(wantLabels) {
		t.Fatalf("got %d parts, want %d: %+v", len(refreshed.Parts), len(wantLabels), refreshed.Parts)
	}
	for i, want := range wantLabels {
		if refreshed.Parts[i].Label != want {
			t.Errorf("part[%d].Label = %q (pos=%d), want %q (full list: %+v)",
				i, refreshed.Parts[i].Label, refreshed.Parts[i].Position, want, refreshed.Parts)
		}
	}
	if !refreshed.Parts[0].Done || !refreshed.Parts[4].Done {
		t.Errorf("expected Vol 1 and user extra part to stay done=true, got %+v", refreshed.Parts)
	}
}

// TestRefreshWorkSource_DoesNotReaddHiddenVolAfterNullSourcePartID kiểm tra Mục 5:
// Khi người dùng đã ẩn 1 Vol (hidden=1), sau đó đổi sang nguồn không có danh sách tập (source_part_id=NULL),
// rồi Làm mới có lại danh sách tập -> dòng đã ẩn phải được khớp lại, giữ hidden=1 và không tạo bản trùng hiện ra.
func TestRefreshWorkSource_DoesNotReaddHiddenVolAfterNullSourcePartID(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "8001",
		Title:      "Hidden Vol Test LN",
		Total:      intPtrVal(3),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1"},
			{SourcePartID: "rdb-2", Label: "Vol 2"},
			{SourcePartID: "rdb-3", Label: "Vol 3"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Ẩn Vol 2 (hidden = 1).
	if _, err := store.RemoveWorkPart(created.UUID, created.Parts[1].UUID); err != nil {
		t.Fatalf("RemoveWorkPart(Vol 2): %v", err)
	}

	// Đổi sang AniList đang ra (Total=nil, Parts rỗng) -> đặt source_part_id=NULL trên mọi dòng kể cả Vol 2 đang ẩn.
	if _, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "40001",
		Title:      "Hidden Vol Test LN",
	}); err != nil {
		t.Fatalf("AttachSourceToWork anilist: %v", err)
	}

	// Làm mới khi AniList có tổng 3 vol -> Vol 2 vẫn phải ẩn, chỉ hiện Vol 1 và Vol 3 (không tạo trùng Vol 2).
	refreshed, _, err := store.RefreshWorkSource(RefreshSourceInput{
		WorkUUID: created.UUID,
		Title:    "Hidden Vol Test LN",
		Total:    intPtrVal(3),
		Unit:     "volume",
	})
	if err != nil {
		t.Fatalf("RefreshWorkSource: %v", err)
	}

	if len(refreshed.Parts) != 2 {
		t.Fatalf("expected only 2 visible parts (Vol 1, Vol 3), got %d: %+v", len(refreshed.Parts), refreshed.Parts)
	}
	if refreshed.Parts[0].Label != "Vol 1" || refreshed.Parts[1].Label != "Vol 3" {
		t.Errorf("unexpected visible parts: %+v", refreshed.Parts)
	}

	// Xác minh trong DB chỉ có đúng 3 dòng parts, và dòng Vol 2 giữ hidden=1 kèm source_part_id="vol-2" + position=2.
	var totalRows, hiddenCount, pos2 int
	var spid2, label2 string
	if err := store.DB().QueryRow(`SELECT COUNT(*) FROM parts WHERE work_uuid = ?`, created.UUID).Scan(&totalRows); err != nil {
		t.Fatal(err)
	}
	if totalRows != 3 {
		t.Fatalf("expected exactly 3 total rows in parts (no duplicate), got %d", totalRows)
	}
	if err := store.DB().QueryRow(`
		SELECT position, label, COALESCE(source_part_id, ''), hidden
		FROM parts WHERE work_uuid = ? AND hidden = 1
	`, created.UUID).Scan(&pos2, &label2, &spid2, &hiddenCount); err != nil {
		t.Fatalf("expected hidden Vol 2 row preserved: %v", err)
	}
	if spid2 != "vol-2" || label2 != "Vol 2" || pos2 != 2 || hiddenCount != 1 {
		t.Errorf("unexpected hidden row state: pos=%d label=%q spid=%q hidden=%d", pos2, label2, spid2, hiddenCount)
	}
}

// TestUpdateWork_DoesNotDuplicateRanobeDBVol1 tái hiện lỗi người dùng gặp trên Your Story:
// Sau khi gắn nguồn RanobeDB (có rdb-book-45300 = Vol 1), vào Chỉnh sửa và lưu lại (in.Total = 1)
// trước đây gọi syncVolumeChecklistTx chỉ kiểm tra source_part_id = 'vol-1' nên chèn thêm một Vol 1 trùng.
func TestUpdateWork_DoesNotDuplicateRanobeDBVol1(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "completed",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "9999",
		Title:      "Your Story",
		Total:      intPtrVal(1),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-45300", Label: "Vol 1", Tooltip: "Kimi no Hanashi"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}
	if _, err := store.ToggleWorkPart(created.UUID, created.Parts[0].UUID, true); err != nil {
		t.Fatalf("tick Vol 1: %v", err)
	}

	// Lưu Chỉnh sửa với Total=1 (không đổi số vol, chỉ sửa tên/số chương/mô tả).
	updated, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "completed",
		Title:       "Your Story",
		Total:       intPtrVal(1),
		Chapters:    intPtrVal(12),
		Description: "Edited description",
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatalf("UpdateWork(total=1): %v", err)
	}
	if len(updated.Parts) != 1 {
		t.Fatalf("expected 1 part (no duplicate Vol 1!), got %d: %+v", len(updated.Parts), updated.Parts)
	}
	if updated.Parts[0].SourcePartID != "rdb-book-45300" || !updated.Parts[0].Done || updated.Parts[0].Tooltip != "Kimi no Hanashi" {
		t.Errorf("unexpected part[0]: %+v", updated.Parts[0])
	}

	// Nếu người dùng tăng Total lên 2 -> giữ nguyên Vol 1 của RanobeDB (done=1) và chỉ thêm Vol 2 mới.
	updated2, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "completed",
		Title:       "Your Story",
		Total:       intPtrVal(2),
		Chapters:    intPtrVal(12),
		Description: "Edited description",
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatalf("UpdateWork(total=2): %v", err)
	}
	if len(updated2.Parts) != 2 {
		t.Fatalf("expected 2 parts (Vol 1 + Vol 2), got %d: %+v", len(updated2.Parts), updated2.Parts)
	}
	if updated2.Parts[0].SourcePartID != "rdb-book-45300" || !updated2.Parts[0].Done {
		t.Errorf("expected Vol 1 kept from RanobeDB with done=true, got %+v", updated2.Parts[0])
	}
	if updated2.Parts[1].Label != "Vol 2" || updated2.Parts[1].SourcePartID != "vol-2" || updated2.Parts[1].Done {
		t.Errorf("expected Vol 2 added as vol-2 with done=false, got %+v", updated2.Parts[1])
	}
}

// TestUpdateWork_RanobeDBWithSubBooksDoesNotAddFakeVols kiểm tra lỗi với các bộ như 86 / Monogatari:
// Bộ có 2 tập chính + 1 ngoại truyện (sub) => ws.total = 3. Khi mở Chỉnh sửa và lưu lại (không đổi số vol),
// không được tự chèn thêm Vol 3 giả.
func TestUpdateWork_RanobeDBWithSubBooksDoesNotAddFakeVols(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "6547",
		Title:      "86 Eighty-Six",
		Total:      intPtrVal(3), // 2 tập chính + 1 ngoại truyện
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1", Tooltip: "86 Vol 1"},
			{SourcePartID: "rdb-sub-1", Label: "86 Alter.1", Tooltip: "86 Alter.1"},
			{SourcePartID: "rdb-2", Label: "Vol 2", Tooltip: "86 Vol 2"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	// Người dùng sửa ghi chú/tên trong Edit, không đổi Số vol (in.Total = 3 giống ws.total).
	updated, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        created.UUID,
		Status:      "active",
		Title:       "86 Eighty-Six (VN)",
		Total:       intPtrVal(3),
		Description: "Updated",
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatalf("UpdateWork: %v", err)
	}
	if len(updated.Parts) != 3 {
		t.Fatalf("expected exactly 3 parts (no fake Vol 3!), got %d: %+v", len(updated.Parts), updated.Parts)
	}
	if updated.Parts[0].Label != "Vol 1" || updated.Parts[1].Label != "86 Alter.1" || updated.Parts[2].Label != "Vol 2" {
		t.Errorf("unexpected parts list: %+v", updated.Parts)
	}
}

// TestSyncVolumeChecklist_ShrinkDeletesByVolNumberNotPosition kiểm tra khi giảm tổng số vol
// mà giữa chừng có ngoại truyện làm lệch position: Vol 5 (position=6) vẫn phải được giữ khi giảm tổng về 5.
func TestSyncVolumeChecklist_ShrinkDeletesByVolNumberNotPosition(t *testing.T) {
	store := openTestStore(t)

	novel, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "novel",
		Status:   "active",
		Title:    "Manual With Sub",
		Total:    intPtrVal(6),
	})
	if err != nil {
		t.Fatalf("CreateManualWork: %v", err)
	}
	// Chèn 1 ngoại truyện vào trước Vol 5 để đẩy Vol 5 sang position=6 và Vol 6 sang position=7.
	if _, err := store.DB().Exec(`
		UPDATE parts SET position = position + 1 WHERE work_uuid = ? AND position >= 5
	`, novel.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`
		INSERT INTO parts (uuid, work_uuid, position, label, tooltip, source_part_id, done, hidden)
		VALUES ('sub-mid-uuid', ?, 5, 'Ngoại truyện 1', '', NULL, 0, 0)
	`, novel.UUID); err != nil {
		t.Fatal(err)
	}

	// Giảm tổng số vol từ 6 về 5 -> chỉ xóa Vol 6, PHẢI giữ Vol 5 (dù position=6 > 5) và Ngoại truyện 1.
	res, err := store.SetWorkTotalVolumes(novel.UUID, 5)
	if err != nil {
		t.Fatalf("SetWorkTotalVolumes(5): %v", err)
	}

	hasVol5 := false
	hasVol6 := false
	hasSub := false
	for _, p := range res.Detail.Parts {
		switch p.Label {
		case "Vol 5":
			hasVol5 = true
		case "Vol 6":
			hasVol6 = true
		case "Ngoại truyện 1":
			hasSub = true
		}
	}
	if !hasVol5 {
		t.Errorf("expected Vol 5 preserved even though position=6, got %+v", res.Detail.Parts)
	}
	if hasVol6 {
		t.Errorf("expected Vol 6 deleted when shrinking total to 5, got %+v", res.Detail.Parts)
	}
	if !hasSub {
		t.Errorf("expected side story preserved, got %+v", res.Detail.Parts)
	}
}

// TestAttachSourceSwitch_KeepTagsPreservesOldSourceTags tái hiện lỗi khi đổi nguồn AniList -> RanobeDB
// có tick "Giữ" ở trường Thể loại & Tag: trước đây set tags_locked=1 nhưng quên chép current.Tags sang
// origin='user' nên toàn bộ tag cũ biến mất và giao diện hiện "Chưa có tag nào.".
func TestAttachSourceSwitch_KeepTagsPreservesOldSourceTags(t *testing.T) {
	store := openTestStore(t)

	created, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "98610",
		Title:      "86: Eighty Six",
		Tags:       []string{"Action", "Drama", "Dystopian", "Class Struggle"},
		Total:      intPtrVal(14),
		Unit:       "volume",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}
	if _, err := store.AddWorkUserTag(created.UUID, "Yêu thích"); err != nil {
		t.Fatalf("AddWorkUserTag: %v", err)
	}

	// Đổi sang RanobeDB với KeepFields=["tags"].
	switched, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:   created.UUID,
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "6547",
		Title:      "86 Eighty-Six",
		Tags:       []string{"Action", "Sci-Fi", "Anime Tie-in"},
		KeepFields: []string{"tags"},
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork: %v", err)
	}

	// Toàn bộ 4 tag AniList phải được giữ riêng trong Tags (origin='locked_source'),
	// còn tag tự đặt "Yêu thích" phải nằm tách biệt trong UserTags (origin='user').
	gotTags := map[string]bool{}
	for _, tg := range switched.Tags {
		gotTags[tg] = true
	}
	for _, want := range []string{"Action", "Drama", "Dystopian", "Class Struggle"} {
		if !gotTags[want] {
			t.Errorf("expected kept source tag %q in Tags after switch, got Tags=%v UserTags=%v", want, switched.Tags, switched.UserTags)
		}
	}
	if len(switched.UserTags) != 1 || switched.UserTags[0] != "Yêu thích" {
		t.Errorf("expected UserTags to remain strictly personal ['Yêu thích'], got %v", switched.UserTags)
	}

	// Khi hoàn tác trường tags (offline): phải quay về đúng 3 tag gốc của RanobeDB,
	// xóa sạch tag nguồn cũ bị khóa và giữ nguyên tag cá nhân "Yêu thích".
	unlocked, _, err := store.UnlockWorkField(created.UUID, "tags")
	if err != nil {
		t.Fatalf("UnlockWorkField(tags): %v", err)
	}
	if len(unlocked.Tags) != 3 {
		t.Errorf("expected 3 RanobeDB tags after unlock, got %v", unlocked.Tags)
	}
	if len(unlocked.UserTags) != 1 || unlocked.UserTags[0] != "Yêu thích" {
		t.Errorf("expected UserTags ['Yêu thích'] preserved without leaked old source tags after unlock, got %v", unlocked.UserTags)
	}
}
