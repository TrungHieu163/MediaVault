# Database và cấu trúc code

SQLite qua `modernc.org/sqlite` (thuần Go, không cần GCC).
Cấu hình kết nối mỗi lần mở:
- `PRAGMA foreign_keys = ON;`
- `PRAGMA journal_mode = WAL;`
- `PRAGMA busy_timeout = 5000;`
- Quản lý phiên bản schema bằng `PRAGMA user_version` (hiện tại = `7`). Trước khi chạy migration luôn sao lưu `library.db` vào `data/backups/`.
- Toàn bộ mốc thời gian lưu dạng ISO 8601 UTC (ví dụ `2026-12-22T15:30:00Z`).

---

## 1. Nguyên tắc tách dữ liệu nguồn & phần sửa tay

- **Dữ liệu gốc từ nguồn** lưu ở `work_sources` (và các dòng `origin = 'source'` ở `aliases`, `work_tags`).
- **Phần người dùng tự nhập / sửa tay** lưu ở `works` (và các dòng `origin = 'user'` ở `aliases`, `work_tags`).
- **Giá trị hiển thị:** `COALESCE(works.<trường>, work_sources.<trường>)`.
  - Khi tác phẩm có gắn nguồn: cột tương ứng trong `works` khác `NULL` nghĩa là **trường đó đã khóa** (ưu tiên bản sửa của người dùng; làm mới không ghi đè).
  - **Hoàn tác về nguồn (mở khóa):** đặt lại cột trong `works` về `NULL` (với ảnh bìa thì xóa file ảnh sửa tay `<uuid>_user.<ext>`, quay về `<uuid>_source.<ext>`).
  - **Với `tags`:** khi `works.tags_locked = 0` hiển thị các tag `origin = 'source'`; khi người dùng giữ/khóa tag khi đổi nguồn hoặc sửa tag nguồn thì đặt `tags_locked = 1` và tách riêng bản sao tag nguồn bị khóa (`origin = 'locked_source'`, schema v6) với tag cá nhân của người dùng (`origin = 'user'`). Nhờ đó khi **Hoàn tác** tag về nguồn (`tags_locked = 0`), hệ thống xóa sạch `locked_source` mà vẫn giữ nguyên toàn bộ tag cá nhân `user` (và không cần mạng). Với tác phẩm nhập tay chưa gắn nguồn thì dùng trực tiếp `origin = 'user'`.
  - **Với `aliases`:** làm mới chỉ cập nhật các dòng `origin = 'source'`, không bao giờ đụng các tên phụ người dùng tự thêm (`origin = 'user'`).
- **Cập nhật thời gian:**
  - `works.updated_at` chỉ đổi khi **người dùng sửa** (dùng để sắp xếp và gộp dữ liệu).
  - `work_sources.synced_at` đổi khi **làm mới từ nguồn** (không đổi `works.updated_at`).

---

## 2. Cấu trúc bảng SQLite (v1)

