package sources

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func makeTinyValidPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// makeHeaderBombPNG tạo header PNG hợp lệ với kích thước 20000x20000 (vượt trần 10000x10000 & 25M pixel).
func makeHeaderBombPNG() []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], 20000)
	binary.BigEndian.PutUint32(ihdr[4:8], 20000)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // RGB
	var chunk bytes.Buffer
	chunk.WriteString("IHDR")
	chunk.Write(ihdr[:])
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.Write(chunk.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk.Bytes()))
	return buf.Bytes()
}

func TestDownloadCover_BlocksLoopbackSSRFOnDefaultClient(t *testing.T) {
	pngBytes := makeTinyValidPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	coversDir := t.TempDir()
	// Dùng default client (nil) gọi vào 127.0.0.1 phải bị chặn chống SSRF.
	if _, err := DownloadCover(context.Background(), nil, srv.URL+"/cover.png", coversDir, "w1", "source"); err == nil {
		t.Fatalf("expected default client to block loopback cover download (SSRF)")
	}

	// Truyền srv.Client() tường minh trong test vẫn tải thành công.
	name, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/cover.png", coversDir, "w1", "source")
	if err != nil {
		t.Fatalf("expected explicit test client to succeed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(coversDir, name)); err != nil {
		t.Fatalf("expected saved cover file: %v", err)
	}
}

func TestDownloadCover_RejectsPathTraversalBombAndCorruptImage(t *testing.T) {
	pngBytes := makeTinyValidPNG(t)
	bombBytes := makeHeaderBombPNG()
	corruptBytes := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("corrupt-payload")...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/bomb.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bombBytes)
		case "/corrupt.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(corruptBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	coversDir := t.TempDir()

	// Chặn path traversal ở workUUID và suffix.
	for _, bad := range []string{"", ".", "..", "../escape", `..\escape`, "sub/dir", "a:b"} {
		if _, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/ok.png", coversDir, bad, "source"); err == nil {
			t.Errorf("expected invalid workUUID %q rejected", bad)
		}
		if _, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/ok.png", coversDir, "w1", bad); err == nil {
			t.Errorf("expected invalid suffix %q rejected", bad)
		}
	}

	// Chặn ảnh bomb 20000x20000 trước khi decode full.
	if _, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/bomb.png", coversDir, "w1", "source"); err == nil {
		t.Fatalf("expected pixel bomb PNG to be rejected")
	}

	// Chặn ảnh hỏng / polyglot.
	if _, err := DownloadCover(context.Background(), srv.Client(), srv.URL+"/corrupt.png", coversDir, "w1", "source"); err == nil {
		t.Fatalf("expected corrupt PNG to be rejected")
	}
}

func TestDownloadCover_LocalProxyAllowsPublicURLAndBlocksInternalAndRedirectSSRF(t *testing.T) {
	pngBytes := makeTinyValidPNG(t)

	// Máy chủ nội bộ (loopback) mà SSRF không bao giờ được phép truy cập qua proxy hay redirect.
	var internalHits int32
	internalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&internalHits, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer internalSrv.Close()

	// Proxy cục bộ chạy trên 127.0.0.1 giả lập HTTP_PROXY=http://127.0.0.1:7890.
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/public.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/redirect-internal":
			http.Redirect(w, r, internalSrv.URL+"/secret.png", http.StatusFound)
		case "/redirect-private":
			http.Redirect(w, r, "http://192.168.1.5/secret.png", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxySrv.Close()

	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}

	fakeLookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "cdn.example.com":
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		case "rebind.internal.test":
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		default:
			return nil, &net.DNSError{Err: "no such host", Name: host}
		}
	}

	clientWithProxy := newSafeCoverClientWith(http.ProxyURL(proxyURL), fakeLookup)
	coversDir := t.TempDir()

	// 1. Proxy cục bộ (127.0.0.1) gọi tới URL công cộng -> PHẢI THÀNH CÔNG (không bị chặn nhầm IP của proxy).
	name, err := DownloadCover(context.Background(), clientWithProxy, "http://cdn.example.com/public.png", coversDir, "w1", "proxyok")
	if err != nil {
		t.Fatalf("expected local proxy fetching public URL to succeed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(coversDir, name)); err != nil {
		t.Fatalf("expected downloaded cover file via proxy: %v", err)
	}

	// 2. Proxy cục bộ nhưng URL đích trỏ về 127.0.0.1 / localhost / private IP / DNS nội bộ -> PHẢI BỊ CHẶN.
	for _, blocked := range []string{
		internalSrv.URL + "/secret.png",
		"http://localhost:8080/secret.png",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/cover.png",
		"http://rebind.internal.test/public.png",
	} {
		if _, err := DownloadCover(context.Background(), clientWithProxy, blocked, coversDir, "w2", "blocked"); err == nil {
			t.Errorf("expected proxied request to internal target %q blocked", blocked)
		}
	}

	// 3. Proxy cục bộ gọi URL công cộng nhưng bị redirect 302 sang IP nội bộ / loopback -> PHẢI BỊ CHẶN ở CheckRedirect.
	if _, err := DownloadCover(context.Background(), clientWithProxy, "http://cdn.example.com/redirect-internal", coversDir, "w3", "redir1"); err == nil {
		t.Fatalf("expected redirect to loopback blocked")
	}
	if _, err := DownloadCover(context.Background(), clientWithProxy, "http://cdn.example.com/redirect-private", coversDir, "w3", "redir2"); err == nil {
		t.Fatalf("expected redirect to private IP blocked")
	}
	if atomic.LoadInt32(&internalHits) != 0 {
		t.Fatalf("internal loopback server should never have been contacted, got %d hits", internalHits)
	}

	// 4. Kết nối trực tiếp (không proxy) tới domain phân giải về 127.0.0.1 -> PHẢI BỊ CHẶN.
	directClient := newSafeCoverClientWith(nil, fakeLookup)
	if _, err := DownloadCover(context.Background(), directClient, "http://rebind.internal.test/cover.png", coversDir, "w4", "direct"); err == nil {
		t.Fatalf("expected direct SSRF to DNS-resolved loopback blocked")
	}
}

func TestDownloadCoverBlocksIPv6ZoneNonCanonicalIPv4AndSpecialPrefixes(t *testing.T) {
	coversDir := t.TempDir()
	proxyHit := false
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()

	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	failingLookup := func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: host}
	}
	proxiedClient := newSafeCoverClientWith(http.ProxyURL(proxyURL), failingLookup)

	blockedURLs := []string{
		"http://[::1%25lo]/cover.png",
		"http://[fe80::1%25eth0]/cover.png",
		"http://127.1/cover.png",
		"http://2130706433/cover.png",
		"http://0x7f000001/cover.png",
		"http://0177.0.0.1/cover.png",
		"http://0.1.2.3/cover.png",
		"http://240.0.0.1/cover.png",
		"http://[64:ff9b::127.0.0.1]/cover.png",
	}
	for _, raw := range blockedURLs {
		if _, err := DownloadCover(context.Background(), proxiedClient, raw, coversDir, "w5", "ssrf"); err == nil {
			t.Errorf("expected SSRF URL %q to be blocked before reaching proxy", raw)
		}
	}
	if proxyHit {
		t.Fatalf("proxy should never have been contacted for blocked URLs")
	}
}
