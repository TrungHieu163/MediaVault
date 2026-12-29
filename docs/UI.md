# Hướng dẫn thiết kế UI — MediaVault (Phong cách Playnite + Benri)

Tài liệu này quy định chuẩn giao diện cho ứng dụng desktop Windows (Wails) quản lý kho **Game, Anime, Manga, Novel**. Mục tiêu là tạo cảm giác **công cụ Windows thực thụ**: phẳng, gọn, mật độ thông tin chặt, thao tác nhanh bằng bàn phím/chuột phải và **không mang "mùi AI"**.

---

## 1. Triết lý thị giác
- **Giao diện lùi lại làm nền tĩnh:** Dùng tông xám trung tính lì hoàn toàn, để chính **ảnh bìa tác phẩm** tạo nên màu sắc cho màn hình.
- **Phẳng và sắc nét:** Phân tách các khu vực bằng đường kẻ mảnh `1px`, không dùng bóng đổ (`box-shadow`) dày (chỉ dùng bóng nhẹ cho menu chuột phải và modal nổi).
- **Mật độ thông tin desktop:** Gọn gàng, ưu tiên hiển thị nhiều tác phẩm cùng lúc và cho phép xem/sửa chi tiết ngay mà không phải mở quá nhiều cửa sổ.

---

## 2. Hệ thống màu sắc (Design Tokens)

### Dark Mode (Mặc định)
| Vai trò | Mã màu | Ghi chú |
|---|---|---|
| Nền chính (`--bg-main`) | `#141416` | Vùng nội dung chính, detail pane |
| Nền panel (`--bg-panel`) | `#19191C` | Toolbar, sidebar, master list, filter panel |
| Bề mặt control (`--bg-elev`) | `#212125` | Input, select, nút ghost, tag |
| Hover (`--bg-hover`) | `#25252A` | Dòng hoặc nút khi di chuột |
| Viền chính (`--border`) | `#2A2A2F` | Đường kẻ chia khung `1px` |
| Viền phụ (`--border-sub`) | `#222226` | Đường kẻ giữa các dòng danh sách |
| Chữ chính (`--text-main`) | `#E6E6EA` | Tiêu đề, nội dung chính |
| Chữ phụ (`--text-sub`) | `#ABABB5` | Tên gốc, nhãn phụ, mô tả |
| Chữ mờ (`--text-mute`) | `#90909A` | Placeholder, ngày tháng, ID nguồn |

### Chế độ Gradient (Tùy chọn chuyển đổi — giữ key `"light"` trong `config.json` để tương thích ngược)
- Nền cửa sổ dùng gradient tối sâu ánh nhẹ theo màu nhấn hiện tại (`--grad-bg`), panel bán trong suốt (`rgba(18, 18, 24, 0.62)`), viền ánh theo màu nhấn (`--grad-border`).
- Modal, menu chuột phải (`.ctx-menu`) và bảng Bộ lọc dùng nền đậm `rgba(18, 18, 26, 0.92)` kèm `backdrop-filter: blur(12px)` để giữ độ tương phản sắc nét.

### Màu nhấn duy nhất (Accent)
Chỉ dùng cho: nút hành động chính, gạch chân tab đang chọn, viền trái dòng đang chọn, thanh tiến độ và biểu tượng khóa trường.
- **6 bộ màu chọn nhanh:** Xanh thép (`#4C82F7`, mặc định), Cam gạch (`#D96B43`), Xanh ngọc (`#2EA89C`), Xanh lá (`#4EA86E`), Tím oải hương (`#8B6CF6`), Hồng đào (`#D95B82`).
- **Tùy chọn RGB tự do (`#RRGGBB`):** Hỗ trợ bảng chọn màu hệ thống + ô nhập mã Hex; tự tính các sắc độ hover, nền nút chính (`--accent-fill`, tự đổi màu chữ tương phản trắng/đen), nền dòng chọn và nền Gradient tương ứng.

