package sources

import "context"

// SearchItem là kết quả gọn hiển thị trong danh sách tìm kiếm từ nguồn ngoài.
type SearchItem struct {
	Source          string   `json:"source"`
	SourceType      string   `json:"sourceType"` // "game" | "anime" | "manga" | "novel"
	SourceID        string   `json:"sourceId"`
	Title           string   `json:"title"`
	NativeTitle     string   `json:"nativeTitle"`
	Year            *int     `json:"year"`
	CoverURL        string   `json:"coverUrl"`
	SiteURL         string   `json:"siteUrl"`
	Total           *int     `json:"total"`
	Unit            string   `json:"unit"`
	Format          string   `json:"format"`
	Platforms       []string `json:"platforms"`
	AniListID       string   `json:"anilistId,omitempty"`
	AlreadyInDB     bool     `json:"alreadyInDb"`
	DuplicateOf     string   `json:"duplicateOf"`               // tên tác phẩm trùng trong thư viện (nếu có)
	DuplicateSource string   `json:"duplicateSource,omitempty"` // vd "anilist" nếu phát hiện trùng qua anilist_id
	MatchedAniList  bool     `json:"matchedAnilist,omitempty"`  // true khi đổi nguồn khớp đúng anilist_id đang gắn
}

// SourcePart là từng phần con lấy từ nguồn (ví dụ DLC từ RAWG hoặc tập Vol từ RanobeDB).
type SourcePart struct {
	SourcePartID string
	Label        string
	Tooltip      string
}

// SourceRelation là quan hệ giữa tác phẩm này với tác phẩm khác trên cùng nguồn (để gợi ý nối Series).
type SourceRelation struct {
	Source           string
	TargetSourceType string // "game" | "anime" | "manga" | "novel"
	TargetSourceID   string
	Relation         string // "SOURCE" | "ADAPTATION" | "PARENT" | "PREQUEL" | "SEQUEL" | "SIDE_STORY" | "SPIN_OFF" | "SERIES"
}

// WorkData là dữ liệu chi tiết đầy đủ chuẩn hóa từ một nguồn bất kỳ (AniList, RAWG, RanobeDB, ...).
type WorkData struct {
	Source      string
	SourceType  string
	SourceID    string
	AniListID   string
	Title       string
	Year        *int
	Description string
	CoverURL    string
	SiteURL     string
	Total       *int
	Chapters    *int
	Unit        string
	Aliases     []string
	Tags        []string
	Creators    []string
	Platforms   []string
	Parts       []SourcePart
	Relations   []SourceRelation
	RawJSON     string
}

// Adapter là giao diện chung cho mọi nguồn dữ liệu (AniList, RAWG, hoặc nguồn thay thế sau này).
type Adapter interface {
	Name() string
	SupportsCategory(category string) bool
	Search(ctx context.Context, category, query string) ([]SearchItem, error)
	GetDetail(ctx context.Context, category, sourceID string) (WorkData, error)
}
