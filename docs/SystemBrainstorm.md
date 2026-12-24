# Đặc tả dự án: Ứng dụng lưu trữ cá nhân cho Game, Anime, Manga, Novel

## 1. Mục tiêu & Đối tượng sử dụng
- **Mục tiêu:** Xây dựng ứng dụng desktop gọn nhẹ để lưu lại các Game, Anime, Manga, Novel đã và muốn xem/chơi. Trọng tâm là quản lý thông tin gọn gàng, sạch sẽ, không thêm tính năng thừa.
- **Người dùng:** 1 người dùng/máy, dữ liệu lưu hoàn toàn cục bộ (offline-first). Bạn bè muốn dùng thì tự tải/cài bản riêng với kho dữ liệu riêng.
- **Không có:** Tài khoản, đăng nhập, đồng bộ đám mây, chia sẻ, tính năng cộng đồng.

- **Ưu tiên số 1:** thêm tác phẩm thật tiện bằng thông tin có sẵn từ nguồn (tìm tên, chọn, thêm); nhập tay là phương án khi không tìm thấy.

## 2. Nền tảng, Công nghệ & Kiến trúc Portable
- **Hệ điều hành:** Chỉ Windows (10/11), tận dụng WebView2 có sẵn.
- **Hình thức:** App **Portable** (bấm file `.exe` là chạy, không cần mở terminal/localhost).
- **Công nghệ đề xuất:** **Wails v2** (Backend **Go** + Frontend **HTML/CSS/JS hoặc TS**).
  - Dùng driver SQLite thuần Go (`modernc.org/sqlite`) để biên dịch không cần cài MinGW/GCC.
  - Tận dụng thư viện chuẩn của Go cho HTTP (`net/http`), JSON (`encoding/json`), nén/giải nén ZIP (`archive/zip`).
  - *Lưu ý về người dùng:* Tôi không thông thạo Go, Rust hay C#, vì vậy hãy viết code Go đơn giản, rõ ràng, dễ đọc, có chú thích ngắn gọn và hướng dẫn từng bước dễ làm khi thiết lập/biên dịch.
- **Cấu trúc thư mục Portable** (đọc đường dẫn tương đối theo vị trí file `.exe`, không ghi vào `C:\Program Files`):
```text
MediaVault/
├── MediaVault.exe          # File chạy duy nhất
└── data/
    ├── library.db          # SQLite chứa toàn bộ dữ liệu thư viện
    ├── config.json         # Cài đặt riêng từng máy (API Key, tùy chọn...)
    ├── covers/             # Ảnh bìa tải về cục bộ
    ├── webview/            # Dữ liệu của WebView2 (cache, localStorage)
    └── backups/            # Bản sao lưu tự động trước khi ghi đè/nâng cấp DB
```
- **Đúng nghĩa Portable:**
  - Đặt `WebviewUserDataPath` = `data/webview` (mặc định Wails ghi vào `%APPDATA%`).
  - Kiểm tra máy có WebView2 chưa; thiếu thì báo và hướng dẫn cài.
  - Không ghi được vào thư mục `data/` thì báo lỗi rõ ràng.
  - Ảnh trong `data/covers/` được đưa lên giao diện qua handler của `AssetServer` (Go), chỉ đọc trong thư mục này.
- **An toàn tối thiểu:**
  - Nội dung từ nguồn ngoài hiển thị dạng chữ thuần (không chèn bằng `innerHTML`).
  - Link chỉ nhận `http`/`https`, mở bằng trình duyệt mặc định.
  - Khi giải nén ZIP, chặn đường dẫn thoát ra ngoài `data/`.