### 4 chấm màu trạng thái (`6px` tròn)
Không dùng badge nền màu cầu vồng; chỉ hiển thị 1 chấm màu nhỏ kèm chữ ngắn gọn:
- **Đang theo dõi/chơi:** `#5BA87A` (xanh lá dịu)
- **Đã hoàn thành:** `#4C82F7` (xanh lam, cố định để không lẫn với Dropped khi chọn màu cam)
- **Dự định xem/chơi:** `#B8955A` (vàng đất dịu)
- **Dropped:** `#9A6060` (đỏ trầm)

Nơi chỉ hiện chấm (không kèm chữ) phải có tooltip tên trạng thái.

---

## 3. Chữ viết (Typography) & Hình khối
- **Font chữ giao diện:** Đóng gói cục bộ **`Be Vietnam Pro`** (400/500/600/700, đủ bộ tiếng Việt & Latin, `.woff2`) trong `frontend/src/assets/fonts/`, không tải từ mạng. Trong *Cài đặt → Giao diện*, người dùng chọn được 3 chế độ: *Be Vietnam Pro* (mặc định), *Segoe UI* (hệ thống Windows), hoặc *Tùy chọn trên máy...* (nhập tên font cài sẵn trên máy, tự lùi về *Be Vietnam Pro* nếu thiếu). Font dự phòng cho chữ Nhật: `Yu Gothic UI`, `Meiryo`; gắn `lang="ja"` cho tên tiếng Nhật. Cỡ chữ chuẩn `12.5px`, line-height `1.45`.
- **Font số & mã:** Đóng gói cục bộ **`JetBrains Mono`** (Variable 400–700, `.woff2`) kết hợp `font-variant-numeric: tabular-nums` cho số tập/vol/chương, năm phát hành, ngày tháng, ID nguồn, mã Hex/RGB và số đếm (giữ cố định không đổi theo font giao diện).
- **Bo góc nhỏ nhất quán:**
  - Nút/input/tag/ảnh bìa: `2px–4px`
  - Modal/context menu: `4px`
  - Không dùng kiểu bo tròn pill (`999px`) cho nút hoặc thẻ.
- **Ảnh bìa chuẩn hóa:** Ảnh dọc (Anime, Manga, Novel, bìa dọc Game) hiển thị khung **`2:3`** (`130×195px` ở Detail Pane, `object-fit: cover`, viền mảnh `1px`). Ảnh ngang (`rộng > cao`, thường gặp ở ảnh RAWG cho Game) tự thích ứng sang khung ngang **`16:9`** (`260×146px` ở Detail Pane, `64×36px` ở kết quả tìm RAWG) để không bị cắt mất hai bên.
- **Icon:** Dùng duy nhất 1 bộ icon nét mảnh đơn sắc (ví dụ Lucide, `stroke-width: 1.5`, cỡ `13px–14px`).

---

## 4. Bố cục màn hình chính (Full Viewport `100vh`)

Ứng dụng cố định chiều cao bằng cửa sổ Windows, chỉ cuộn độc lập bên trong từng cột.

- Cửa sổ tối thiểu `1100×650`.
- Dưới `1440px`, bảng Bộ lọc **nổi đè lên** nội dung thay vì đẩy cột.
- Khi Detail Pane hẹp hơn `640px`, hai cột thân xếp thành một.

1. **Thanh công cụ trên cùng (`Toolbar`, cao `42px`):**
   - Trái: Logo + tên app + nhãn phiên bản nhỏ (`v1.0.0`).
   - Giữa: Ô tìm kiếm nhanh theo tên chính, tên Nhật, alias (`Ctrl+K` hoặc `/`).
   - Phải: Cụm 3 nút chuyển chế độ xem (**Chi tiết · Danh sách · Lưới**), dropdown sắp xếp, nút đóng/mở **Bộ lọc** (hiện số bộ lọc đang bật), và nút **`+ Thêm`**.

2. **Sidebar trái (`168px`, cố định):**
   - Nhóm *Thư viện*: `Tất cả`, `Game`, `Anime`, `Manga`, `Novel` kèm số lượng căn phải.
   - Đáy sidebar: `Làm mới nhóm`, `Xóa hàng loạt`, `Sao lưu & Khôi phục`, `Cài đặt`, nút chuyển nhanh `Chế độ tối / Chế độ Gradient`.

