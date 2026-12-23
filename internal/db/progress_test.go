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
