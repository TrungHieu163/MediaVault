package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRAWGBaseURL  = "https://api.rawg.io/api"
	defaultSteamCDNBase = "https://shared.fastly.steamstatic.com"

	rawgSubPageSize  = 40
	rawgMaxSubPages  = 15 // tối đa 600 mục DLC/series mỗi game để tránh vòng lặp vô hạn
	maxRAWGBodyBytes = 4 * 1024 * 1024
)

var (
	reSteamAppID   = regexp.MustCompile(`store\.steampowered\.com/app/(\d+)`)
	reRAWGQueryKey = regexp.MustCompile(`([?&]key=)([^&\s"'<>]+)`)
)

// ErrMissingRAWGKey báo hiệu người dùng chưa dán RAWG API key trong Cài đặt.
var ErrMissingRAWGKey = errors.New("chưa có RAWG API key — hãy vào Cài đặt để dán API key miễn phí từ RAWG")

// RAWGAdapter gọi RAWG API cho mục Game (chung interface Adapter với AniList).
type RAWGAdapter struct {
	BaseURL      string
	SteamCDNBase string
	APIKey       string
	Client       *http.Client
}

func NewRAWGAdapter(apiKey string) *RAWGAdapter {
	return &RAWGAdapter{
		BaseURL:      defaultRAWGBaseURL,
		SteamCDNBase: defaultSteamCDNBase,
		APIKey:       strings.TrimSpace(apiKey),
		Client: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (r *RAWGAdapter) Name() string {
	return "rawg"
}

func (r *RAWGAdapter) SupportsCategory(category string) bool {
	return category == "game"
}

type rawgPlatformEntry struct {
	Platform struct {
		Name string `json:"name"`
	} `json:"platform"`
}

type rawgGameSummary struct {
	ID              int                 `json:"id"`
	Slug            string              `json:"slug"`
	Name            string              `json:"name"`
	Released        string              `json:"released"`
	BackgroundImage string              `json:"background_image"`
	Platforms       []rawgPlatformEntry `json:"platforms"`
}

type rawgGameDetail struct {
	ID               int                 `json:"id"`
	Slug             string              `json:"slug"`
	Name             string              `json:"name"`
	AlternativeNames []string            `json:"alternative_names"`
	Released         string              `json:"released"`
	DescriptionRaw   string              `json:"description_raw"`
	BackgroundImage  string              `json:"background_image"`
	AdditionsCount   int                 `json:"additions_count"`
	GameSeriesCount  int                 `json:"game_series_count"`
	Platforms        []rawgPlatformEntry `json:"platforms"`
	Developers       []struct {
		Name string `json:"name"`
	} `json:"developers"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Tags []struct {
		Name     string `json:"name"`
		Language string `json:"language"`
	} `json:"tags"`
	Stores []struct {
		Store struct {
			ID   int    `json:"id"`
			Slug string `json:"slug"`
		} `json:"store"`
	} `json:"stores"`
}

// TestConnection kiểm tra nhanh RAWG API key có hợp lệ không (chỉ tốn 1 lượt gọi nhỏ).
func (r *RAWGAdapter) TestConnection(ctx context.Context) error {
	if strings.TrimSpace(r.APIKey) == "" {
		return ErrMissingRAWGKey
	}
	_, err := r.doGET(ctx, "/games", map[string]string{"page_size": "1"})
	return err
}

func (r *RAWGAdapter) Search(ctx context.Context, category, query string) ([]SearchItem, error) {
	if !r.SupportsCategory(category) {
		return nil, fmt.Errorf("RAWG không hỗ trợ mục %q", category)
	}
	if strings.TrimSpace(r.APIKey) == "" {
		return nil, ErrMissingRAWGKey
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchItem{}, nil
	}

	raw, err := r.doGET(ctx, "/games", map[string]string{
		"search":    q,
		"page_size": "20",
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Results []rawgGameSummary `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được kết quả tìm kiếm từ RAWG: %w", err)
	}

	items := make([]SearchItem, 0, len(parsed.Results))
	for _, g := range parsed.Results {
		plats := extractRAWGPlatforms(g.Platforms)
		items = append(items, SearchItem{
			Source:     "rawg",
			SourceType: "game",
			SourceID:   strconv.Itoa(g.ID),
			Title:      strings.TrimSpace(g.Name),
			Year:       parseYearPrefix(g.Released),
			CoverURL:   strings.TrimSpace(g.BackgroundImage),
			SiteURL:    rawgSiteURL(g.Slug, g.ID),
			Platforms:  plats,
		})
	}
	return items, nil
}

// SearchByCreator tìm danh sách Game trên RAWG theo tên Studio (Developer, nếu không thấy thì thử Publisher).
func (r *RAWGAdapter) SearchByCreator(ctx context.Context, category, creator string) ([]SearchItem, error) {
	if !r.SupportsCategory(category) {
		return nil, fmt.Errorf("RAWG không hỗ trợ mục %q", category)
	}
	if strings.TrimSpace(r.APIKey) == "" {
		return nil, ErrMissingRAWGKey
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return []SearchItem{}, nil
	}

	type rawgNamedEntity struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	pickEntityIDs := func(endpoint string) ([]string, error) {
		raw, err := r.doGET(ctx, endpoint, map[string]string{
			"search":    q,
			"page_size": "5",
		})
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Results []rawgNamedEntity `json:"results"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("không đọc được danh sách Studio từ RAWG: %w", err)
		}
		if len(parsed.Results) == 0 {
			return nil, nil
		}
		// Nếu có Studio khớp đúng tên (không phân biệt hoa/thường), ưu tiên chỉ lấy Studio đó cho gọn kết quả.
		qLow := strings.ToLower(q)
		for _, e := range parsed.Results {
			if strings.ToLower(strings.TrimSpace(e.Name)) == qLow {
				return []string{strconv.Itoa(e.ID)}, nil
			}
		}
		limit := 3
		if len(parsed.Results) < limit {
			limit = len(parsed.Results)
		}
		ids := make([]string, 0, limit)
		for _, e := range parsed.Results[:limit] {
			ids = append(ids, strconv.Itoa(e.ID))
		}
		return ids, nil
	}

	paramKey := "developers"
	ids, err := pickEntityIDs("/developers")
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		paramKey = "publishers"
		ids, err = pickEntityIDs("/publishers")
		if err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return []SearchItem{}, nil
	}

	raw, err := r.doGET(ctx, "/games", map[string]string{
		paramKey:    strings.Join(ids, ","),
		"page_size": "20",
		"ordering":  "-added",
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Results []rawgGameSummary `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được danh sách game theo Studio từ RAWG: %w", err)
	}

	items := make([]SearchItem, 0, len(parsed.Results))
	for _, g := range parsed.Results {
		items = append(items, SearchItem{
			Source:     "rawg",
			SourceType: "game",
			SourceID:   strconv.Itoa(g.ID),
			Title:      strings.TrimSpace(g.Name),
			Year:       parseYearPrefix(g.Released),
			CoverURL:   strings.TrimSpace(g.BackgroundImage),
			SiteURL:    rawgSiteURL(g.Slug, g.ID),
			Platforms:  extractRAWGPlatforms(g.Platforms),
		})
	}
	return items, nil
}

// GetRelatedWorks tải danh sách game cùng dòng (/game-series) trên RAWG.
func (r *RAWGAdapter) GetRelatedWorks(ctx context.Context, category, sourceID string) ([]RecommendedItem, error) {
	if !r.SupportsCategory(category) {
		return nil, fmt.Errorf("RAWG không hỗ trợ mục %q", category)
	}
	if strings.TrimSpace(r.APIKey) == "" {
		return nil, ErrMissingRAWGKey
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return nil, fmt.Errorf("ID RAWG không hợp lệ: %q", sourceID)
	}

	raw, err := r.doGET(ctx, fmt.Sprintf("/games/%d/game-series", idNum), map[string]string{
		"page_size": "24",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Results []rawgGameSummary `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được danh sách game cùng series từ RAWG: %w", err)
	}

	seen := map[int]bool{idNum: true}
	out := make([]RecommendedItem, 0, len(parsed.Results))
	for _, g := range parsed.Results {
		if g.ID <= 0 || seen[g.ID] {
			continue
		}
		seen[g.ID] = true
		out = append(out, RecommendedItem{
			Source:        "rawg",
			Category:      "game",
			SourceID:      strconv.Itoa(g.ID),
			Title:         strings.TrimSpace(g.Name),
			Year:          parseYearPrefix(g.Released),
			CoverURL:      strings.TrimSpace(g.BackgroundImage),
			SiteURL:       rawgSiteURL(g.Slug, g.ID),
			RelationCode:  "SERIES",
			RelationLabel: RelationLabelVi("SERIES"),
			Platforms:     extractRAWGPlatforms(g.Platforms),
		})
	}
	return out, nil
}

// SearchCreatorWorksNewest tải danh sách game cùng hãng phát triển trên RAWG, mới nhất trước (hỗ trợ phân trang).
func (r *RAWGAdapter) SearchCreatorWorksNewest(ctx context.Context, category, creator string, page int) (CreatorWorksPage, error) {
	if !r.SupportsCategory(category) {
		return CreatorWorksPage{}, fmt.Errorf("RAWG không hỗ trợ mục %q", category)
	}
	if strings.TrimSpace(r.APIKey) == "" {
		return CreatorWorksPage{}, ErrMissingRAWGKey
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return CreatorWorksPage{}, nil
	}
	if page < 1 {
		page = 1
	}

	type rawgNamedEntity struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	pickEntityIDs := func(endpoint string) ([]string, error) {
		raw, err := r.doGET(ctx, endpoint, map[string]string{
			"search":    q,
			"page_size": "5",
		})
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Results []rawgNamedEntity `json:"results"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("không đọc được danh sách hãng game từ RAWG: %w", err)
		}
		if len(parsed.Results) == 0 {
			return nil, nil
		}
		qLow := strings.ToLower(q)
		for _, e := range parsed.Results {
			if strings.ToLower(strings.TrimSpace(e.Name)) == qLow {
				return []string{strconv.Itoa(e.ID)}, nil
			}
		}
		return []string{strconv.Itoa(parsed.Results[0].ID)}, nil
	}

	paramKey := "developers"
	ids, err := pickEntityIDs("/developers")
	if err != nil {
		return CreatorWorksPage{}, err
	}
	if len(ids) == 0 {
		paramKey = "publishers"
		ids, err = pickEntityIDs("/publishers")
		if err != nil {
			return CreatorWorksPage{}, err
		}
	}
	if len(ids) == 0 {
		return CreatorWorksPage{}, nil
	}

	raw, err := r.doGET(ctx, "/games", map[string]string{
		paramKey:    strings.Join(ids, ","),
		"page_size": "24",
		"page":      strconv.Itoa(page),
		"ordering":  "-released",
	})
	if err != nil {
		return CreatorWorksPage{}, err
	}
	var parsed struct {
		Next    *string           `json:"next"`
		Results []rawgGameSummary `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return CreatorWorksPage{}, fmt.Errorf("không đọc được danh sách game theo hãng từ RAWG: %w", err)
	}

	items := make([]RecommendedItem, 0, len(parsed.Results))
	seen := map[int]bool{}
	for _, g := range parsed.Results {
		if g.ID <= 0 || seen[g.ID] {
			continue
		}
		seen[g.ID] = true
		items = append(items, RecommendedItem{
			Source:    "rawg",
			Category:  "game",
			SourceID:  strconv.Itoa(g.ID),
			Title:     strings.TrimSpace(g.Name),
			Year:      parseYearPrefix(g.Released),
			CoverURL:  strings.TrimSpace(g.BackgroundImage),
			SiteURL:   rawgSiteURL(g.Slug, g.ID),
			Platforms: extractRAWGPlatforms(g.Platforms),
		})
	}
	_, hasMore := nextRAWGPageNumber(parsed.Next, page, len(parsed.Results))
	return CreatorWorksPage{Items: items, HasMore: hasMore}, nil
}

func (r *RAWGAdapter) GetDetail(ctx context.Context, category, sourceID string) (WorkData, error) {
	if !r.SupportsCategory(category) {
		return WorkData{}, fmt.Errorf("RAWG không hỗ trợ mục %q", category)
	}
	if strings.TrimSpace(r.APIKey) == "" {
		return WorkData{}, ErrMissingRAWGKey
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return WorkData{}, fmt.Errorf("ID RAWG không hợp lệ: %q", sourceID)
	}

	raw, err := r.doGET(ctx, fmt.Sprintf("/games/%d", idNum), nil)
	if err != nil {
		return WorkData{}, err
	}

	var g rawgGameDetail
	if err := json.Unmarshal(raw, &g); err != nil {
		return WorkData{}, fmt.Errorf("không đọc được chi tiết game từ RAWG: %w", err)
	}
	if g.ID <= 0 {
		return WorkData{}, fmt.Errorf("dữ liệu game #%s từ RAWG không hợp lệ (thiếu ID)", sourceID)
	}

	title := strings.TrimSpace(g.Name)
	if title == "" {
		title = "Không rõ tên"
	}

	// Tên phụ: alternative_names, loại trùng tên chính.
	aliases := collectUniqueStrings(title, g.AlternativeNames)

	// Studio: lấy từ developers (không trộn publisher theo đúng lựa chọn của người dùng).
	devNames := make([]string, 0, len(g.Developers))
	for _, d := range g.Developers {
		devNames = append(devNames, d.Name)
	}
	creators := collectUniqueStrings("", devNames)

	// Thể loại & Tag: lấy genres + tags tiếng Anh (hoặc không ghi language), khử trùng không phân biệt hoa thường.
	rawTags := make([]string, 0, len(g.Genres)+len(g.Tags))
	for _, ge := range g.Genres {
		rawTags = append(rawTags, ge.Name)
	}
	for _, tg := range g.Tags {
		lang := strings.ToLower(strings.TrimSpace(tg.Language))
		if lang == "" || lang == "eng" {
			rawTags = append(rawTags, tg.Name)
		}
	}
	tags := collectUniqueStrings("", rawTags)

	// Hệ máy phát hành.
	platforms := extractRAWGPlatforms(g.Platforms)

	// Ưu tiên thử lấy bìa dọc 2:3 chuẩn Steam (600x900) nếu game có trên Steam và mạng truy cập được Steam CDN.
	coverURL := strings.TrimSpace(g.BackgroundImage)
	if hasSteamStore(g) {
		if steamCover := r.tryResolveSteamVerticalCover(ctx, idNum); steamCover != "" {
			coverURL = steamCover
		}
	}

	// Chỉ gọi /additions khi additions_count > 0 để tiết kiệm hạn mức 20.000 lượt/tháng.
	// Duyệt đủ các trang kế tiếp (next) nhưng chỉ truyền tham số page qua doGET, tuyệt đối không lưu hay log URL chứa key.
	parts := []SourcePart{}
	if g.AdditionsCount > 0 {
		parts = r.fetchAllAdditions(ctx, idNum)
	}

	// Chỉ gọi /game-series khi game_series_count > 0 để tiết kiệm hạn mức, lấy đủ mọi trang kế tiếp.
	relations := []SourceRelation{}
	if g.GameSeriesCount > 0 {
		relations = r.fetchAllGameSeries(ctx, idNum)
	}

	return WorkData{
		Source:      "rawg",
		SourceType:  "game",
		SourceID:    strconv.Itoa(g.ID),
		Title:       title,
		Year:        parseYearPrefix(g.Released),
		Description: strings.TrimSpace(g.DescriptionRaw),
		CoverURL:    coverURL,
		SiteURL:     rawgSiteURL(g.Slug, g.ID),
		Aliases:     aliases,
		Tags:        tags,
		Creators:    creators,
		Platforms:   platforms,
		Parts:       parts,
		Relations:   relations,
		RawJSON:     redactRAWGKey(string(raw), r.APIKey),
	}, nil
}

func (r *RAWGAdapter) fetchAllAdditions(ctx context.Context, gameID int) []SourcePart {
	path := fmt.Sprintf("/games/%d/additions", gameID)
	parts := []SourcePart{}
	seenIDs := map[int]bool{}

	for page := 1; page <= rawgMaxSubPages; {
		raw, err := r.doGET(ctx, path, map[string]string{
			"page":      strconv.Itoa(page),
			"page_size": strconv.Itoa(rawgSubPageSize),
		})
		if err != nil {
			break
		}
		var resp struct {
			Next    *string `json:"next"`
			Results []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &resp) != nil {
			break
		}
		for _, a := range resp.Results {
			if a.ID <= 0 || seenIDs[a.ID] {
				continue
			}
			if name := strings.TrimSpace(a.Name); name != "" {
				seenIDs[a.ID] = true
				parts = append(parts, SourcePart{
					SourcePartID: strconv.Itoa(a.ID),
					Label:        name,
				})
			}
		}
		nextPage, ok := nextRAWGPageNumber(resp.Next, page, len(resp.Results))
		if !ok {
			break
		}
		page = nextPage
	}
	return parts
}

func (r *RAWGAdapter) fetchAllGameSeries(ctx context.Context, gameID int) []SourceRelation {
	path := fmt.Sprintf("/games/%d/game-series", gameID)
	relations := []SourceRelation{}
	seenIDs := map[int]bool{gameID: true}

	for page := 1; page <= rawgMaxSubPages; {
		raw, err := r.doGET(ctx, path, map[string]string{
			"page":      strconv.Itoa(page),
			"page_size": strconv.Itoa(rawgSubPageSize),
		})
		if err != nil {
			break
		}
		var resp struct {
			Next    *string `json:"next"`
			Results []struct {
				ID int `json:"id"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &resp) != nil {
			break
		}
		for _, s := range resp.Results {
			if s.ID <= 0 || seenIDs[s.ID] {
				continue
			}
			seenIDs[s.ID] = true
			relations = append(relations, SourceRelation{
				Source:           "rawg",
				TargetSourceType: "game",
				TargetSourceID:   strconv.Itoa(s.ID),
				Relation:         "SERIES",
			})
		}
		nextPage, ok := nextRAWGPageNumber(resp.Next, page, len(resp.Results))
		if !ok {
			break
		}
		page = nextPage
	}
	return relations
}