3. **Vùng giữa (linh hoạt):**
   - **Thanh 4 tab trạng thái kiểu Benri (cao `36px`):** `Tất cả` · 4 trạng thái (tự đổi nhãn theo mục đang chọn ở Sidebar: *Game* dùng `Đang chơi / Đã chơi / Dự định chơi`; *Anime* dùng `Đang xem / Đã xem / Dự định xem`; *Manga & Novel* dùng `Đang đọc / Đã đọc / Dự định đọc`; *Tất cả* dùng `Đang theo dõi/chơi / Đã hoàn thành / Dự định xem/chơi`), kèm chấm màu và số lượng nhỏ.
   - **Khung hiển thị chính:** Thay đổi theo 1 trong 3 chế độ xem bên dưới.

4. **Bảng Bộ lọc bên phải (`236px`, mặc định ĐÓNG):**
   - Chỉ mở khi bấm nút `Lọc` trên toolbar.
   - Gồm: Nguồn dữ liệu (`AniList`, `RanobeDB`, `RAWG`, `Nhập tay`), **Tình trạng phát hành** (`Đang ra`, `Hoàn thành`, `Sắp ra`, `Tạm ngưng`, `Đã hủy`; khi lọc thì bộ không có dữ liệu hoặc Game sẽ không hiện), checkbox lọc nhanh (*Chỉ hiện nhập tay*, *Có trường đã khóa*, *Chưa có ảnh bìa*), Năm phát hành, Studio / Tác giả, Hệ máy đã chơi, Nhóm Series, danh sách Thể loại/Tag (có ô tìm nhanh tag) và nút `Xóa toàn bộ bộ lọc`.

---

## 5. Chi tiết 3 chế độ xem

### A. Chế độ `Chi tiết` (Details View — Mặc định)
Khung **Master–Detail** luôn mở sẵn:
- **Cột Master List bên trái (`290px`):** Danh sách dọc mật độ chặt (mỗi dòng cao `48px`) gồm ảnh bìa nhỏ `26×39px`, tên 1 dòng, tiến độ gọn bên dưới và chấm trạng thái sát phải. Dòng đang chọn có nền nhẹ + vạch màu nhấn `2px` bên trái.
- **Khung Detail Pane bên phải (chiếm toàn bộ phần còn lại):**
  - *Phần đầu phẳng:* Ảnh bìa tự co giãn đúng tỉ lệ thật (dọc `2:3`, vuông `1:1` cho bìa console, ngang `16:9`), metadata 1 dòng (`Mục · Năm · Số chap (nếu có) · Nguồn #ID`, tên nguồn là link mở trang gốc), tiêu đề chính (`20px`), tên gốc & aliases cỡ nhỏ mờ, và dãy nút hành động nằm ngang (`Dropdown trạng thái`, `+1 tiến độ`, `Làm mới nguồn`, `Gắn / Đổi nguồn`, `Thêm vào Series`, `Chỉnh sửa`, `Xóa`).
  - *Phần thân chia 2 cột kiểu Playnite:*
    - **Cột trái (`260px`, dạng Key–Value):** Thông tin cơ bản (Anime/Manga/Novel hiện thêm **Tình trạng phát hành** tách khỏi trạng thái xem/đọc, tự ẩn dòng này nếu chưa có dữ liệu; Manga/Novel hiện riêng cả `Số vol` và `Số chap`), **Studio / Tác giả** (bấm vào để lọc xem các tác phẩm cùng studio/tác giả), **Thể loại & Tag** (tag tự thêm hiển thị đầu tiên theo màu nhấn có nút `×` xóa nhanh + ô thêm tag tại chỗ; bấm vào tag bất kỳ để lọc ngay), **Hệ máy đã chơi** (chỉ Game, tick trực tiếp), Mốc thời gian (`Thêm / Cập nhật`), danh sách **Trường đã khóa** (có nút `Hoàn tác về nguồn` cho từng trường), và **Link cá nhân** (xem/thêm/xóa nhanh).
    - **Cột phải (`1fr`, nội dung chính):** Tóm tắt, **Tiến độ** (Manga/Novel tách riêng bộ đếm *Chương đã đọc / Tổng số chap* sửa trực tiếp tại chỗ và lưới *Checklist Vol 1…N*; Anime dùng bộ đếm số tập; Game dùng checklist DLC), **Liên kết Series / Franchise** (gồm banner gợi ý nối tự động từ API nếu có + danh sách tác phẩm cùng nhóm bấm vào nhảy thẳng sang), **Cùng Studio / Cùng tác giả** (các bộ đã có trong kho), **Khối "Gợi ý"** (đặt ngay dưới *Cùng tác giả*; chỉ tải khi bấm `Xem gợi ý`; chỉ hiện tác phẩm chưa có trong thư viện; tách nhóm *Liên quan* kèm loại quan hệ bỏ `CHARACTER`/`OTHER` và nhóm *Cùng tác giả/studio/hãng* mới nhất trước, mỗi lần 12 bộ + nút `Xem thêm`, không lặp nhóm Liên quan; mỗi dòng có bìa hiển thị trực tiếp không lưu vào `data/covers/`, tên, loại, năm, tình trạng phát hành nếu có, chọn trạng thái và nút `Thêm`, thêm xong biến khỏi danh sách; mất mạng hoặc nguồn chưa hỗ trợ thì báo nhẹ), và **Ghi chú cá nhân** tự động lưu.