```sql
CREATE TABLE works (
  uuid         TEXT PRIMARY KEY,
  category     TEXT NOT NULL CHECK (category IN ('game','anime','manga','novel')),
  status       TEXT NOT NULL CHECK (status IN ('active','completed','planned','dropped')),
  title        TEXT,                 -- NULL = lấy từ nguồn (bắt buộc có nếu nhập tay)
  title_search TEXT,                 -- chữ thường, bỏ dấu của works.title (để tìm nhanh)
  year         INTEGER,              -- NULL = lấy từ nguồn
  description  TEXT,                 -- NULL = lấy từ nguồn (chữ thuần, không HTML)
  cover_file   TEXT,                 -- tên file trong data/covers/, NULL = lấy từ nguồn
  total        INTEGER,              -- tổng tập (Anime) hoặc tổng vol (Manga/Novel), NULL = lấy từ nguồn
  chapters     INTEGER,              -- tổng số chap tách riêng cho Manga/Novel (schema v3), NULL = lấy từ nguồn
  unit         TEXT CHECK (unit IS NULL OR unit IN ('episode','volume','chapter')),
  release_status TEXT CHECK (release_status IS NULL OR release_status IN ('','releasing','finished','upcoming','hiatus','cancelled')), -- tình trạng phát hành tác phẩm (schema v7, chỉ Anime/Manga/Novel), NULL = lấy từ nguồn
  progress     INTEGER NOT NULL DEFAULT 0,
  notes        TEXT NOT NULL DEFAULT '',
  tags_locked  INTEGER NOT NULL DEFAULT 0,
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);

CREATE TABLE work_sources (
  work_uuid    TEXT PRIMARY KEY REFERENCES works(uuid) ON DELETE CASCADE,
  source       TEXT NOT NULL,        -- 'anilist' | 'ranobedb' | 'rawg' (không CHECK cứng để dễ thêm/đổi nguồn sau)
  source_type  TEXT NOT NULL CHECK (source_type IN ('game','anime','manga','novel')),
  source_id    TEXT NOT NULL,
  title        TEXT,
  title_search TEXT,                 -- chữ thường, bỏ dấu của work_sources.title
  year         INTEGER,
  description  TEXT,                 -- đã bỏ thẻ HTML từ nguồn
  cover_file   TEXT,                 -- tên file tải về trong data/covers/
  cover_url    TEXT,                 -- URL gốc (dùng tải lại khi khôi phục từ JSON)
  total        INTEGER,
  chapters     INTEGER,              -- tổng số chap từ nguồn (schema v3)
  unit         TEXT CHECK (unit IS NULL OR unit IN ('episode','volume','chapter')),
  release_status TEXT CHECK (release_status IS NULL OR release_status IN ('releasing','finished','upcoming','hiatus','cancelled')), -- tình trạng phát hành từ nguồn (schema v7)
  site_url     TEXT,                 -- link trang gốc (AniList / https://rawg.io/games/{slug})
  raw_json     TEXT,                 -- giữ nguyên phản hồi gốc để đối chiếu/dùng sau
  synced_at    TEXT NOT NULL,
  UNIQUE (source, source_type, source_id) -- chặn trùng theo (nguồn + loại + ID)
);

CREATE TABLE aliases (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name      TEXT NOT NULL,
  search    TEXT NOT NULL,           -- chữ thường, bỏ dấu (hỗ trợ tìm tiếng Việt không dấu)
  origin    TEXT NOT NULL CHECK (origin IN ('source','user')),
  UNIQUE (work_uuid, name, origin)
);

CREATE TABLE tags (
  id   INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE work_tags (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  tag_id    INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  origin    TEXT NOT NULL CHECK (origin IN ('source','user','locked_source')), -- schema v6
  PRIMARY KEY (work_uuid, tag_id, origin)
);

CREATE TABLE parts (                 -- checklist Vol (Manga/Novel) hoặc DLC (Game)
  uuid           TEXT PRIMARY KEY,
  work_uuid      TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  position       INTEGER NOT NULL,
  label          TEXT NOT NULL,
  tooltip        TEXT NOT NULL DEFAULT '', -- tên đầy đủ hiển thị khi rê chuột (schema v4, vd tên tập RanobeDB)
  source_part_id TEXT,               -- ID DLC từ RAWG, 'rdb-book-<id>' từ RanobeDB, hoặc 'vol-1'...'vol-N'
  done           INTEGER NOT NULL DEFAULT 0,
  hidden         INTEGER NOT NULL DEFAULT 0 -- 1 = người dùng đã ẩn/xóa mục thừa (vd: bản GOTY từ RAWG) để làm mới không tự thêm lại
);

CREATE TABLE work_platforms (        -- chỉ dùng cho Game
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name        TEXT NOT NULL COLLATE NOCASE, -- schema v5: chống trùng khác hoa/thường
  from_source INTEGER NOT NULL DEFAULT 0, -- 1 = nguồn báo game phát hành trên máy này
  played      INTEGER NOT NULL DEFAULT 0, -- 1 = người dùng tick đã chơi (làm mới không bao giờ bỏ tick)
  PRIMARY KEY (work_uuid, name)
);

CREATE TABLE links (                 -- link đọc/xem cá nhân (chỉ nhận http/https)
  uuid      TEXT PRIMARY KEY,
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  label     TEXT NOT NULL DEFAULT '',
  url       TEXT NOT NULL,
  position  INTEGER NOT NULL
);

CREATE TABLE series (
  uuid       TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE series_members (
  series_uuid TEXT NOT NULL REFERENCES series(uuid) ON DELETE CASCADE,
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  role        TEXT NOT NULL DEFAULT '', -- vd: Nguyên tác, Chuyển thể, Phần tiếp theo, Ngoại truyện
  PRIMARY KEY (series_uuid, work_uuid)
);
-- Mỗi tác phẩm thuộc tối đa 1 Series; sau này muốn nới thì chỉ cần bỏ index này
CREATE UNIQUE INDEX one_series_per_work ON series_members(work_uuid);

CREATE TABLE source_relations (      -- lưu quan hệ từ AniList / RanobeDB / RAWG để gợi ý nối Series (kèm đối chiếu chéo offline RanobeDB ↔ AniList qua raw_json)
  work_uuid        TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  source           TEXT NOT NULL,    -- 'anilist' | 'ranobedb' | 'rawg'
  target_source_type TEXT NOT NULL CHECK (target_source_type IN ('game','anime','manga','novel')),
  target_source_id TEXT NOT NULL,
  relation         TEXT NOT NULL,    -- 'SOURCE' | 'ADAPTATION' | 'PARENT' | 'PREQUEL' | 'SEQUEL' | 'SIDE_STORY' | 'SPIN_OFF' | 'SERIES'
  UNIQUE (work_uuid, source, target_source_type, target_source_id)
);

CREATE TABLE deleted_works (         -- phục vụ chế độ Gộp (Merge) khi khôi phục sao lưu
  uuid       TEXT PRIMARY KEY,
  deleted_at TEXT NOT NULL
);

-- Chỉ mục phục vụ tìm kiếm, lọc và sắp xếp
CREATE INDEX idx_works_cat_status      ON works(category, status);
CREATE INDEX idx_works_updated         ON works(updated_at DESC);
CREATE INDEX idx_aliases_work          ON aliases(work_uuid);
CREATE INDEX idx_aliases_search        ON aliases(search);
CREATE INDEX idx_parts_work            ON parts(work_uuid, position);
CREATE INDEX idx_links_work            ON links(work_uuid, position);
CREATE INDEX idx_source_relations_join ON source_relations(source, target_source_type, target_source_id);
```

