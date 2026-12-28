# Kế hoạch làm MediaVault

Làm lần lượt. Mỗi bước phải chạy thử được trước khi sang bước sau. Thứ tự có thể đổi nếu bạn muốn.

## Chuẩn bị
- [x] **0. Cài công cụ:** Go, Node.js LTS, Git, Wails v2; lấy API key RAWG.
  *Kiểm tra:* `wails doctor` không báo thiếu thành phần bắt buộc.
- [x] **1. Gọi thử AniList và RAWG, sửa `API.md`** theo kết quả thật; đọc lại điều khoản.
  *Kiểm tra:* có ví dụ thật cho anime, manga, light novel, game; nêu rõ phần còn thiếu. Bạn duyệt.
- [x] **2. Rà `DATABASE.md`** (database và thư mục code) theo kết quả bước 1.
  *Kiểm tra:* có UUID, dữ liệu gốc tách khỏi phần sửa tay, Series, mục đã xóa. Bạn duyệt.

## Dùng được cơ bản
- [x] **3. Khung app portable:** cửa sổ tối thiểu 1100×650, thư mục `data/`.
  *Kiểm tra:* chép thư mục app sang chỗ khác vẫn chạy, không sinh dữ liệu trong `%APPDATA%`.
- [x] **4. Database và migration.**
  *Kiểm tra:* mở lần đầu tạo `library.db`; test migration đạt.
- [x] **5. Nhập tay và chế độ Chi tiết:** 4 mục, 4 trạng thái, dán ảnh bìa.
  *Kiểm tra:* thêm mỗi mục một bộ, tắt mở lại vẫn còn.
- [x] **6. Sửa, xóa, đổi trạng thái, ghi chú, link.**
  *Kiểm tra:* xóa có hỏi xác nhận; link mở bằng trình duyệt.

## Thêm thông tin có sẵn (ưu tiên)
- [x] **7. Tìm và thêm từ AniList:** tải ảnh bìa, cảnh báo trùng.
  *Kiểm tra:* thêm một anime, manga, light novel; tắt mạng vẫn thấy bìa.
- [x] **8. Tìm và thêm từ RAWG, màn hình Cài đặt API key, gắn/đổi nguồn.**
  *Kiểm tra:* thêm một game và tick hệ máy đã chơi; gắn nguồn cho một bộ đã nhập tay; thiếu key thì báo rõ.
- [x] **9. Sao lưu ZIP và khôi phục ghi đè.**
  *Kiểm tra:* sao lưu, xóa vài bộ, khôi phục lại đủ cả ảnh.
  **Xong bước này mới nên nhập dữ liệu thật.**

## Hoàn thiện
- [x] **10. Tiến độ:** bộ đếm, checklist Vol/DLC, nút `+1`.
- [x] **11. Tìm kiếm (cả không dấu, tên phụ), lọc, sắp xếp.**
- [x] **12. Series và gợi ý nối.**
- [x] **13. Làm mới từ nguồn, khóa và hoàn tác trường.**
- [x] **14. Chế độ Danh sách, Lưới, menu chuột phải, phím tắt.**
- [x] **15. Sao lưu JSON và Gộp.**
- [x] **16. Light mode và màu nhấn.**
- [x] **17. Đưa lên GitHub công khai và tự cập nhật.**
  *Kiểm tra:* trước khi đẩy, chắc chắn không có `data/`; cập nhật thử từ bản cũ, dữ liệu còn nguyên.

## Nâng cấp sau v1.0
- [x] **18. Chỉ cho mở một cửa sổ app (`SingleInstanceLock`), không làm hỏng bước khởi động lại khi tự cập nhật.**
  *Kiểm tra:* đang mở MediaVault, mở thêm lần 2 thì cửa sổ cũ hiện lên (không mở cửa sổ thứ 2); thu nhỏ cửa sổ rồi mở lần 2 vẫn khôi phục lên trước; khi tự cập nhật từ bản cũ, bản mới chờ bản cũ thoát hẳn rồi mở lên bình thường, không bị chặn bởi khóa 1 cửa sổ.