### B. Chế độ `Danh sách` (List View)
- Bảng dữ liệu phẳng nhiều cột (`Tên`, `Mục`, `Trạng thái`, `Tiến độ`, `Năm`, `Nguồn`, `Series`, `Cập nhật`).
- Tiêu đề cột cố định (`sticky`), bấm vào tiêu đề cột để sắp xếp tăng/giảm.
- Dòng cao `36px`, click để chọn, double-click (hoặc `Enter`) để nhảy sang `Chi tiết`.

### C. Chế độ `Lưới` (Grid View)
- Lưới poster tự co giãn (`minmax(132px, 1fr)`), ảnh bìa đặt thẳng lên nền không bọc khung card dày.
- Ngay dưới bìa là chấm trạng thái + tên tối đa 2 dòng + dòng phụ nhỏ (`Mục · Tiến độ`).

---

## 6. Tương tác chuẩn Desktop
- **Điều hướng bàn phím:**
  - `↑` / `↓` (và `←` / `→` trong Lưới): chuyển tác phẩm đang chọn, tự cuộn theo tầm nhìn.
  - `Enter`: mở tác phẩm đang chọn ở chế độ `Chi tiết`.
  - `Ctrl+K` hoặc `/`: focus ngay vào ô tìm kiếm.
  - `Esc`: đóng Context Menu → Modal → Bảng Bộ lọc theo thứ tự ưu tiên.
- **Menu chuột phải (Context Menu):** Áp dụng trên mọi dòng/thẻ ở cả 3 chế độ xem, gồm: *Xem chi tiết*, *Đổi trạng thái (4 mục)*, *+1 Tiến độ*, *Làm mới từ nguồn*, *Gắn / Đổi nguồn*, *Thêm vào Series*, *Chỉnh sửa thông tin*, *Xóa khỏi thư viện*.
- Khi đang gõ trong ô nhập, tắt phím tắt `/`, mũi tên và `Enter` của danh sách.
- **Nhập tay nhanh:** Hỗ trợ dán ảnh bìa trực tiếp từ clipboard (`Ctrl+V`) trong modal thêm thủ công.

---

