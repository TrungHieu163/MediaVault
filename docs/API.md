# Nguồn dữ liệu (Đã kiểm chứng bằng gọi thử thật)

Tài liệu này được cập nhật sau khi gọi thử trực tiếp **AniList GraphQL API**, **RanobeDB API v0** và **RAWG API**, đồng thời rà lại điều khoản sử dụng hiện hành của các nguồn.

---

## 1. Điều khoản sử dụng (Đã rà lại)

### RanobeDB (Tùy chọn cho mục Novel — mặc định vẫn là AniList)
- **Dữ liệu công khai:** Không cần API key (`GET https://ranobedb.org/api/v0`, chỉ đọc, phiên bản `v0`).
- **Giấy phép & điều khoản** (`https://ranobedb.org/about/terms-of-use`):
  - Chỉ cho phép sử dụng **phi thương mại (non-commercial)**.
  - Dữ liệu theo giấy phép **ODbL 1.0** và **DbCL 1.0** → **bắt buộc ghi nguồn kèm link bấm được về RanobeDB** (`https://ranobedb.org` / `https://ranobedb.org/series/{id}`).
  - Không liên kết tới nguồn dịch lậu, không gây quá tải dịch vụ.
- **Giới hạn gọi:** Không trả header rate-limit cứng; chính sách yêu cầu **tối đa 60 lượt/phút** → MediaVault tự giãn cách `>= 1,05–1,1 giây/lượt` cho mọi thao tác gọi RanobeDB.

### AniList
- **Dữ liệu công khai:** Không cần API key (`POST https://graphql.anilist.co`).
- **Hạn chế trong điều khoản:** Điều khoản chính thức **cấm dùng API cho ứng dụng danh sách/theo dõi cạnh tranh không đồng bộ ngược về AniList** và cấm thu thập/lưu trữ hàng loạt (hoarding/scraping). Điều này trùng khớp với rủi ro đã ghi nhận ở `SystemBrainstorm.md`.
- **Cách ứng xử của MediaVault:** Chỉ dùng cho mục đích cá nhân, phi thương mại; lưu đệm cục bộ và không gọi hàng loạt; thiết kế adapter tách riêng để dễ đổi sang MyAnimeList API nếu cần.
- **Giới hạn gọi thực tế (đo được):** Header phản hồi hiện trả `X-RateLimit-Limit: 30` (**30 lượt/phút**, thấp hơn mức 90 lượt/phút thường thấy ở tài liệu cũ) và `X-RateLimit-Remaining` giảm dần sau mỗi lượt. `Retry-After` / `X-RateLimit-Reset` chỉ xuất hiện khi bị mã `429`.

### RAWG
- **Gói miễn phí:** Tối đa **20.000 lượt/tháng**, miễn phí cho dự án cá nhân/phi thương mại (và dự án nhỏ dưới 100.000 MAU / 500.000 lượt xem trang/tháng).
- **Yêu cầu bắt buộc:**
  - Kèm `?key=...` ở mọi lượt gọi (lấy từ `data/config.json`, không nhúng vào `.exe`).
  - **Ghi nguồn và gắn link bấm được về RAWG** tại mọi nơi hiển thị dữ liệu/ảnh từ RAWG (trong kết quả tìm kiếm gắn link `Dữ liệu từ RAWG` → `https://rawg.io`, ở chi tiết game gắn link tới `https://rawg.io/games/{slug}`).
  - Không làm bản sao (clone) của RAWG.
- **Giới hạn gọi thực tế:** RAWG **không trả header rate-limit**; hạn mức 20.000 lượt/tháng được tính phía server RAWG.

---

## 2. AniList (Anime, Manga, Light Novel)

- **Endpoint:** `POST https://graphql.anilist.co`
- **Phân loại khi tìm kiếm:**
  - `Anime`: `type: ANIME`
  - `Novel`: `type: MANGA`, `format: NOVEL`
  - `Manga`: `type: MANGA`, `format_not: NOVEL`

### Query GraphQL đã kiểm chứng
```graphql
query ($q: String, $type: MediaType, $format: MediaFormat, $formatNot: MediaFormat) {
  Page(perPage: 20) {
    media(search: $q, type: $type, format: $format, format_not: $formatNot) {
      id
      type
      format
      status
      siteUrl
      title { romaji english native }
      synonyms
      startDate { year }
      episodes
      chapters
      volumes
      description(asHtml: false)
      coverImage { extraLarge large }
      genres
      tags { name }
      studios(isMain: true) { nodes { name } }
      staff(perPage: 10) {
        edges {
          role
          node { name { full } }
        }
      }
      relations {
        edges {
          relationType
          node { id type format title { romaji } }
        }
      }
    }
  }
}
```

