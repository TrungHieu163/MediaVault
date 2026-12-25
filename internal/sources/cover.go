package sources

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mediavault/internal/covers"
	"mediavault/internal/paths"
)

const (
	maxRemoteCoverBytes = 10 * 1024 * 1024 // Giới hạn ảnh bìa tải về tối đa 10 MB
	maxCoverRedirects   = 5
)

var (
	cgnatPrefix      = netip.MustParsePrefix("100.64.0.0/10")
	thisNetPrefix    = netip.MustParsePrefix("0.0.0.0/8")
	reservedV4Prefix = netip.MustParsePrefix("240.0.0.0/4")
	nat64Prefix      = netip.MustParsePrefix("64:ff9b::/96")
	nat64LocalPrefix = netip.MustParsePrefix("64:ff9b:1::/48")
)

// isBlockedRemoteAddr trả về true nếu địa chỉ IP thuộc mạng nội bộ, loopback, link-local,
// multicast, CGNAT, NAT64, hoặc dải dành riêng/không xác định (chống SSRF).
func isBlockedRemoteAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	// Bỏ zone (vd ::1%lo, fe80::1%eth0) và gỡ IPv4-mapped IPv6 (vd ::ffff:127.0.0.1).
	addr = addr.WithZone("").Unmap()

	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		if cgnatPrefix.Contains(addr) || thisNetPrefix.Contains(addr) || reservedV4Prefix.Contains(addr) {
			return true
		}
	} else if addr.Is6() {
		if nat64Prefix.Contains(addr) || nat64LocalPrefix.Contains(addr) {
			return true
		}
	}
	return false
}

// isBlockedRemoteIP trả về true nếu IP thuộc mạng nội bộ, loopback, link-local, multicast hoặc không xác định (chống SSRF).
func isBlockedRemoteIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	return isBlockedRemoteAddr(addr)
}

// isSuspiciousNumericHost chặn các dạng IPv4 phi chuẩn (vd 127.1, 2130706433, 0x7f000001, 0177.0.0.1)
// mà netip.ParseAddr từ chối nhưng một số proxy/resolver có thể phân giải thành 127.0.0.1.
func isSuspiciousNumericHost(host string) bool {
	if host == "" {
		return false
	}
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		if strings.HasPrefix(p, "0x") || strings.HasPrefix(p, "0X") {
			hexPart := p[2:]
			if hexPart == "" {
				return false
			}
			for i := 0; i < len(hexPart); i++ {
				c := hexPart[i]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
					return false
				}
			}
			continue
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

type coverProxyCtxKey struct{}

// canonicalHostPort chuẩn hóa host:port từ URL giống cách net/http.Transport dùng khi dial proxy.
func canonicalHostPort(u *url.URL) string {
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}

// validateTargetCoverURL kiểm tra URL đích không trỏ tới localhost hay IP nội bộ/loopback/link-local.
// Khi đi qua proxy, vẫn kiểm tra IP literal, tên miền localhost và kết quả DNS (nếu máy giải được).
func validateTargetCoverURL(
	ctx context.Context,
	u *url.URL,
	lookup func(context.Context, string) ([]net.IPAddr, error),
	viaProxy bool,
) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("URL ảnh bìa không hợp lệ")
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" {
		return fmt.Errorf("URL ảnh bìa thiếu tên miền")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("chặn tải ảnh bìa từ địa chỉ nội bộ hoặc loopback (%s)", host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" || isBlockedRemoteAddr(addr) {
			return fmt.Errorf("chặn tải ảnh bìa từ địa chỉ nội bộ hoặc loopback (%s)", host)
		}
		return nil
	}
	if isSuspiciousNumericHost(host) {
		return fmt.Errorf("chặn tải ảnh bìa từ địa chỉ IP không chuẩn (%s)", host)
	}
	if viaProxy && lookup != nil {
		// Nếu máy cục bộ phân giải được DNS của host đích mà trỏ vào IP nội bộ thì chặn ngay trước khi gửi qua proxy.
		if ips, err := lookup(ctx, host); err == nil {
			for _, ipAddr := range ips {
				if isBlockedRemoteIP(ipAddr.IP) {
					return fmt.Errorf("chặn tải ảnh bìa từ địa chỉ nội bộ hoặc loopback (%s)", host)
				}
			}
		}
	}
	return nil
}