- **Tự động cập nhật (Auto-update) cho bản Portable:**
  - Phân phối bản mới qua **GitHub Releases** (không dùng server riêng).
  - Quy trình: kiểm tra phiên bản mới → tải file tạm `MediaVault.new.exe` → đổi tên file đang chạy thành `MediaVault.old.exe` → đổi `MediaVault.new.exe` thành `MediaVault.exe` → khởi động lại app → bản mới tự xóa `MediaVault.old.exe`.
  - Kho GitHub phải công khai (không nhúng token vào app). `.gitignore` phải loại thư mục `data/` để không đẩy API key và thư viện cá nhân lên. Kiểm tra SHA-256 của file tải về trước khi thay.
  - Bản mới không khởi động được thì khôi phục `.old.exe`; chỉ xóa bản cũ sau khi bản mới chạy ổn (thử lại nếu file còn bị khóa).
  - Kiểm tra bản mới âm thầm khi mở app: nếu có bản mới hơn chỉ hiện thông báo nhẹ (không tự tải/cài); tắt mạng không hiện lỗi làm phiền.
  - Chỉ cho phép mở **1 cửa sổ ứng dụng** (`SingleInstanceLock`); khi khởi động lại sau tự cập nhật, bản mới chờ tiến trình cũ thoát hẳn rồi mới lấy khóa.
  - Lưu ý: file `.exe` không ký số có thể bị SmartScreen hoặc phần mềm diệt virus cảnh báo.
- **Nâng cấp cấu trúc Database (Migration):** Dùng `PRAGMA user_version` của SQLite. Khi mở bản mới thấy phiên bản DB cũ hơn code, tự động sao lưu `library.db` vào `data/backups/` trước rồi mới chạy migration để không mất dữ liệu cũ.

## 3. Cấu trúc chính
- **4 mục (Category):**
  1. `Game`
  2. `Anime`
  3. `Manga`
  4. `Novel` — trọng tâm là Light Novel Nhật Bản; nếu có nhu cầu thêm loại khác thì tự nhập tay.
- Mỗi tác phẩm có một `UUID` riêng, không đổi.
- **4 trạng thái (Status) áp dụng cho mỗi mục** (lưu chung 4 mã, hiển thị tự nhiên theo mục):
  1. Đang theo dõi/chơi (*Game:* Đang chơi · *Anime:* Đang xem · *Manga/Novel:* Đang đọc)
  2. Đã hoàn thành (*Game:* Đã chơi · *Anime:* Đã xem · *Manga/Novel:* Đã đọc)
  3. Dự định xem/chơi (*Game:* Dự định chơi · *Anime:* Dự định xem · *Manga/Novel:* Dự định đọc)
  4. Dropped
  - Người dùng di chuyển tự do giữa 4 trạng thái theo ý muốn.
- **Studio / Tác giả:** Lưu kèm thông tin người/đơn vị tạo tác phẩm (nhãn hiển thị theo mục: *Studio* cho Game & Anime, *Tác giả* cho Manga & Novel) để dễ bấm xem các tác phẩm cùng studio/tác giả trong thư viện.

## 4. Chức năng & Nghiệp vụ chi tiết

1. **Thêm tác phẩm (từ nguồn ngoài hoặc nhập tay):**
   - Tìm kiếm từ nguồn dữ liệu bên ngoài và chọn để thêm vào thư viện.
   - Chặn trùng theo `(nguồn + loại + ID)`; cảnh báo (vẫn cho thêm) khi trùng tên trong cùng mục, kể cả giữa các nguồn khác nhau.
   - Nếu nguồn không có thì **nhập tay thật nhanh** (chỉ bắt buộc *Tên*, *Mục*, *Trạng thái*; hỗ trợ dán ảnh bìa từ clipboard).
   - Cho phép **gắn/đổi liên kết nguồn sau** đối với tác phẩm ban đầu nhập tay khi nguồn về sau có dữ liệu, không cần xóa tạo lại.
   - **Tải ảnh bìa về lưu cục bộ** (`data/covers/`) thay vì chỉ lưu URL ngoài để tránh mất ảnh khi link hỏng hoặc offline.
   - **Thêm hàng loạt:** Chọn mục (*Game/Anime/Manga/Novel*) và trạng thái chung, dán danh sách tên (mỗi dòng 1 bộ, tối đa 50 dòng). Tìm lần lượt có giãn cách theo giới hạn API của AniList và RAWG, hiện tiến độ và cho phép hủy. Hiện bảng duyệt trước khi lưu: mặc định chọn kết quả đầu tiên của từng dòng, cho đổi sang kết quả khác, bỏ qua, đổi trạng thái từng dòng, tick hệ máy đã chơi (với Game); bộ đã có trong thư viện được đánh dấu và mặc định bỏ qua; bộ không tìm thấy cho chọn nhập tay (giữ nguyên tên đã gõ) hoặc bỏ qua. Chỉ thêm vào thư viện khi người dùng bấm xác nhận; lỗi một dòng không làm hỏng các dòng khác, cuối cùng báo số thành công, bỏ qua và lỗi.