### Ánh xạ dữ liệu
| AniList | App | Lưu ý thực tế |
|---|---|---|
| `id` | `source_id` | Lưu kèm `type` (`ANIME`/`MANGA`) vì không nên giả định ID không trùng giữa Anime và Manga |
| `title.romaji` (thiếu thì `english`, rồi `native`) | tên chính | — |
| Các tên còn lại + `synonyms` | tên phụ (`aliases`) | Thường có 10–15 tên nhiều ngôn ngữ; đôi khi có sẵn tên Việt |
| `startDate.year` | năm | Có thể rỗng với bộ chưa phát hành |
| `description(asHtml: false)` | mô tả | **Vẫn còn thẻ HTML** (`<br>`, `<i>`, ...) → cần đổi `<br>` thành xuống dòng, bỏ thẻ HTML và hiển thị chữ thuần |
| `coverImage.extraLarge` (thiếu thì `large`) | ảnh bìa | Ảnh dọc tỉ lệ gần 2:3, tải về `data/covers/` |
| `genres` + `tags[].name` | thể loại / tag | Lấy thẳng, không lọc spoiler; khử trùng không phân biệt hoa thường |
| `studios(isMain: true)` (Anime) / `staff` vai trò `Story`, `Story & Art`, `Original Creator` (Manga/Novel) | Studio / Tác giả (`creators`) | Dùng để xem các tác phẩm cùng tác giả/studio |
| `episodes` / `volumes` / `chapters` | tổng tiến độ | **Thường rỗng (`null`) với Manga/Novel đang ra** |
| `status` | tình trạng phát hành (`release_status`) | `RELEASING` → Đang ra, `FINISHED` → Hoàn thành, `NOT_YET_RELEASED` → Sắp ra, `HIATUS` → Tạm ngưng, `CANCELLED` → Đã hủy; thiếu/khác để trống |
| `relations.edges` | gợi ý nối Series | Lưu `node.id`, `node.type`, `relationType` |

**Nhãn quan hệ nên giữ:**
- `SOURCE`: Nguyên tác
- `ADAPTATION`: Chuyển thể
- `PARENT`: Bản gốc *(ghi nhận thêm khi gọi thử spin-off/ngoại truyện)*
- `PREQUEL`: Phần trước
- `SEQUEL`: Phần tiếp theo
- `SIDE_STORY`, `SPIN_OFF`: Ngoại truyện
- **Bỏ qua:** `CHARACTER`, `OTHER`, `ALTERNATIVE` (tránh kéo nhạc MV hoặc bản khác mạch vào cùng gợi ý).

### Ví dụ gọi thử thật (AniList)
1. **Anime — *Sousou no Frieren* (`id: 154587`, `TV`, `FINISHED`, `2023`):**
   - `romaji`: `Sousou no Frieren` · `english`: `Frieren: Beyond Journey’s End` · `native`: `葬送のフリーレン`
   - `synonyms`: có sẵn `"Frieren - Pháp sư tiễn táng"` cùng nhiều tên ngôn ngữ khác.
   - `episodes`: `28` · `genres`: `Adventure, Drama, Fantasy` · `tags`: 28 tag.
   - `relations`: 6 liên kết (`ADAPTATION` manga `118586`, `SEQUEL` mùa 2 `182255`, `SIDE_STORY` ONA `170068`/`189513`, và 2 MV `CHARACTER`/`OTHER` sẽ bị bỏ qua).
2. **Manga (đang ra) — *Berserk* (`id: 30002`, `MANGA`, `RELEASING`, `1989`):**
   - `volumes`: `null`, `chapters`: `null` (dù đã có rất nhiều tập).
   - `genres`: 6 thể loại · `tags`: 65 tag · `relations`: 10 liên kết (các bản anime chuyển thể và one-shot).
3. **Light Novel (đã hoàn thành) — *Mushoku Tensei: Isekai Ittara Honki Dasu* (`id: 85470`, `NOVEL`, `FINISHED`):**
   - `volumes`: `26`, `chapters`: `334` (đủ để tự tạo checklist Vol 1…26).
   - Ngoại truyện *Mushoku Tensei: Dasoku-hen* (`id: 165131`, `FINISHED`): `volumes: 4`, `chapters: 51`, có `relations` trỏ `PARENT` về bản chính `85470`.