// nextRAWGPageNumber đọc số trang kế tiếp từ trường next của RAWG mà không dùng trực tiếp URL đó
// (tránh rò rỉ hoặc tái phát tán URL có chứa ?key=...).
func nextRAWGPageNumber(nextRaw *string, currentPage, resultCount int) (int, bool) {
	if nextRaw == nil || resultCount == 0 {
		return 0, false
	}
	nextStr := strings.TrimSpace(*nextRaw)
	if nextStr == "" {
		return 0, false
	}
	if u, err := url.Parse(nextStr); err == nil {
		if p := strings.TrimSpace(u.Query().Get("page")); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				if n <= currentPage {
					return 0, false
				}
				return n, true
			}
		}
	}
	return currentPage + 1, true
}

// redactRAWGKey che toàn bộ API key (kể cả dạng URL-encoded) và tham số query ?key=/&key=
// để đảm bảo không bao giờ lưu hoặc ghi log API key.
func redactRAWGKey(text, key string) string {
	if text == "" {
		return ""
	}
	out := reRAWGQueryKey.ReplaceAllString(text, "${1}[REDACTED]")
	k := strings.TrimSpace(key)
	if k != "" {
		out = strings.ReplaceAll(out, k, "[REDACTED]")
		if enc := url.QueryEscape(k); enc != "" && enc != k {
			out = strings.ReplaceAll(out, enc, "[REDACTED]")
		}
	}
	return out
}

