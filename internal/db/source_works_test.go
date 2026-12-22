package db

import (
	"path/filepath"
	"testing"
)

func TestCreateWorkFromSourceAndDuplicateBlocking(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	y2014 := 2014
	vol26 := 26
	detail, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:    "novel",
		Status:      "active",
		Source:      "anilist",
		SourceType:  "novel",
		SourceID:    "85470",
		Title:       "Mushoku Tensei",
		Year:        &y2014,
		Description: "Isekai light novel.",
		CoverFile:   "mt_source.jpg",
		CoverURL:    "https://cdn.example/mt.jpg",
		SiteURL:     "https://anilist.co/manga/85470",
		Total:       &vol26,
		Unit:        "volume",
		Aliases:     []string{"Chuyển sinh thất nghiệp", "無職転生"},
		Tags:        []string{"Fantasy", "Drama", "Magic"},
		Creators:    []string{"Rifujin na Magonote"},
		Relations: []SourceRelationInput{
			{Source: "anilist", TargetSourceType: "anime", TargetSourceID: "108465", Relation: "ADAPTATION"},
		},
		RawJSON: `{"id":85470}`,
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource failed: %v", err)
	}

	if detail.Title != "Mushoku Tensei" || detail.Source != "anilist" || detail.SourceID != "85470" {
		t.Fatalf("unexpected source work detail: %+v", detail)
	}
	if len(detail.Tags) != 3 || len(detail.Creators) != 1 || len(detail.Aliases) != 2 {
		t.Fatalf("expected 3 tags, 1 creator, 2 aliases; got tags=%+v creators=%+v aliases=%+v", detail.Tags, detail.Creators, detail.Aliases)
	}

	// Các cột ghi đè trong works phải là NULL (chưa khóa trường nào).
	var rawTitle *string
	if err := store.DB().QueryRow(`SELECT title FROM works WHERE uuid = ?`, detail.UUID).Scan(&rawTitle); err != nil {
		t.Fatal(err)
	}
	if rawTitle != nil {
		t.Fatalf("expected works.title to be NULL for unedited source work, got %q", *rawTitle)
	}

	// Tự động sinh đủ 26 vol trong bảng parts cho Light Novel có tổng vol.
	var partCount int
	_ = store.DB().QueryRow(`SELECT COUNT(*) FROM parts WHERE work_uuid = ?`, detail.UUID).Scan(&partCount)
	if partCount != 26 {
		t.Fatalf("expected 26 volume parts, got %d", partCount)
	}

	// Chặn thêm trùng theo (source + source_type + source_id).
	_, err = store.CreateWorkFromSource(CreateFromSourceInput{
		Category:   "novel",
		Status:     "planned",
		Source:     "anilist",
		SourceType: "novel",
		SourceID:   "85470",
		Title:      "Mushoku Tensei",
	})
	if err == nil {
		t.Fatalf("expected duplicate (source, source_type, source_id) to be rejected")
	}

	// GetExistingSourceIDs phải báo đúng ID đã có.
	existing, err := store.GetExistingSourceIDs("anilist", "novel", []string{"85470", "99999"})
	if err != nil {
		t.Fatalf("GetExistingSourceIDs failed: %v", err)
	}
	if !existing["85470"] || existing["99999"] {
		t.Fatalf("unexpected existing map: %+v", existing)
	}
}
