package backup

import (
	"path/filepath"
	"testing"

	"mediavault/internal/db"
)

func TestBackupRestoreAndMergePreservesReleaseStatus(t *testing.T) {
	dir := t.TempDir()
	dbA := filepath.Join(dir, "a.db")
	storeA, err := db.Open(dbA, filepath.Join(dir, "backupsA"))
	if err != nil {
		t.Fatalf("Open A failed: %v", err)
	}
	defer storeA.Close()

	// Tạo Anime có release_status từ nguồn và Novel sửa tay release_status.
	anime, err := storeA.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:      "anime",
		Status:        "active",
		Source:        "anilist",
		SourceType:    "anime",
		SourceID:      "501",
		Title:         "Anime A",
		ReleaseStatus: "releasing",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource anime failed: %v", err)
	}
	novel, err := storeA.CreateWorkFromSource(db.CreateFromSourceInput{
		Category:      "novel",
		Status:        "planned",
		Source:        "ranobedb",
		SourceType:    "novel",
		SourceID:      "701",
		Title:         "Novel B",
		ReleaseStatus: "releasing",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource novel failed: %v", err)
	}
	// Sửa tay release_status của novel -> khóa ở works.release_status = "hiatus".
	if _, _, err := storeA.UpdateWork(db.UpdateWorkInput{
		UUID:          novel.UUID,
		Status:        novel.Status,
		Title:         novel.Title,
		ReleaseStatus: "hiatus",
		CoverAction:   "keep",
	}); err != nil {
		t.Fatalf("UpdateWork novel failed: %v", err)
	}

	// 1. Xuất JSON và khôi phục ghi đè sang DB B.
	jsonPath := filepath.Join(dir, "backup.json")
	if _, err := ExportJSON(storeA, jsonPath, "1.0.0"); err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}

	storeB, err := db.Open(filepath.Join(dir, "b.db"), filepath.Join(dir, "backupsB"))
	if err != nil {
		t.Fatalf("Open B failed: %v", err)
	}
	defer storeB.Close()

	snap, _, err := LoadJSONSnapshot(jsonPath)
	if err != nil {
		t.Fatalf("LoadJSONSnapshot failed: %v", err)
	}
	if _, err := RestoreJSONOverwrite(storeB, filepath.Join(dir, "coversB"), snap); err != nil {
		t.Fatalf("RestoreJSONOverwrite failed: %v", err)
	}

	gotAnime, err := storeB.GetWorkDetail(anime.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail anime in B failed: %v", err)
	}
	if gotAnime.ReleaseStatus != "releasing" {
		t.Fatalf("restored anime.ReleaseStatus = %q, want releasing", gotAnime.ReleaseStatus)
	}
	gotNovel, err := storeB.GetWorkDetail(novel.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail novel in B failed: %v", err)
	}
	if gotNovel.ReleaseStatus != "hiatus" {
		t.Fatalf("restored novel.ReleaseStatus = %q, want hiatus", gotNovel.ReleaseStatus)
	}
	// Kiểm tra novel vẫn giữ khóa release_status (source gốc vẫn là "releasing").
	unlockedNovel, _, err := storeB.UnlockWorkField(novel.UUID, "release_status")
	if err != nil {
		t.Fatalf("UnlockWorkField novel in B failed: %v", err)
	}
	if unlockedNovel.ReleaseStatus != "releasing" {
		t.Fatalf("after unlock in B, novel.ReleaseStatus = %q, want releasing", unlockedNovel.ReleaseStatus)
	}

	// 2. Gộp (Merge): tạo bản incoming đổi release_status của anime thành "finished" -> phải phát hiện xung đột và cập nhật khi chọn use_incoming.
	finished := "finished"
	incoming := snap
	for i := range incoming.Works {
		if incoming.Works[i].UUID == anime.UUID {
			incoming.Works[i].ReleaseStatus = &finished
			incoming.Works[i].UpdatedAt = "2027-01-01T00:00:00Z"
		}
	}

	plan, err := PlanMerge(storeA, incoming)
	if err != nil {
		t.Fatalf("PlanMerge failed: %v", err)
	}
	foundConflict := false
	for _, c := range plan.Conflicts {
		if c.LocalUUID == anime.UUID {
			for _, d := range c.Differences {
				if d == "Tình trạng phát hành" {
					foundConflict = true
				}
			}
		}
	}
	if !foundConflict {
		t.Fatalf("expected merge conflict on 'Tình trạng phát hành', got %+v", plan.Conflicts)
	}

	if _, err := ApplyMerge(storeA, filepath.Join(dir, "coversA"), incoming, "", MergeOptions{
		DefaultStrategy: MergeUseIncoming,
	}); err != nil {
		t.Fatalf("ApplyMerge failed: %v", err)
	}
	mergedAnime, err := storeA.GetWorkDetail(anime.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail after merge failed: %v", err)
	}
	if mergedAnime.ReleaseStatus != "finished" {
		t.Fatalf("merged anime.ReleaseStatus = %q, want finished", mergedAnime.ReleaseStatus)
	}

	// 3. Gộp từ bản sao lưu cũ (schema v6, chưa có release_status) -> không báo xung đột giả và bảo toàn release_status local.
	oldSnap := snap
	oldSnap.SchemaVersion = 6
	for i := range oldSnap.Works {
		oldSnap.Works[i].ReleaseStatus = nil
		if oldSnap.Works[i].Source != nil {
			srcCopy := *oldSnap.Works[i].Source
			srcCopy.ReleaseStatus = nil
			oldSnap.Works[i].Source = &srcCopy
		}
		if oldSnap.Works[i].UUID == anime.UUID {
			oldSnap.Works[i].Notes = "updated note from v6 backup"
			oldSnap.Works[i].UpdatedAt = "2027-02-01T00:00:00Z"
		}
	}
	if _, err := ApplyMerge(storeA, filepath.Join(dir, "coversA"), oldSnap, "", MergeOptions{
		DefaultStrategy: MergeUseIncoming,
	}); err != nil {
		t.Fatalf("ApplyMerge from v6 failed: %v", err)
	}
	preservedAnime, err := storeA.GetWorkDetail(anime.UUID)
	if err != nil {
		t.Fatalf("GetWorkDetail after v6 merge failed: %v", err)
	}
	if preservedAnime.ReleaseStatus != "finished" {
		t.Fatalf("v6 merge wiped local releaseStatus: got %q, want finished", preservedAnime.ReleaseStatus)
	}
}
