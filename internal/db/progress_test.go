package db

import (
	"path/filepath"
	"testing"
)

func TestAnimeCounterIncrementAndSuggestComplete(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	ep2 := 2
	anime, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "anime",
		Status:   "active",
		Title:    "Short OVA",
		Total:    &ep2,
	})
	if err != nil {
		t.Fatal(err)
	}

	// +1 lần 1 -> 1/2, chưa gợi ý hoàn thành.
	r1, err := store.IncrementWorkProgress(anime.UUID)
	if err != nil {
		t.Fatalf("increment 1 failed: %v", err)
	}
	if r1.Detail.Progress != 1 || r1.SuggestComplete || r1.Detail.Status != "active" {
		t.Fatalf("unexpected r1: progress=%d suggest=%v status=%s", r1.Detail.Progress, r1.SuggestComplete, r1.Detail.Status)
	}

	// +1 lần 2 -> 2/2, gợi ý chuyển sang Đã hoàn thành nhưng KHÔNG tự đổi status!
	r2, err := store.IncrementWorkProgress(anime.UUID)
	if err != nil {
		t.Fatalf("increment 2 failed: %v", err)
	}
	if r2.Detail.Progress != 2 || !r2.SuggestComplete || r2.Detail.Status != "active" {
		t.Fatalf("unexpected r2: progress=%d suggest=%v status=%s", r2.Detail.Progress, r2.SuggestComplete, r2.Detail.Status)
	}

	// +1 lần 3 khi đã đủ tổng -> phải từ chối.
	if _, err := store.IncrementWorkProgress(anime.UUID); err == nil {
		t.Fatalf("expected increment past total to fail")
	}
}