2. **Tiến độ (Vol/Chương/Phần):**
   - **Anime:** bộ đếm số tập. Mỗi mùa là một tác phẩm riêng, nối với nhau bằng Series.
   - **Manga/Novel:** tách riêng 2 phần độc lập — **số chương** (điền được trực tiếp cả số chương đã đọc lẫn tổng số chap, lưu riêng ở cột `chapters` và đồng bộ từ AniList nếu có) và **checklist Vol 1…N** (khi biết tổng số vol từ nguồn hoặc tự nhập).
   - **Game:** checklist DLC/bản mở rộng nếu nguồn có.
   - Không có dữ liệu thì để trống, tác phẩm vẫn lưu bình thường.
   - `+1`: tăng bộ đếm, hoặc đánh dấu mục đầu tiên chưa tick. Ẩn nút khi không có gì để tăng.
   - Đủ tiến độ thì **gợi ý** chuyển sang *Đã hoàn thành*, không tự chuyển (với Manga/Novel có cả checklist Vol lẫn tổng số chap, chỉ gợi ý khi cả hai đều đã đủ).

   - **Hệ máy đã chơi (chỉ Game):** nguồn cung cấp các hệ máy game được phát hành, người dùng tick máy mình đã chơi (chọn được nhiều, không bắt buộc). Nhập tay thì chọn từ `PC`, `Nintendo DS`, `Nintendo 3DS`, `PSP`, `Nintendo Switch` hoặc gõ thêm. Làm mới không bỏ máy đã tick.

3. **Liên kết các tác phẩm liên quan (Series/Franchise):**
   - Gom theo mô hình **Nhóm Series/Franchise** (không nối từng cặp 1-1 rời rạc), có thể kèm nhãn vai trò ngắn (vd: Nguyên tác, Chuyển thể, Phần tiếp theo, Ngoại truyện).
   - Mỗi tác phẩm thuộc tối đa 1 Series (spin-off nằm chung Series với bản gốc). Database dùng bảng liên kết để sau này nới được nếu cần.
   - Tạo, đổi tên, xóa Series; thêm/gỡ tác phẩm. Xóa Series không xóa tác phẩm.
   - Gợi ý nối chỉ có hiệu lực khi người dùng xác nhận.
   - Tận dụng dữ liệu `relations` từ API (nếu có) để **tự gợi ý nối** với các tác phẩm đã có sẵn trong thư viện.

4. **Ghi chú & Link cá nhân:**
   - Ô ghi chú cá nhân (tự lưu sau khi ngừng gõ) và danh sách link đọc/xem do người dùng tự dán.

