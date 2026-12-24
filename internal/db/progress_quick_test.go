package db

import "testing"

func TestSetAllMainVolumesDone_SkipsSubAndRejectsGameDLC(t *testing.T) {
	store := openTestStore(t)

	// 1. Novel RanobeDB có 3 tập chính + 1 ngoại truyện ("sub").
	novel, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "3343",
		Title:      "Re:Zero",
		Total:      intPtrVal(4),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-book-1", Label: "Vol 1", Tooltip: "Re:Zero 1"},
			{SourcePartID: "rdb-book-2", Label: "Vol 2", Tooltip: "Re:Zero 2"},
			{SourcePartID: "rdb-book-sub", Label: "Re:Zero Tanpenshuu 1", Tooltip: "Re:Zero Tanpenshuu 1"},
			{SourcePartID: "rdb-book-3", Label: "Vol 3", Tooltip: "Re:Zero 3"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource novel: %v", err)
	}

	// "Tick tất cả" chỉ đánh dấu tập chính (Vol 1, 2, 3), KHÔNG đánh dấu ngoại truyện (sub).
	res, err := store.SetAllMainVolumesDone(novel.UUID, true)
	if err != nil {
		t.Fatalf("SetAllMainVolumesDone(true): %v", err)
	}
	if !res.SuggestComplete {
		t.Errorf("expected SuggestComplete=true once all main vols are done")
	}
	for _, p := range res.Detail.Parts {
		wantDone := p.SourcePartID != "rdb-book-sub"
		if p.Done != wantDone {
			t.Errorf("part %s (%s) done=%v, want %v", p.SourcePartID, p.Label, p.Done, wantDone)
		}
	}

	// Tick thêm ngoại truyện rồi bấm "Bỏ tick tất cả" -> bỏ toàn bộ checklist.
	if _, err := store.ToggleWorkPart(novel.UUID, res.Detail.Parts[2].UUID, true); err != nil {
		t.Fatalf("tick sub: %v", err)
	}
	cleared, err := store.SetAllMainVolumesDone(novel.UUID, false)
	if err != nil {
		t.Fatalf("SetAllMainVolumesDone(false): %v", err)
	}
	for _, p := range cleared.Detail.Parts {
		if p.Done {
			t.Errorf("expected part %s unticked after clear all", p.Label)
		}
	}

	// 2. Game có DLC -> SetAllMainVolumesDone phải từ chối, không tick DLC.
	game, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "game",
		Status:     "active",
		Source:     "rawg",
		SourceType: "game",
		SourceID:   "3328",
		Title:      "The Witcher 3",
		Parts: []SourcePartInput{
			{SourcePartID: "dlc-1", Label: "Hearts of Stone"},
			{SourcePartID: "dlc-2", Label: "Blood and Wine"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource game: %v", err)
	}
	if _, err := store.SetAllMainVolumesDone(game.UUID, true); err == nil {
		t.Fatalf("expected error calling SetAllMainVolumesDone on Game")
	}
}

func TestMarkVolumesUpTo_MarksMainUpToTargetAndPreservesLater(t *testing.T) {
	store := openTestStore(t)

	novel, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "777",
		Title:      "Test LN",
		Total:      intPtrVal(5),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1"},
			{SourcePartID: "rdb-sub", Label: "Short Stories 1"},
			{SourcePartID: "rdb-2", Label: "Vol 2"},
			{SourcePartID: "rdb-3", Label: "Vol 3"},
			{SourcePartID: "rdb-4", Label: "Vol 4"},
		},
	})
	if err != nil {
		t.Fatalf("seed novel: %v", err)
	}

	// Giả sử Vol 4 đã tick trước; chuột phải Vol 3 -> "Đánh dấu đến đây":
	// Vol 1, Vol 2, Vol 3 được đánh dấu; Short Stories 1 (sub) KHÔNG tự tick; Vol 4 vẫn giữ nguyên done=true.
	if _, err := store.ToggleWorkPart(novel.UUID, novel.Parts[4].UUID, true); err != nil {
		t.Fatalf("tick Vol 4: %v", err)
	}

	res, err := store.MarkVolumesUpTo(novel.UUID, novel.Parts[3].UUID) // Vol 3
	if err != nil {
		t.Fatalf("MarkVolumesUpTo(Vol 3): %v", err)
	}
	want := []bool{true, false, true, true, true}
	for i, p := range res.Detail.Parts {
		if p.Done != want[i] {
			t.Errorf("part[%d] (%s) done=%v, want %v", i, p.Label, p.Done, want[i])
		}
	}
}