**Migration v2 (`add_creators_tables`):**
```sql
ALTER TABLE works ADD COLUMN creators_locked INTEGER NOT NULL DEFAULT 0;

CREATE TABLE creators (
  id     INTEGER PRIMARY KEY,
  name   TEXT NOT NULL UNIQUE COLLATE NOCASE,
  search TEXT NOT NULL             -- chữ thường, bỏ dấu
);

CREATE TABLE work_creators (
  work_uuid  TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  creator_id INTEGER NOT NULL REFERENCES creators(id) ON DELETE CASCADE,
  origin     TEXT NOT NULL CHECK (origin IN ('source','user')),
  PRIMARY KEY (work_uuid, creator_id, origin)
);

CREATE INDEX idx_work_creators_creator ON work_creators(creator_id);
CREATE INDEX idx_creators_search       ON creators(search);
```
- Bảng `creators` dùng chung cho *Studio* (Game, Anime) và *Tác giả* (Manga, Novel), giúp bấm xem nhanh các tác phẩm cùng studio/tác giả và giữ nguyên cơ chế khóa/hoàn tác offline giống `work_tags`.

**Migration v3:**
- Thêm cột `chapters INTEGER` vào `works` và `work_sources` để tách riêng tổng số chương cho Manga/Novel (tham gia đầy đủ vào cơ chế khóa/mở khóa, lọc `HasLockedFields` và `PreviewAttachSource`).

**Migration v4:**
- Thêm cột `tooltip TEXT NOT NULL DEFAULT ''` vào `parts` để lưu tên đầy đủ của tập (vd tên sách RanobeDB).

**Migration v5:**
- Xây lại bảng `work_platforms` với `name TEXT NOT NULL COLLATE NOCASE`, tự gộp các dòng trùng khác hoa/thường và giữ lại `MAX(from_source)`, `MAX(played)`.

**Migration v6:**
- Mở rộng ràng buộc `work_tags.origin` thành `CHECK (origin IN ('source','user','locked_source'))` để tách biệt hoàn toàn tag nguồn bị khóa và tag cá nhân người dùng.

**Migration v7 (`add_release_status`):**
- Thêm cột `release_status TEXT` vào `works` và `work_sources` để lưu tình trạng phát hành của tác phẩm (`releasing` = Đang ra, `finished` = Hoàn thành, `upcoming` = Sắp ra, `hiatus` = Tạm ngưng, `cancelled` = Đã hủy; chỉ áp dụng cho Anime, Manga, Novel, không áp dụng cho Game). Tham gia đầy đủ cơ chế khóa/hoàn tác (`COALESCE(works.release_status, work_sources.release_status)`), lọc `HasLockedFields`, `PreviewAttachSource`, sao lưu/khôi phục và gộp dữ liệu.

**Đường mở rộng sau này (không làm ở bản này):**
- Khi cần thêm chấm điểm: tạo bảng `ratings(work_uuid PRIMARY KEY REFERENCES works(uuid) ON DELETE CASCADE, score REAL, updated_at TEXT)` qua migration mới, không phải đụng cấu trúc các bảng cũ.

---

## 3. Các điểm đã điều chỉnh so với bản nháp (theo kết quả Bước 1)