4. **Light Novel (đang ra) — *Re:Zero kara Hajimeru Isekai Seikatsu* (`id: 85737`, `NOVEL`, `RELEASING`, `2014`):**
   - `volumes`: `null`, `chapters`: `null`.
   - `synonyms`: có sẵn `"Re: Zero - Bắt đầu lại ở thế giới khác"`.
   - `relations`: 16 liên kết (anime, các phần manga chuyển thể, ngoại truyện Ex/Tanpenshuu).
5. **Thử tìm bằng tiếng Việt trên AniList:**
   - Gõ `"Thám tử lừng danh Conan"`, `"Pháp sư tiễn táng"`, `"Chuyển sinh thất nghiệp"`, `"Đảo hải tặc"` → **cả 4 đều trả về `0` kết quả** (dù tên Việt có nằm trong `synonyms`).

---

## 3. RAWG (Game)

- **Base URL:** `https://api.rawg.io/api` (mọi request gắn `?key=...`)
- **Tìm kiếm:** `GET /games?search=...&page_size=20`
  - Trả về đủ để hiển thị danh sách chọn (`id`, `slug`, `name`, `released`, `background_image`, `platforms`, `genres`, `tags`), **chưa có** `description_raw`, `alternative_names`, `additions_count`, `game_series_count`.
- **Chi tiết (gọi khi chọn thêm hoặc làm mới):** `GET /games/{id}`
- **DLC / bản mở rộng:** `GET /games/{id}/additions?page_size=20` — **chỉ gọi khi `additions_count > 0`** để tiết kiệm hạn mức.
- **Cùng series:** `GET /games/{id}/game-series?page_size=20` — **chỉ gọi khi `game_series_count > 0`**.

### Ánh xạ dữ liệu
| RAWG | App | Lưu ý thực tế |
|---|---|---|
| `id` | `source_id` | — |
| `slug` | `site_url` | Tự ghép `https://rawg.io/games/{slug}` để dẫn link về RAWG |
| `name` | tên chính | — |
| `alternative_names` (ở chi tiết) | tên phụ (`aliases`) | Thường rỗng hoặc là tên tiếng Nga/Ba Lan |
| `released` | năm | Dạng `YYYY-MM-DD`, lấy 4 ký tự đầu; có thể rỗng |
| `description_raw` (ở chi tiết) | mô tả | Chữ thuần, không dính thẻ HTML |
| `genres` + `tags` | thể loại / tag | Lọc tag có `language == "eng"` (hoặc rỗng) và khử trùng với `genres` (vd: `RPG` lặp ở cả hai) |
| `developers[].name` (ở chi tiết) | Studio (`creators`) | Đã xác nhận có sẵn ở `/games/{id}` (vd: `CD PROJEKT RED`, `FromSoftware`) |
| `platforms[].platform.name` | hệ máy phát hành | Đưa vào danh sách để người dùng tick hệ máy đã chơi |
| `background_image` | ảnh bìa | Ảnh ngang (~16:9). Nếu game có trên Steam (`/games/{id}/stores`), thử nhanh lấy bìa dọc `600×900` từ Steam CDN (chỉ dùng được khi mạng không chặn `steamstatic.com`); không tải được thì dùng ảnh ngang RAWG và Detail Pane tự mở khung `16:9` |
| `/additions` | checklist `parts` (DLC) | **Có thể lẫn bản GOTY/Complete Edition** |
| `/game-series` | gợi ý nối Series | Danh sách game cùng dòng, không có nhãn vai trò cụ thể |

### Ví dụ gọi thử thật (RAWG)
1. **Game nhiều DLC & Series — *The Witcher 3: Wild Hunt* (`id: 3328`, `slug: the-witcher-3-wild-hunt`, `2015-05-18`):**
   - `platforms`: `PC`, `PlayStation 4`, `PlayStation 5`, `Xbox One`, `Xbox Series S/X`, `Nintendo Switch`, `macOS`.
   - `genres`: `Action, RPG` · `tags`: 20 tag tiếng Anh (`Singleplayer`, `Open World`, `Story Rich`, `RPG` bị trùng với `genres`, ...).
   - `additions` (3 mục): `Hearts of Stone`, `Blood and Wine`, **và lẫn `The Witcher 3 Wild Hunt - Complete Edition`**.
   - `game-series` (9 mục): `The Witcher`, `The Witcher 2`, `Gwent`, `Thronebreaker`, `The Witcher: Remake`, ...
2. **Game ít DLC, không thuộc series — *Elden Ring* (`id: 326243`, `slug: elden-ring`, `2022-02-25`):**
   - `alternative_names`: rỗng.
   - `platforms`: `PC`, `PlayStation 4`, `PlayStation 5`, `Xbox One`, `Xbox Series S/X`.
   - `additions` (1 mục): `Elden Ring: Shadow of the Erdtree` (sạch, không lẫn bản đặc biệt).
   - `game-series`: `0` mục.
