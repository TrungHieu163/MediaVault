package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mediavault/internal/paths"
)

const (
	// DefaultRepo là kho GitHub công khai chứa bản phát hành (không nhúng token vào app).
	DefaultRepo        = "TrungHieu163/MediaVault"
	defaultAPIBaseURL  = "https://api.github.com"
	maxExeDownloadSize = 250 * 1024 * 1024 // 250 MB
	maxChecksumSize    = 256 * 1024        // 256 KB
	maxUpdateRedirects = 10
)

var allowedUpdateHosts = map[string]bool{
	"github.com":                           true,
	"api.github.com":                       true,
	"objects.githubusercontent.com":        true,
	"objects-origin.githubusercontent.com": true,
	"release-assets.githubusercontent.com": true,
	"github-releases.githubusercontent.com": true,
}

var reHex64 = regexp.MustCompile(`(?i)\b([a-f0-9]{64})\b`)

// CheckResult mô tả kết quả kiểm tra phiên bản mới từ GitHub Releases.
type CheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseName     string `json:"releaseName"`
	ReleaseNotes    string `json:"releaseNotes"`
	ReleaseURL      string `json:"releaseUrl"`
	PublishedAt     string `json:"publishedAt"`
	AssetName       string `json:"assetName"`
	AssetSize       int64  `json:"assetSize"`
	DownloadURL     string `json:"downloadUrl"`
	ExpectedSHA256  string `json:"expectedSha256"`
	RepoURL         string `json:"repoUrl"`
}

// DownloadProgress báo tiến độ tải và cài bản cập nhật cho giao diện.
type DownloadProgress struct {
	Stage      string `json:"stage"` // "downloading" | "verifying" | "swapping" | "restarting"
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
	Message    string `json:"message"`
}

// Checker xử lý kiểm tra, tải và xác thực bản cập nhật từ GitHub Releases.
type Checker struct {
	Repo                 string
	APIBaseURL           string
	Client               *http.Client
	allowInsecureForTest bool // chỉ bật trong unit test dùng httptest cục bộ
}