5. **Tìm kiếm, Lọc & Sắp xếp:**
   - Lưu kèm **danh sách tên phụ/Aliases** (Nhật, Romaji, Anh, Việt nếu có) từ nguồn, cho phép tự thêm tên phụ (tên Việt thường không có sẵn). Tìm kiếm hỗ trợ tên chính, tên phụ và **Studio / Tác giả**, kể cả gõ không dấu; hộp thoại *Tìm từ nguồn* cũng hỗ trợ tìm theo tên hoặc theo Studio / Tác giả.
   - Lưu **mô tả/tóm tắt** của tác phẩm.
   - Lọc theo: *Mục* (4 loại), *Trạng thái* (4 loại), *Thể loại/Tag* (cả tag nguồn và tag tự thêm); thêm *Nguồn*, *Năm*, *Series*, *Studio / Tác giả*, *Chỉ nhập tay*, *Có trường đã khóa*, *Chưa có ảnh bìa*, *Hệ máy đã chơi*.
   - Sắp xếp cơ bản: *Cập nhật gần nhất*, *Ngày thêm*, *Tên A–Z*, *Theo mục* (`Game → Anime → Manga → Novel`); chế độ Danh sách sắp xếp được theo từng cột.
   - **Tag/Thể loại & Tag tự thêm (Custom tags):** Lấy thẳng tag/thể loại chính thức từ nguồn (**không cần lọc tag spoiler**). Người dùng có thể **tự thêm/xóa tag cá nhân** ngay ở trang Chi tiết hoặc trong hộp thoại Nhập tay/Chỉnh sửa (có danh sách tag sẵn để tick chọn nhanh); tag tự thêm hiển thị nổi bật theo **màu nhấn** của ứng dụng, lọc được toàn thư viện và không ghi đè tag gốc từ nguồn.

6. **Làm mới thông tin từ nguồn (Refresh):**
   - **Tách dữ liệu gốc từ API với phần sửa tay:** hiển thị bản sửa nếu có, không thì bản gốc. Trường đã sửa được coi là đã khóa; dữ liệu gốc không bị chỉnh.
   - Làm mới chỉ cập nhật `source_synced_at`, không đổi `updated_at`. Không bao giờ xóa vol/phần đã đánh dấu.
   - Cho phép mở khóa/hoàn tác từng trường về lại dữ liệu gốc của nguồn.
   - Xử lý giới hạn gọi API (rate limit): ưu tiên làm mới từng tác phẩm hoặc theo nhóm nhỏ (vd: chỉ nhóm *Đang theo dõi*), có hàng đợi giãn cách và thông báo tóm tắt số mục thành công/lỗi.

7. **Sao lưu & Khôi phục:**
   - Chỉ hỗ trợ đúng **2 định dạng**:
     - **ZIP:** Gồm dữ liệu + toàn bộ ảnh bìa cục bộ (khôi phục offline 100%). Chụp DB bằng `VACUUM INTO`, kèm `manifest.json` ghi phiên bản định dạng. **Không** gồm `config.json` (API key).
     - **JSON:** Chỉ gồm dữ liệu (nhẹ; khi khôi phục xong nếu có mạng có thể tải lại ảnh từ nguồn).
   - Khi **nhập file khôi phục**, cho phép người dùng chọn 1 trong 2 chế độ:
     - **Ghi đè toàn bộ** (tự động tạo 1 bản backup tạm trước khi ghi đè).
     - **Gộp (Merge)** với kho hiện tại: nhận diện trùng qua `UUID` hoặc `(nguồn + ID)`; khi xung đột cho chọn cách xử lý (*Giữ bản đang có*, *Lấy bản mới hơn*, hoặc *Ưu tiên file nhập*).

   - Ghi nhận tác phẩm đã xóa (`UUID`, `deleted_at`). Khi Gộp, mặc định không khôi phục mục đã xóa, có tùy chọn khôi phục.
   - Từ chối file tạo bởi phiên bản mới hơn app. Nhóm bản sao lưu an toàn (`pre-restore`, `pre-delete`, `pre-migrate`, `pre-optimize`) giữ tối đa **5 bản mới nhất** (tính chung cả nhóm, không xóa file của nhóm tự sao lưu hay file người dùng tự đặt tên).
   - **Tự sao lưu khi đóng app:** Nếu bật (và thư viện không trống), mỗi lần đóng app tự động sao lưu ZIP và ghi đè an toàn file của ngày hôm nay (`MediaVault-auto-YYYYMMDD.zip`, không gồm `config.json`), cho phép chọn thư mục lưu trong *Cài đặt* (mặc định `data/backups/`), giữ tối đa **5 ngày gần nhất** (không xóa bản an toàn hay các file khác trong thư mục). Nếu ghi file mới thất bại thì file cũ phải còn nguyên và không được chặn đóng app.