3. **Kiểm tra thêm DLC — *Cyberpunk 2077*:**
   - `additions` (1 mục): `Cyberpunk 2077: Phantom Liberty` (sạch).

---

## 4. RanobeDB (Light Novel — tùy chọn bên cạnh AniList)

- **Base URL:** `https://ranobedb.org/api/v0` (chỉ áp dụng cho mục `novel`; mặc định giao diện vẫn chọn **AniList**, chỉ gọi RanobeDB khi người dùng chuyển sang).
- **Tìm kiếm series:** `GET /series?q=...&limit=20` (hỗ trợ tốt tiếng Anh, Romaji, tiếng Nhật).
- **Tìm theo tác giả:** `GET /staff?q=...&limit=3` → `GET /series?staff={id}&limit=20`.
- **Chi tiết series:** `GET /series/{id}` (thực tế bọc trong `{"series": {...}}`).

### Ánh xạ dữ liệu
| RanobeDB | App | Lưu ý thực tế |
|---|---|---|
| `id` | `source_id` | 1 series = 1 tác phẩm; `site_url = https://ranobedb.org/series/{id}` |
| `romaji_orig` → `romaji` → `title` → `title_orig` | tên chính | Ưu tiên Romaji đồng bộ với AniList |
| `title`, `title_orig`, `romaji`, `titles[]`, `aliases` | tên phụ (`aliases`) | Đủ cả Nhật, Romaji, Anh; khi đổi nguồn giữ nguyên tên phụ cũ |
| `start_date` / `c_start_date` | năm | Dạng `YYYYMMDD`, bỏ qua `0` và `99999999` |
| `description` → `book_description.description` → `description_ja` | mô tả | `series.description` thường rỗng; làm sạch link Markdown |
| `books[0].image.filename` | ảnh bìa | `https://images.ranobedb.org/{filename}` (thực tế phục vụ bản ~240×343, không có kích thước lớn hơn) |
| `books[]` (đã phát hành, `c_release_date <= hôm nay`) | checklist `parts` | `source_part_id = "rdb-book-<id>"`. Tập `"main"` đánh số liên tục `Vol 1`, `Vol 2`... (không dùng thẳng `sort_order`). Tập `"sub"` giữ tên riêng. Rê chuột hiện tên đầy đủ (`parts.tooltip`). Làm mới tự thêm tập mới phát hành |
| `staff[]` (`role_type == "author"`) | Tác giả (`creators`) | Ưu tiên `romaji`, fallback `name` |
| `tags[]` | thể loại / tag | Chuẩn hóa viết hoa chữ đầu |
| `child_series[]` | gợi ý nối Series | Ánh xạ `prequel`, `sequel`, `side story`, `spin-off`, `parent story` |
| `anilist_id` | đối chiếu trùng & đổi nguồn | Cảnh báo trùng khi bộ đã có từ AniList và đẩy đúng kết quả khớp lên #1 khi đổi nguồn |
| `publication_status` | tình trạng phát hành (`release_status`) | `ongoing` → Đang ra, `completed` → Hoàn thành, `hiatus`/`stalled` → Tạm ngưng, `cancelled` → Đã hủy; `unknown`/trống để trống |
| *(không có)* | `chapters` | RanobeDB là CSDL tập xuất bản, không lưu tổng số chương |

---

## 5. Khối "Gợi ý" (tải theo yêu cầu khi bấm "Xem gợi ý")