func NewChecker(repo string) *Checker {
	if strings.TrimSpace(repo) == "" {
		repo = DefaultRepo
	}
	return &Checker{
		Repo:       strings.TrimSpace(repo),
		APIBaseURL: defaultAPIBaseURL,
		Client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"` // GitHub API mới có thể trả "sha256:<64-hex>"
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}

// CheckLatest gọi GitHub Releases API (kho công khai, không cần token) để kiểm tra bản mới hơn.
func (c *Checker) CheckLatest(ctx context.Context, currentVersion string) (CheckResult, error) {
	repo := strings.TrimSpace(c.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	base := strings.TrimRight(c.APIBaseURL, "/")
	if base == "" {
		base = defaultAPIBaseURL
	}
	client := c.httpClient()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s/releases/latest", base, repo), nil)
	if err != nil {
		return CheckResult{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", fmt.Sprintf("MediaVault/%s", NormalizeVersion(currentVersion)))

	resp, err := client.Do(req)
	if err != nil {
		return CheckResult{}, fmt.Errorf("không kết nối được tới GitHub (hãy kiểm tra kết nối mạng): %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return CheckResult{}, fmt.Errorf("lỗi đọc phản hồi từ GitHub: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusNotFound:
		return CheckResult{
			CurrentVersion:  NormalizeVersion(currentVersion),
			LatestVersion:   NormalizeVersion(currentVersion),
			UpdateAvailable: false,
			RepoURL:         fmt.Sprintf("https://github.com/%s", repo),
		}, fmt.Errorf("chưa có bản phát hành (Release) nào trên GitHub %s", repo)
	case http.StatusForbidden, http.StatusTooManyRequests:
		return CheckResult{}, fmt.Errorf("GitHub đang giới hạn lượt kiểm tra (HTTP %d), vui lòng thử lại sau ít phút", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckResult{}, fmt.Errorf("GitHub trả về lỗi HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return CheckResult{}, fmt.Errorf("dữ liệu phát hành từ GitHub không hợp lệ: %w", err)
	}

	curVer := NormalizeVersion(currentVersion)
	latestVer := NormalizeVersion(rel.TagName)
	updateAvail := CompareVersions(latestVer, curVer) > 0

	res := CheckResult{
		CurrentVersion:  curVer,
		LatestVersion:   latestVer,
		UpdateAvailable: updateAvail,
		ReleaseName:     strings.TrimSpace(rel.Name),
		ReleaseNotes:    strings.TrimSpace(rel.Body),
		ReleaseURL:      strings.TrimSpace(rel.HTMLURL),
		PublishedAt:     strings.TrimSpace(rel.PublishedAt),
		RepoURL:         fmt.Sprintf("https://github.com/%s", repo),
	}
	if res.ReleaseName == "" {
		res.ReleaseName = rel.TagName
	}

	// Tìm asset MediaVault.exe (hoặc file .exe duy nhất trong bản phát hành) và mã SHA-256 đi kèm.
	exeAsset, checksumAsset := pickReleaseAssets(rel.Assets)
	if exeAsset != nil {
		res.AssetName = exeAsset.Name
		res.AssetSize = exeAsset.Size
		res.DownloadURL = exeAsset.BrowserDownloadURL

		// Ưu tiên 1: digest do GitHub API cung cấp ("sha256:...").
		if h := parseDigestSHA256(exeAsset.Digest); h != "" {
			res.ExpectedSHA256 = h
		}
		// Ưu tiên 2: file SHA256SUMS.txt / *.sha256 đính kèm trong Release.
		// Chỉ tải file checksum khi thực sự có bản cập nhật mới để tránh lỗi mạng vô ích khi đã ở bản mới nhất.
		var checksumErr error
		if res.UpdateAvailable && res.ExpectedSHA256 == "" && checksumAsset != nil && checksumAsset.BrowserDownloadURL != "" {
			rawSum, err := c.fetchText(ctx, checksumAsset.BrowserDownloadURL, curVer)
			if err != nil {
				checksumErr = err
			} else {
				res.ExpectedSHA256 = ParseSHA256Text(rawSum, exeAsset.Name)
			}
		}
		// Ưu tiên 3: dòng SHA-256 ghi trong phần ghi chú Release.
		if res.ExpectedSHA256 == "" && rel.Body != "" {
			res.ExpectedSHA256 = ParseSHA256Text(rel.Body, exeAsset.Name)
		}
		if res.UpdateAvailable && res.ExpectedSHA256 == "" && checksumErr != nil {
			return res, fmt.Errorf("không tải được file mã kiểm tra %s từ GitHub: %w", checksumAsset.Name, checksumErr)
		}
	}

	return res, nil
}

// DownloadAndVerify tải file bản mới xuống destNewExe và đối chiếu chặt chẽ SHA-256 trước khi cho phép thay thế.
func (c *Checker) DownloadAndVerify(
	ctx context.Context,
	downloadURL string,
	expectedSHA256 string,
	expectedSize int64,
	destNewExe string,
	onProgress func(DownloadProgress),
) error {
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if len(expected) != 64 || !reHex64.MatchString(expected) {
		return fmt.Errorf("bản phát hành thiếu mã kiểm tra SHA-256 hợp lệ — từ chối tự cập nhật để đảm bảo an toàn")
	}
	if err := c.validateURL(downloadURL); err != nil {
		return fmt.Errorf("đường dẫn tải bản cập nhật không hợp lệ: %w", err)
	}

	_ = os.Remove(destNewExe)

	dlClient := &http.Client{
		Timeout:       5 * time.Minute,
		CheckRedirect: c.checkRedirect,
	}
	if c.Client != nil && c.Client.Transport != nil {
		dlClient.Transport = c.Client.Transport
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MediaVault-Updater")

	resp, err := dlClient.Do(req)
	if err != nil {
		return fmt.Errorf("tải bản cập nhật thất bại (kiểm tra kết nối mạng): %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("không tải được file cập nhật (HTTP %d)", resp.StatusCode)
	}

	total := expectedSize
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}

	outFile, err := os.OpenFile(destNewExe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("không tạo được file tạm %s: %w", filepath.Base(destNewExe), err)
	}

	cleanupFile := true
	defer func() {
		if cleanupFile {
			_ = os.Remove(destNewExe)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxExeDownloadSize+1)
	buf := make([]byte, 64*1024)
	var written int64
	lastEmit := time.Time{}

	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxExeDownloadSize {
				_ = outFile.Close()
				return fmt.Errorf("file bản cập nhật vượt quá giới hạn kích thước an toàn")
			}
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				_ = outFile.Close()
				return fmt.Errorf("lỗi ghi file bản cập nhật: %w", wErr)
			}
			_, _ = hasher.Write(buf[:n])

			if onProgress != nil && (lastEmit.IsZero() || time.Since(lastEmit) >= 120*time.Millisecond) {
				pct := 0
				if total > 0 {
					pct = int((written * 100) / total)
					if pct > 100 {
						pct = 100
					}
				}
				onProgress(DownloadProgress{
					Stage:      "downloading",
					Downloaded: written,
					Total:      total,
					Percent:    pct,
					Message:    "Đang tải MediaVault.new.exe...",
				})
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = outFile.Close()
			return fmt.Errorf("lỗi trong quá trình tải bản cập nhật: %w", readErr)
		}
	}

	if err := outFile.Close(); err != nil {
		return fmt.Errorf("không đóng được file bản cập nhật: %w", err)
	}
	if written == 0 {
		return fmt.Errorf("file tải về bị rỗng")
	}

	if onProgress != nil {
		onProgress(DownloadProgress{
			Stage:      "verifying",
			Downloaded: written,
			Total:      written,
			Percent:    100,
			Message:    "Đang xác thực mã SHA-256...",
		})
	}

	actual := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if actual != expected {
		return fmt.Errorf("mã SHA-256 không khớp (tệp tải về có thể bị hỏng hoặc không đúng bản phát hành)")
	}

	cleanupFile = false
	return nil
}

// SwapExecutables đổi tên file đang chạy thành MediaVault.old.exe và đưa MediaVault.new.exe vào thay thế.
// Nếu bước đổi tên thứ hai thất bại thì tự động khôi phục lại file cũ.
func SwapExecutables(currentExe, newExe, oldExe string) error {
	// Xóa bản .old.exe còn sót lại (nếu có) trước khi đổi tên.
	if _, err := os.Stat(oldExe); err == nil {
		if err := os.Remove(oldExe); err != nil {
			return fmt.Errorf("không thể dọn file %s cũ: %w", filepath.Base(oldExe), err)
		}
	}

	if err := os.Rename(currentExe, oldExe); err != nil {
		return fmt.Errorf("không thể đổi tên file đang chạy thành %s: %w", filepath.Base(oldExe), err)
	}

	if err := os.Rename(newExe, currentExe); err != nil {
		// Khôi phục ngay bản cũ nếu đưa bản mới vào vị trí thất bại.
		_ = os.Rename(oldExe, currentExe)
		_ = os.Remove(newExe)
		return fmt.Errorf("không thể đặt bản mới vào vị trí chạy (đã khôi phục bản cũ): %w", err)
	}
	return nil
}

// RollbackSwap hoàn tác lại bản .old.exe nếu bản mới không thể khởi động được.
// Tuyệt đối không xóa currentExe trước khi đảm bảo oldExe đã được đưa về vị trí nguyên tử.
func RollbackSwap(currentExe, oldExe string) error {
	if _, err := os.Stat(oldExe); err != nil {
		return fmt.Errorf("không tìm thấy bản cũ %s để khôi phục: %w", filepath.Base(oldExe), err)
	}

	// Ưu tiên thay thế nguyên tử bằng MoveFileExW (không cần xóa currentExe trước).
	if err := paths.ReplaceFileAtomic(oldExe, currentExe); err == nil {
		return nil
	}

	// Dự phòng: đổi tên bản lỗi sang .failed.exe trước, đưa bản cũ về vị trí chạy rồi mới xóa .failed.exe.
	failedExe := filepath.Join(filepath.Dir(currentExe), "MediaVault.failed.exe")
	_ = os.Remove(failedExe)

	movedCurrent := false
	if _, err := os.Stat(currentExe); err == nil {
		if err := os.Rename(currentExe, failedExe); err != nil {
			return fmt.Errorf("không thể tách bản cập nhật lỗi sang %s: %w", filepath.Base(failedExe), err)
		}
		movedCurrent = true
	}

	if err := os.Rename(oldExe, currentExe); err != nil {
		if movedCurrent {
			_ = os.Rename(failedExe, currentExe)
		}
		return fmt.Errorf("không thể khôi phục bản cũ %s: %w", filepath.Base(oldExe), err)
	}

	if movedCurrent {
		_ = os.Remove(failedExe)
	}
	return nil
}

// LaunchUpdatedExecutable khởi động bản MediaVault.exe mới vừa thay thế,
// truyền kèm PID tiến trình hiện tại để bản mới chờ bản cũ thoát hẳn trước khi lấy khóa SingleInstanceLock.
func LaunchUpdatedExecutable(exePath string) error {
	cmd := exec.Command(exePath, "--post-update", "--wait-pid", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}

// CleanupOldExecutable xóa MediaVault.old.exe sau khi bản mới đã khởi động ổn định.
// Thử lại nhiều lần vì Windows có thể còn giữ khóa file trong lúc tiến trình cũ đang thoát.
func CleanupOldExecutable(exeDir string) error {
	oldExe := filepath.Join(exeDir, "MediaVault.old.exe")
	newExe := filepath.Join(exeDir, "MediaVault.new.exe")
	failedExe := filepath.Join(exeDir, "MediaVault.failed.exe")

	// Dọn file .new.exe / .failed.exe bị bỏ dở nếu có.
	_ = os.Remove(newExe)
	_ = os.Remove(failedExe)

	if _, err := os.Stat(oldExe); os.IsNotExist(err) {
		return nil
	}

	var lastErr error
	for i := 0; i < 15; i++ {
		err := os.Remove(oldExe)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		lastErr = err
		time.Sleep(500 * time.Millisecond)
	}
	return lastErr
}

// IsPackagedExecutable kiểm tra app đang chạy từ file .exe thật chứ không phải bản tạm wails dev / go run.
func IsPackagedExecutable(exePath string) bool {
	if !strings.HasSuffix(strings.ToLower(exePath), ".exe") {
		return false
	}
	cleanExe := strings.ToLower(filepath.Clean(exePath))
	cleanTmp := strings.ToLower(filepath.Clean(os.TempDir()))
	if strings.HasPrefix(cleanExe, cleanTmp) || strings.Contains(cleanExe, "go-build") {
		return false
	}
	return true
}

// NormalizeVersion bỏ tiền tố 'v'/'V' và khoảng trắng.
func NormalizeVersion(v string) string {
	s := strings.TrimSpace(v)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	return s
}

// CompareVersions so sánh 2 chuỗi phiên bản SemVer 2.0.0 (vd "1.0.2" vs "0.9.5", "1.0.0" > "1.0.0-beta.1").
// Trả về >0 nếu a > b, <0 nếu a < b, 0 nếu bằng nhau.
func CompareVersions(a, b string) int {
	va := parseSemver(a)
	vb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if va.core[i] > vb.core[i] {
			return 1
		}
		if va.core[i] < vb.core[i] {
			return -1
		}
	}
	// Theo SemVer 2.0.0: bản chính thức (không có pre-release) luôn lớn hơn bản pre-release cùng major.minor.patch.
	if len(va.prerelease) == 0 && len(vb.prerelease) == 0 {
		return 0
	}
	if len(va.prerelease) == 0 {
		return 1
	}
	if len(vb.prerelease) == 0 {
		return -1
	}

	n := len(va.prerelease)
	if len(vb.prerelease) < n {
		n = len(vb.prerelease)
	}
	for i := 0; i < n; i++ {
		ia := va.prerelease[i]
		ib := vb.prerelease[i]
		if ia == ib {
			continue
		}
		isNumA := isAllDigits(ia)
		isNumB := isAllDigits(ib)
		switch {
		case isNumA && isNumB:
			if cmp := compareNumericStrings(ia, ib); cmp != 0 {
				return cmp
			}
		case isNumA && !isNumB:
			// SemVer: định danh số luôn nhỏ hơn định danh chữ.
			return -1
		case !isNumA && isNumB:
			return 1
		default:
			if ia > ib {
				return 1
			}
			return -1
		}
	}
	if len(va.prerelease) > len(vb.prerelease) {
		return 1
	}
	if len(va.prerelease) < len(vb.prerelease) {
		return -1
	}
	return 0
}

type parsedSemver struct {
	core       [3]int
	prerelease []string
}

func parseSemver(v string) parsedSemver {
	var out parsedSemver
	clean := NormalizeVersion(v)
	// Bỏ build metadata (+...) theo chuẩn SemVer.
	if idx := strings.IndexByte(clean, '+'); idx >= 0 {
		clean = clean[:idx]
	}
	corePart := clean
	if idx := strings.IndexByte(clean, '-'); idx >= 0 {
		corePart = clean[:idx]
		pre := strings.TrimSpace(clean[idx+1:])
		if pre != "" {
			out.prerelease = strings.Split(pre, ".")
		}
	}
	parts := strings.Split(corePart, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(strings.TrimSpace(parts[i])); err == nil && n >= 0 {
			out.core[i] = n
		}
	}
	return out
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// compareNumericStrings so sánh 2 chuỗi chữ số không âm có độ dài bất kỳ (tránh tràn int64).
func compareNumericStrings(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) > len(b) {
			return 1
		}
		return -1
	}
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

// ParseSHA256Text trích xuất mã SHA-256 (64 ký tự hex) ứng với targetFileName từ nội dung SHA256SUMS.txt hoặc ghi chú.
func ParseSHA256Text(content, targetFileName string) string {
	targetLower := strings.ToLower(strings.TrimSpace(targetFileName))
	lines := strings.Split(content, "\n")

	// Ưu tiên dòng có nhắc đúng tên file (vd "abcdef...  MediaVault.exe").
	if targetLower != "" {
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), targetLower) {
				if m := reHex64.FindStringSubmatch(line); len(m) == 2 {
					return strings.ToLower(m[1])
				}
			}
		}
	}

	// Nếu file chỉ có duy nhất 1 mã SHA-256 thì lấy mã đó.
	all := reHex64.FindAllStringSubmatch(content, -1)
	if len(all) == 1 && len(all[0]) == 2 {
		return strings.ToLower(all[0][1])
	}
	return ""
}

func parseDigestSHA256(digest string) string {
	d := strings.TrimSpace(digest)
	if strings.HasPrefix(strings.ToLower(d), "sha256:") {
		h := strings.TrimSpace(d[7:])
		if len(h) == 64 && reHex64.MatchString(h) {
			return strings.ToLower(h)
		}
	}
	return ""
}

func pickReleaseAssets(assets []githubAsset) (*githubAsset, *githubAsset) {
	var exeAsset *githubAsset
	var fallbackExe *githubAsset
	var checksumAsset *githubAsset

	for i := range assets {
		a := &assets[i]
		lower := strings.ToLower(strings.TrimSpace(a.Name))
		if lower == "mediavault.exe" {
			exeAsset = a
		} else if strings.HasSuffix(lower, ".exe") && fallbackExe == nil {
			fallbackExe = a
		}
		if lower == "sha256sums.txt" || strings.HasSuffix(lower, ".sha256") || strings.Contains(lower, "sha256") {
			checksumAsset = a
		}
	}
	if exeAsset == nil {
		exeAsset = fallbackExe
	}
	return exeAsset, checksumAsset
}

func (c *Checker) validateURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || u == nil || u.Host == "" {
		return fmt.Errorf("URL không hợp lệ")
	}
	scheme := strings.ToLower(u.Scheme)
	if c.allowInsecureForTest {
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("giao thức không được hỗ trợ: %q", u.Scheme)
		}
		return nil
	}
	if scheme != "https" {
		return fmt.Errorf("chỉ cho phép tải bản cập nhật qua HTTPS")
	}
	if port := u.Port(); port != "" && port != "443" {
		return fmt.Errorf("cổng URL không được phép: %s", port)
	}
	host := strings.ToLower(u.Hostname())
	if !allowedUpdateHosts[host] {
		return fmt.Errorf("tên miền %q không nằm trong danh sách tin cậy của GitHub", host)
	}
	return nil
}

func (c *Checker) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxUpdateRedirects {
		return fmt.Errorf("quá nhiều lần chuyển hướng (tối đa %d)", maxUpdateRedirects)
	}
	if req.URL == nil {
		return fmt.Errorf("URL chuyển hướng không hợp lệ")
	}
	return c.validateURL(req.URL.String())
}

func (c *Checker) httpClient() *http.Client {
	base := c.Client
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	return &http.Client{
		Transport:     base.Transport,
		Jar:           base.Jar,
		Timeout:       base.Timeout,
		CheckRedirect: c.checkRedirect,
	}
}

func (c *Checker) fetchText(ctx context.Context, rawURL, curVer string) (string, error) {
	if err := c.validateURL(rawURL); err != nil {
		return "", fmt.Errorf("URL checksum không hợp lệ: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("MediaVault/%s", curVer))
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumSize))
	if err != nil {
		return "", err
	}
	return string(b), nil
}
