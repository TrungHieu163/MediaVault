# Nguồn dữ liệu — bản nháp

> Soạn từ tài liệu, **chưa gọi thử**. Bước 1 trong `PLAN.md` là gọi thật để xác nhận rồi sửa file này.

## AniList (Anime, Manga, Light Novel)
- `POST https://graphql.anilist.co`, không cần key cho dữ liệu công khai.
- Giới hạn gọi: đọc header phản hồi; gặp mã 429 thì chờ theo `Retry-After`.
- Phân loại: `type: ANIME` → Anime; `type: MANGA` + `format: NOVEL` → Novel (lọc `format`); còn lại → Manga (`format_not: NOVEL`).

```graphql
query ($q: String, $type: MediaType) {
  Page(perPage: 20) {
    media(search: $q, type: $type) {
      id type format siteUrl
      title { romaji english native }
      synonyms
      startDate { year }
      episodes chapters volumes
      description(asHtml: false)
      coverImage { extraLarge large }
      genres
      tags { name }
      relations { edges { relationType node { id type format } } }
    }
  }
}
```

| AniList | App |
|---|---|
| `id` | `source_id` |
| `title.romaji` (thiếu thì `english`) | tên chính |
| các tên còn lại + `synonyms` | tên phụ |
| `startDate.year` | năm |
| `description` | mô tả (bỏ thẻ HTML) |
| `coverImage.extraLarge` | ảnh bìa (tải về) |
| `genres`, `tags` | thể loại, tag |
| `episodes` / `volumes`, `chapters` | tổng tiến độ, **có thể rỗng** |
| `relations` | gợi ý nối Series |

Nhãn quan hệ: `SOURCE` Nguyên tác, `ADAPTATION` Chuyển thể, `PREQUEL` Phần trước, `SEQUEL` Phần tiếp theo, `SIDE_STORY`/`SPIN_OFF` Ngoại truyện. Bỏ qua `CHARACTER`, `OTHER` để không gom nhầm.

## RAWG (Game)
- `https://api.rawg.io/api`, mọi lượt gọi cần `?key=...` (lấy từ `config.json`).
- Tìm: `GET /games?search=...&page_size=20`
- Chi tiết: `GET /games/{id}`
- DLC, bản mở rộng: `GET /games/{id}/additions`
- Cùng series: `GET /games/{id}/game-series`

| RAWG | App |
|---|---|
| `id`, `slug` | `source_id`, link trang gốc |
| `name`, `alternative_names` (ở chi tiết) | tên chính, tên phụ |
| `released` | năm |
| `description_raw` | mô tả |
| `genres`, `tags` | thể loại, tag |
| `platforms` | danh sách hệ máy phát hành (để tick máy đã chơi) |
| `background_image` | ảnh |

**Lưu ý:** `background_image` là ảnh ngang, không phải bìa dọc 2:3. Cắt giữa có thể xấu; người dùng có thể dán bìa khác.

## Cần xác nhận khi gọi thử
- Light Novel có đủ tổng số vol không (bộ đang ra thường rỗng).
- Tìm bằng tên Việt có ra kết quả không.
- DLC của RAWG có lẫn bản GOTY, bản đặc biệt không.
- Điều khoản hiện hành của cả hai.
