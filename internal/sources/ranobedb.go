package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultRanobeDBBaseURL  = "https://ranobedb.org/api/v0"
	defaultRanobeDBSiteBase = "https://ranobedb.org"
	defaultRanobeDBImgBase  = "https://images.ranobedb.org"

	// Giới hạn chính sách RanobeDB: tối đa 60 lượt/phút (>= 1 giây/lượt).
	defaultRanobeDBMinInterval = 1050 * time.Millisecond
	ranobeDBCacheTTL           = 10 * time.Minute
	ranobeDBMaxCacheEntries    = 200
	maxRanobeDBBodyBytes       = 8 * 1024 * 1024
)

type ranobeDBCacheEntry struct {
	data      WorkData
	fetchedAt time.Time
}

// RanobeDBAdapter gọi RanobeDB REST API v0 công khai (không cần API key) cho mục Novel.
// Dữ liệu phát hành theo giấy phép ODbL 1.0 / DbCL 1.0 (phi thương mại, bắt buộc ghi nguồn).
type RanobeDBAdapter struct {
	BaseURL      string
	SiteBaseURL  string
	ImageBaseURL string
	Client       *http.Client
	MinInterval  time.Duration
	Now          func() time.Time

	rateMu      sync.Mutex
	lastReqAt   time.Time
	cacheMu     sync.Mutex
	detailCache map[string]ranobeDBCacheEntry
}

func NewRanobeDBAdapter() *RanobeDBAdapter {
	return &RanobeDBAdapter{
		BaseURL:      defaultRanobeDBBaseURL,
		SiteBaseURL:  defaultRanobeDBSiteBase,
		ImageBaseURL: defaultRanobeDBImgBase,
		Client: &http.Client{
			Timeout: 20 * time.Second,
		},
		MinInterval: defaultRanobeDBMinInterval,
		Now:         time.Now,
		detailCache: map[string]ranobeDBCacheEntry{},
	}
}

func (a *RanobeDBAdapter) Name() string {
	return "ranobedb"
}

func (a *RanobeDBAdapter) SupportsCategory(category string) bool {
	return category == "novel"
}

func (a *RanobeDBAdapter) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *RanobeDBAdapter) baseURL() string {
	if strings.TrimSpace(a.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(a.BaseURL), "/")
	}
	return defaultRanobeDBBaseURL
}

func (a *RanobeDBAdapter) siteBaseURL() string {
	if strings.TrimSpace(a.SiteBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(a.SiteBaseURL), "/")
	}
	return defaultRanobeDBSiteBase
}

func (a *RanobeDBAdapter) imageURL(filename string) string {
	fn := strings.TrimSpace(filename)
	if fn == "" {
		return ""
	}
	if strings.HasPrefix(fn, "http://") || strings.HasPrefix(fn, "https://") {
		return fn
	}
	base := defaultRanobeDBImgBase
	if strings.TrimSpace(a.ImageBaseURL) != "" {
		base = strings.TrimRight(strings.TrimSpace(a.ImageBaseURL), "/")
	}
	trimmed := strings.TrimLeft(fn, "/")
	parts := strings.Split(trimmed, "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	if len(escaped) == 0 {
		return ""
	}
	return base + "/" + strings.Join(escaped, "/")
}

// waitRateLimit bảo đảm không bao giờ vượt quá 60 lượt/phút tới RanobeDB.
// Kiểm tra ctx.Err() trước khi đặt chỗ, và hoàn lại lastReqAt nếu ctx bị hủy trong lúc chờ.
func (a *RanobeDBAdapter) waitRateLimit(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	gap := a.MinInterval
	if gap <= 0 {
		return nil
	}

	a.rateMu.Lock()
	if err := ctx.Err(); err != nil {
		a.rateMu.Unlock()
		return err
	}
	prevLastReqAt := a.lastReqAt
	now := a.now()
	var wait time.Duration
	var reservedSlot time.Time
	if !a.lastReqAt.IsZero() {
		nextSlot := a.lastReqAt.Add(gap)
		if nextSlot.After(now) {
			wait = nextSlot.Sub(now)
			reservedSlot = nextSlot
		} else {
			reservedSlot = now
		}
	} else {
		reservedSlot = now
	}
	a.lastReqAt = reservedSlot
	a.rateMu.Unlock()

	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			a.rateMu.Lock()
			if a.lastReqAt.Equal(reservedSlot) {
				a.lastReqAt = prevLastReqAt
			}
			a.rateMu.Unlock()
			return ctx.Err()
		case <-t.C:
		}
	}
	return ctx.Err()
}