8. **Quản lý phụ trợ gọn nhẹ:**
   - `created_at`, `updated_at` tự động (chỉ để sắp xếp và gộp dữ liệu); `updated_at` chỉ đổi khi người dùng sửa.
   - Xác nhận khi xóa tác phẩm và tự động gỡ khỏi nhóm Series liên quan.
   - **Xóa hàng loạt:** Hiển thị toàn bộ thư viện (độc lập với bộ lọc đang chọn ở màn hình chính), phân trang trực tiếp từ SQLite (`50 bộ/trang`, giữ lựa chọn khi chuyển trang), hỗ trợ tìm nhanh và lọc theo mục. Luôn có bước xác nhận và **tự động tạo 1 bản sao lưu ZIP an toàn (`pre-delete-*.zip`) trước khi xóa** — nếu sao lưu lỗi thì dừng ngay, không xóa bất kỳ tác phẩm nào.

## 5. Nguồn dữ liệu (ĐỌC LẠI ĐIỀU KHOẢN CHÍNH THỨC TRƯỚC KHI CODE)
| Mục | Nguồn | Người dùng cần | Lưu ý |
|---|---|---|---|
| Anime, Manga, Light Novel | **AniList** | Không cần key (dữ liệu công khai) | Tôn trọng giới hạn gọi API; không tải hàng loạt. |
| Game | **RAWG** | API key miễn phí | Chỉ phi thương mại; tối đa 20.000 lượt/tháng; phải dẫn link về RAWG nơi dùng dữ liệu. |

- **Rủi ro AniList đã biết:** điều khoản cấm dùng API trong app danh sách/theo dõi cạnh tranh, không nêu ngoại lệ cho dự án cá nhân. Vẫn chọn dùng cho mục đích cá nhân, phi thương mại (kho GitHub công khai để tự cập nhật, không quảng bá); nguồn thay thế nếu bị chặn là MyAnimeList API.
- Mỗi nguồn là một **adapter** chung một interface, để đổi nguồn không phải đổi database.
- **API Key:** không nhúng vào `.exe`; mỗi người tự dán trong *Cài đặt* (lưu trong `data/config.json`), kèm hướng dẫn ngắn.

## 6. Những thứ KHÔNG làm (Out of scope)
Để giữ app gọn đúng mục tiêu, **không tự ý thêm** các tính năng sau:
- Đánh giá, chấm điểm (có thể mở rộng sau, chưa làm ở bản này).
- Thêm mục ngoài 4 mục chính; quản lý route/ending của game.
- Ngày bắt đầu, ngày hoàn thành.
- Theo dõi lịch sử đọc/chơi lại (re-watch / re-play).
- Trạng thái "Tạm dừng" (On-Hold).
- Bộ lọc ẩn tag spoiler.
- Xuất/nhập file Excel (`.xlsx`).
- Tài khoản, cloud sync, chia sẻ, cộng đồng.

## 7. Việc đầu tiên cần bạn (AI) thực hiện
Trước khi viết code:
1. Đọc điều khoản chính thức của **AniList** và **RAWG**; thử gọi mẫu để xác nhận có đủ dữ liệu: Light Novel, tổng số vol, liên kết series, tên phụ, DLC. Báo lại nếu có điểm không đáp ứng.
2. Đề xuất **cấu trúc Database SQLite** và **cấu trúc thư mục mã nguồn Wails** tối giản, bám sát đặc tả (chừa đường để sau này thêm chấm điểm).
3. Chờ người dùng duyệt rồi mới viết code.
