package covers_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mediavault/internal/backup"
	"mediavault/internal/covers"
	"mediavault/internal/db"
)

// makeNoisyPNG tạo một ảnh PNG có dải màu mịn pha nhiễu giả lập ảnh bìa thật (PNG lớn ~vài trăm KB, nén JPEG 85 giảm mạnh).
func makeNoisyPNG(t *testing.T, w, h int, transparentBorder bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	var rng uint32 = 0x12345678
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if transparentBorder && (x < 40 || y < 40) {
				img.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 0})
				continue
			}
			rng = rng*1664525 + 1013904223
			jitter := int((rng >> 24) & 0x0F) // nhiễu nhẹ 0..15 khiến PNG khó nén nhưng JPEG nén rất tốt
			r := uint8((x*220/w + jitter) % 256)
			g := uint8((y*220/h + jitter) % 256)
			b := uint8(((x+y)*180/(w+h) + jitter) % 256)
			img.SetNRGBA(x, y, color.NRGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestOptimizeImage_ResizeAndCompressLargePNG(t *testing.T) {
	raw := makeNoisyPNG(t, 1200, 900, false)
	out, ext, ok := covers.OptimizeImage(raw, ".png")
	if !ok {
		t.Fatalf("expected large noisy PNG to be optimized")
	}
	if ext != ".jpg" {
		t.Fatalf("expected .jpg extension, got %q", ext)
	}
	if len(out) >= len(raw) {
		t.Fatalf("expected smaller output (%d < %d)", len(out), len(raw))
	}

	decoded, format, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode optimized jpeg: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("expected jpeg format, got %q", format)
	}
	b := decoded.Bounds()
	if b.Dx() != 600 || b.Dy() != 450 {
		t.Fatalf("expected resized dimensions 600x450, got %dx%d", b.Dx(), b.Dy())
	}
}

func TestOptimizeImage_TransparentPNGCompositeDark(t *testing.T) {
	raw := makeNoisyPNG(t, 800, 800, true)
	out, ext, ok := covers.OptimizeImage(raw, ".png")
	if !ok || ext != ".jpg" {
		t.Fatalf("expected transparent PNG optimized to .jpg, ok=%v ext=%q", ok, ext)
	}

	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	// Pixel ở góc (5, 5) vốn trong suốt hoàn toàn -> sau khi phủ nền tối phải gần #141416 (20, 20, 22).
	r16, g16, b16, _ := decoded.At(5, 5).RGBA()
	r, g, b := int(r16>>8), int(g16>>8), int(b16>>8)
	if absInt(r-0x14) > 10 || absInt(g-0x14) > 10 || absInt(b-0x16) > 10 {
		t.Fatalf("expected dark backdrop near (20,20,22), got (%d,%d,%d)", r, g, b)
	}
}

func TestOptimizeImage_KeepGIFUntouched(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	img := image.NewPaletted(image.Rect(0, 0, 800, 800), pal)
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()

	out, ext, ok := covers.OptimizeImage(raw, ".gif")
	if ok || ext != ".gif" || !bytes.Equal(out, raw) {
		t.Fatalf("expected GIF kept untouched, ok=%v ext=%q sameBytes=%v", ok, ext, bytes.Equal(out, raw))
	}
}

func TestOptimizeImage_KeepOriginalWhenNotSmaller(t *testing.T) {
	// Ảnh JPEG nhỏ chất lượng thấp (Q20) -> nén lại ở Q85 sẽ lớn hơn nên phải giữ nguyên file gốc.
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8((x + y) % 256), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 20}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()

	out, ext, ok := covers.OptimizeImage(raw, ".jpg")
	if ok || ext != ".jpg" || !bytes.Equal(out, raw) {
		t.Fatalf("expected low-Q small JPEG kept untouched, ok=%v ext=%q", ok, ext)
	}
}

func TestOptimizeImage_CorruptBytesFallback(t *testing.T) {
	raw := []byte("not-a-valid-image-payload")
	out, ext, ok := covers.OptimizeImage(raw, ".png")
	if ok || ext != ".png" || !bytes.Equal(out, raw) {
		t.Fatalf("expected corrupt bytes kept untouched, ok=%v ext=%q", ok, ext)
	}
}

