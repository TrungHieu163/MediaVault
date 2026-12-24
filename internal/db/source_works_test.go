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

func TestAttachSourceToManualWorkPreservesPlayedPlatformsAndKeepFields(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "library.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	// Tạo game nhập tay trước, có ghi chú, link, tên phụ và 1 hệ máy đã chơi.
	manual, err := store.CreateManualWork(CreateManualWorkInput{
		Category:  "game",
		Status:    "active",
		Title:     "The Witcher 3 (Bản Việt Hóa)",
		Aliases:   []string{"Thợ Săn Quái Vật 3"},
		Platforms: []string{"PC"},
	})
	if err != nil {
		t.Fatalf("CreateManualWork failed: %v", err)
	}
	if _, err := store.UpdateWorkNotes(manual.UUID, "Ghi chú riêng phải còn nguyên."); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkLink(manual.UUID, "Guide", "https://example.com/guide"); err != nil {
		t.Fatal(err)
	}

	// Gắn nguồn RAWG, chọn GIỮ tên hiện tại ("title"), còn các trường khác nhận từ RAWG.
	y2015 := 2015
	attached, _, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:    manual.UUID,
		Source:      "rawg",
		SourceType:  "game",
		SourceID:    "3328",
		Title:       "The Witcher 3: Wild Hunt",
		Year:        &y2015,
		Description: "Open world RPG.",
		CoverFile:   "w3_source.jpg",
		CoverURL:    "https://cdn.example/w3.jpg",
		SiteURL:     "https://rawg.io/games/the-witcher-3-wild-hunt",
		Aliases:     []string{"Wiedźmin 3"},
		Tags:        []string{"RPG", "Open World"},
		Creators:    []string{"CD PROJEKT RED"},
		Platforms:   []string{"PC", "PlayStation 5", "Nintendo Switch"},
		Parts:       []SourcePartInput{{SourcePartID: "43050", Label: "Hearts of Stone"}},
		KeepFields:  []string{"title"},
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork failed: %v", err)
	}

	// Tên giữ nguyên bản nhập tay, còn năm / studio / tag / bìa / mô tả nhận từ RAWG.
	if attached.Title != "The Witcher 3 (Bản Việt Hóa)" {
		t.Fatalf("expected title kept, got %q", attached.Title)
	}
	if attached.Year == nil || *attached.Year != 2015 || attached.Source != "rawg" || attached.SourceID != "3328" {
		t.Fatalf("unexpected attached metadata: %+v", attached)
	}
	if len(attached.Creators) != 1 || attached.Creators[0] != "CD PROJEKT RED" || len(attached.Tags) != 2 {
		t.Fatalf("expected RAWG studio & tags, got creators=%+v tags=%+v", attached.Creators, attached.Tags)
	}
	if attached.Notes != "Ghi chú riêng phải còn nguyên." || len(attached.Links) != 1 {
		t.Fatalf("notes or links lost after attach: notes=%q links=%+v", attached.Notes, attached.Links)
	}

	// Hệ máy PC phải vẫn còn played=true dù đã gắn nguồn mới có thêm PS5, Switch.
	pcPlayed := false
	for _, p := range attached.Platforms {
		if p.Name == "PC" && p.Played && p.FromSource {
			pcPlayed = true
		}
	}
	if !pcPlayed || len(attached.Platforms) != 3 {
		t.Fatalf("expected PC played+fromSource and 3 total platforms, got %+v", attached.Platforms)
	}

	// Tên phụ tự nhập phải còn nguyên cùng tên phụ nguồn.
	if len(attached.Aliases) != 2 {
		t.Fatalf("expected 2 aliases (1 user + 1 source), got %+v", attached.Aliases)
	}
}

func TestAttachSourceToWork_PreservesOldCoverWhenNewCoverEmpty(t *testing.T) {
	store := openTestStore(t)

	// 1. Tác phẩm nhập tay đã có ảnh riêng -> gắn nguồn mà tải ảnh mới thất bại (CoverFile="") và không tick KeepFields=["cover"].
	manual, err := store.CreateManualWork(CreateManualWorkInput{
		Category:  "novel",
		Status:    "active",
		Title:     "Manual LN",
		CoverFile: "manual_old.jpg",
	})
	if err != nil {
		t.Fatalf("CreateManualWork: %v", err)
	}

	attached, oldCovers, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:  manual.UUID,
		Source:    "anilist",
		SourceID:  "99001",
		Title:     "Manual LN",
		CoverFile: "", // tải ảnh mới lỗi
		CoverURL:  "https://example.com/failed.jpg",
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork failed: %v", err)
	}
	if attached.CoverFile != "manual_old.jpg" {
		t.Errorf("expected old cover manual_old.jpg preserved when new cover download failed, got %q", attached.CoverFile)
	}
	if len(oldCovers) != 0 {
		t.Errorf("expected no old covers marked for deletion when preserving old cover, got %v", oldCovers)
	}

	// 2. Tác phẩm có nguồn cũ với ảnh nguồn -> đổi sang nguồn mới mà tải ảnh mới thất bại -> vẫn phải giữ ảnh cũ.
	fromSrc, err := store.CreateWorkFromSource(CreateFromSourceInput{
		Category:  "novel",
		Status:    "active",
		Source:    "anilist",
		SourceID:  "99002",
		Title:     "Source LN",
		CoverFile: "old_source_cover.jpg",
		CoverURL:  "https://example.com/old.jpg",
	})
	if err != nil {
		t.Fatalf("CreateWorkFromSource: %v", err)
	}

	switched, oldCovers2, err := store.AttachSourceToWork(AttachSourceInput{
		WorkUUID:  fromSrc.UUID,
		Source:    "ranobedb",
		SourceID:  "55002",
		Title:     "Source LN",
		CoverFile: "", // tải ảnh mới lỗi
		CoverURL:  "https://example.com/new-failed.jpg",
	})
	if err != nil {
		t.Fatalf("AttachSourceToWork switch failed: %v", err)
	}
	if switched.CoverFile != "old_source_cover.jpg" {
		t.Errorf("expected old source cover old_source_cover.jpg preserved on failed download, got %q", switched.CoverFile)
	}
	if len(oldCovers2) != 0 {
		t.Errorf("expected old source cover NOT marked for deletion, got %v", oldCovers2)
	}
}
