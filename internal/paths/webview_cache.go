package paths

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// webViewCacheRelDirs là danh sách các thư mục bộ nhớ đệm (cache/shader/crashpad) của WebView2 (Chromium)
// có thể xóa an toàn sau mỗi lần đóng app mà không làm mất dữ liệu ứng dụng.
var webViewCacheRelDirs = []string{
	filepath.Join("EBWebView", "Default", "Cache"),
	filepath.Join("EBWebView", "Default", "Code Cache"),
	filepath.Join("EBWebView", "Default", "GPUCache"),
	filepath.Join("EBWebView", "Default", "DawnGraphiteCache"),
	filepath.Join("EBWebView", "Default", "DawnWebGPUCache"),
	filepath.Join("EBWebView", "Default", "Service Worker", "CacheStorage"),
	filepath.Join("EBWebView", "Default", "Service Worker", "ScriptCache"),
	filepath.Join("EBWebView", "GrShaderCache"),
	filepath.Join("EBWebView", "GraphiteDawnCache"),
	filepath.Join("EBWebView", "ShaderCache"),
	filepath.Join("EBWebView", "Crashpad", "reports"),
}

// WebViewCleanResult tóm tắt dung lượng đã giải phóng và số file còn bị khóa khi dọn thư mục WebView2.
type WebViewCleanResult struct {
	FreedBytes      int64
	RemainingLocked int
}

// DirSizeBytes tính tổng dung lượng (byte) của toàn bộ file trong một thư mục.
func DirSizeBytes(root string) int64 {
	cleanRoot := strings.TrimSpace(root)
	if cleanRoot == "" {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(cleanRoot, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// CleanWebViewCache dọn các thư mục cache/shader/crashpad bên trong data/webview/.
// File nào đang bị tiến trình khác khóa sẽ được bỏ qua an toàn (không trả lỗi).
func CleanWebViewCache(webviewDir string) WebViewCleanResult {
	cleanRoot := strings.TrimSpace(webviewDir)
	if cleanRoot == "" {
		return WebViewCleanResult{}
	}
	var res WebViewCleanResult
	for _, rel := range webViewCacheRelDirs {
		target := filepath.Join(cleanRoot, rel)
		if !isInsideDir(target, cleanRoot) {
			continue
		}
		sub := removeDirContentsBestEffort(target, true)
		res.FreedBytes += sub.FreedBytes
		res.RemainingLocked += sub.RemainingLocked
	}
	return res
}

// PurgeWebViewDir xóa toàn bộ nội dung bên trong data/webview/ (nhưng giữ lại chính thư mục data/webview/).
// Chỉ nên gọi khi WebView2 chưa chạy (trước wails.Run) hoặc sau khi wails.Run đã thoát.
func PurgeWebViewDir(webviewDir string) WebViewCleanResult {
	cleanRoot := strings.TrimSpace(webviewDir)
	if cleanRoot == "" {
		return WebViewCleanResult{}
	}
	return removeDirContentsBestEffort(cleanRoot, false)
}

// removeDirContentsBestEffort xóa file theo thứ tự từ trong ra ngoài; file bị khóa sẽ được đếm vào RemainingLocked.
func removeDirContentsBestEffort(dir string, removeRoot bool) WebViewCleanResult {
	var res WebViewCleanResult
	if _, err := os.Stat(dir); err != nil {
		return res
	}

	var dirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir || removeRoot {
				dirs = append(dirs, p)
			}
			return nil
		}
		var sz int64
		if info, statErr := d.Info(); statErr == nil {
			sz = info.Size()
		}
		if rmErr := os.Remove(p); rmErr == nil {
			res.FreedBytes += sz
		} else if !os.IsNotExist(rmErr) {
			res.RemainingLocked++
		}
		return nil
	})

	// Xóa thư mục rỗng từ sâu nhất lên nông nhất.
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	return res
}