func TestCompleteWorkWithOption_AndRevertKeepsProgress(t *testing.T) {
	store := openTestStore(t)

	// 1. Anime 24 tập đang ở tập 5 -> chuyển Đã xem + markAllProgress=true -> thành 24/24.
	anime, err := store.CreateManualWork(CreateManualWorkInput{
		Category: "anime",
		Status:   "active",
		Title:    "Frieren",
		Total:    intPtrVal(24),
	})
	if err != nil {
		t.Fatalf("create anime: %v", err)
	}
	if _, err := store.SetWorkProgress(anime.UUID, 5, "episode"); err != nil {
		t.Fatalf("set progress: %v", err)
	}

	completed, err := store.CompleteWorkWithOption(anime.UUID, true)
	if err != nil {
		t.Fatalf("CompleteWorkWithOption(true): %v", err)
	}
	if completed.Status != "completed" || completed.Progress != 24 {
		t.Fatalf("got status=%q progress=%d, want completed/24", completed.Status, completed.Progress)
	}

	// Chuyển ngược lại sang Đang xem -> tiến độ PHẢI giữ nguyên 24!
	reverted, err := store.UpdateWorkStatus(anime.UUID, "active")
	if err != nil {
		t.Fatalf("UpdateWorkStatus(active): %v", err)
	}
	if reverted.Status != "active" || reverted.Progress != 24 {
		t.Fatalf("reverted status=%q progress=%d, want active/24", reverted.Status, reverted.Progress)
	}

	// 2. Manga có 3 Vol chính + 1 sub + 30 chap -> chọn Không (markAllProgress=false) giữ nguyên tiến độ;
	// chọn Có (true) đánh dấu đủ 3 Vol chính + 30 chap, KHÔNG đánh dấu sub!
	manga, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "active",
		Source:     "ranobedb",
		SourceType: "novel",
		SourceID:   "888",
		Title:      "Test Series",
		Total:      intPtrVal(4),
		Chapters:   intPtrVal(30),
		Unit:       "volume",
		Parts: []SourcePartInput{
			{SourcePartID: "rdb-1", Label: "Vol 1"},
			{SourcePartID: "rdb-2", Label: "Vol 2"},
			{SourcePartID: "rdb-sub", Label: "Side Story"},
			{SourcePartID: "rdb-3", Label: "Vol 3"},
		},
	})
	if err != nil {
		t.Fatalf("create novel: %v", err)
	}

	keepProg, err := store.CompleteWorkWithOption(manga.UUID, false)
	if err != nil {
		t.Fatalf("CompleteWorkWithOption(false): %v", err)
	}
	if keepProg.Status != "completed" || keepProg.Progress != 0 || keepProg.Parts[0].Done {
		t.Fatalf("expected progress untouched when markAllProgress=false, got prog=%d part0=%v", keepProg.Progress, keepProg.Parts[0].Done)
	}

	fullProg, err := store.CompleteWorkWithOption(manga.UUID, true)
	if err != nil {
		t.Fatalf("CompleteWorkWithOption(true): %v", err)
	}
	if fullProg.Progress != 30 {
		t.Errorf("chapters progress = %d, want 30", fullProg.Progress)
	}
	if !fullProg.Parts[0].Done || !fullProg.Parts[1].Done || fullProg.Parts[2].Done || !fullProg.Parts[3].Done {
		t.Errorf("expected main vols done and sub untouched, got %+v", fullProg.Parts)
	}

	// 3. Game có DLC -> CompleteWorkWithOption(true) KHÔNG đánh dấu DLC!
	game, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "game",
		Status:     "active",
		Source:     "rawg",
		SourceType: "game",
		SourceID:   "999",
		Title:      "Elden Ring",
		Parts:      []SourcePartInput{{SourcePartID: "dlc-er", Label: "Shadow of the Erdtree"}},
	})
	if err != nil {
		t.Fatalf("create game: %v", err)
	}
	doneGame, err := store.CompleteWorkWithOption(game.UUID, true)
	if err != nil {
		t.Fatalf("CompleteWorkWithOption game: %v", err)
	}
	if doneGame.Status != "completed" || doneGame.Parts[0].Done {
		t.Errorf("expected Game completed with DLC untouched, got status=%q dlcDone=%v", doneGame.Status, doneGame.Parts[0].Done)
	}
}