func TestOptimizeExistingLibrary_BackupCompressUpdateDBAndCleanOrphans(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	backupsDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Tác phẩm nhập tay có bìa PNG lớn (1200x800).
	png1 := makeNoisyPNG(t, 1200, 800, false)
	if err := os.WriteFile(filepath.Join(coversDir, "w1_user.png"), png1, 0o644); err != nil {
		t.Fatal(err)
	}
	w1, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "w1",
		Category:  "game",
		Status:    "active",
		Title:     "Big PNG Game",
		CoverFile: "w1_user.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Tác phẩm từ nguồn có bìa PNG lớn (900x1200).
	png2 := makeNoisyPNG(t, 900, 1200, false)
	if err := os.WriteFile(filepath.Join(coversDir, "w2_source.png"), png2, 0o644); err != nil {
		t.Fatal(err)
	}
	w2, err := store.CreateWorkFromSource(db.CreateFromSourceInput{
		UUID:       "w2",
		Category:   "anime",
		Status:     "completed",
		Source:     "anilist",
		SourceType: "anime",
		SourceID:   "2026",
		Title:      "Big PNG Anime",
		CoverFile:  "w2_source.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Tác phẩm có file ảnh bị lỗi -> phải giữ nguyên, không làm hỏng ảnh khác.
	badBytes := []byte("corrupted-png-bytes")
	if err := os.WriteFile(filepath.Join(coversDir, "w3_user.png"), badBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	w3, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "w3",
		Category:  "manga",
		Status:    "planned",
		Title:     "Corrupt Cover Manga",
		CoverFile: "w3_user.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4. Một file mồ côi cũ (từ phiên trước) không được bất kỳ bản ghi nào tham chiếu -> phải bị xóa.
	orphanPath := filepath.Join(coversDir, "orphan_old.png")
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(orphanPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	summary, err := covers.OptimizeExistingLibrary(store, coversDir, func() (string, error) {
		return backup.CreatePreOptimizeBackup(store, coversDir, backupsDir, "1.0.9")
	})
	if err != nil {
		t.Fatalf("OptimizeExistingLibrary failed: %v", err)
	}
	if summary.Optimized != 2 {
		t.Fatalf("expected 2 optimized covers, got %+v", summary)
	}
	if summary.BytesSaved <= 0 {
		t.Fatalf("expected positive BytesSaved, got %d", summary.BytesSaved)
	}
	if !strings.HasPrefix(filepath.Base(summary.BackupPath), "pre-optimize-") {
		t.Fatalf("expected pre-optimize-*.zip backup, got %q", summary.BackupPath)
	}
	if _, err := backup.InspectZIP(summary.BackupPath); err != nil {
		t.Fatalf("pre-optimize backup ZIP invalid: %v", err)
	}

	// Xác minh DB đã cập nhật sang .jpg cho w1 và w2, giữ nguyên w3.
	d1, _ := store.GetWorkDetail(w1.UUID)
	if d1.CoverFile != "w1_user.jpg" {
		t.Fatalf("expected w1 cover updated to w1_user.jpg, got %q", d1.CoverFile)
	}
	d2, _ := store.GetWorkDetail(w2.UUID)
	if d2.CoverFile != "w2_source.jpg" {
		t.Fatalf("expected w2 cover updated to w2_source.jpg, got %q", d2.CoverFile)
	}
	d3, _ := store.GetWorkDetail(w3.UUID)
	if d3.CoverFile != "w3_user.png" {
		t.Fatalf("expected corrupt cover w3 kept as w3_user.png, got %q", d3.CoverFile)
	}

	// File .png cũ của w1, w2 và file mồ côi phải đã bị dọn; file lỗi w3_user.png vẫn còn nguyên.
	for _, gone := range []string{"w1_user.png", "w2_source.png", "orphan_old.png"} {
		if _, err := os.Stat(filepath.Join(coversDir, gone)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed", gone)
		}
	}
	gotBad, err := os.ReadFile(filepath.Join(coversDir, "w3_user.png"))
	if err != nil || !bytes.Equal(gotBad, badBytes) {
		t.Errorf("expected corrupt cover file kept intact, err=%v", err)
	}
}

func TestOptimizeExistingLibrary_BackupFailureDoesNotTouchCovers(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Tạo một file thường làm backupsDir để MkdirAll / ExportZIP chắc chắn thất bại.
	badBackupsDir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(badBackupsDir, []byte("block"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	png1 := makeNoisyPNG(t, 1200, 800, false)
	origPath := filepath.Join(coversDir, "w1_user.png")
	if err := os.WriteFile(origPath, png1, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "w1",
		Category:  "game",
		Status:    "active",
		Title:     "Should Stay Untouched",
		CoverFile: "w1_user.png",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := covers.OptimizeExistingLibrary(store, coversDir, func() (string, error) {
		return backup.CreatePreOptimizeBackup(store, coversDir, badBackupsDir, "1.0.9")
	}); err == nil {
		t.Fatalf("expected error when safety backup cannot be created")
	}

	// Ảnh gốc và DB phải còn nguyên 100%, không tạo file .jpg mới.
	if _, err := os.Stat(filepath.Join(coversDir, "w1_user.jpg")); !os.IsNotExist(err) {
		t.Fatalf("must not write .jpg when safety backup fails")
	}
	afterBytes, err := os.ReadFile(origPath)
	if err != nil || !bytes.Equal(afterBytes, png1) {
		t.Fatalf("original cover must remain untouched on backup failure")
	}
	d1, _ := store.GetWorkDetail("w1")
	if d1.CoverFile != "w1_user.png" {
		t.Fatalf("DB cover_file must remain w1_user.png, got %q", d1.CoverFile)
	}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestOptimizeExistingLibrary_PreservesRecentFilesAndAvoidsNameCollision(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	coversDir := filepath.Join(dir, "covers")
	backupsDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := db.Open(dbPath, backupsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Tạo ảnh PNG lớn w1_user.png và đặt sẵn một file w1_user.jpg khác đang tồn tại để kiểm tra không ghi đè đụng tên.
	png1 := makeNoisyPNG(t, 1200, 800, false)
	if err := os.WriteFile(filepath.Join(coversDir, "w1_user.png"), png1, 0o644); err != nil {
		t.Fatal(err)
	}
	existingJpgBytes := []byte("existing-separate-cover-do-not-overwrite")
	if err := os.WriteFile(filepath.Join(coversDir, "w1_user.jpg"), existingJpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	w1, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "w1",
		Category:  "game",
		Status:    "active",
		Title:     "Collision Test",
		CoverFile: "w1_user.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	// w2 tham chiếu w1_user.jpg để chứng minh file này không bị ghi đè mất.
	if _, err := store.CreateManualWork(db.CreateManualWorkInput{
		UUID:      "w2",
		Category:  "anime",
		Status:    "active",
		Title:     "Existing JPG Owner",
		CoverFile: "w1_user.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	// Tạo một file vừa mới được người dùng thêm (ModTime = hiện tại) chưa gắn vào DB -> KHÔNG được xóa nhầm!
	recentPath := filepath.Join(coversDir, "brand_new_cover.png")
	if err := os.WriteFile(recentPath, []byte("just-added"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary, err := covers.OptimizeExistingLibrary(store, coversDir, func() (string, error) {
		return backup.CreatePreOptimizeBackup(store, coversDir, backupsDir, "1.0.9")
	})
	if err != nil {
		t.Fatalf("OptimizeExistingLibrary failed: %v", err)
	}
	if summary.Optimized != 1 {
		t.Fatalf("expected 1 optimized cover, got %+v", summary)
	}

	// w1 phải được đổi sang tên không trùng (vd w1_user_opt_1.jpg), còn w1_user.jpg vẫn giữ nguyên nội dung gốc!
	d1, _ := store.GetWorkDetail(w1.UUID)
	if d1.CoverFile == "w1_user.jpg" || d1.CoverFile == "w1_user.png" || !strings.HasSuffix(d1.CoverFile, ".jpg") {
		t.Fatalf("expected non-colliding .jpg name for w1, got %q", d1.CoverFile)
	}
	gotExisting, err := os.ReadFile(filepath.Join(coversDir, "w1_user.jpg"))
	if err != nil || !bytes.Equal(gotExisting, existingJpgBytes) {
		t.Fatalf("existing w1_user.jpg must NOT be overwritten, err=%v", err)
	}

	// File mới thêm brand_new_cover.png phải còn nguyên vẹn!
	if _, err := os.Stat(recentPath); err != nil {
		t.Fatalf("recent unreferenced file must be preserved, err=%v", err)
	}
}