type safeCoverRoundTripper struct {
	transport *http.Transport
	proxyFunc func(*http.Request) (*url.URL, error)
	lookup    func(context.Context, string) ([]net.IPAddr, error)
}

func (rt *safeCoverRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	var proxyURL *url.URL
	if rt.proxyFunc != nil {
		var err error
		proxyURL, err = rt.proxyFunc(req)
		if err != nil {
			return nil, err
		}
	}
	if err := validateTargetCoverURL(req.Context(), req.URL, rt.lookup, proxyURL != nil); err != nil {
		return nil, err
	}
	if proxyURL != nil {
		// Cho phép DialContext kết nối đúng tới host:port của proxy cấu hình trong môi trường
		// (vd 127.0.0.1:7890), nhưng vẫn chặn URL đích trỏ về nội bộ.
		ctx := context.WithValue(req.Context(), coverProxyCtxKey{}, canonicalHostPort(proxyURL))
		req = req.Clone(ctx)
	}
	return rt.transport.RoundTrip(req)
}

// newSafeCoverClient tạo HTTP client chống SSRF:
// - Luôn kiểm tra URL đích (kể cả khi đi qua HTTP_PROXY/HTTPS_PROXY và ở mọi redirect hop).
// - Kết nối trực tiếp: phân giải DNS, chặn mọi IP nội bộ và dial trực tiếp IP đã duyệt (chống DNS rebinding).
// - Kết nối qua proxy môi trường: cho phép dial đúng địa chỉ proxy cục bộ nhưng vẫn chặn URL đích nội bộ.
func newSafeCoverClient() *http.Client {
	return newSafeCoverClientWith(http.ProxyFromEnvironment, net.DefaultResolver.LookupIPAddr)
}

func newSafeCoverClientWith(
	proxyFunc func(*http.Request) (*url.URL, error),
	lookup func(context.Context, string) ([]net.IPAddr, error),
) *http.Client {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 proxyFunc,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowedProxy, ok := ctx.Value(coverProxyCtxKey{}).(string); ok && allowedProxy != "" && strings.EqualFold(addr, allowedProxy) {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("địa chỉ máy chủ ảnh bìa không hợp lệ: %w", err)
			}
			if addr, err := netip.ParseAddr(host); err == nil {
				if addr.Zone() != "" || isBlockedRemoteAddr(addr) {
					return nil, fmt.Errorf("chặn tải ảnh bìa từ địa chỉ nội bộ hoặc loopback (%s)", host)
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(addr.Unmap().String(), port))
			}
			if isSuspiciousNumericHost(host) {
				return nil, fmt.Errorf("chặn tải ảnh bìa từ địa chỉ IP không chuẩn (%s)", host)
			}
			ips, err := lookup(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("không phân giải được địa chỉ IP cho %s", host)
			}
			for _, ipAddr := range ips {
				if isBlockedRemoteIP(ipAddr.IP) {
					return nil, fmt.Errorf("chặn tải ảnh bìa từ địa chỉ nội bộ hoặc loopback (%s)", host)
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}

	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &safeCoverRoundTripper{
			transport: transport,
			proxyFunc: proxyFunc,
			lookup:    lookup,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxCoverRedirects {
				return fmt.Errorf("URL ảnh bìa chuyển hướng quá %d lần", maxCoverRedirects)
			}
			var proxyURL *url.URL
			if proxyFunc != nil {
				proxyURL, _ = proxyFunc(req)
			}
			if err := validateTargetCoverURL(req.Context(), req.URL, lookup, proxyURL != nil); err != nil {
				return err
			}
			return nil
		},
	}
}