1. **`work_sources`: thêm `source_type`, đổi khóa duy nhất thành `UNIQUE (source, source_type, source_id)`** và **không khóa cứng `CHECK (source IN ...)`** — khớp quy tắc chặn trùng `(nguồn + loại + ID)` trong đặc tả và đổi/thêm nguồn (vd: MyAnimeList) không cần sửa DB.
2. **`work_sources`: thêm cột `unit`** — để khi người dùng sửa tay tổng số tập/vol rồi hoàn tác về nguồn, cả `total` và `unit` đều quay lại đúng dữ liệu gốc.
3. **`works` & `work_sources`: thêm cột `title_search`** — lưu tên chính dạng chữ thường không dấu, giúp tìm kiếm tiếng Việt không dấu nhanh mà không cần extension SQLite.
4. **`work_tags`: thêm cột `origin` (`'source' | 'user'`)** và `tags.name COLLATE NOCASE` — giúp hoàn tác tag về lại dữ liệu gốc của nguồn ngay cả khi đang offline, đồng thời tránh trùng tag khác hoa thường (vd: `RPG` từ `genres` và `tags` của RAWG).
5. **`parts`: thêm cột `hidden`** — xử lý phát hiện ở Bước 1 (RAWG `/additions` lẫn bản *Complete/GOTY Edition*): người dùng xóa mục thừa sẽ đánh dấu `hidden = 1` để lần làm mới sau không tự thêm lại, đồng thời không bao giờ xóa mục đã tick (`done = 1`).
6. **`source_relations`: thêm `source` và `target_source_type`** — khớp chính xác sang `work_sources(source, source_type, source_id)` cho cả AniList (`PARENT`, `ADAPTATION`, `SEQUEL`, ...) lẫn RAWG (`/game-series` dùng `relation = 'SERIES'`).

---

## 4. Cấu trúc thư mục mã nguồn (Wails v2)

```text
MediaVault/
├── main.go                  # mở cửa sổ Wails v2 (min 1100×650), WebviewUserDataPath=data/webview, AssetServer đọc data/covers/
├── app.go                   # struct App chứa các hàm expose cho frontend gọi
├── wails.json               # cấu hình Wails v2
├── go.mod / go.sum
├── docs/                    # tài liệu thiết kế & kế hoạch
├── internal/
│   ├── paths/               # tính đường dẫn data/ theo vị trí file .exe, khóa pre-launch single instance, replace nguyên tử
│   ├── config/              # đọc/ghi data/config.json (RAWG API key, theme Tối/Gradient, màu nhấn RGB, ui_font, auto-backup)
│   ├── covers/              # kiểm tra/tối ưu ảnh bìa (resize, nén JPEG, chặn decompression bomb)
│   ├── db/                  # mở SQLite, migration (PRAGMA user_version v7 + tự backup), truy vấn + unit test
│   ├── sources/             # source.go (interface chung), anilist.go, ranobedb.go, rawg.go, cover.go (chống SSRF)
│   ├── backup/              # xuất/nhập ZIP (VACUUM INTO + manifest.json) & JSON, logic gộp + unit test
│   └── update/              # kiểm tra GitHub Releases, xác thực SHA-256, đổi/rollback .exe an toàn
└── frontend/
    ├── index.html
    ├── package.json         # Vite + TypeScript thuần (không framework)
    ├── tsconfig.json
    └── src/
        ├── main.ts          # khởi chạy app, đăng ký phím tắt toàn cục
        ├── styles/          # fonts.css (@font-face cục bộ), tokens.css (Tối/Gradient + Màu nhấn), layout.css, components.css
        ├── assets/fonts/    # 15 file .woff2 Be Vietnam Pro & JetBrains Mono đóng gói cục bộ (offline)
        ├── api/             # wrapper mỏng gọi các hàm Go của Wails
        ├── state/           # trạng thái đang chọn, chế độ xem, bộ lọc
        └── ui/              # toolbar, sidebar, masterList, detailPane, listView, gridView, modals, contextMenu
```

**Lưu ý khi phát triển:**
- Khi chạy `wails dev`, file chạy tạm có thể nằm ở thư mục build tạm của Wails → `internal/paths` sẽ hỗ trợ biến môi trường tùy chọn (chỉ dùng khi dev) hoặc fallback hợp lý về thư mục dự án khi không tìm thấy file `.exe` đóng gói, còn bản `wails build` luôn lấy chính xác thư mục chứa `MediaVault.exe`.
- Thư mục `data/` luôn bị `.gitignore` bỏ qua, không bao giờ đưa lên Git.
