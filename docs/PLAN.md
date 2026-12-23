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
- [ ] **16. Light mode và màu nhấn.**
- [ ] **17. Đưa lên GitHub công khai và tự cập nhật.**
  *Kiểm tra:* trước khi đẩy, chắc chắn không có `data/`; cập nhật thử từ bản cũ, dữ liệu còn nguyên.

Bước 10–16: AI ghi cách kiểm tra cụ thể trước khi bắt đầu từng bước, theo đặc tả.
