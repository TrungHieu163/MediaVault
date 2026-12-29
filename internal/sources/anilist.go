package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAniListEndpoint = "https://graphql.anilist.co"
	maxAniListBodyBytes    = 4 * 1024 * 1024
)

// RateLimitError biểu diễn lỗi giới hạn lượt gọi (HTTP 429) kèm thời gian cần chờ nếu có.
type RateLimitError struct {
	RetryAfter time.Duration
	Message    string
}

func (e *RateLimitError) Error() string {
	return e.Message
}

// AniListAdapter gọi AniList GraphQL API công khai cho Anime, Manga và Light Novel.
type AniListAdapter struct {
	Endpoint string
	Client   *http.Client

	rlMu          sync.Mutex
	rateRemaining int
	hasRateHeader bool
}

func NewAniListAdapter() *AniListAdapter {
	return &AniListAdapter{
		Endpoint:      defaultAniListEndpoint,
		rateRemaining: -1,
		Client: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

// LastRateLimitRemaining trả về X-RateLimit-Remaining gần nhất từ AniList (-1 nếu chưa có).
func (a *AniListAdapter) LastRateLimitRemaining() int {
	a.rlMu.Lock()
	defer a.rlMu.Unlock()
	if !a.hasRateHeader {
		return -1
	}
	return a.rateRemaining
}

func (a *AniListAdapter) Name() string {
	return "anilist"
}

func (a *AniListAdapter) SupportsCategory(category string) bool {
	return category == "anime" || category == "manga" || category == "novel"
}

const aniListSearchQuery = `
query ($q: String, $type: MediaType, $format: MediaFormat, $formatNot: MediaFormat) {
  Page(perPage: 20) {
    media(search: $q, type: $type, format: $format, format_not: $formatNot) {
      id
      type
      format
      status
      siteUrl
      title { romaji english native }
      startDate { year }
      episodes
      chapters
      volumes
      coverImage { extraLarge large }
    }
  }
}
`

const aniListDetailQuery = `
query ($id: Int, $type: MediaType) {
  Media(id: $id, type: $type) {
    id
    type
    format
    status
    source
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
    studios(isMain: true) {
      nodes { name }
    }
    staff(perPage: 15) {
      edges {
        role
        node { name { full } }
      }
    }
    relations {
      edges {
        relationType
        node {
          id
          type
          format
          source
          startDate { year month day }
        }
      }
    }
  }
}
`

type aniListMedia struct {
	ID      int    `json:"id"`
	Type    string `json:"type"`
	Format  string `json:"format"`
	Status  string `json:"status"`
	Source  string `json:"source"`
	SiteURL string `json:"siteUrl"`
	Title   struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	Synonyms  []string `json:"synonyms"`
	StartDate aniListFuzzyDate `json:"startDate"`
	Episodes    *int   `json:"episodes"`
	Chapters    *int   `json:"chapters"`
	Volumes     *int   `json:"volumes"`
	Description string `json:"description"`
	CoverImage  struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	Genres  []string `json:"genres"`
	Tags    []struct {
		Name string `json:"name"`
	} `json:"tags"`
	Studios struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"studios"`
	Staff struct {
		Edges []struct {
			Role string `json:"role"`
			Node struct {
				Name struct {
					Full string `json:"full"`
				} `json:"name"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"staff"`
	Relations struct {
		Edges []struct {
			RelationType string `json:"relationType"`
			Node         struct {
				ID        int              `json:"id"`
				Type      string           `json:"type"`
				Format    string           `json:"format"`
				Source    string           `json:"source"`
				StartDate aniListFuzzyDate `json:"startDate"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"relations"`
}

func (a *AniListAdapter) Search(ctx context.Context, category, query string) ([]SearchItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchItem{}, nil
	}
	vars, err := aniListSearchVariables(category, q)
	if err != nil {
		return nil, err
	}

	rawData, err := a.doGraphQL(ctx, aniListSearchQuery, vars)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Page struct {
			Media []aniListMedia `json:"media"`
		} `json:"Page"`
	}
	if err := json.Unmarshal(rawData, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được kết quả tìm kiếm từ AniList: %w", err)
	}

	items := make([]SearchItem, 0, len(parsed.Page.Media))
	for _, m := range parsed.Page.Media {
		items = append(items, aniListMediaToSearchItem(category, m))
	}
	return items, nil
}

func aniListMediaToSearchItem(category string, m aniListMedia) SearchItem {
	title := pickAniListTitle(m.Title.Romaji, m.Title.English, m.Title.Native)
	total, unit := pickAniListProgress(category, m.Episodes, m.Volumes, m.Chapters)
	cover := strings.TrimSpace(m.CoverImage.ExtraLarge)
	if cover == "" {
		cover = strings.TrimSpace(m.CoverImage.Large)
	}
	return SearchItem{
		Source:      "anilist",
		SourceType:  category,
		SourceID:    strconv.Itoa(m.ID),
		Title:       title,
		NativeTitle: strings.TrimSpace(m.Title.Native),
		Year:        m.StartDate.Year,
		CoverURL:    cover,
		SiteURL:     strings.TrimSpace(m.SiteURL),
		Total:         total,
		Unit:          unit,
		Format:        m.Format,
		ReleaseStatus: mapAniListStatus(m.Status),
	}
}

const aniListStudioSearchQuery = `
query ($q: String) {
  Page(perPage: 5) {
    studios(search: $q) {
      id
      name
      media(perPage: 20, sort: POPULARITY_DESC) {
        nodes {
          id
          type
          format
          status
          siteUrl
          title { romaji english native }
          startDate { year }
          episodes
          chapters
          volumes
          coverImage { extraLarge large }
        }
      }
    }
  }
}
`

const aniListStaffSearchQuery = `
query ($q: String) {
  Page(perPage: 5) {
    staff(search: $q) {
      id
      name { full native alternative }
      staffMedia(type: MANGA, perPage: 25, sort: POPULARITY_DESC) {
        nodes {
          id
          type
          format
          status
          siteUrl
          title { romaji english native }
          startDate { year }
          episodes
          chapters
          volumes
          coverImage { extraLarge large }
        }
      }
    }
  }
}
`

func matchAniListStaffName(q, full, native string, alternative []string) bool {
	if MatchCreatorName(q, full) || MatchCreatorName(q, native) {
		return true
	}
	for _, alt := range alternative {
		if MatchCreatorName(q, alt) {
			return true
		}
	}
	return false
}

// SearchByCreator tìm tác phẩm trên AniList theo tên Studio (Anime) hoặc tên Tác giả (Manga / Novel).
// Ưu tiên khớp đúng tên Studio/Tác giả trước (hỗ trợ đảo họ-tên); chỉ mở rộng gộp tối đa 3 kết quả gần nhất khi không ai khớp đúng.
func (a *AniListAdapter) SearchByCreator(ctx context.Context, category, creator string) ([]SearchItem, error) {
	if !a.SupportsCategory(category) {
		return nil, fmt.Errorf("AniList không hỗ trợ mục %q", category)
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return []SearchItem{}, nil
	}

	seen := map[int]bool{}
	items := make([]SearchItem, 0, 20)

	if category == "anime" {
		rawData, err := a.doGraphQL(ctx, aniListStudioSearchQuery, map[string]any{"q": q})
		if err != nil {
			return nil, err
		}
		type studioEntry struct {
			Name  string `json:"name"`
			Media struct {
				Nodes []aniListMedia `json:"nodes"`
			} `json:"media"`
		}
		var parsed struct {
			Page struct {
				Studios []studioEntry `json:"studios"`
			} `json:"Page"`
		}
		if err := json.Unmarshal(rawData, &parsed); err != nil {
			return nil, fmt.Errorf("không đọc được kết quả tìm Studio từ AniList: %w", err)
		}

		chosen := make([]studioEntry, 0, len(parsed.Page.Studios))
		for _, st := range parsed.Page.Studios {
			if MatchCreatorName(q, st.Name) {
				chosen = append(chosen, st)
			}
		}
		if len(chosen) == 0 {
			limit := len(parsed.Page.Studios)
			if limit > 3 {
				limit = 3
			}
			chosen = parsed.Page.Studios[:limit]
		}

		for _, st := range chosen {
			for _, m := range st.Media.Nodes {
				if m.Type != "ANIME" || seen[m.ID] {
					continue
				}
				seen[m.ID] = true
				items = append(items, aniListMediaToSearchItem(category, m))
				if len(items) >= 20 {
					return items, nil
				}
			}
		}
		return items, nil
	}

	// Manga hoặc Novel -> tìm theo tác giả (Staff)
	rawData, err := a.doGraphQL(ctx, aniListStaffSearchQuery, map[string]any{"q": q})
	if err != nil {
		return nil, err
	}
	type staffEntry struct {
		Name struct {
			Full        string   `json:"full"`
			Native      string   `json:"native"`
			Alternative []string `json:"alternative"`
		} `json:"name"`
		StaffMedia struct {
			Nodes []aniListMedia `json:"nodes"`
		} `json:"staffMedia"`
	}
	var parsed struct {
		Page struct {
			Staff []staffEntry `json:"staff"`
		} `json:"Page"`
	}
	if err := json.Unmarshal(rawData, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được kết quả tìm tác giả từ AniList: %w", err)
	}

	chosen := make([]staffEntry, 0, len(parsed.Page.Staff))
	for _, st := range parsed.Page.Staff {
		if matchAniListStaffName(q, st.Name.Full, st.Name.Native, st.Name.Alternative) {
			chosen = append(chosen, st)
		}
	}
	if len(chosen) == 0 {
		limit := len(parsed.Page.Staff)
		if limit > 3 {
			limit = 3
		}
		chosen = parsed.Page.Staff[:limit]
	}

	for _, st := range chosen {
		for _, m := range st.StaffMedia.Nodes {
			if m.Type != "MANGA" || seen[m.ID] {
				continue
			}
			if category == "novel" && m.Format != "NOVEL" {
				continue
			}
			if category == "manga" && m.Format == "NOVEL" {
				continue
			}
			seen[m.ID] = true
			items = append(items, aniListMediaToSearchItem(category, m))
			if len(items) >= 20 {
				return items, nil
			}
		}
	}
	return items, nil
}

func (a *AniListAdapter) GetDetail(ctx context.Context, category, sourceID string) (WorkData, error) {
	if !a.SupportsCategory(category) {
		return WorkData{}, fmt.Errorf("AniList không hỗ trợ mục %q", category)
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return WorkData{}, fmt.Errorf("ID AniList không hợp lệ: %q", sourceID)
	}

	mediaType := "MANGA"
	if category == "anime" {
		mediaType = "ANIME"
	}

	rawData, err := a.doGraphQL(ctx, aniListDetailQuery, map[string]any{
		"id":   idNum,
		"type": mediaType,
	})
	if err != nil {
		return WorkData{}, err
	}

	var parsed struct {
		Media json.RawMessage `json:"Media"`
	}
	if err := json.Unmarshal(rawData, &parsed); err != nil || len(parsed.Media) == 0 || string(parsed.Media) == "null" {
		return WorkData{}, fmt.Errorf("không tìm thấy tác phẩm #%s trên AniList", sourceID)
	}

	var m aniListMedia
	if err := json.Unmarshal(parsed.Media, &m); err != nil {
		return WorkData{}, fmt.Errorf("không đọc được chi tiết tác phẩm từ AniList: %w", err)
	}
	if m.ID <= 0 {
		return WorkData{}, fmt.Errorf("dữ liệu tác phẩm #%s từ AniList không hợp lệ (thiếu ID)", sourceID)
	}

	title := pickAniListTitle(m.Title.Romaji, m.Title.English, m.Title.Native)
	total, unit := pickAniListDetailTotal(category, m.Episodes, m.Volumes)
	cover := strings.TrimSpace(m.CoverImage.ExtraLarge)
	if cover == "" {
		cover = strings.TrimSpace(m.CoverImage.Large)
	}

	// Tên phụ: các tên còn lại (English, Native, Romaji) + synonyms, bỏ trùng và bỏ tên chính.
	aliases := collectUniqueStrings(title, append([]string{m.Title.Romaji, m.Title.English, m.Title.Native}, m.Synonyms...))

	// Thể loại + Tag chính thức (không lọc spoiler theo đặc tả), khử trùng không phân biệt hoa thường.
	rawTags := append([]string{}, m.Genres...)
	for _, t := range m.Tags {
		rawTags = append(rawTags, t.Name)
	}
	tags := collectUniqueStrings("", rawTags)

	// Studio (Anime) hoặc Tác giả (Manga/Novel).
	creators := extractAniListCreators(category, m)

	// Liên kết Series / Franchise.
	relations := extractAniListRelations(m)

	var chapters *int
	if (category == "manga" || category == "novel") && m.Chapters != nil && *m.Chapters > 0 {
		ch := *m.Chapters
		chapters = &ch
	}

	return WorkData{
		Source:      "anilist",
		SourceType:  category,
		SourceID:    strconv.Itoa(m.ID),
		Title:       title,
		Year:        m.StartDate.Year,
		Description: StripHTML(m.Description),
		CoverURL:    cover,
		SiteURL:     strings.TrimSpace(m.SiteURL),
		Total:         total,
		Chapters:      chapters,
		Unit:          unit,
		ReleaseStatus: mapAniListStatus(m.Status),
		Aliases:       aliases,
		Tags:        tags,
		Creators:    creators,
		Relations:   relations,
		RawJSON:     string(parsed.Media),
	}, nil
}

func (a *AniListAdapter) doGraphQL(ctx context.Context, query string, variables map[string]any) (json.RawMessage, error) {
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = defaultAniListEndpoint
	}
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	payload, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MediaVault/0.1 (Personal Desktop App)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("không kết nối được tới AniList (hãy kiểm tra kết nối mạng): %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAniListBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("lỗi đọc phản hồi từ AniList: %w", err)
	}
	if len(body) > maxAniListBodyBytes {
		return nil, fmt.Errorf("phản hồi từ AniList vượt quá giới hạn kích thước an toàn")
	}

	if remStr := strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")); remStr != "" {
		if rem, convErr := strconv.Atoi(remStr); convErr == nil {
			a.rlMu.Lock()
			a.rateRemaining = rem
			a.hasRateHeader = true
			a.rlMu.Unlock()
		}
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		wait := parseRetryAfter(retryAfter, time.Now())
		if retryAfter != "" {
			return nil, &RateLimitError{
				RetryAfter: wait,
				Message:    fmt.Sprintf("AniList đang giới hạn lượt gọi (HTTP 429), vui lòng thử lại sau %d giây", retryAfterDisplaySeconds(wait)),
			}
		}
		return nil, &RateLimitError{
			RetryAfter: wait,
			Message:    "AniList đang giới hạn lượt gọi (HTTP 429), vui lòng chờ một lát rồi thử lại",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AniList trả về lỗi HTTP %d", resp.StatusCode)
	}

	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("phản hồi AniList không hợp lệ: %w", err)
	}
	if len(envelope.Errors) > 0 {
		return nil, fmt.Errorf("AniList báo lỗi: %s", envelope.Errors[0].Message)
	}
	return envelope.Data, nil
}

func aniListSearchVariables(category, query string) (map[string]any, error) {
	switch category {
	case "anime":
		return map[string]any{"q": query, "type": "ANIME"}, nil
	case "novel":
		return map[string]any{"q": query, "type": "MANGA", "format": "NOVEL"}, nil
	case "manga":
		return map[string]any{"q": query, "type": "MANGA", "formatNot": "NOVEL"}, nil
	default:
		return nil, fmt.Errorf("AniList không hỗ trợ mục %q", category)
	}
}

func pickAniListTitle(romaji, english, native string) string {
	for _, s := range []string{romaji, english, native} {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return "Không rõ tên"
}

func pickAniListProgress(category string, episodes, volumes, chapters *int) (*int, string) {
	if category == "anime" {
		if episodes != nil && *episodes > 0 {
			v := *episodes
			return &v, "episode"
		}
		return nil, "episode"
	}
	if volumes != nil && *volumes > 0 {
		v := *volumes
		return &v, "volume"
	}
	if chapters != nil && *chapters > 0 {
		v := *chapters
		return &v, "chapter"
	}
	return nil, ""
}

// pickAniListDetailTotal chỉ gán Total cho tổng số tập (Anime) hoặc tổng số Vol (Manga/Novel).
// Tổng số chương của Manga/Novel được lưu riêng ở trường Chapters để không bị trùng/lệch với Total.
func pickAniListDetailTotal(category string, episodes, volumes *int) (*int, string) {
	if category == "anime" {
		if episodes != nil && *episodes > 0 {
			v := *episodes
			return &v, "episode"
		}
		return nil, "episode"
	}
	if volumes != nil && *volumes > 0 {
		v := *volumes
		return &v, "volume"
	}
	return nil, ""
}

func extractAniListCreators(category string, m aniListMedia) []string {
	if category == "anime" {
		names := make([]string, 0, len(m.Studios.Nodes))
		for _, s := range m.Studios.Nodes {
			names = append(names, s.Name)
		}
		return collectUniqueStrings("", names)
	}

	// Với Manga / Novel: lấy tác giả chính từ staff (Story, Story & Art, Original Creator).
	var names []string
	for _, edge := range m.Staff.Edges {
		role := strings.ToLower(strings.TrimSpace(edge.Role))
		if strings.HasPrefix(role, "story") || strings.Contains(role, "original creator") || strings.Contains(role, "original story") {
			names = append(names, edge.Node.Name.Full)
		}
	}
	return collectUniqueStrings("", names)
}

var keptAniListRelations = map[string]bool{
	"SOURCE":     true,
	"ADAPTATION": true,
	"PARENT":     true,
	"PREQUEL":    true,
	"SEQUEL":     true,
	"SIDE_STORY": true,
	"SPIN_OFF":   true,
}

func extractAniListRelations(m aniListMedia) []SourceRelation {
	out := []SourceRelation{}
	seen := map[string]bool{}
	adaptCandidates := []aniListAdaptationCandidate{}
	for idx, edge := range m.Relations.Edges {
		if strings.ToUpper(strings.TrimSpace(edge.RelationType)) != "ADAPTATION" || edge.Node.ID <= 0 {
			continue
		}
		targetType := mapAniListNodeCategory(edge.Node.Type, edge.Node.Format)
		if targetType == "" {
			continue
		}
		adaptCandidates = append(adaptCandidates, aniListAdaptationCandidate{
			index:          idx,
			targetCategory: targetType,
			targetSource:   edge.Node.Source,
			startDate:      edge.Node.StartDate,
		})
	}
	resolvedAdapt := resolveAniListAdaptationRoles(m.Source, adaptCandidates)

	for idx, edge := range m.Relations.Edges {
		if !keptAniListRelations[edge.RelationType] {
			continue
		}
		if edge.Node.ID <= 0 {
			continue
		}
		targetType := mapAniListNodeCategory(edge.Node.Type, edge.Node.Format)
		if targetType == "" {
			continue
		}
		targetID := strconv.Itoa(edge.Node.ID)
		key := targetType + ":" + targetID
		if seen[key] {
			continue
		}
		seen[key] = true
		rel := edge.RelationType
		if override, ok := resolvedAdapt[idx]; ok {
			rel = override
		}
		out = append(out, SourceRelation{
			Source:           "anilist",
			TargetSourceType: targetType,
			TargetSourceID:   targetID,
			Relation:         rel,
		})
	}
	return out
}

func mapAniListNodeCategory(mediaType, format string) string {
	switch strings.ToUpper(mediaType) {
	case "ANIME":
		return "anime"
	case "MANGA":
		if strings.ToUpper(format) == "NOVEL" {
			return "novel"
		}
		return "manga"
	default:
		return ""
	}
}

func mapAniListStatus(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "RELEASING":
		return "releasing"
	case "FINISHED":
		return "finished"
	case "NOT_YET_RELEASED":
		return "upcoming"
	case "HIATUS":
		return "hiatus"
	case "CANCELLED":
		return "cancelled"
	default:
		return ""
	}
}

type aniListFuzzyDate struct {
	Year  *int `json:"year"`
	Month *int `json:"month"`
	Day   *int `json:"day"`
}

type aniListAdaptationCandidate struct {
	index          int
	targetCategory string
	targetSource   string
	startDate      aniListFuzzyDate
}

func aniListSourceToCategory(src string) string {
	switch strings.ToUpper(strings.TrimSpace(src)) {
	case "LIGHT_NOVEL", "NOVEL", "WEB_NOVEL":
		return "novel"
	case "MANGA":
		return "manga"
	case "ANIME":
		return "anime"
	default:
		return ""
	}
}

func isAniListOriginTargetSource(targetCategory, targetSource string) bool {
	s := strings.ToUpper(strings.TrimSpace(targetSource))
	if s == "ORIGINAL" {
		return true
	}
	// Light Novel trên AniList đôi khi ghi source là WEB_NOVEL hoặc NOVEL.
	if targetCategory == "novel" && (s == "WEB_NOVEL" || s == "NOVEL") {
		return true
	}
	return false
}

// cmpAniListFuzzyDate so sánh 2 ngày phát hành của AniList.
// Trả về -1 nếu a chắc chắn sớm hơn b, +1 nếu a chắc chắn muộn hơn b, 0 nếu bằng nhau hoặc thiếu dữ liệu để phân định.
func cmpAniListFuzzyDate(a, b aniListFuzzyDate) int {
	if a.Year == nil || b.Year == nil || *a.Year <= 0 || *b.Year <= 0 {
		return 0
	}
	if *a.Year != *b.Year {
		if *a.Year < *b.Year {
			return -1
		}
		return 1
	}
	if a.Month == nil || b.Month == nil || *a.Month <= 0 || *b.Month <= 0 {
		return 0
	}
	if *a.Month != *b.Month {
		if *a.Month < *b.Month {
			return -1
		}
		return 1
	}
	if a.Day == nil || b.Day == nil || *a.Day <= 0 || *b.Day <= 0 {
		return 0
	}
	if *a.Day != *b.Day {
		if *a.Day < *b.Day {
			return -1
		}
		return 1
	}
	return 0
}

// resolveAniListAdaptationRoles xác định cạnh ADAPTATION nào thực sự là "Nguyên tác" (SOURCE):
// - Chỉ ghi SOURCE khi source của CẢ HAI bên cho phép xác định chắc chắn.
// - Ưu tiên source trước (vd Anime ORIGINAL -> mọi ADAPTATION đều là Chuyển thể, bất kể ngày phát hành).
// - Nếu nhiều tác phẩm cùng khớp loại nguyên tác thì chỉ bộ phát hành sớm nhất (duy nhất) là Nguyên tác.
// - Thiếu dữ liệu hoặc mâu thuẫn thì giữ nguyên ADAPTATION ("Chuyển thể").
func resolveAniListAdaptationRoles(curSource string, candidates []aniListAdaptationCandidate) map[int]string {
	out := map[int]string{}
	curSrc := strings.ToUpper(strings.TrimSpace(curSource))
	if curSrc == "" || curSrc == "ORIGINAL" {
		return out
	}
	wantCat := aniListSourceToCategory(curSrc)
	if wantCat == "" {
		return out
	}

	matched := make([]aniListAdaptationCandidate, 0, len(candidates))
	for _, c := range candidates {
		if c.targetCategory != wantCat {
			continue
		}
		if strings.TrimSpace(c.targetSource) == "" {
			continue
		}
		if !isAniListOriginTargetSource(c.targetCategory, c.targetSource) {
			continue
		}
		matched = append(matched, c)
	}

	if len(matched) == 0 {
		return out
	}
	if len(matched) == 1 {
		out[matched[0].index] = "SOURCE"
		return out
	}

	// Nhiều tác phẩm cùng khớp loại nguyên tác: dùng ngày phát hành để phân xử.
	// Nếu có bộ thiếu năm phát hành thì không đủ dữ liệu khẳng định bộ nào sớm nhất -> giữ Chuyển thể.
	for _, c := range matched {
		if c.startDate.Year == nil || *c.startDate.Year <= 0 {
			return out
		}
	}
	best := matched[0]
	for _, c := range matched[1:] {
		if cmpAniListFuzzyDate(c.startDate, best.startDate) < 0 {
			best = c
		}
	}
	// Xác nhận best thực sự sớm hơn hẳn mọi bộ còn lại (không trùng ngày hoặc thiếu tháng/ngày khi cùng năm).
	for _, c := range matched {
		if c.index == best.index {
			continue
		}
		if cmpAniListFuzzyDate(best.startDate, c.startDate) >= 0 {
			return out
		}
	}
	out[best.index] = "SOURCE"
	return out
}

const aniListRelatedQuery = `
query ($id: Int, $type: MediaType) {
  Media(id: $id, type: $type) {
    id
    source
    relations {
      edges {
        relationType
        node {
          id
          type
          format
          status
          source
          siteUrl
          title { romaji english native }
          startDate { year month day }
          coverImage { large medium }
        }
      }
    }
  }
}
`

const aniListStudioNewestQuery = `
query ($q: String, $page: Int) {
  Page(perPage: 5) {
    studios(search: $q) {
      id
      name
      media(page: $page, perPage: 25, sort: START_DATE_DESC) {
        pageInfo { hasNextPage }
        nodes {
          id
          type
          format
          status
          siteUrl
          title { romaji english native }
          startDate { year }
          coverImage { large medium }
        }
      }
    }
  }
}
`

const aniListStaffNewestQuery = `
query ($q: String, $page: Int) {
  Page(perPage: 5) {
    staff(search: $q) {
      id
      name { full native alternative }
      staffMedia(type: MANGA, page: $page, perPage: 25, sort: START_DATE_DESC) {
        pageInfo { hasNextPage }
        nodes {
          id
          type
          format
          status
          siteUrl
          title { romaji english native }
          startDate { year }
          coverImage { large medium }
        }
      }
    }
  }
}
`

type aniListRecNode struct {
	ID      int    `json:"id"`
	Type    string `json:"type"`
	Format  string `json:"format"`
	Status  string `json:"status"`
	Source  string `json:"source"`
	SiteURL string `json:"siteUrl"`
	Title   struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	StartDate aniListFuzzyDate `json:"startDate"`
	CoverImage struct {
		Large  string `json:"large"`
		Medium string `json:"medium"`
	} `json:"coverImage"`
}

func aniListNodeToRecommended(n aniListRecNode, relCode string) (RecommendedItem, bool) {
	if n.ID <= 0 {
		return RecommendedItem{}, false
	}
	cat := mapAniListNodeCategory(n.Type, n.Format)
	if cat == "" {
		return RecommendedItem{}, false
	}
	cover := strings.TrimSpace(n.CoverImage.Large)
	if cover == "" {
		cover = strings.TrimSpace(n.CoverImage.Medium)
	}
	return RecommendedItem{
		Source:        "anilist",
		Category:      cat,
		SourceID:      strconv.Itoa(n.ID),
		Title:         pickAniListTitle(n.Title.Romaji, n.Title.English, n.Title.Native),
		Year:          n.StartDate.Year,
		CoverURL:      cover,
		SiteURL:       strings.TrimSpace(n.SiteURL),
		ReleaseStatus: mapAniListStatus(n.Status),
		RelationCode:  relCode,
		RelationLabel: RelationLabelVi(relCode),
	}, true
}

// GetRelatedWorks tải danh sách tác phẩm liên quan từ AniList, bỏ qua CHARACTER và OTHER.
func (a *AniListAdapter) GetRelatedWorks(ctx context.Context, category, sourceID string) ([]RecommendedItem, error) {
	if !a.SupportsCategory(category) {
		return nil, fmt.Errorf("AniList không hỗ trợ mục %q", category)
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return nil, fmt.Errorf("ID AniList không hợp lệ: %q", sourceID)
	}
	mediaType := "MANGA"
	if category == "anime" {
		mediaType = "ANIME"
	}

	rawData, err := a.doGraphQL(ctx, aniListRelatedQuery, map[string]any{
		"id":   idNum,
		"type": mediaType,
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Media *struct {
			ID        int    `json:"id"`
			Source    string `json:"source"`
			Relations struct {
				Edges []struct {
					RelationType string         `json:"relationType"`
					Node         aniListRecNode `json:"node"`
				} `json:"edges"`
			} `json:"relations"`
		} `json:"Media"`
	}
	if err := json.Unmarshal(rawData, &parsed); err != nil || parsed.Media == nil {
		return []RecommendedItem{}, nil
	}

	adaptCandidates := []aniListAdaptationCandidate{}
	for idx, edge := range parsed.Media.Relations.Edges {
		if strings.ToUpper(strings.TrimSpace(edge.RelationType)) != "ADAPTATION" || edge.Node.ID <= 0 {
			continue
		}
		targetCat := mapAniListNodeCategory(edge.Node.Type, edge.Node.Format)
		if targetCat == "" {
			continue
		}
		adaptCandidates = append(adaptCandidates, aniListAdaptationCandidate{
			index:          idx,
			targetCategory: targetCat,
			targetSource:   edge.Node.Source,
			startDate:      edge.Node.StartDate,
		})
	}
	resolvedAdapt := resolveAniListAdaptationRoles(parsed.Media.Source, adaptCandidates)

	seen := map[string]bool{}
	out := make([]RecommendedItem, 0, len(parsed.Media.Relations.Edges))
	for idx, edge := range parsed.Media.Relations.Edges {
		rt := strings.ToUpper(strings.TrimSpace(edge.RelationType))
		if rt == "CHARACTER" || rt == "OTHER" || rt == "" {
			continue
		}
		resolvedRT := rt
		if override, ok := resolvedAdapt[idx]; ok {
			resolvedRT = override
		}
		item, ok := aniListNodeToRecommended(edge.Node, resolvedRT)
		if !ok {
			continue
		}
		key := item.Category + ":" + item.SourceID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out, nil
}

// SearchCreatorWorksNewest tải tác phẩm cùng Studio (Anime) hoặc Tác giả (Manga/Novel) trên AniList, mới nhất trước.
func (a *AniListAdapter) SearchCreatorWorksNewest(ctx context.Context, category, creator string, page int) (CreatorWorksPage, error) {
	if !a.SupportsCategory(category) {
		return CreatorWorksPage{}, fmt.Errorf("AniList không hỗ trợ mục %q", category)
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return CreatorWorksPage{}, nil
	}
	if page < 1 {
		page = 1
	}

	if category == "anime" {
		rawData, err := a.doGraphQL(ctx, aniListStudioNewestQuery, map[string]any{
			"q":    q,
			"page": page,
		})
		if err != nil {
			return CreatorWorksPage{}, err
		}
		var parsed struct {
			Page struct {
				Studios []struct {
					Name  string `json:"name"`
					Media struct {
						PageInfo struct {
							HasNextPage bool `json:"hasNextPage"`
						} `json:"pageInfo"`
						Nodes []aniListRecNode `json:"nodes"`
					} `json:"media"`
				} `json:"studios"`
			} `json:"Page"`
		}
		if err := json.Unmarshal(rawData, &parsed); err != nil {
			return CreatorWorksPage{}, fmt.Errorf("không đọc được danh sách tác phẩm cùng Studio từ AniList: %w", err)
		}
		if len(parsed.Page.Studios) == 0 {
			return CreatorWorksPage{}, ErrCreatorNotFound
		}
		matchedIdx := -1
		for i, st := range parsed.Page.Studios {
			if MatchCreatorName(q, st.Name) {
				matchedIdx = i
				break
			}
		}
		if matchedIdx < 0 {
			return CreatorWorksPage{}, ErrCreatorNotFound
		}
		chosen := parsed.Page.Studios[matchedIdx]
		seen := map[string]bool{}
		items := make([]RecommendedItem, 0, len(chosen.Media.Nodes))
		for _, n := range chosen.Media.Nodes {
			if strings.ToUpper(n.Type) != "ANIME" {
				continue
			}
			item, ok := aniListNodeToRecommended(n, "")
			if !ok {
				continue
			}
			key := item.Category + ":" + item.SourceID
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, item)
		}
		return CreatorWorksPage{Items: items, HasMore: chosen.Media.PageInfo.HasNextPage}, nil
	}

	// Manga / Novel -> tìm theo tác giả (Staff)
	rawData, err := a.doGraphQL(ctx, aniListStaffNewestQuery, map[string]any{
		"q":    q,
		"page": page,
	})
	if err != nil {
		return CreatorWorksPage{}, err
	}
	var parsed struct {
		Page struct {
			Staff []struct {
				Name struct {
					Full        string   `json:"full"`
					Native      string   `json:"native"`
					Alternative []string `json:"alternative"`
				} `json:"name"`
				StaffMedia struct {
					PageInfo struct {
						HasNextPage bool `json:"hasNextPage"`
					} `json:"pageInfo"`
					Nodes []aniListRecNode `json:"nodes"`
				} `json:"staffMedia"`
			} `json:"staff"`
		} `json:"Page"`
	}
	if err := json.Unmarshal(rawData, &parsed); err != nil {
		return CreatorWorksPage{}, fmt.Errorf("không đọc được danh sách tác phẩm cùng tác giả từ AniList: %w", err)
	}
	if len(parsed.Page.Staff) == 0 {
		return CreatorWorksPage{}, ErrCreatorNotFound
	}
	matchedIdx := -1
	for i, st := range parsed.Page.Staff {
		if MatchCreatorName(q, st.Name.Full) || MatchCreatorName(q, st.Name.Native) {
			matchedIdx = i
			break
		}
		for _, alt := range st.Name.Alternative {
			if MatchCreatorName(q, alt) {
				matchedIdx = i
				break
			}
		}
		if matchedIdx >= 0 {
			break
		}
	}
	if matchedIdx < 0 {
		return CreatorWorksPage{}, ErrCreatorNotFound
	}
	chosen := parsed.Page.Staff[matchedIdx]
	seen := map[string]bool{}
	items := make([]RecommendedItem, 0, len(chosen.StaffMedia.Nodes))
	for _, n := range chosen.StaffMedia.Nodes {
		if strings.ToUpper(n.Type) != "MANGA" {
			continue
		}
		item, ok := aniListNodeToRecommended(n, "")
		if !ok {
			continue
		}
		key := item.Category + ":" + item.SourceID
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, item)
	}
	return CreatorWorksPage{Items: items, HasMore: chosen.StaffMedia.PageInfo.HasNextPage}, nil
}

func collectUniqueStrings(exclude string, items []string) []string {
	seen := map[string]bool{}
	if ex := strings.ToLower(strings.TrimSpace(exclude)); ex != "" {
		seen[ex] = true
	}
	out := []string{}
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

var (
	reHTMLComment = regexp.MustCompile(`<!--[\s\S]*?-->`)
	reHTMLBr      = regexp.MustCompile(`(?i)<br\s*/?>`)
	reHTMLTag     = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	reManyNL      = regexp.MustCompile(`\n{3,}`)
)

// StripHTML đổi <br> thành xuống dòng, bỏ comment/thẻ HTML và giải mã HTML entities thành chữ thuần an toàn.
func StripHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = reHTMLComment.ReplaceAllString(s, "")
	s = reHTMLBr.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)

	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	s = strings.Join(lines, "\n")
	s = reManyNL.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
