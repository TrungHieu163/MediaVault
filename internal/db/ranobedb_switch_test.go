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