- [x] **19. Tự sao lưu ZIP tối đa 1 lần/ngày khi đóng app, chọn được thư mục trong Cài đặt, giữ 10 bản.**
  *Kiểm tra:* chọn thư mục tự sao lưu trong Cài đặt, đóng app thấy sinh 1 file ZIP; mở rồi đóng lại cùng ngày không sinh thêm bản thứ 2; vượt quá 10 bản thì tự xóa bản cũ nhất; test đơn vị đạt.
- [x] **20. Kiểm tra bản mới khi mở app, chỉ thông báo, không tự cài.**
  *Kiểm tra:* mở app khi có bản mới hơn trên GitHub thì hiện thông báo nhẹ (không tự tải/cài), bấm vào mở phần cập nhật; tắt mạng khi mở app không hiện lỗi làm phiền.
- [x] **21. Tự sao lưu mỗi lần đóng app.**
  *Kiểm tra:* mở app thêm/sửa 1 bộ rồi đóng → sinh file `MediaVault-auto-YYYYMMDD.zip`; mở sửa tiếp rồi đóng lại cùng ngày → file ngày hôm nay được cập nhật bản mới (vẫn chỉ 1 file/ngày); giữ tối đa 10 ngày gần nhất; ghi mới lỗi thì file cũ còn nguyên; thư viện trống thì bỏ qua; lỗi sao lưu không chặn đóng app; unit test đạt.
- [x] **22. Thêm hàng loạt.**
  *Kiểm tra:* chọn mục + trạng thái chung, dán danh sách tên (tối đa 50 dòng), bấm tìm → chạy lần lượt có giãn cách + tiến độ + hủy được; hiện bảng duyệt cho đổi kết quả, bỏ qua, đổi trạng thái từng dòng, tick hệ máy Game; bộ đã có bị đánh dấu & mặc định bỏ qua; bộ không tìm thấy chọn được nhập tay (giữ tên đã gõ) hoặc bỏ qua; chỉ thêm khi bấm xác nhận; báo tổng số thành công, bỏ qua, lỗi.
- [x] **23. Tình trạng phát hành (v1.2.0, schema v7).**
  *Kiểm tra:* lấy từ AniList (`status`) và RanobeDB (`publication_status`) cho Anime/Manga/Novel (không áp dụng cho Game), tách hẳn trạng thái xem/đọc; ẩn dòng ở Chi tiết nếu trống; sửa tay được và khóa khi làm mới; lọc theo tình trạng bỏ qua bộ không có dữ liệu; bộ cũ được điền khi Làm mới; sao lưu/khôi phục/gộp giữ nguyên; migration và unit test đạt.
- [x] **24. Khối "Gợi ý" (v1.2.0).**
  *Kiểm tra:* đặt dưới khối Cùng tác giả; chỉ tải khi bấm "Xem gợi ý"; chỉ hiện bộ chưa có trong thư viện (kể cả so trùng chéo RanobeDB ↔ AniList qua `anilist_id`), trùng tên bộ nhập tay/khác nguồn hiện nhãn "Có thể đã có" và hỏi xác nhận khi thêm; nhóm Liên quan ghi đúng loại quan hệ (bỏ `CHARACTER`/`OTHER`, phân biệt *Nguyên tác*/*Chuyển thể* theo `source` 2 phía và gộp thêm Anime/Manga AniList cho Novel RanobeDB); nhóm Cùng tác giả/studio/hãng khớp đúng tên (chấp nhận đảo họ tên), mới nhất trước, mỗi lần 12 bộ + nút "Xem thêm"; không tải ảnh vào `data/covers/` khi chưa thêm; mất mạng hoặc nguồn không hỗ trợ báo nhẹ.

Bước 10–16: AI ghi cách kiểm tra cụ thể trước khi bắt đầu từng bước, theo đặc tả.
