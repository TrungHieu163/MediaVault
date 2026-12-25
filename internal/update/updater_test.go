package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.0", "0.1.0", 1},
		{"v1.0.0", "0.9.9", 1},
		{"1.0.1", "v1.0.0", 1},
		{"0.1.0", "v0.1.0", 0},
		{"0.1.0", "0.2.0", -1},
		{"1.2.3", "1.2.10", -1},
		// SemVer pre-release
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
		{"1.0.0-rc.1", "1.0.0-beta.11", 1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		// Định danh pre-release toàn chữ số > 19 chữ số (không tràn strconv.Atoi)
		{"1.0.0-beta.999999999999999999999", "1.0.0-beta.1000000000000000000000", -1},
		{"1.0.0-beta.1000000000000000000000", "1.0.0-beta.999999999999999999999", 1},
		{"1.0.0-beta.000123", "1.0.0-beta.123", 0},
		{"1.0.0-999999999999999999999999", "1.0.0-alpha", -1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseSHA256Text(t *testing.T) {
	h1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	h2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	multi := fmt.Sprintf("%s  other.zip\n%s  MediaVault.exe\n", h1, h2)
	if got := ParseSHA256Text(multi, "MediaVault.exe"); got != h2 {
		t.Fatalf("expected %s, got %q", h2, got)
	}
	if got := ParseSHA256Text(h1+"\n", "MediaVault.exe"); got != h1 {
		t.Fatalf("expected single hash %s, got %q", h1, got)
	}
}

func TestCheckLatestAndDownloadVerifySHA256(t *testing.T) {
	fakeExeBytes := []byte("MZ-fake-mediavault-new-binary-payload-v1.0.0")
	sum := sha256.Sum256(fakeExeBytes)
	expectedHash := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/TrungHieu163/MediaVault/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v1.0.0",
				"name":         "MediaVault v1.0.0",
				"body":         "Bản phát hành đầu tiên",
				"html_url":     "https://github.com/TrungHieu163/MediaVault/releases/tag/v1.0.0",
				"published_at": "2026-12-23T06:00:00Z",
				"assets": []map[string]any{
					{
						"name":                 "MediaVault.exe",
						"size":                 len(fakeExeBytes),
						"browser_download_url": srv.URL + "/download/MediaVault.exe",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 90,
						"browser_download_url": srv.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  MediaVault.exe\n", expectedHash)
		case "/download/MediaVault.exe":
			_, _ = w.Write(fakeExeBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		Repo:                 DefaultRepo,
		APIBaseURL:           srv.URL,
		Client:               srv.Client(),
		allowInsecureForTest: true,
	}

	res, err := checker.CheckLatest(context.Background(), "0.1.0")
	if err != nil {
		t.Fatalf("CheckLatest failed: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "1.0.0" {
		t.Fatalf("expected update to 1.0.0 available, got %+v", res)
	}
	if res.ExpectedSHA256 != expectedHash {
		t.Fatalf("expected hash %s, got %s", expectedHash, res.ExpectedSHA256)
	}

	// Đã ở bản mới nhất thì UpdateAvailable = false.
	upToDate, err := checker.CheckLatest(context.Background(), "1.0.0")
	if err != nil {
		t.Fatalf("CheckLatest up-to-date failed: %v", err)
	}
	if upToDate.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable=false when already 1.0.0")
	}

	// Tải và kiểm tra SHA-256 đúng.
	dir := t.TempDir()
	newExe := filepath.Join(dir, "MediaVault.new.exe")
	if err := checker.DownloadAndVerify(context.Background(), res.DownloadURL, res.ExpectedSHA256, res.AssetSize, newExe, nil); err != nil {
		t.Fatalf("DownloadAndVerify valid failed: %v", err)
	}
	gotBytes, err := os.ReadFile(newExe)
	if err != nil || string(gotBytes) != string(fakeExeBytes) {
		t.Fatalf("downloaded file mismatch: err=%v", err)
	}

	// Tải với SHA-256 sai -> phải báo lỗi và XÓA ngay file .new.exe!
	badExe := filepath.Join(dir, "MediaVault.bad.exe")
	wrongHash := "0000000000000000000000000000000000000000000000000000000000000000"
	if err := checker.DownloadAndVerify(context.Background(), res.DownloadURL, wrongHash, res.AssetSize, badExe, nil); err == nil {
		t.Fatalf("expected error on SHA-256 mismatch")
	}
	if _, err := os.Stat(badExe); !os.IsNotExist(err) {
		t.Fatalf("expected mismatched file deleted immediately")
	}
}

func TestSwapRollbackAndCleanup(t *testing.T) {
	dir := t.TempDir()
	curExe := filepath.Join(dir, "MediaVault.exe")
	newExe := filepath.Join(dir, "MediaVault.new.exe")
	oldExe := filepath.Join(dir, "MediaVault.old.exe")

	_ = os.WriteFile(curExe, []byte("old-v0.1.0"), 0o755)
	_ = os.WriteFile(newExe, []byte("new-v1.0.0"), 0o755)

	if err := SwapExecutables(curExe, newExe, oldExe); err != nil {
		t.Fatalf("SwapExecutables failed: %v", err)
	}
	curBytes, _ := os.ReadFile(curExe)
	oldBytes, _ := os.ReadFile(oldExe)
	if string(curBytes) != "new-v1.0.0" || string(oldBytes) != "old-v0.1.0" {
		t.Fatalf("unexpected swap state: cur=%q old=%q", string(curBytes), string(oldBytes))
	}

	// Thử rollback khi bản mới không chạy được.
	if err := RollbackSwap(curExe, oldExe); err != nil {
		t.Fatalf("RollbackSwap failed: %v", err)
	}
	curBytes, _ = os.ReadFile(curExe)
	if string(curBytes) != "old-v0.1.0" {
		t.Fatalf("expected rollback to restore old binary, got %q", string(curBytes))
	}

	// Thử dọn MediaVault.old.exe và .new.exe khi bản mới khởi động ổn định.
	_ = os.WriteFile(oldExe, []byte("stale-old"), 0o755)
	_ = os.WriteFile(newExe, []byte("stale-new"), 0o755)
	if err := CleanupOldExecutable(dir); err != nil {
		t.Fatalf("CleanupOldExecutable failed: %v", err)
	}
	if _, err := os.Stat(oldExe); !os.IsNotExist(err) {
		t.Fatalf("expected oldExe removed")
	}
	if _, err := os.Stat(newExe); !os.IsNotExist(err) {
		t.Fatalf("expected newExe removed")
	}
}

func TestParseWaitPIDAndPostUpdateFlag(t *testing.T) {
	if pid, ok := ParseWaitPID([]string{"MediaVault.exe", "--post-update", "--wait-pid", "12345"}); !ok || pid != 12345 {
		t.Fatalf("expected pid=12345 ok=true, got pid=%d ok=%v", pid, ok)
	}
	if pid, ok := ParseWaitPID([]string{"MediaVault.exe", "--wait-pid=9876"}); !ok || pid != 9876 {
		t.Fatalf("expected pid=9876 ok=true, got pid=%d ok=%v", pid, ok)
	}
	if _, ok := ParseWaitPID([]string{"MediaVault.exe", "--wait-pid", "abc"}); ok {
		t.Fatalf("expected invalid pid to return ok=false")
	}
	if !HasPostUpdateFlag([]string{"MediaVault.exe", "--post-update"}) {
		t.Fatalf("expected HasPostUpdateFlag=true")
	}
	if HasPostUpdateFlag([]string{"MediaVault.exe"}) {
		t.Fatalf("expected HasPostUpdateFlag=false")
	}
}

func TestWaitForProcessExit(t *testing.T) {
	// Chạy 1 tiến trình con ngắn (~250ms) rồi kiểm tra WaitForProcessExit chờ đúng tới khi tiến trình con thoát.
	cmd := exec.Command("cmd", "/c", "ping", "-n", "1", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start child process in test env: %v", err)
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
	}()

	if err := WaitForProcessExit(pid, 5*time.Second); err != nil {
		t.Fatalf("WaitForProcessExit failed: %v", err)
	}

	// PID không tồn tại nữa phải trả nil ngay lập tức (không treo).
	if err := WaitForProcessExit(pid, 1*time.Second); err != nil {
		t.Fatalf("WaitForProcessExit on already exited pid failed: %v", err)
	}
}

func TestUpdaterRejectsHTTPAndNonGitHubURLsAndRedirects(t *testing.T) {
	checker := NewChecker(DefaultRepo)
	validHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	dest := filepath.Join(t.TempDir(), "MediaVault.new.exe")

	badURLs := []string{
		"http://github.com/TrungHieu163/MediaVault/releases/download/v1.0.0/MediaVault.exe",
		"https://evil.example.com/MediaVault.exe",
		"https://github.com.evil.com/MediaVault.exe",
		"https://github.com:8443/TrungHieu163/MediaVault/releases/download/v1.0.0/MediaVault.exe",
		"ftp://github.com/file.exe",
	}
	for _, u := range badURLs {
		if err := checker.DownloadAndVerify(context.Background(), u, validHash, 10, dest, nil); err == nil {
			t.Errorf("DownloadAndVerify should reject %q", u)
		}
		if _, err := checker.fetchText(context.Background(), u, "1.0.0"); err == nil {
			t.Errorf("fetchText should reject %q", u)
		}
	}

	// Kiểm tra CheckRedirect cũng chặn chuyển hướng sang domain ngoài allowlist.
	reqBad, _ := http.NewRequest(http.MethodGet, "https://evil.example/payload.exe", nil)
	if err := checker.checkRedirect(reqBad, []*http.Request{reqBad}); err == nil {
		t.Fatalf("checkRedirect should reject redirect to non-GitHub host")
	}
	for _, goodURL := range []string{
		"https://objects.githubusercontent.com/release/MediaVault.exe",
		"https://objects-origin.githubusercontent.com/release/MediaVault.exe",
		"https://github-releases.githubusercontent.com/12345/MediaVault.exe",
		"https://release-assets.githubusercontent.com/github-production-release-asset/MediaVault.exe",
	} {
		reqGood, _ := http.NewRequest(http.MethodGet, goodURL, nil)
		if err := checker.checkRedirect(reqGood, []*http.Request{reqGood}); err != nil {
			t.Fatalf("checkRedirect should allow %s, got %v", goodURL, err)
		}
	}
}

func TestCheckLatestReturnsErrorWhenChecksumFetchFails(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/TrungHieu163/MediaVault/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.0.0",
				"name":     "MediaVault v2.0.0",
				"body":     "Không có SHA trong release notes",
				"assets": []map[string]any{
					{
						"name":                 "MediaVault.exe",
						"size":                 100,
						"browser_download_url": srv.URL + "/download/MediaVault.exe",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 64,
						"browser_download_url": srv.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		Repo:                 DefaultRepo,
		APIBaseURL:           srv.URL,
		Client:               srv.Client(),
		allowInsecureForTest: true,
	}

	_, err := checker.CheckLatest(context.Background(), "1.0.0")
	if err == nil {
		t.Fatalf("expected error when SHA256SUMS.txt download fails and no fallback SHA exists")
	}
}

func TestCheckLatestSkipsChecksumFetchWhenAlreadyUpToDate(t *testing.T) {
	checksumFetched := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/TrungHieu163/MediaVault/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.0.15",
				"name":     "MediaVault v1.0.15",
				"body":     "No hash in body",
				"html_url": "https://github.com/TrungHieu163/MediaVault/releases/tag/v1.0.15",
				"assets": []map[string]any{
					{
						"name":                 "MediaVault.exe",
						"size":                 100,
						"browser_download_url": srv.URL + "/download/MediaVault.exe",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 64,
						"browser_download_url": srv.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			checksumFetched = true
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		Repo:                 DefaultRepo,
		APIBaseURL:           srv.URL,
		Client:               srv.Client(),
		allowInsecureForTest: true,
	}

	res, err := checker.CheckLatest(context.Background(), "1.0.15")
	if err != nil {
		t.Fatalf("expected no error when already up to date, got %v", err)
	}
	if res.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable=false")
	}
	if checksumFetched {
		t.Fatalf("expected CheckLatest not to fetch SHA256SUMS.txt when already up to date")
	}
}

func TestRollbackSwapPreservesCurrentExeWhenOldMissing(t *testing.T) {
	dir := t.TempDir()
	curExe := filepath.Join(dir, "MediaVault.exe")
	oldExe := filepath.Join(dir, "MediaVault.old.exe")
	if err := os.WriteFile(curExe, []byte("current-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Nếu oldExe không tồn tại -> RollbackSwap báo lỗi nhưng TUYỆT ĐỐI không xóa currentExe!
	if err := RollbackSwap(curExe, oldExe); err == nil {
		t.Fatalf("expected error when oldExe is missing")
	}
	got, err := os.ReadFile(curExe)
	if err != nil || string(got) != "current-binary" {
		t.Fatalf("currentExe must remain untouched when rollback fails: err=%v got=%q", err, string(got))
	}
}
