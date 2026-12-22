# Database và cấu trúc code — bản đề xuất (chờ duyệt)

SQLite, `PRAGMA foreign_keys = ON`, `PRAGMA user_version = 1`. Ngày giờ lưu dạng ISO 8601 UTC.

## Nguyên tắc
- Dữ liệu từ nguồn nằm ở `work_sources`, phần bạn sửa nằm ở `works`.
- Giá trị hiển thị: `COALESCE(works.x, work_sources.x)`. Cột trong `works` khác rỗng nghĩa là **đã khóa**; hoàn tác = đặt lại `NULL`.

## Bảng
```sql
CREATE TABLE works (
  uuid        TEXT PRIMARY KEY,
  category    TEXT NOT NULL CHECK (category IN ('game','anime','manga','novel')),
  status      TEXT NOT NULL CHECK (status IN ('active','completed','planned','dropped')),
  title       TEXT,          -- NULL = lấy từ nguồn
  year        INTEGER,
  description TEXT,
  cover_file  TEXT,
  total       INTEGER,       -- tổng tập/vol/chương
  unit        TEXT,          -- 'episode' | 'volume' | 'chapter'
  progress    INTEGER,
  notes       TEXT,
  tags_locked INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE TABLE work_sources (
  work_uuid   TEXT PRIMARY KEY REFERENCES works(uuid) ON DELETE CASCADE,
  source      TEXT NOT NULL,  -- 'anilist' | 'rawg'
  source_id   TEXT NOT NULL,
  title TEXT, year INTEGER, description TEXT, cover_file TEXT, total INTEGER,
  cover_url   TEXT,
  site_url    TEXT,
  raw_json    TEXT,           -- giữ nguyên phản hồi để dùng sau
  synced_at   TEXT NOT NULL,
  UNIQUE (source, source_id)
);

CREATE TABLE aliases (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name      TEXT NOT NULL,
  search    TEXT NOT NULL,    -- chữ thường, bỏ dấu
  origin    TEXT NOT NULL     -- 'source' | 'user'
);

CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE work_tags (
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  tag_id    INTEGER NOT NULL REFERENCES tags(id),
  PRIMARY KEY (work_uuid, tag_id)
);

CREATE TABLE parts (          -- vol hoặc DLC
  uuid      TEXT PRIMARY KEY,
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  position  INTEGER NOT NULL,
  label     TEXT NOT NULL,
  source_part_id TEXT,
  done      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE work_platforms ( -- chỉ dùng cho Game
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  from_source INTEGER NOT NULL DEFAULT 0, -- nguồn báo có phát hành
  played      INTEGER NOT NULL DEFAULT 0, -- người dùng đã tick
  PRIMARY KEY (work_uuid, name)
);

CREATE TABLE links (
  uuid      TEXT PRIMARY KEY,
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  label     TEXT,
  url       TEXT NOT NULL,
  position  INTEGER NOT NULL
);

CREATE TABLE series (uuid TEXT PRIMARY KEY, name TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE series_members (
  series_uuid TEXT NOT NULL REFERENCES series(uuid) ON DELETE CASCADE,
  work_uuid   TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  role        TEXT,
  PRIMARY KEY (series_uuid, work_uuid)
);
-- Giới hạn 1 Series mỗi tác phẩm; muốn nới thì bỏ index này
CREATE UNIQUE INDEX one_series_per_work ON series_members(work_uuid);

CREATE TABLE source_relations (  -- để gợi ý nối
  work_uuid TEXT NOT NULL REFERENCES works(uuid) ON DELETE CASCADE,
  target_source_id TEXT NOT NULL,
  relation TEXT NOT NULL
);

CREATE TABLE deleted_works (uuid TEXT PRIMARY KEY, deleted_at TEXT NOT NULL);
```

Sau này thêm chấm điểm bằng một bảng `ratings` riêng, không sửa bảng cũ.

## Thư mục code
```text
MediaVault/
├── main.go              # mở cửa sổ, đường dẫn data/
├── app.go               # hàm cho giao diện gọi
├── internal/
│   ├── db/              # kết nối, migration, truy vấn
│   ├── sources/         # source.go (interface), anilist.go, rawg.go
│   ├── backup/          # ZIP, JSON, gộp
│   └── update/          # tự cập nhật
└── frontend/src/        # HTML, CSS, TypeScript
```
