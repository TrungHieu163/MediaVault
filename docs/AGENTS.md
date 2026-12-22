# Luật làm việc cho AI — MediaVault

## Đọc trước khi làm
1. `SystemBrainstorm.md`: chức năng và nghiệp vụ (nguồn đúng nhất).
2. `UI.md`: giao diện.
3. `PLAN.md`: đang ở bước nào.
4. `API.md`, `DATABASE.md`: bản nháp, cần kiểm chứng ở bước 1 và 2.

Các file mâu thuẫn nhau hoặc thiếu thông tin thì **hỏi, không tự đoán**.

## Cách làm việc
- Mỗi lần chỉ làm **một bước** trong `PLAN.md`, xong thì dừng.
- Trước khi code: nói ngắn gọn sẽ tạo/sửa file nào.
- Sau khi code: tự chạy build và test; hướng dẫn người dùng tự kiểm tra từng thao tác. Chỉ đánh dấu `[x]` khi người dùng xác nhận chạy được.
- Không chạy được lệnh hoặc chưa kiểm tra được gì thì nói rõ, không báo là đã xong.
- Không tự thêm tính năng. Xem mục "KHÔNG làm" trong đặc tả.
- Đổi thiết kế, database hoặc thêm thư viện ngoài: hỏi trước, sau đó cập nhật tài liệu liên quan.
- Trả lời bằng tiếng Việt, giải thích đơn giản. Người dùng **không rành Go**.

## Công nghệ
- **Wails v2** (không dùng v3), Go, SQLite qua `modernc.org/sqlite` (không cần GCC).
- Frontend: HTML/CSS/TypeScript thuần, không dùng framework nếu chưa được đồng ý.
- Chỉ hỗ trợ Windows 10/11.

## Code
- Đơn giản, dễ đọc; chú thích ngắn ở chỗ khó hiểu; hàm nhỏ, tên rõ nghĩa.
- Chia theo trách nhiệm: database, nguồn dữ liệu, sao lưu, giao diện.
- Mỗi nguồn (AniList, RAWG) là một adapter chung một interface.
- Luôn xử lý lỗi và hiện thông báo dễ hiểu; không nuốt lỗi.

## An toàn dữ liệu (không được vi phạm)
- Đường dẫn tính theo vị trí file `.exe`, mọi thứ nằm trong `data/`.
- Đổi cấu trúc database phải qua migration, sao lưu trước.
- Không xóa hoặc ghi đè dữ liệu người dùng khi chưa xác nhận.
- Khi phát triển chỉ dùng dữ liệu thử, không đụng thư viện thật.
- Không ghi API key vào code, log hay Git. `.gitignore` phải có `data/`.
- Viết test cho migration, sao lưu/khôi phục và gộp dữ liệu.

## Lệnh thường dùng
- `wails doctor`: kiểm tra môi trường
- `wails dev`: chạy thử
- `go test ./...`: chạy test
- `wails build`: tạo file `.exe`

Sau mỗi bước đã được xác nhận thì tạo một Git commit.