- **Không tự gọi khi mở trang Chi tiết** và **không tải ảnh vào `data/covers/`** cho đến khi người dùng bấm nút **Thêm** (dùng lại luồng `AddWorkFromSource`).
- **Nhóm "Liên quan":**
  - AniList: `Media.relations.edges` (bỏ `CHARACTER` và `OTHER`, giữ các quan hệ còn lại kèm nhãn tiếng Việt; chỉ đổi `ADAPTATION` sang **Nguyên tác** khi `source` của **cả hai bên** xác định chắc chắn theo `LIGHT_NOVEL`, `NOVEL`, `WEB_NOVEL`, `MANGA`, `ANIME`, `ORIGINAL`, ưu tiên `source` trước rồi mới dùng ngày phát hành để chọn duy nhất bộ sớm nhất nếu nhiều bộ cùng khớp; thiếu dữ liệu hoặc mâu thuẫn thì giữ *Chuyển thể*).
  - RanobeDB: `series.child_series` (lọc thêm trùng `anilist_id` với bộ Novel AniList đã có trong kho; chiều `prequel`/`sequel`, `side story`/`main story`, `spin-off`/`parent story` đều định hướng trực tiếp từ series đang xem). Nếu series có `anilist_id`, tự lấy thêm bản **Anime, Manga** liên quan từ AniList gộp vào nhóm Liên quan (không trùng, chỉ ghi *Nguyên tác*/*Chuyển thể* khi `source` hai bên chắc chắn); nếu AniList lỗi vẫn giữ nguyên phần gợi ý của RanobeDB kèm thông báo nhẹ.
  - RAWG: `GET /games/{id}/game-series?page_size=24`.
- **Nhóm "Cùng tác giả / Studio / Hãng phát triển":**
  - Khớp đúng tên tác giả/studio/hãng (chấp nhận đảo thứ tự họ và tên, không lấy đại kết quả đầu nếu không khớp → báo *"Không tìm thấy đúng tác giả"*).
  - So trùng chéo nguồn: gợi ý AniList tự ẩn Novel đã có qua RanobeDB (dựa theo `anilist_id` trong `raw_json`); trùng tên chính/tên phụ trong cùng mục với bộ nhập tay hoặc khác nguồn thì không ẩn mà gắn nhãn *"Có thể đã có"* và hỏi xác nhận khi bấm Thêm.
  - AniList: `studios` / `staff` với `sort: START_DATE_DESC` (mới nhất trước), phân trang mỗi lần hiện 12 bộ chưa có trong kho (không lặp nhóm Liên quan), giữ buffer trong phiên để hạn chế gọi thừa API và giãn cách khi `X-RateLimit-Remaining` thấp.
  - RanobeDB: `GET /staff` → `GET /series?staff={id}&sort=Start+date+desc&limit=24&page={page}` (giãn cách `>= 1,05s/lượt`).
  - RAWG: `GET /developers` (fallback `/publishers`) → `GET /games?developers=...&ordering=-released&page_size=24&page={page}`.

---

## 6. Các điểm còn thiếu / hạn chế cần lưu ý khi thiết kế

1. **Tổng số vol của Manga & Light Novel đang ra thường bị rỗng (`null`) trên AniList:**
   - Các bộ đã hoàn thành như *Mushoku Tensei* có đủ `volumes: 26`, nhưng bộ đang ra như *Re:Zero*, *Berserk* đều trả `null`.
   - **Cách xử lý (đúng đặc tả):** Chưa có tổng số vol thì dùng bộ đếm tập/chương; người dùng có thể tự nhập tổng vol nếu muốn chuyển sang checklist.
2. **Không tìm được bằng tên tiếng Việt trên AniList:**
   - Khi thêm mới từ nguồn, người dùng cần gõ tên Romaji, tiếng Anh hoặc tiếng Nhật.
   - Sau khi đã lưu vào thư viện, `synonyms` (nếu có tên Việt) và tên phụ tự thêm sẽ giúp tìm trong app bằng tiếng Việt (kể cả không dấu).
3. **DLC của RAWG đôi khi lẫn bản Complete / GOTY Edition:**
   - Ví dụ *The Witcher 3* trả kèm `Complete Edition` trong `/additions`, và RAWG không có cờ phân biệt rõ DLC thật với bản gộp.
   - **Cách xử lý:** Lấy về checklist bình thường và cho phép người dùng xóa bớt mục thừa trong checklist nếu không cần theo dõi.
4. **Ảnh `background_image` của RAWG là ảnh ngang (~16:9), không phải bìa dọc 2:3:**
   - Khi ép khung 2:3 bằng `object-fit: cover` sẽ cắt hai bên; người dùng có thể dán ảnh bìa dọc từ clipboard để thay thế (đồng thời khóa trường ảnh bìa để làm mới không ghi đè).
5. **Giới hạn AniList thực tế là 30 lượt/phút:**
   - Khi làm mới theo nhóm (Bước 13), phải đọc `X-RateLimit-Remaining`, giãn cách ~2–2,5 giây/lượt và tạm dừng theo `Retry-After` nếu gặp mã `429`.
6. **Mô tả AniList vẫn dính thẻ HTML ngay cả khi truyền `asHtml: false`:**
   - Cần xử lý lọc thẻ HTML ở backend Go trước khi lưu và hiển thị dạng chữ thuần.
7. **Điểm cần rà ở Bước 2 (`DATABASE.md`):**
   - Bảng `work_sources` nên chặn trùng theo `(source, category/source_type, source_id)` và `source_relations` nên lưu kèm `source` + `target_type` để khớp với quy tắc `(nguồn + loại + ID)` trong `SystemBrainstorm.md`.