func (r *RAWGAdapter) doGET(ctx context.Context, path string, params map[string]string) ([]byte, error) {
	key := strings.TrimSpace(r.APIKey)
	if key == "" {
		return nil, ErrMissingRAWGKey
	}

	base := strings.TrimRight(r.BaseURL, "/")
	if base == "" {
		base = defaultRAWGBaseURL
	}
	u, err := url.Parse(base + path)
	if err != nil {
		return nil, fmt.Errorf("đường dẫn RAWG không hợp lệ")
	}
	q := u.Query()
	q.Set("key", key)
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()

	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("không tạo được yêu cầu tới RAWG")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MediaVault/0.1 (Personal Desktop App)")

	resp, err := client.Do(req)
	if err != nil {
		// Giữ nguyên ngữ nghĩa context.Canceled / context.DeadlineExceeded nhưng tuyệt đối không để lọt URL chứa ?key=...
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("kết nối tới RAWG bị hủy hoặc quá thời gian: %w", ctxErr)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("kết nối tới RAWG bị hủy: %w", context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("kết nối tới RAWG quá thời gian: %w", context.DeadlineExceeded)
		}
		return nil, fmt.Errorf("không kết nối được tới RAWG (hãy kiểm tra kết nối mạng)")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRAWGBodyBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("đọc phản hồi từ RAWG bị hủy hoặc quá thời gian: %w", ctxErr)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("đọc phản hồi từ RAWG bị hủy: %w", context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("đọc phản hồi từ RAWG quá thời gian: %w", context.DeadlineExceeded)
		}
		return nil, fmt.Errorf("lỗi đọc phản hồi từ RAWG")
	}
	if len(body) > maxRAWGBodyBytes {
		return nil, fmt.Errorf("phản hồi từ RAWG vượt quá giới hạn kích thước an toàn")
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("RAWG API key không hợp lệ hoặc đã bị từ chối (HTTP %d) — hãy kiểm tra lại trong Cài đặt", resp.StatusCode)
	case http.StatusNotFound:
		return nil, fmt.Errorf("không tìm thấy game này trên RAWG (HTTP 404)")
	case http.StatusTooManyRequests:
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		wait := parseRetryAfter(retryAfter, time.Now())
		if retryAfter != "" {
			return nil, &RateLimitError{
				RetryAfter: wait,
				Message:    fmt.Sprintf("RAWG đang giới hạn lượt gọi (HTTP 429), vui lòng thử lại sau %d giây", retryAfterDisplaySeconds(wait)),
			}
		}
		return nil, &RateLimitError{
			RetryAfter: wait,
			Message:    "RAWG đang giới hạn lượt gọi (HTTP 429), vui lòng thử lại sau",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("RAWG trả về lỗi HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func extractRAWGPlatforms(entries []rawgPlatformEntry) []string {
	names := make([]string, 0, len(entries))
	for _, p := range entries {
		names = append(names, p.Platform.Name)
	}
	return collectUniqueStrings("", names)
}

func parseYearPrefix(released string) *int {
	s := strings.TrimSpace(released)
	if len(s) < 4 {
		return nil
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1900 || y > 2100 {
		return nil
	}
	return &y
}

func rawgSiteURL(slug string, id int) string {
	s := strings.TrimSpace(slug)
	if s != "" {
		return "https://rawg.io/games/" + url.PathEscape(s)
	}
	if id > 0 {
		return fmt.Sprintf("https://rawg.io/games/%d", id)
	}
	return "https://rawg.io"
}

func hasSteamStore(g rawgGameDetail) bool {
	for _, s := range g.Stores {
		if s.Store.ID == 1 || strings.EqualFold(s.Store.Slug, "steam") {
			return true
		}
	}
	return false
}

// tryResolveSteamVerticalCover tìm Steam AppID từ /games/{id}/stores rồi kiểm tra nhanh ảnh bìa dọc 600x900.
// Dùng timeout ngắn (3 giây) để nếu mạng chặn Steam CDN sẽ rơi ngay về ảnh ngang RAWG không bị chờ lâu.
func (r *RAWGAdapter) tryResolveSteamVerticalCover(ctx context.Context, gameID int) string {
	raw, err := r.doGET(ctx, fmt.Sprintf("/games/%d/stores", gameID), nil)
	if err != nil {
		return ""
	}
	var resp struct {
		Results []struct {
			StoreID int    `json:"store_id"`
			URL     string `json:"url"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}

	appID := ""
	for _, item := range resp.Results {
		if m := reSteamAppID.FindStringSubmatch(item.URL); len(m) == 2 {
			appID = m[1]
			break
		}
	}
	if appID == "" {
		return ""
	}

	cdnBase := strings.TrimRight(r.SteamCDNBase, "/")
	if cdnBase == "" {
		cdnBase = defaultSteamCDNBase
	}
	candidates := []string{
		fmt.Sprintf("%s/store_item_assets/steam/apps/%s/library_600x900_2x.jpg", cdnBase, appID),
		fmt.Sprintf("%s/store_item_assets/steam/apps/%s/library_600x900.jpg", cdnBase, appID),
	}

	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}

	for _, candidate := range candidates {
		probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, candidate, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			// Nếu lỗi kết nối/DNS (vd ISP chặn steamstatic.com) thì dừng thử ngay.
			return ""
		}
		statusCode := resp.StatusCode
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		_ = resp.Body.Close()
		cancel()
		if statusCode == http.StatusOK && strings.HasPrefix(ct, "image/") {
			return candidate
		}
	}
	return ""
}
