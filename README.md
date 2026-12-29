# MediaVault

Ứng dụng desktop gọn nhẹ, **offline-first** và **portable** dành cho Windows 10/11 để lưu trữ và theo dõi thư viện **Game, Anime, Manga và Light Novel** cá nhân.

- **Không tài khoản, không cloud, không quảng cáo** — toàn bộ dữ liệu nằm gọn trong thư mục `data/` ngay cạnh file `MediaVault.exe`.
- **Ưu tiên lấy dữ liệu có sẵn** từ **AniList** (Anime, Manga, Light Novel), **RanobeDB** (Light Novel) và **RAWG** (Game), nhập tay nhanh khi nguồn không có.
- **Giao diện phẳng kiểu desktop** (lấy cảm hứng từ Playnite & Benri), để ảnh bìa làm màu sắc chính.

---

## Tính năng chính

- **4 mục riêng biệt:** `Game`, `Anime`, `Manga`, `Novel` (mỗi mục có nhãn trạng thái tự nhiên riêng: *Đang chơi / Đã chơi*, *Đang xem / Đã xem*, *Đang đọc / Đã đọc*, *Dự định*, *Dropped*).
- **Tìm & thêm từ nguồn ngoài:**
  - **AniList** (miễn phí, không cần API key): Anime, Manga, Light Novel.
  - **RanobeDB** (miễn phí, không cần API key): Light Novel kèm đầy đủ danh sách tập (Vol) đã phát hành.
  - **RAWG** (miễn phí, mỗi người tự dán API key cá nhân trong *Cài đặt → Nguồn dữ liệu*): Game, hệ máy phát hành, DLC/bản mở rộng.
  - Tự động tải ảnh bìa về lưu cục bộ (`data/covers/`) để xem offline; tự thích ứng khung **`2:3`** (ảnh dọc) và **`16:9`** (ảnh ngang).
  - Cảnh báo trùng theo nguồn/ID và trùng tên cùng mục; cho phép **gắn/đổi nguồn** về sau cho tác phẩm đã nhập tay.
- **Tách dữ liệu gốc & phần sửa tay:** Trường nào bạn sửa đổi sẽ được **khóa** (làm mới không ghi đè), kèm nút **Hoàn tác** từng trường về dữ liệu gốc của nguồn ngay cả khi offline.
- **Làm mới từ nguồn:** Cập nhật 1 tác phẩm hoặc **Làm mới nhóm** theo hàng đợi giãn cách (tôn trọng giới hạn lượt gọi API của AniList & RAWG).
- **Tiến độ & Hệ máy:** Bộ đếm tập/chương, checklist Vol `1…N` / DLC (ẩn được mục thừa từ nguồn), nút `+1` nhanh, gợi ý chuyển sang *Đã hoàn thành* khi đủ tiến độ; tick hệ máy đã chơi cho Game.
- **Studio / Tác giả & Series:** Bấm vào Studio/Tác giả hoặc Tag để lọc các tác phẩm cùng nhóm; gom **Series / Franchise** kèm gợi ý nối tự động từ dữ liệu `relations` của API.
- **3 chế độ xem & điều khiển nhanh:** `Chi tiết` (Master–Detail), `Danh sách` (bảng sắp xếp theo cột), `Lưới` (poster phẳng); menu chuột phải trên cả 3 chế độ; tìm kiếm không dấu theo tên chính, tên Nhật và tên phụ.
- **Sao lưu & Khôi phục:** Xuất/nhập **ZIP** (dữ liệu + ảnh bìa) và **JSON** (dữ liệu gọn nhẹ); hỗ trợ **Ghi đè toàn bộ** (tự tạo backup an toàn vào `data/backups/`) và **Gộp (Merge)** xử lý xung đột. *Không bao giờ đóng gói `config.json` (API key).*
- **Giao diện & Cài đặt 4 tab:** Chế độ **Tối** / **Gradient** (phối ánh nền theo màu nhấn), 6 màu nhấn sẵn + bảng chọn màu **RGB** tùy ý, tùy chọn **Font chữ giao diện** (`Be Vietnam Pro` mặc định đóng gói cục bộ, `Segoe UI`, hoặc font cài sẵn trên máy; số liệu luôn dùng `JetBrains Mono` đóng gói cục bộ). Hộp thoại Cài đặt chia 4 tab: *Giao diện* · *Nguồn dữ liệu* · *Sao lưu & Dữ liệu* · *Cập nhật & Thông tin*.
- **Tự cập nhật:** Kiểm tra bản phát hành mới từ GitHub Releases, xác thực **SHA-256**, tự thay file `.exe` an toàn và giữ nguyên `data/`.

---

## Cách dùng nhanh (không cần cài đặt)