func TestNovelChecklistAutoCreatedAndIncrementMarksFirstUnchecked(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	vol3 := 3
	novel, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "novel",
		Status:   "active",
		Title:    "Short Light Novel",
		Total:    &vol3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(novel.Parts) != 3 || novel.Parts[0].Label != "Vol 1" || novel.Parts[2].Label != "Vol 3" {
		t.Fatalf("expected auto-created Vol 1..3 checklist, got %+v", novel.Parts)
	}

	// Tick Vol 2 trước, rồi bấm +1 phải tick Vol 1 (mục đầu tiên chưa tick).
	if _, err := store.ToggleWorkPart(novel.UUID, novel.Parts[1].UUID, true); err != nil {
		t.Fatal(err)
	}
	r1, err := store.IncrementWorkProgress(novel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if !r1.Detail.Parts[0].Done || !r1.Detail.Parts[1].Done || r1.Detail.Parts[2].Done || r1.SuggestComplete {
		t.Fatalf("expected Vol 1 & Vol 2 done, Vol 3 pending; got %+v", r1.Detail.Parts)
	}

	// Bấm +1 lần nữa -> tick Vol 3 -> đủ 3/3 -> gợi ý hoàn thành (không tự đổi trạng thái).
	r2, err := store.IncrementWorkProgress(novel.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Detail.Parts[2].Done || !r2.SuggestComplete || r2.Detail.Status != "active" {
		t.Fatalf("expected all done + suggestComplete=true + status still active; got %+v", r2)
	}

	// Giảm tổng vol xuống 2 KHÔNG ĐƯỢC xóa Vol 3 vì Vol 3 đã tick done=1!
	vol2 := 2
	edited, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        novel.UUID,
		Status:      "active",
		Title:       "Short Light Novel",
		Total:       &vol2,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(edited.Parts) != 3 {
		t.Fatalf("done Vol 3 must never be deleted when reducing total, got %d parts", len(edited.Parts))
	}
}

func TestGameDLCHideSourcePartAndIncrement(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	game, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "game",
		Status:     "active",
		Source:     "rawg",
		SourceType: "game",
		SourceID:   "3328",
		Title:      "The Witcher 3",
		Parts: []SourcePartInput{
			{SourcePartID: "257255", Label: "The Witcher 3 - Complete Edition"},
			{SourcePartID: "43050", Label: "Hearts of Stone"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ẩn bản Complete Edition (source_part_id != "") -> chỉ còn 1 DLC hiển thị.
	afterHide, err := store.RemoveWorkPart(game.UUID, game.Parts[0].UUID)
	if err != nil {
		t.Fatalf("RemoveWorkPart failed: %v", err)
	}
	if len(afterHide.Parts) != 1 || afterHide.Parts[0].Label != "Hearts of Stone" {
		t.Fatalf("expected only Hearts of Stone visible, got %+v", afterHide.Parts)
	}

	// Bấm +1 -> tick Hearts of Stone -> gợi ý hoàn thành.
	res, err := store.IncrementWorkProgress(game.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Detail.Parts[0].Done || !res.SuggestComplete {
		t.Fatalf("expected Hearts of Stone done and suggestComplete=true, got %+v", res)
	}

	// Không cho xóa/ẩn DLC đang được đánh dấu hoàn thành.
	if _, err := store.RemoveWorkPart(game.UUID, res.Detail.Parts[0].UUID); err == nil {
		t.Fatalf("expected removing a done part to be blocked")
	}

	// ListWorks trả về đúng PartsTotal=1, PartsDone=1 để hiện ở Master List.
	list, err := store.ListWorks("game", "all", "")
	if err != nil || len(list) != 1 || list[0].PartsTotal != 1 || list[0].PartsDone != 1 {
		t.Fatalf("unexpected summary parts counts: %+v err=%v", list, err)
	}
}

func TestWorkSummaryChaptersAndClearingVolumesPrunesUncheckedParts(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// 1. Manga nhập tay chỉ có Số chap (không có Số vol): WorkSummary phải trả đúng Chapters=80, Total=nil.
	ch80 := 80
	manualManga, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "manga",
		Status:   "active",
		Title:    "Manual Chapter Manga",
		Chapters: &ch80,
	})
	if err != nil {
		t.Fatal(err)
	}
	summaries, err := store.QueryWorks(ListWorksFilter{Category: "manga"})
	if err != nil || len(summaries) != 1 || summaries[0].UUID != manualManga.UUID {
		t.Fatalf("QueryWorks failed: %+v err=%v", summaries, err)
	}
	if summaries[0].Total != nil || summaries[0].Chapters == nil || *summaries[0].Chapters != 80 {
		t.Fatalf("expected WorkSummary Total=nil Chapters=80, got Total=%v Chapters=%v", summaries[0].Total, summaries[0].Chapters)
	}

	// 2. Bản ghi nguồn kiểu cũ (ws.unit='chapter', ws.total=50, ws.chapters=NULL):
	// GetWorkDetail & QueryWorks phải trả Total=nil, Chapters=50; khi đổi tổng chap sang 60 phải đồng bộ cả hai.
	ch50 := 50
	legacy, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "manga",
		Status:     "active",
		Source:     "anilist",
		SourceType: "manga",
		SourceID:   "50505",
		Title:      "Legacy Chapter Manga",
		Total:      &ch50,
		Unit:       "chapter",
	})
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Total != nil || legacy.Chapters == nil || *legacy.Chapters != 50 {
		t.Fatalf("expected legacy Total=nil Chapters=50, got Total=%v Chapters=%v", legacy.Total, legacy.Chapters)
	}
	afterSet60, err := store.SetWorkTotalChapters(legacy.UUID, 60)
	if err != nil {
		t.Fatal(err)
	}
	if afterSet60.Detail.Total != nil || afterSet60.Detail.Chapters == nil || *afterSet60.Detail.Chapters != 60 {
		t.Fatalf("expected detail Total=nil Chapters=60, got Total=%v Chapters=%v", afterSet60.Detail.Total, afterSet60.Detail.Chapters)
	}
	listAll, err := store.ListWorks("manga", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range listAll {
		if it.UUID == legacy.UUID {
			if it.Total != nil || it.Chapters == nil || *it.Chapters != 60 {
				t.Fatalf("expected summary Total=nil Chapters=60 for legacy after edit, got Total=%v Chapters=%v", it.Total, it.Chapters)
			}
		}
	}

	// 3. Novel có cả Vol (26) và Chap (334): sau khi cập nhật tiến độ chương (unit='chapter'),
	// Total vẫn phải giữ nguyên 26 (không bị ẩn mất Số vol).
	vol26, ch334 := 26, 334
	mt, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "85470",
		Title:      "Mushoku Tensei",
		Total:      &vol26,
		Chapters:   &ch334,
		Unit:       "volume",
	})
	if err != nil {
		t.Fatal(err)
	}
	mtProg, err := store.SetWorkProgress(mt.UUID, 12, "chapter")
	if err != nil {
		t.Fatal(err)
	}
	if mtProg.Detail.Total == nil || *mtProg.Detail.Total != 26 || mtProg.Detail.Chapters == nil || *mtProg.Detail.Chapters != 334 {
		t.Fatalf("expected Total=26 and Chapters=334 preserved after chapter progress update, got Total=%v Chapters=%v", mtProg.Detail.Total, mtProg.Detail.Chapters)
	}

	// 4. Xóa trắng Số vol (Total=nil) trong UpdateWork phải dọn sạch các ô Vol chưa tick (done=0)
	// nhưng tuyệt đối giữ nguyên ô Vol đã tick (done=1).
	vol4 := 4
	manualNovel, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "novel",
		Status:   "active",
		Title:    "Clear Vol Novel",
		Total:    &vol4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(manualNovel.Parts) != 4 {
		t.Fatalf("expected 4 vols initially, got %d", len(manualNovel.Parts))
	}
	// Trường hợp chưa tick ô nào -> xóa trắng Số vol phải dọn sạch cả 4 ô.
	clearedAll, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        manualNovel.UUID,
		Status:      "active",
		Title:       "Clear Vol Novel",
		Total:       nil,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	if clearedAll.Total != nil || len(clearedAll.Parts) != 0 {
		t.Fatalf("expected Total=nil and 0 parts after clearing unchecked vols, got Total=%v parts=%+v", clearedAll.Total, clearedAll.Parts)
	}

	// Tạo lại 3 ô Vol, tick Vol 1, rồi xóa trắng Số vol -> Vol 2, 3 bị dọn, Vol 1 (done=1) vẫn được giữ an toàn.
	vol3 := 3
	with3, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        manualNovel.UUID,
		Status:      "active",
		Title:       "Clear Vol Novel",
		Total:       &vol3,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ToggleWorkPart(with3.UUID, with3.Parts[0].UUID, true); err != nil {
		t.Fatal(err)
	}
	clearedPartial, _, err := store.UpdateWork(UpdateWorkInput{
		UUID:        manualNovel.UUID,
		Status:      "active",
		Title:       "Clear Vol Novel",
		Total:       nil,
		CoverAction: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(clearedPartial.Parts) != 1 || !clearedPartial.Parts[0].Done || clearedPartial.Parts[0].Label != "Vol 1" {
		t.Fatalf("expected only checked Vol 1 preserved, got %+v", clearedPartial.Parts)
	}
}
