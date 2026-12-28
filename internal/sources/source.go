package sources

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRetryAfter = 15 * time.Second
	maxRetryAfter     = 1 * time.Hour
)

// parseRetryAfter phân tích header HTTP Retry-After ở cả dạng số giây (vd "45")
// lẫn dạng HTTP-date (RFC1123/RFC850/ANSIC qua http.ParseTime), chống tràn int64
// với trần tối đa 1 giờ và fallback về 15s nếu không hợp lệ.
func parseRetryAfter(raw string, now time.Time) time.Duration {
	s := strings.TrimSpace(raw)
	if s == "" {
		return defaultRetryAfter
	}
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		if sec <= 0 {
			return defaultRetryAfter
		}
		maxSec := int64(maxRetryAfter / time.Second)
		if sec > maxSec {
			return maxRetryAfter
		}
		return time.Duration(sec) * time.Second
	} else if errors.Is(err, strconv.ErrRange) {
		if strings.HasPrefix(s, "-") {
			return defaultRetryAfter
		}
		return maxRetryAfter
	}
	if t, err := http.ParseTime(s); err == nil {
		d := t.Sub(now)
		if d <= 0 {
			return defaultRetryAfter
		}
		if d > maxRetryAfter {
			return maxRetryAfter
		}
		return d
	}
	return defaultRetryAfter
}

// retryAfterDisplaySeconds làm tròn lên tối thiểu 1 giây để tránh in thông báo "sau 0 giây".
func retryAfterDisplaySeconds(d time.Duration) int {
	sec := int(math.Ceil(d.Seconds()))
	if sec < 1 {
		return 1
	}
	return sec
}

// cloneWorkData sao chép sâu WorkData (các con trỏ và slice) để dữ liệu cache không bị caller sửa ngầm.
func cloneWorkData(in WorkData) WorkData {
	out := in
	if in.Year != nil {
		v := *in.Year
		out.Year = &v
	}
	if in.Total != nil {
		v := *in.Total
		out.Total = &v
	}
	if in.Chapters != nil {
		v := *in.Chapters
		out.Chapters = &v
	}
	if in.Aliases != nil {
		out.Aliases = append([]string(nil), in.Aliases...)
	}
	if in.Tags != nil {
		out.Tags = append([]string(nil), in.Tags...)
	}
	if in.Creators != nil {
		out.Creators = append([]string(nil), in.Creators...)
	}
	if in.Platforms != nil {
		out.Platforms = append([]string(nil), in.Platforms...)
	}
	if in.Parts != nil {
		out.Parts = append([]SourcePart(nil), in.Parts...)
	}
	if in.Relations != nil {
		out.Relations = append([]SourceRelation(nil), in.Relations...)
	}
	return out
}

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
	ReleaseStatus   string   `json:"releaseStatus,omitempty"`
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
	Total         *int
	Chapters      *int
	Unit          string
	ReleaseStatus string
	Aliases       []string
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

// ErrCreatorNotFound báo khi tìm kiếm cùng tác giả/studio/hãng không có kết quả nào khớp đúng tên.
var ErrCreatorNotFound = errors.New("Không tìm thấy đúng tác giả")

// RecommendedItem là một tác phẩm gợi ý từ nguồn ngoài (chưa có trong thư viện, chưa tải ảnh vào data/covers/).
type RecommendedItem struct {
	Source              string   `json:"source"`
	Category            string   `json:"category"` // "game" | "anime" | "manga" | "novel"
	SourceID            string   `json:"sourceId"`
	Title               string   `json:"title"`
	Year                *int     `json:"year"`
	CoverURL            string   `json:"coverUrl"`
	SiteURL             string   `json:"siteUrl"`
	ReleaseStatus       string   `json:"releaseStatus,omitempty"`
	RelationCode        string   `json:"relationCode,omitempty"`
	RelationLabel       string   `json:"relationLabel,omitempty"`
	AniListID           string   `json:"anilistId,omitempty"`
	Platforms           []string `json:"platforms,omitempty"`
	PossibleDuplicateOf string   `json:"possibleDuplicateOf,omitempty"`
}

// MatchCreatorName kiểm tra tên tác giả/studio/hãng có khớp chính xác không (không phân biệt hoa thường,
// bỏ dấu phẩy/khoảng trắng thừa, và chấp nhận đảo thứ tự họ và tên, vd "Tappei Nagatsuki" <-> "Nagatsuki Tappei").
func MatchCreatorName(query, candidate string) bool {
	tokensA := creatorNameTokens(query)
	tokensB := creatorNameTokens(candidate)
	if len(tokensA) == 0 || len(tokensA) != len(tokensB) {
		return false
	}
	sameOrder := true
	for i := range tokensA {
		if tokensA[i] != tokensB[i] {
			sameOrder = false
			break
		}
	}
	if sameOrder {
		return true
	}
	if len(tokensA) < 2 {
		return false
	}
	sort.Strings(tokensA)
	sort.Strings(tokensB)
	for i := range tokensA {
		if tokensA[i] != tokensB[i] {
			return false
		}
	}
	return true
}

func creatorNameTokens(raw string) []string {
	cleaned := strings.NewReplacer(",", " ", "　", " ").Replace(strings.ToLower(strings.TrimSpace(raw)))
	return strings.Fields(cleaned)
}

// CreatorWorksPage là một trang tác phẩm cùng tác giả/studio/hãng (mới nhất trước).
type CreatorWorksPage struct {
	Items   []RecommendedItem
	HasMore bool
}

// RelationLabelVi chuyển mã loại quan hệ từ nguồn sang nhãn tiếng Việt gọn gàng.
func RelationLabelVi(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "SOURCE":
		return "Nguyên tác"
	case "ADAPTATION":
		return "Chuyển thể"
	case "PARENT":
		return "Bản gốc"
	case "PREQUEL":
		return "Phần trước"
	case "SEQUEL":
		return "Phần tiếp theo"
	case "SIDE_STORY", "SPIN_OFF":
		return "Ngoại truyện"
	case "ALTERNATIVE":
		return "Bản khác"
	case "SUMMARY":
		return "Tóm tắt"
	case "COMPILATION":
		return "Tổng hợp"
	case "CONTAINS":
		return "Bao gồm"
	case "SERIES":
		return "Cùng series"
	default:
		return ""
	}
}