1. Vào trang [**Releases**](https://github.com/TrungHieu163/MediaVault/releases/latest) và tải `MediaVault.exe`.
2. Đặt `MediaVault.exe` vào một thư mục riêng (ví dụ `D:\Apps\MediaVault\`) rồi mở chạy.
   > Nếu Windows SmartScreen cảnh báo (vì file `.exe` không ký số), bấm **More info → Run anyway**.
3. Để tìm và thêm **Game** từ RAWG:
   - Đăng ký API key miễn phí tại [rawg.io/apidocs](https://rawg.io/apidocs) (20.000 lượt/tháng cho mục đích cá nhân).
   - Mở **Cài đặt → Nguồn dữ liệu** trong MediaVault → dán key → **Kiểm tra kết nối** → **Lưu API key**.
   > **Anime, Manga và Light Novel** dùng AniList & RanobeDB công khai nên không cần API key.

### Cấu trúc thư mục portable

```text
MediaVault/
├── MediaVault.exe          # File chạy duy nhất
└── data/
    ├── library.db          # SQLite chứa toàn bộ thư viện (schema v7)
    ├── config.json         # Cài đặt riêng máy (API key, chế độ hiển thị, màu nhấn, font chữ, tự sao lưu)
    ├── covers/             # Ảnh bìa tải về cục bộ
    ├── webview/            # Cache của WebView2 (không sinh dữ liệu ở %APPDATA%)
    └── backups/            # Tối đa 5 bản sao lưu tự động gần nhất mỗi loại
```

Muốn chuyển sang máy khác, chỉ cần chép nguyên thư mục `MediaVault/`.

---

## Phím tắt & thao tác chuột

| Thao tác | Công dụng |
|---|---|
| `Ctrl+K` hoặc `/` | Nhảy vào ô tìm kiếm nhanh |
| `↑` `↓` (`←` `→` trong Lưới) | Di chuyển giữa các tác phẩm |
| `Enter` | Mở tác phẩm đang chọn ở chế độ **Chi tiết** |
| `Chuột phải` | Mở menu thao tác nhanh trên cả 3 chế độ xem |
| `Nút Back / Forward` trên chuột (hoặc `Alt+←` / `Alt+→`) | Lùi / tiến các trang vừa xem |
| `Esc` | Đóng theo thứ tự: Menu chuột phải → Hộp thoại → Bảng Bộ lọc |
| `Ctrl+V` (trong hộp thoại Thêm/Sửa) | Dán ảnh bìa trực tiếp từ clipboard |

---

## Hướng dẫn tự Fork và Build

MediaVault dùng **Wails v2** + **Go** + **SQLite thuần Go (`modernc.org/sqlite`)** nên **không cần cài MinGW/GCC**.

### 1. Yêu cầu môi trường (Windows 10/11)

- [Go](https://go.dev/dl/) `1.26` trở lên
- [Node.js LTS](https://nodejs.org/) (kèm `npm`)
- [Git](https://git-scm.com/downloads)
- **WebView2 Runtime** (thường có sẵn trên Windows 10/11)
- **Wails CLI v2** (không dùng v3):

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4
```

Kiểm tra môi trường:

```powershell
wails doctor
```

### 2. Fork và clone mã nguồn

1. Bấm nút **Fork** ở góc trên phải trang repo GitHub này để tạo bản sao trên tài khoản của bạn.
2. Clone bản fork về máy:

```powershell
git clone https://github.com/<TEN-GITHUB-CUA-BAN>/MediaVault.git
cd MediaVault
```

3. *(Tùy chọn)* Nếu bạn muốn tính năng **Tự cập nhật** trỏ về bản fork của chính mình, sửa hằng số `DefaultRepo` trong [`internal/update/updater.go`](internal/update/updater.go):

```go
const (
    DefaultRepo = "<TEN-GITHUB-CUA-BAN>/MediaVault"
)
```

4. *(Tùy chọn)* Nếu bạn muốn chạy song song bản fork và bản gốc trên cùng một máy Windows, hãy đổi `UniqueId` trong [`main.go`](main.go) và `preLaunchLockName` trong [`internal/paths/single_instance_windows.go`](internal/paths/single_instance_windows.go).

### 3. Chạy thử, chạy test và build file `.exe`

```powershell
# Chạy chế độ phát triển (tự reload giao diện)
wails dev

# Chạy toàn bộ unit test Go (migration, nguồn, tiến độ, tìm kiếm, Series, sao lưu/gộp, cập nhật)
go test -count=1 ./...

# Kiểm tra & build frontend riêng (PowerShell Windows)
cd frontend
npm.cmd install
npm.cmd run build
cd ..

# Build bản portable duy nhất tại build\bin\MediaVault.exe
wails build
```

> **Lưu ý trên PowerShell:** Nếu lệnh `npm` báo lỗi `PSSecurityException`, hãy dùng `npm.cmd` thay cho `npm`.

### 4. Đóng gói bản phát hành (Release) lên GitHub của bạn

**Cách 1 — Tự động qua GitHub Actions (khuyên dùng):**

Kho đã có sẵn workflow [`.github/workflows/release.yml`](.github/workflows/release.yml). Mỗi khi muốn ra bản mới, chỉ cần đẩy tag có dạng `vX.Y.Z`:

```powershell
git tag v1.0.2
git push origin v1.0.2
```

GitHub Actions sẽ tự cài môi trường trên máy ảo Windows, build frontend, chạy `go test -count=1 ./...`, build `MediaVault.exe` kèm đúng số phiên bản, tạo `SHA256SUMS.txt` và đăng thẳng lên trang **Releases** (mất khoảng 2–4 phút).

**Cách 2 — Build & đóng gói trên máy bằng PowerShell:**

Dùng script [`scripts/release.ps1`](scripts/release.ps1) để kiểm tra Git sạch (chắc chắn không dính `data/`), chạy test, build kèm số phiên bản và tạo file `SHA256SUMS.txt` trong `dist-release/`:

```powershell
.\scripts\release.ps1 -Version "1.0.2"
```

Sau đó vào `https://github.com/<TEN-GITHUB-CUA-BAN>/MediaVault/releases/new`, tạo Tag `v1.0.2` (target `main`), kéo thả **cả 2 file** `MediaVault.exe` và `SHA256SUMS.txt` rồi bấm **Publish release**.

Các máy đang dùng bản cũ chỉ cần vào **Cài đặt → Kiểm tra cập nhật → Tải & cập nhật ngay** để lên bản mới mà không mất dữ liệu trong `data/`.

---

## Công nghệ & Cấu trúc mã nguồn

- **Desktop shell:** Wails v2 (`v2.17.4`)
- **Backend:** Go + `modernc.org/sqlite` (thuần Go, không CGO)
- **Frontend:** HTML / CSS / TypeScript thuần với Vite (không framework)

```text
MediaVault/
├── main.go                       # Khởi tạo cửa sổ Wails, single-instance lock, AssetServer cho /covers/
├── app.go                        # Các hàm Go expose sang frontend
├── attach_search.go              # Tìm kiếm phục vụ gắn/đổi nguồn cho tác phẩm đã có
├── batch_add.go                  # Tìm và thêm hàng loạt tác phẩm từ nguồn
├── covers.go                     # Xử lý đọc/ghi ảnh bìa an toàn (chống path traversal)
├── recommendations.go            # Tải gợi ý Liên quan & Cùng tác giả/studio/hãng (phân trang)
├── .github/workflows/release.yml # Tự động test, build, tạo SHA256SUMS.txt và đăng Release khi push tag
├── build/
│   ├── appicon.svg               # Icon gốc vector SVG (nguồn của appicon.png và icon.ico)
│   ├── appicon.png               # Icon PNG 1024×1024 dùng khi build Wails
│   └── windows/icon.ico          # Icon Windows đa cỡ (16–256px)
├── scripts/release.ps1           # Script đóng gói phát hành trên máy kèm SHA-256
├── docs/                         # Tài liệu đặc tả, UI, API, Database và kế hoạch 18 bước
├── internal/
│   ├── paths/           # Đường dẫn portable, replace file nguyên tử, single-instance lock
│   ├── config/          # Đọc/ghi data/config.json
│   ├── covers/          # Tối ưu ảnh bìa và kiểm tra an toàn trước khi giải mã
│   ├── db/              # SQLite, migration (schema v7, tự backup), truy vấn, tiến độ, Series, refresh
│   ├── sources/         # Adapter chung + AniList + RanobeDB + RAWG + tải ảnh bìa (chống SSRF)
│   ├── backup/          # Sao lưu/khôi phục ZIP & JSON + logic Gộp (Merge)
│   └── update/          # Kiểm tra GitHub Releases, xác thực SHA-256, đổi/rollback .exe
└── frontend/src/        # Giao diện thuần TypeScript + CSS
```

---

## Lưu ý về dữ liệu & điều khoản nguồn

- Thư mục `data/` đã nằm trong `.gitignore` — **không bao giờ** đưa API key hay thư viện cá nhân lên Git.
- Dữ liệu Game được cung cấp bởi [**RAWG**](https://rawg.io) (chỉ dùng cho mục đích cá nhân, phi thương mại, tối đa 20.000 lượt/tháng).
- Dữ liệu Anime, Manga và Light Novel được lấy từ [**AniList**](https://anilist.co) cho mục đích lưu trữ cá nhân, phi thương mại.
- Dữ liệu Light Novel bổ sung được cung cấp bởi [**RanobeDB**](https://ranobedb.org) (giấy phép ODbL 1.0 / DbCL 1.0, phi thương mại).
- Xem chi tiết thiết kế và tài liệu kỹ thuật trong thư mục [`docs/`](docs/).
