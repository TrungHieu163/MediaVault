package covers

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// MaxCoverDimension là kích thước tối đa (pixel) cho cạnh dài nhất của ảnh bìa sau khi tối ưu.
	MaxCoverDimension = 600
	// CoverJPEGQuality là chất lượng nén JPEG (0–100) cho ảnh bìa đã tối ưu.
	CoverJPEGQuality = 85
)

// darkBackdrop là màu nền tối (#141416, khớp --bg-main) phủ dưới ảnh có nền trong suốt trước khi lưu JPEG.
var darkBackdrop = color.RGBA{R: 0x14, G: 0x14, B: 0x16, A: 0xFF}

// OptimizeImage thu nhỏ ảnh sao cho cạnh dài tối đa 600px, phủ nền tối nếu ảnh có độ trong suốt,
// rồi nén sang JPEG chất lượng 85.
//   - Ảnh GIF được giữ nguyên 100% (không nén, không đổi đuôi).
//   - Chỉ trả về kết quả nén (.jpg) nếu dung lượng nhỏ hơn hẳn file gốc.
//   - Nếu gặp lỗi giải mã/mã hóa, trả về nguyên dữ liệu gốc để không làm mất ảnh bìa.
func OptimizeImage(raw []byte, origExt string) ([]byte, string, bool) {
	if len(raw) == 0 {
		return raw, origExt, false
	}

	// Giữ nguyên ảnh GIF (có thể là ảnh động).
	if strings.EqualFold(strings.TrimSpace(origExt), ".gif") || http.DetectContentType(raw) == "image/gif" {
		return raw, ".gif", false
	}

	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, origExt, false
	}
	if strings.EqualFold(format, "gif") {
		return raw, ".gif", false
	}

	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return raw, origExt, false
	}

	// Tính kích thước đích (giữ nguyên tỉ lệ, chỉ thu nhỏ khi cạnh dài > MaxCoverDimension).
	dstW, dstH := w, h
	if w > MaxCoverDimension || h > MaxCoverDimension {
		if w >= h {
			dstW = MaxCoverDimension
			dstH = int(math.Round(float64(h) * float64(MaxCoverDimension) / float64(w)))
		} else {
			dstH = MaxCoverDimension
			dstW = int(math.Round(float64(w) * float64(MaxCoverDimension) / float64(h)))
		}
		if dstW < 1 {
			dstW = 1
		}
		if dstH < 1 {
			dstH = 1
		}
	}

	// Bước 1: nếu cần thu nhỏ, scale ảnh trên kênh RGBA để giữ alpha mượt trước khi phủ nền tối.
	var prepared image.Image = src
	if dstW != w || dstH != h {
		scaled := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, bounds, draw.Src, nil)
		prepared = scaled
	}

	// Bước 2: phủ nền tối (#141416) rồi vẽ ảnh lên bằng draw.Over để xử lý sạch mọi vùng trong suốt.
	canvas := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(darkBackdrop), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), prepared, prepared.Bounds().Min, draw.Over)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: CoverJPEGQuality}); err != nil {
		return raw, origExt, false
	}

	compressed := out.Bytes()
	if len(compressed) == 0 || len(compressed) >= len(raw) {
		return raw, origExt, false
	}
	return compressed, ".jpg", true
}