## 7. Hộp thoại & trạng thái màn hình
- **Thêm tác phẩm:** gồm các chế độ `Tìm từ nguồn` (hỗ trợ tìm theo tên hoặc theo Studio/Tác giả), `Nhập tay` và `Thêm hàng loạt`, có thanh chọn nhanh 4 mục (`Game · Anime · Manga · Novel`) ngay đầu hộp thoại để đổi nhãn trạng thái và trường riêng theo từng loại (*Game:* Studio, Hệ máy đã chơi; *Anime:* Studio, Năm phát sóng, Số tập; *Manga / Novel:* Tác giả, tách riêng Số vol và Số chap; cả 4 mục đều có *Tag tự thêm* kèm khung tick chọn nhanh từ tag có sẵn). Ở chế độ `Thêm hàng loạt`: dán tối đa 50 dòng, hỗ trợ cả *Tìm từ nguồn* (giãn cách API, có thanh tiến độ + nút Hủy) lẫn *Nhập thuần tay* (offline); bảng duyệt cho đổi kết quả, xóa dòng bằng nút thùng rác, đổi trạng thái từng dòng, tick hệ máy (Game), chọn nhập tay mục không thấy, chỉ thêm khi bấm xác nhận và hiện báo cáo số thành công, bỏ qua, lỗi.
- **Xóa hàng loạt:** hiển thị toàn bộ thư viện phân trang từ SQLite (`50 bộ/trang`), có tìm kiếm, lọc mục, bước xác nhận an toàn và tự tạo bản ZIP `pre-delete-*.zip` trước khi xóa (lỗi sao lưu thì dừng không xóa).
- **Gắn / Đổi nguồn:** cùng ô tìm kiếm, cho xem trước trường nào thay đổi.
- **Chỉnh sửa:** đánh dấu trường đã khóa, sửa được tên phụ, chọn tay Tình trạng phát hành (cho Anime, Manga, Novel, kể cả khi tác phẩm chưa có dữ liệu).
- **Series:** tạo, đổi tên, xóa; tìm và thêm/gỡ tác phẩm.
- **Sao lưu & Khôi phục:** xuất ZIP/JSON; chọn Ghi đè hoặc Gộp; danh sách xung đột, có lựa chọn áp dụng cho tất cả.
- **Cài đặt (4 tab):**
  - *Giao diện:* Chế độ Tối / Gradient, 6 màu nhấn sẵn + bảng chọn màu RGB (`#RRGGBB`), và chọn Font chữ giao diện (*Be Vietnam Pro* mặc định / *Segoe UI* / *Tùy chọn trên máy...*).
  - *Nguồn dữ liệu:* RAWG API key (ẩn/hiện, kiểm tra kết nối, nút *Lưu API key* ngay trong tab) và tóm tắt nguồn miễn phí (AniList, RanobeDB).
  - *Sao lưu & Dữ liệu:* Tự sao lưu ZIP mỗi lần đóng app (bật/tắt, chọn thư mục, giữ 5 ngày gần nhất) và dọn bộ nhớ đệm WebView2 (`data/webview/`).
  - *Cập nhật & Thông tin:* Phiên bản, kho GitHub, đường dẫn `data/` và kiểm tra/tự cập nhật (có nhãn báo nhẹ trên Toolbar và chấm báo trên tab khi có bản mới, không tự cài).
- **Xác nhận xóa:** nêu tên tác phẩm.
- **Trạng thái cần thiết kế:** kho trống (lần đầu mở), không có kết quả, mất mạng, lỗi API, thiếu API key, đang làm mới, thiếu ảnh bìa.

---

## 8. Danh sách CẤM tuyệt đối (Anti-AI-Slop)
- **KHÔNG** dùng nền xanh đen slate (`#0F172A`), gradient tím/xanh/hồng phát sáng, hay hiệu ứng glassmorphism/blur lòe loẹt.
- **KHÔNG** đặt hero banner hay hàng thẻ KPI thống kê ở đầu trang (mở app là thấy ngay danh sách).
- **KHÔNG** dùng emoji làm icon giao diện.
- **KHÔNG** bọc card lồng trong card nhiều tầng, không tô badge trạng thái đủ màu cầu vồng.
- **KHÔNG** tự ý thêm các mục ngoài phạm vi dự án (chấm điểm, trạng thái Tạm dừng, xuất Excel, tài khoản).