var defaultSafeCoverClient = newSafeCoverClient()

// validateCoverPathSegment đảm bảo workUUID / suffix là chuỗi phẳng an toàn (không chứa /, \, .., :).
func validateCoverPathSegment(label, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || s == ".." ||
		strings.Contains(s, "..") ||
		strings.ContainsAny(s, `/\:`) ||
		strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("%s không hợp lệ cho tên file ảnh bìa", label)
	}
	return s, nil
}

// DownloadCover tải ảnh bìa từ URL http/https về thư mục data/covers/ để hiển thị offline 100%.
func DownloadCover(ctx context.Context, client *http.Client, rawURL, coversDir, workUUID, suffix string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", nil
	}

	cleanUUID, err := validateCoverPathSegment("workUUID", workUUID)
	if err != nil {
		return "", err
	}
	cleanSuffix, err := validateCoverPathSegment("suffix", suffix)
	if err != nil {
		return "", err
	}

	u, err := url.Parse(trimmed)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("URL ảnh bìa không hợp lệ")
	}

	if client == nil {
		client = defaultSafeCoverClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "MediaVault/0.1 (Personal Desktop App)")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("không tải được ảnh bìa: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("tải ảnh bìa thất bại (HTTP %d)", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteCoverBytes+1))
	if err != nil {
		return "", fmt.Errorf("lỗi đọc dữ liệu ảnh bìa: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("ảnh bìa tải về bị rỗng")
	}
	if len(data) > maxRemoteCoverBytes {
		return "", fmt.Errorf("ảnh bìa vượt quá giới hạn 10 MB")
	}

	ext, ok := imageExtFromMIME(http.DetectContentType(data))
	if !ok {
		return "", fmt.Errorf("định dạng ảnh bìa không được hỗ trợ")
	}

	// Kiểm tra kích thước pixel (chống decompression bomb) và giải mã thực sự (chống ảnh hỏng/polyglot).
	if _, err := covers.ValidateAndDecodeImage(data); err != nil {
		return "", fmt.Errorf("ảnh bìa tải về không hợp lệ: %w", err)
	}

	// Thu nhỏ cạnh dài tối đa 600px, nén JPEG chất lượng 85 (chỉ dùng nếu nhỏ hơn file gốc; GIF giữ nguyên).
	data, ext, _ = covers.OptimizeImage(data, ext)

	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		return "", fmt.Errorf("không tạo được thư mục ảnh bìa: %w", err)
	}

	filename := fmt.Sprintf("%s_%s%s", cleanUUID, cleanSuffix, ext)
	if filepath.Base(filename) != filename || strings.ContainsAny(filename, `/\`) {
		return "", fmt.Errorf("tên file ảnh bìa không hợp lệ")
	}

	absCoversDir, err := filepath.Abs(coversDir)
	if err != nil {
		return "", fmt.Errorf("không xác định được thư mục ảnh bìa: %w", err)
	}
	dest, err := filepath.Abs(filepath.Join(absCoversDir, filename))
	if err != nil {
		return "", fmt.Errorf("không xác định được đường dẫn ảnh bìa: %w", err)
	}
	rel, err := filepath.Rel(absCoversDir, dest)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", fmt.Errorf("đường dẫn ảnh bìa nằm ngoài thư mục covers")
	}

	if err := writeFileAtomic(absCoversDir, dest, data); err != nil {
		return "", fmt.Errorf("không lưu được ảnh bìa cục bộ: %w", err)
	}
	return filename, nil
}

func writeFileAtomic(dir, destPath string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".mv-dlcover-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := paths.ReplaceFileAtomic(tmpPath, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func imageExtFromMIME(mime string) (string, bool) {
	switch mime {
	case "image/png":
		return ".png", true
	case "image/jpeg":
		return ".jpg", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	default:
		return "", false
	}
}