func (a *RanobeDBAdapter) doGet(ctx context.Context, rawURL string) ([]byte, error) {
	if err := a.waitRateLimit(ctx); err != nil {
		return nil, err
	}

	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MediaVault/1.0 (Personal Desktop App)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("không kết nối được tới RanobeDB (hãy kiểm tra kết nối mạng): %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRanobeDBBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("lỗi đọc phản hồi từ RanobeDB: %w", err)
	}
	if len(body) > maxRanobeDBBodyBytes {
		return nil, fmt.Errorf("phản hồi từ RanobeDB vượt quá giới hạn kích thước an toàn")
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		wait := parseRetryAfter(retryAfter, a.now())
		if retryAfter != "" {
			return nil, &RateLimitError{
				RetryAfter: wait,
				Message:    fmt.Sprintf("RanobeDB đang giới hạn lượt gọi (HTTP 429), vui lòng thử lại sau %d giây", retryAfterDisplaySeconds(wait)),
			}
		}
		return nil, &RateLimitError{
			RetryAfter: wait,
			Message:    "RanobeDB đang giới hạn lượt gọi (HTTP 429), vui lòng chờ một lát rồi thử lại",
		}
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("không tìm thấy dữ liệu trên RanobeDB (HTTP 404)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("RanobeDB trả về lỗi HTTP %d", resp.StatusCode)
	}
	return body, nil
}

type rdbImage struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Spoiler  bool   `json:"spoiler"`
	NSFW     bool   `json:"nsfw"`
}

type rdbSeriesSearchItem struct {
	ID         int     `json:"id"`
	Title      string  `json:"title"`
	TitleOrig  *string `json:"title_orig"`
	Romaji     *string `json:"romaji"`
	RomajiOrig *string `json:"romaji_orig"`
	Lang              string  `json:"lang"`
	OLang             string  `json:"olang"`
	PublicationStatus string  `json:"publication_status"`
	CStartDate        int     `json:"c_start_date"`
	CEndDate   int     `json:"c_end_date"`
	CNumBooks  int     `json:"c_num_books"`
	AniListID  *int    `json:"anilist_id"`
	Book       *struct {
		ID    int       `json:"id"`
		Image *rdbImage `json:"image"`
	} `json:"book"`
}

type rdbBook struct {
	ID            int            `json:"id"`
	Title         string         `json:"title"`
	TitleOrig     *string        `json:"title_orig"`
	Romaji        *string        `json:"romaji"`
	RomajiOrig    *string        `json:"romaji_orig"`
	Lang          string         `json:"lang"`
	SortOrder     float64        `json:"sort_order"`
	BookType      string         `json:"book_type"` // "main" | "sub"
	CReleaseDate  int            `json:"c_release_date"`
	CReleaseDates map[string]int `json:"c_release_dates"`
	Image         *rdbImage      `json:"image"`
}

type rdbSeriesDetail struct {
	ID                int     `json:"id"`
	Title             string  `json:"title"`
	TitleOrig         *string `json:"title_orig"`
	Romaji            *string `json:"romaji"`
	RomajiOrig        *string `json:"romaji_orig"`
	Lang              string  `json:"lang"`
	OLang             string  `json:"olang"`
	Description       string  `json:"description"`
	Aliases           string  `json:"aliases"`
	PublicationStatus string  `json:"publication_status"`
	StartDate         int     `json:"start_date"`
	EndDate           int     `json:"end_date"`
	CStartDate        int     `json:"c_start_date"`
	CEndDate          int     `json:"c_end_date"`
	CNumBooks         int     `json:"c_num_books"`
	AniListID         *int    `json:"anilist_id"`
	MALID             *int    `json:"mal_id"`
	BookDescription   *struct {
		Description   string `json:"description"`
		DescriptionJA string `json:"description_ja"`
	} `json:"book_description"`
	Titles []struct {
		Title    string  `json:"title"`
		Romaji   *string `json:"romaji"`
		Lang     string  `json:"lang"`
		Official bool    `json:"official"`
	} `json:"titles"`
	Staff []struct {
		ID       int     `json:"id"`
		Name     string  `json:"name"`
		Romaji   *string `json:"romaji"`
		RoleType string  `json:"role_type"`
	} `json:"staff"`
	Tags []struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		TType string `json:"ttype"`
	} `json:"tags"`
	Books       []rdbBook `json:"books"`
	ChildSeries []struct {
		ID                int     `json:"id"`
		Title             string  `json:"title"`
		Romaji            *string `json:"romaji"`
		RelationType      string  `json:"relation_type"`
		PublicationStatus string  `json:"publication_status"`
		CStartDate        int     `json:"c_start_date"`
		AniListID         *int    `json:"anilist_id"`
		Book              *struct {
			Image *rdbImage `json:"image"`
		} `json:"book"`
	} `json:"child_series"`
}

func (a *RanobeDBAdapter) Search(ctx context.Context, category, query string) ([]SearchItem, error) {
	if !a.SupportsCategory(category) {
		return nil, fmt.Errorf("RanobeDB chỉ hỗ trợ mục Novel")
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchItem{}, nil
	}

	params := url.Values{}
	params.Set("q", q)
	params.Set("limit", "20")
	endpoint := a.baseURL() + "/series?" + params.Encode()

	body, err := a.doGet(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Series []rdbSeriesSearchItem `json:"series"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("không đọc được kết quả tìm kiếm từ RanobeDB: %w", err)
	}

	items := make([]SearchItem, 0, len(parsed.Series))
	for _, s := range parsed.Series {
		items = append(items, a.searchItemFromSeries(s))
	}
	return items, nil
}

// SearchByCreator tìm Light Novel trên RanobeDB theo tên tác giả (qua /staff rồi /series?staff=...).
// Ưu tiên khớp đúng tên tác giả trước (hỗ trợ đảo họ-tên); chỉ mở rộng gộp tối đa 3 tác giả gần nhất khi không ai khớp đúng.
func (a *RanobeDBAdapter) SearchByCreator(ctx context.Context, category, creator string) ([]SearchItem, error) {
	if !a.SupportsCategory(category) {
		return nil, fmt.Errorf("RanobeDB chỉ hỗ trợ mục Novel")
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return []SearchItem{}, nil
	}

	staffParams := url.Values{}
	staffParams.Set("q", q)
	staffParams.Set("limit", "5")
	staffBody, err := a.doGet(ctx, a.baseURL()+"/staff?"+staffParams.Encode())
	if err != nil {
		return nil, err
	}

	type rdbStaffEntry struct {
		ID     int     `json:"id"`
		Name   string  `json:"name"`
		Romaji *string `json:"romaji"`
	}
	var staffResp struct {
		Staff []rdbStaffEntry `json:"staff"`
	}
	if err := json.Unmarshal(staffBody, &staffResp); err != nil {
		return nil, fmt.Errorf("không đọc được danh sách tác giả từ RanobeDB: %w", err)
	}
	if len(staffResp.Staff) == 0 {
		return []SearchItem{}, nil
	}

	chosen := make([]rdbStaffEntry, 0, len(staffResp.Staff))
	for _, st := range staffResp.Staff {
		if st.ID <= 0 {
			continue
		}
		if MatchCreatorName(q, derefStr(st.Romaji)) || MatchCreatorName(q, st.Name) {
			chosen = append(chosen, st)
		}
	}
	if len(chosen) == 0 {
		for _, st := range staffResp.Staff {
			if st.ID <= 0 {
				continue
			}
			chosen = append(chosen, st)
			if len(chosen) >= 3 {
				break
			}
		}
	}

	seen := map[int]bool{}
	items := make([]SearchItem, 0, 20)
	for _, st := range chosen {
		sp := url.Values{}
		sp.Set("staff", strconv.Itoa(st.ID))
		sp.Set("limit", "20")
		sBody, err := a.doGet(ctx, a.baseURL()+"/series?"+sp.Encode())
		if err != nil {
			return nil, err
		}
		var sParsed struct {
			Series []rdbSeriesSearchItem `json:"series"`
		}
		if err := json.Unmarshal(sBody, &sParsed); err != nil {
			return nil, fmt.Errorf("không đọc được danh sách series theo tác giả từ RanobeDB: %w", err)
		}
		for _, s := range sParsed.Series {
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			items = append(items, a.searchItemFromSeries(s))
			if len(items) >= 20 {
				return items, nil
			}
		}
	}
	return items, nil
}

func (a *RanobeDBAdapter) searchItemFromSeries(s rdbSeriesSearchItem) SearchItem {
	title := pickRanobeDBTitle(derefStr(s.RomajiOrig), derefStr(s.Romaji), s.Title, derefStr(s.TitleOrig))
	nativeTitle := strings.TrimSpace(derefStr(s.TitleOrig))
	year := parseRanobeDBYear(s.CStartDate)
	coverURL := ""
	if s.Book != nil && s.Book.Image != nil {
		coverURL = a.imageURL(s.Book.Image.Filename)
	}
	var total *int
	unit := ""
	if s.CNumBooks > 0 {
		v := s.CNumBooks
		total = &v
		unit = "volume"
	}
	aniListID := ""
	if s.AniListID != nil && *s.AniListID > 0 {
		aniListID = strconv.Itoa(*s.AniListID)
	}

	return SearchItem{
		Source:      "ranobedb",
		SourceType:  "novel",
		SourceID:    strconv.Itoa(s.ID),
		Title:       title,
		NativeTitle: nativeTitle,
		Year:        year,
		CoverURL:    coverURL,
		SiteURL:     fmt.Sprintf("%s/series/%d", a.siteBaseURL(), s.ID),
		Total:         total,
		Unit:          unit,
		Format:        "Light Novel",
		ReleaseStatus: mapRanobeDBStatus(s.PublicationStatus),
		AniListID:     aniListID,
	}
}

// GetDetail tải chi tiết đầy đủ của 1 series từ RanobeDB (có cache ngắn trong bộ nhớ để tránh gọi lặp).
func (a *RanobeDBAdapter) GetDetail(ctx context.Context, category, sourceID string) (WorkData, error) {
	return a.getDetail(ctx, category, sourceID, true)
}

// GetDetailFresh luôn gọi API mới nhất (dùng cho nút Làm mới nguồn).
func (a *RanobeDBAdapter) GetDetailFresh(ctx context.Context, category, sourceID string) (WorkData, error) {
	return a.getDetail(ctx, category, sourceID, false)
}

func (a *RanobeDBAdapter) getDetail(ctx context.Context, category, sourceID string, allowCache bool) (WorkData, error) {
	if !a.SupportsCategory(category) {
		return WorkData{}, fmt.Errorf("RanobeDB chỉ hỗ trợ mục Novel")
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return WorkData{}, fmt.Errorf("ID RanobeDB không hợp lệ: %q", sourceID)
	}
	idKey := strconv.Itoa(idNum)

	if allowCache {
		now := a.now()
		a.cacheMu.Lock()
		if entry, ok := a.detailCache[idKey]; ok {
			if now.Sub(entry.fetchedAt) < ranobeDBCacheTTL {
				cloned := cloneWorkData(entry.data)
				a.cacheMu.Unlock()
				return cloned, nil
			}
			delete(a.detailCache, idKey)
		}
		a.cacheMu.Unlock()
	}

	endpoint := fmt.Sprintf("%s/series/%d", a.baseURL(), idNum)
	body, err := a.doGet(ctx, endpoint)
	if err != nil {
		return WorkData{}, err
	}

	// API thực tế bọc dữ liệu trong {"series": {...}} (có phòng hờ trường hợp trả thẳng object).
	var envelope struct {
		Series json.RawMessage `json:"series"`
	}
	rawSeries := body
	if err := json.Unmarshal(body, &envelope); err == nil && len(envelope.Series) > 0 && string(envelope.Series) != "null" {
		rawSeries = envelope.Series
	}

	var s rdbSeriesDetail
	if err := json.Unmarshal(rawSeries, &s); err != nil || s.ID <= 0 {
		return WorkData{}, fmt.Errorf("không đọc được chi tiết series #%s từ RanobeDB", sourceID)
	}

	data := a.buildWorkData(s, string(rawSeries))

	now := a.now()
	a.cacheMu.Lock()
	if a.detailCache == nil {
		a.detailCache = map[string]ranobeDBCacheEntry{}
	}
	// Dọn các entry đã hết hạn trước khi lưu thêm.
	for k, e := range a.detailCache {
		if now.Sub(e.fetchedAt) >= ranobeDBCacheTTL {
			delete(a.detailCache, k)
		}
	}
	// Giới hạn số lượng entry tối đa để tránh phình RAM.
	if len(a.detailCache) >= ranobeDBMaxCacheEntries {
		if _, exists := a.detailCache[idKey]; !exists {
			var oldestKey string
			var oldestTime time.Time
			for k, e := range a.detailCache {
				if oldestKey == "" || e.fetchedAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.fetchedAt
				}
			}
			if oldestKey != "" {
				delete(a.detailCache, oldestKey)
			}
		}
	}
	a.detailCache[idKey] = ranobeDBCacheEntry{data: cloneWorkData(data), fetchedAt: now}
	a.cacheMu.Unlock()

	return data, nil
}

func (a *RanobeDBAdapter) buildWorkData(s rdbSeriesDetail, rawJSON string) WorkData {
	title := pickRanobeDBTitle(derefStr(s.RomajiOrig), derefStr(s.Romaji), s.Title, derefStr(s.TitleOrig))

	// Tên phụ: gom đủ bản tiếng Anh, tiếng Nhật, Romaji, mảng titles[] và chuỗi aliases.
	rawAliases := []string{
		s.Title,
		derefStr(s.TitleOrig),
		derefStr(s.Romaji),
		derefStr(s.RomajiOrig),
	}
	for _, t := range s.Titles {
		rawAliases = append(rawAliases, t.Title, derefStr(t.Romaji))
	}
	if strings.TrimSpace(s.Aliases) != "" {
		for _, line := range strings.Split(strings.ReplaceAll(s.Aliases, "\r\n", "\n"), "\n") {
			for _, part := range strings.Split(line, ",") {
				rawAliases = append(rawAliases, part)
			}
		}
	}
	aliases := collectUniqueStrings(title, rawAliases)

	// Năm phát hành đầu tiên (bỏ qua 0 và 99999999).
	year := parseRanobeDBYear(s.StartDate)
	if year == nil {
		year = parseRanobeDBYear(s.CStartDate)
	}

	// Mô tả: ưu tiên series.description, fallback book_description.description -> description_ja.
	desc := strings.TrimSpace(s.Description)
	if desc == "" && s.BookDescription != nil {
		desc = strings.TrimSpace(s.BookDescription.Description)
		if desc == "" {
			desc = strings.TrimSpace(s.BookDescription.DescriptionJA)
		}
	}
	desc = CleanRanobeDBDescription(desc)

	// Tác giả: ưu tiên role_type == "author", dùng romaji (fallback name).
	authorNames := []string{}
	allStaff := []string{}
	for _, st := range s.Staff {
		name := strings.TrimSpace(derefStr(st.Romaji))
		if name == "" {
			name = strings.TrimSpace(st.Name)
		}
		if name == "" {
			continue
		}
		allStaff = append(allStaff, name)
		if strings.EqualFold(strings.TrimSpace(st.RoleType), "author") {
			authorNames = append(authorNames, name)
		}
	}
	if len(authorNames) == 0 {
		authorNames = allStaff
	}
	creators := collectUniqueStrings("", authorNames)

	// Tag / Thể loại: chuẩn hóa viết hoa chữ cái đầu cho khớp phong cách AniList.
	rawTags := make([]string, 0, len(s.Tags))
	for _, tg := range s.Tags {
		if formatted := formatRanobeDBTag(tg.Name); formatted != "" {
			rawTags = append(rawTags, formatted)
		}
	}
	tags := collectUniqueStrings("", rawTags)

	// Danh sách tập đã phát hành -> checklist Vol (Req 1 & Req 2).
	todayInt := dateToYYYYMMDD(a.now())
	parts, coverFilename := buildRanobeDBPartsAndCover(s.Books, todayInt)
	coverURL := a.imageURL(coverFilename)

	var total *int
	unit := ""
	if len(parts) > 0 {
		v := len(parts)
		total = &v
		unit = "volume"
	}

	// Quan hệ Series (child_series).
	relations := extractRanobeDBRelations(s)

	aniListID := ""
	if s.AniListID != nil && *s.AniListID > 0 {
		aniListID = strconv.Itoa(*s.AniListID)
	}

	return WorkData{
		Source:      "ranobedb",
		SourceType:  "novel",
		SourceID:    strconv.Itoa(s.ID),
		AniListID:   aniListID,
		Title:       title,
		Year:        year,
		Description: desc,
		CoverURL:    coverURL,
		SiteURL:     fmt.Sprintf("%s/series/%d", a.siteBaseURL(), s.ID),
		Total:         total,
		Chapters:      nil, // RanobeDB không lưu tổng số chương
		Unit:          unit,
		ReleaseStatus: mapRanobeDBStatus(s.PublicationStatus),
		Aliases:       aliases,
		Tags:        tags,
		Creators:    creators,
		Parts:       parts,
		Relations:   relations,
		RawJSON:     rawJSON,
	}
}

// buildRanobeDBPartsAndCover lọc các tập đã phát hành (release_date <= todayYYYYMMDD),
// đánh số liên tục "Vol 1", "Vol 2"... cho tập "main", giữ tên riêng cho tập "sub",
// gắn tooltip tên đầy đủ cho mọi tập, và chọn ảnh bìa từ tập đầu tiên có ảnh.
func buildRanobeDBPartsAndCover(books []rdbBook, todayYYYYMMDD int) ([]SourcePart, string) {
	type indexedBook struct {
		book        rdbBook
		origIdx     int
		releaseDate int
	}

	released := make([]indexedBook, 0, len(books))
	fallbackCover := ""

	for i, b := range books {
		if fallbackCover == "" && b.Image != nil && strings.TrimSpace(b.Image.Filename) != "" {
			fallbackCover = strings.TrimSpace(b.Image.Filename)
		}
		relDate := effectiveBookReleaseDate(b)
		if !isBookReleased(relDate, todayYYYYMMDD) {
			continue
		}
		released = append(released, indexedBook{
			book:        b,
			origIdx:     i,
			releaseDate: relDate,
		})
	}

	sort.SliceStable(released, func(i, j int) bool {
		if released[i].book.SortOrder != released[j].book.SortOrder {
			return released[i].book.SortOrder < released[j].book.SortOrder
		}
		if released[i].releaseDate != released[j].releaseDate {
			return released[i].releaseDate < released[j].releaseDate
		}
		return released[i].origIdx < released[j].origIdx
	})

	parts := make([]SourcePart, 0, len(released))
	coverFilename := ""
	mainVolNum := 0

	for _, item := range released {
		b := item.book
		if coverFilename == "" && b.Image != nil && strings.TrimSpace(b.Image.Filename) != "" {
			coverFilename = strings.TrimSpace(b.Image.Filename)
		}

		fullTitle := pickRanobeDBBookFullTitle(b)
		bType := strings.ToLower(strings.TrimSpace(b.BookType))

		var label string
		if decVol, ok := extractRanobeDBDecimalVolume(b); ok {
			// Mọi tập phụ có số lẻ khác .0 (vd 7.5, 10.5) đều hiện gọn "Vol 7.5", "Vol 10.5"
			// bất kể RanobeDB gắn loại "sub" hay "main", và không làm tăng mainVolNum.
			label = "Vol " + decVol
		} else if bType == "sub" {
			label = pickRanobeDBSubBookLabel(b)
		} else {
			mainVolNum++
			label = fmt.Sprintf("Vol %d", mainVolNum)
		}

		spid := fmt.Sprintf("rdb-book-%d", b.ID)
		if b.ID <= 0 {
			spid = fmt.Sprintf("rdb-idx-%d", len(parts)+1)
		}

		parts = append(parts, SourcePart{
			SourcePartID: spid,
			Label:        label,
			Tooltip:      fullTitle,
		})
	}

	if coverFilename == "" {
		coverFilename = fallbackCover
	}
	return parts, coverFilename
}

func effectiveBookReleaseDate(b rdbBook) int {
	if b.CReleaseDate > 0 && b.CReleaseDate < 99990000 {
		return b.CReleaseDate
	}
	best := 0
	for _, d := range b.CReleaseDates {
		if d > 0 && d < 99990000 && (best == 0 || d < best) {
			best = d
		}
	}
	return best
}

func isBookReleased(releaseDate, todayYYYYMMDD int) bool {
	if releaseDate <= 0 || releaseDate >= 99990000 {
		return false
	}
	return releaseDate <= todayYYYYMMDD
}

func dateToYYYYMMDD(t time.Time) int {
	return t.Year()*10000 + int(t.Month())*100 + t.Day()
}

func pickRanobeDBTitle(romajiOrig, romaji, title, titleOrig string) string {
	for _, s := range []string{romajiOrig, romaji, title, titleOrig} {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return "Không rõ tên"
}

var reRanobeDBTrailingDecimalVol = regexp.MustCompile(`(?i)(?:^|[\s,\-—:]+)(?:vol(?:\.|ume)?\s*)?(\d+\.\d+)\s*$`)

func extractRanobeDBDecimalVolume(b rdbBook) (string, bool) {
	for _, s := range []string{derefStr(b.RomajiOrig), derefStr(b.Romaji), b.Title, derefStr(b.TitleOrig)} {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if m := reRanobeDBTrailingDecimalVol.FindStringSubmatch(trimmed); len(m) == 2 {
			if dot := strings.IndexByte(m[1], '.'); dot >= 0 && strings.Trim(m[1][dot+1:], "0") == "" {
				continue
			}
			return m[1], true
		}
	}
	return "", false
}

func pickRanobeDBSubBookLabel(b rdbBook) string {
	return pickRanobeDBTitle(derefStr(b.RomajiOrig), derefStr(b.Romaji), b.Title, derefStr(b.TitleOrig))
}

func pickRanobeDBBookFullTitle(b rdbBook) string {
	primary := pickRanobeDBTitle(derefStr(b.RomajiOrig), derefStr(b.Romaji), b.Title, derefStr(b.TitleOrig))
	en := strings.TrimSpace(b.Title)
	if en != "" && !strings.EqualFold(en, primary) && en != strings.TrimSpace(derefStr(b.TitleOrig)) {
		return primary + " — " + en
	}
	return primary
}

func parseRanobeDBYear(yyyymmdd int) *int {
	if yyyymmdd <= 0 || yyyymmdd >= 99990000 {
		return nil
	}
	y := yyyymmdd / 10000
	if y < 1900 || y > 2100 {
		return nil
	}
	return &y
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

var (
	reMDLink          = regexp.MustCompile(`\[([^\[\]]+)\]\([^)]+\)`)
	reFromBracketLine = regexp.MustCompile(`(?im)^[ \t]*\[From\s+\[[^\]]+\](?:\([^)]+\))?\][ \t]*$`)
	reFromPlainLine   = regexp.MustCompile(`(?im)^[ \t]*From\s+\[[^\]]+\](?:\([^)]+\))?[ \t]*\.?[ \t]*$`)
)

// CleanRanobeDBDescription bỏ dòng ghi nguồn mô tả ("From [...]") và chuyển link Markdown thành chữ thuần gọn gàng.
func CleanRanobeDBDescription(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	// Bỏ dòng ghi nguồn kiểu "[From [Seven Seas Entertainment](...)]", "From [Seven Seas Entertainment](...)", hoặc "From [Seven Seas Entertainment]".
	s = reFromBracketLine.ReplaceAllString(s, "")
	s = reFromPlainLine.ReplaceAllString(s, "")
	// Thay các link Markdown còn lại trong nội dung mô tả thành chữ thuần.
	for i := 0; i < 3; i++ {
		next := reMDLink.ReplaceAllString(s, "$1")
		if next == s {
			break
		}
		s = next
	}
	return StripHTML(s)
}

func formatRanobeDBTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Nếu tag đã có chữ hoa sẵn (vd "RPG", "Sci-Fi") thì giữ nguyên; nếu toàn chữ thường thì viết hoa từng từ.
	hasUpper := false
	for _, r := range s {
		if unicode.IsUpper(r) {
			hasUpper = true
			break
		}
	}
	if hasUpper {
		return s
	}
	words := strings.Fields(s)
	for i, w := range words {
		runes := []rune(w)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
			words[i] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

func mapRanobeDBStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ongoing":
		return "releasing"
	case "completed":
		return "finished"
	case "hiatus", "stalled":
		return "hiatus"
	case "cancelled", "canceled":
		return "cancelled"
	case "upcoming", "not_yet_released":
		return "upcoming"
	default:
		return ""
	}
}

func mapRanobeDBRelation(relType string) string {
	switch strings.ToLower(strings.TrimSpace(relType)) {
	case "prequel":
		return "PREQUEL"
	case "sequel":
		return "SEQUEL"
	case "side story":
		return "SIDE_STORY"
	case "spin-off":
		return "SPIN_OFF"
	case "parent story", "main story":
		return "PARENT"
	default:
		return ""
	}
}

func extractRanobeDBRelations(s rdbSeriesDetail) []SourceRelation {
	out := []SourceRelation{}
	seen := map[int]bool{}
	for _, cs := range s.ChildSeries {
		if cs.ID <= 0 || seen[cs.ID] {
			continue
		}
		mapped := mapRanobeDBRelation(cs.RelationType)
		if mapped == "" {
			continue
		}
		seen[cs.ID] = true
		out = append(out, SourceRelation{
			Source:           "ranobedb",
			TargetSourceType: "novel",
			TargetSourceID:   strconv.Itoa(cs.ID),
			Relation:         mapped,
		})
	}
	return out
}

// GetRelatedWorks tải các series liên quan (child_series) từ RanobeDB.
func (a *RanobeDBAdapter) GetRelatedWorks(ctx context.Context, category, sourceID string) ([]RecommendedItem, error) {
	items, _, err := a.GetRelatedWorksWithAniListID(ctx, category, sourceID)
	return items, err
}

// GetRelatedWorksWithAniListID tải các series liên quan (child_series) và trả kèm anilist_id của series (nếu có).
func (a *RanobeDBAdapter) GetRelatedWorksWithAniListID(ctx context.Context, category, sourceID string) ([]RecommendedItem, string, error) {
	if !a.SupportsCategory(category) {
		return nil, "", fmt.Errorf("RanobeDB chỉ hỗ trợ mục Novel")
	}
	idNum, err := strconv.Atoi(strings.TrimSpace(sourceID))
	if err != nil || idNum <= 0 {
		return nil, "", fmt.Errorf("ID RanobeDB không hợp lệ: %q", sourceID)
	}

	endpoint := fmt.Sprintf("%s/series/%d", a.baseURL(), idNum)
	body, err := a.doGet(ctx, endpoint)
	if err != nil {
		return nil, "", err
	}
	var envelope struct {
		Series json.RawMessage `json:"series"`
	}
	rawSeries := body
	if err := json.Unmarshal(body, &envelope); err == nil && len(envelope.Series) > 0 && string(envelope.Series) != "null" {
		rawSeries = envelope.Series
	}
	var s rdbSeriesDetail
	if err := json.Unmarshal(rawSeries, &s); err != nil || s.ID <= 0 {
		return []RecommendedItem{}, "", nil
	}

	seriesAniListID := ""
	if s.AniListID != nil && *s.AniListID > 0 {
		seriesAniListID = strconv.Itoa(*s.AniListID)
	}

	seen := map[int]bool{idNum: true}
	out := make([]RecommendedItem, 0, len(s.ChildSeries))
	for _, cs := range s.ChildSeries {
		if cs.ID <= 0 || seen[cs.ID] {
			continue
		}
		mapped := mapRanobeDBRelation(cs.RelationType)
		if mapped == "" {
			continue
		}
		seen[cs.ID] = true
		coverURL := ""
		if cs.Book != nil && cs.Book.Image != nil {
			coverURL = a.imageURL(cs.Book.Image.Filename)
		}
		aniID := ""
		if cs.AniListID != nil && *cs.AniListID > 0 {
			aniID = strconv.Itoa(*cs.AniListID)
		}
		out = append(out, RecommendedItem{
			Source:        "ranobedb",
			Category:      "novel",
			SourceID:      strconv.Itoa(cs.ID),
			Title:         pickRanobeDBTitle("", derefStr(cs.Romaji), cs.Title, ""),
			Year:          parseRanobeDBYear(cs.CStartDate),
			CoverURL:      coverURL,
			SiteURL:       fmt.Sprintf("%s/series/%d", a.siteBaseURL(), cs.ID),
			ReleaseStatus: mapRanobeDBStatus(cs.PublicationStatus),
			RelationCode:  mapped,
			RelationLabel: RelationLabelVi(mapped),
			AniListID:     aniID,
		})
	}
	return out, seriesAniListID, nil
}

// SearchCreatorWorksNewest tải các Light Novel cùng tác giả trên RanobeDB (mới nhất trước, hỗ trợ phân trang).
func (a *RanobeDBAdapter) SearchCreatorWorksNewest(ctx context.Context, category, creator string, page int) (CreatorWorksPage, error) {
	if !a.SupportsCategory(category) {
		return CreatorWorksPage{}, fmt.Errorf("RanobeDB chỉ hỗ trợ mục Novel")
	}
	q := strings.TrimSpace(creator)
	if q == "" {
		return CreatorWorksPage{}, nil
	}
	if page < 1 {
		page = 1
	}

	staffParams := url.Values{}
	staffParams.Set("q", q)
	staffParams.Set("limit", "5")
	staffBody, err := a.doGet(ctx, a.baseURL()+"/staff?"+staffParams.Encode())
	if err != nil {
		return CreatorWorksPage{}, err
	}
	var staffResp struct {
		Staff []struct {
			ID     int     `json:"id"`
			Name   string  `json:"name"`
			Romaji *string `json:"romaji"`
		} `json:"staff"`
	}
	if err := json.Unmarshal(staffBody, &staffResp); err != nil {
		return CreatorWorksPage{}, fmt.Errorf("không đọc được danh sách tác giả từ RanobeDB: %w", err)
	}
	if len(staffResp.Staff) == 0 {
		return CreatorWorksPage{}, ErrCreatorNotFound
	}
	chosenID := 0
	for _, st := range staffResp.Staff {
		if MatchCreatorName(q, derefStr(st.Romaji)) || MatchCreatorName(q, st.Name) {
			chosenID = st.ID
			break
		}
	}
	if chosenID <= 0 {
		return CreatorWorksPage{}, ErrCreatorNotFound
	}

	sp := url.Values{}
	sp.Set("staff", strconv.Itoa(chosenID))
	sp.Set("sort", "Start date desc")
	sp.Set("limit", "24")
	sp.Set("page", strconv.Itoa(page))
	sBody, err := a.doGet(ctx, a.baseURL()+"/series?"+sp.Encode())
	if err != nil {
		return CreatorWorksPage{}, err
	}
	var sParsed struct {
		Series      []rdbSeriesSearchItem `json:"series"`
		TotalPages  int                   `json:"totalPages"`
		CurrentPage int                   `json:"currentPage"`
	}
	if err := json.Unmarshal(sBody, &sParsed); err != nil {
		return CreatorWorksPage{}, fmt.Errorf("không đọc được danh sách series theo tác giả từ RanobeDB: %w", err)
	}

	items := make([]RecommendedItem, 0, len(sParsed.Series))
	seen := map[int]bool{}
	for _, s := range sParsed.Series {
		if s.ID <= 0 || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		si := a.searchItemFromSeries(s)
		items = append(items, RecommendedItem{
			Source:        "ranobedb",
			Category:      "novel",
			SourceID:      si.SourceID,
			Title:         si.Title,
			Year:          si.Year,
			CoverURL:      si.CoverURL,
			SiteURL:       si.SiteURL,
			ReleaseStatus: si.ReleaseStatus,
			AniListID:     si.AniListID,
		})
	}
	hasMore := false
	if sParsed.TotalPages > 0 {
		hasMore = page < sParsed.TotalPages
	} else if len(sParsed.Series) >= 24 {
		hasMore = true
	}
	return CreatorWorksPage{Items: items, HasMore: hasMore}, nil
}
