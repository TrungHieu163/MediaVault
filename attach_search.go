package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"mediavault/internal/config"
	"mediavault/internal/db"
	"mediavault/internal/sources"
)

// adapterFor chọn nguồn dữ liệu phù hợp theo mục và tên nguồn yêu cầu.
// Với mục Novel: MẶC ĐỊNH là "anilist", chỉ dùng "ranobedb" khi người dùng chọn sang.
func (a *App) adapterFor(category, sourceName string) (sources.Adapter, error) {
	cat := strings.ToLower(strings.TrimSpace(category))
	src := strings.ToLower(strings.TrimSpace(sourceName))

	switch cat {
	case "novel":
		if src == "" || src == "anilist" {
			if a.anilist == nil {
				return nil, fmt.Errorf("nguồn AniList chưa sẵn sàng")
			}
			return a.anilist, nil
		}
		if src == "ranobedb" {
			if a.ranobedb == nil {
				return nil, fmt.Errorf("nguồn RanobeDB chưa sẵn sàng")
			}
			return a.ranobedb, nil
		}
		return nil, fmt.Errorf("mục Novel chỉ hỗ trợ nguồn AniList hoặc RanobeDB (không hỗ trợ %q)", sourceName)

	case "anime", "manga":
		if src != "" && src != "anilist" {
			return nil, fmt.Errorf("mục %s chỉ hỗ trợ nguồn AniList (không hỗ trợ %q)", cat, sourceName)
		}
		if a.anilist == nil {
			return nil, fmt.Errorf("nguồn AniList chưa sẵn sàng")
		}
		return a.anilist, nil

	case "game":
		if src != "" && src != "rawg" {
			return nil, fmt.Errorf("mục Game chỉ hỗ trợ nguồn RAWG (không hỗ trợ %q)", sourceName)
		}
		if a.rawgTestAdapter != nil {
			return a.rawgTestAdapter, nil
		}
		a.configMu.Lock()
		cfg, err := config.Load(a.paths.ConfigPath)
		a.configMu.Unlock()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(cfg.RawgAPIKey) == "" {
			return nil, sources.ErrMissingRAWGKey
		}
		return sources.NewRAWGAdapter(cfg.RawgAPIKey), nil

	default:
		return nil, fmt.Errorf("chưa có nguồn dữ liệu cho mục %q", category)
	}
}

func (a *App) adapterForCategory(category string) (sources.Adapter, error) {
	return a.adapterFor(category, "")
}

// annotateRanobeDBAniListDuplicates kiểm tra tối đa maxChecks ứng viên đầu tiên của RanobeDB
// xem có trùng anilist_id với bộ Novel nào từ AniList đang có trong thư viện hay không (Yêu cầu 4).
func (a *App) annotateRanobeDBAniListDuplicates(ctx context.Context, items []sources.SearchItem, maxChecks int) {
	if a.ranobedb == nil || len(items) == 0 || maxChecks <= 0 {
		return
	}
	aniListMap, err := withStoreVal(a, func(store *db.Store) (map[string]string, error) {
		return store.GetAniListNovelMap()
	})
	if err != nil || len(aniListMap) == 0 {
		return
	}

	checked := 0
	for i := range items {
		if items[i].AlreadyInDB {
			continue
		}
		aniID := strings.TrimSpace(items[i].AniListID)
		if aniID == "" {
			if checked >= maxChecks || ctx.Err() != nil {
				break
			}
			checked++
			detail, err := a.ranobedb.GetDetail(ctx, "novel", items[i].SourceID)
			if err != nil {
				continue
			}
			aniID = strings.TrimSpace(detail.AniListID)
			items[i].AniListID = aniID
		}
		if aniID != "" {
			if title, exists := aniListMap[aniID]; exists {
				items[i].DuplicateOf = title
				items[i].DuplicateSource = "anilist"
			}
		}
	}
}

// SearchSourceForAttach tìm danh sách ứng viên từ nguồn mục tiêu cho hộp thoại Gắn / Đổi nguồn.
// - Nếu manualQuery trống: tự lấy các tên sẵn có (Nhật, Romaji, Anh) của tác phẩm để tìm và gộp kết quả.
// - Nếu đang đổi từ AniList sang RanobeDB: kiểm tra anilist_id để đưa kết quả khớp chính xác lên đầu (Yêu cầu 4).
// - Tuyệt đối không tự đổi nguồn — luôn trả danh sách để người dùng tự chọn.
func (a *App) SearchSourceForAttach(workUUID, sourceName, manualQuery string) ([]sources.SearchItem, error) {
	work, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.GetWorkDetail(workUUID)
	})
	if err != nil {
		return nil, err
	}
	adapter, err := a.adapterFor(work.Category, sourceName)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 40*time.Second)
	defer cancel()

	var queries []string
	if q := strings.TrimSpace(manualQuery); q != "" {
		queries = []string{q}
	} else {
		queries = buildAttachAutoQueries(work)
	}
	if len(queries) == 0 {
		return []sources.SearchItem{}, nil
	}

	seen := map[string]bool{}
	merged := make([]sources.SearchItem, 0, 20)
	var firstErr error

	for _, q := range queries {
		if ctx.Err() != nil {
			break
		}
		found, callErr := adapter.Search(ctx, work.Category, q)
		if callErr != nil {
			if firstErr == nil {
				firstErr = callErr
			}
			continue
		}
		for _, it := range found {
			if seen[it.SourceID] {
				continue
			}
			seen[it.SourceID] = true
			merged = append(merged, it)
		}
	}
	if len(merged) == 0 && firstErr != nil {
		return nil, firstErr
	}

	merged, err = a.annotateSearchItems(ctx, adapter.Name(), work.Category, merged, 0)
	if err != nil {
		return nil, err
	}

	// Yêu cầu 4: Khi đổi nguồn AniList -> RanobeDB, dùng anilist_id để đưa đúng kết quả lên vị trí #1.
	if work.Category == "novel" && work.Source == "anilist" && work.SourceID != "" && adapter.Name() == "ranobedb" && a.ranobedb != nil {
		a.promoteMatchingAniListResult(ctx, work.SourceID, merged)
	}

	// Chiều ngược lại (RanobeDB -> AniList): nếu raw_json của RanobeDB có sẵn anilist_id, đưa kết quả đó lên #1.
	if work.Category == "novel" && work.Source == "ranobedb" && adapter.Name() == "anilist" {
		if targetAniID := a.extractStoredRanobeDBAniListID(work.UUID); targetAniID != "" {
			merged = a.promoteOrPrependAniListID(ctx, targetAniID, merged)
		}
	}

	return merged, nil
}

func (a *App) promoteMatchingAniListResult(ctx context.Context, targetAniListID string, items []sources.SearchItem) {
	maxChecks := 6
	if len(items) < maxChecks {
		maxChecks = len(items)
	}
	for i := 0; i < maxChecks; i++ {
		if ctx.Err() != nil {
			return
		}
		aniID := strings.TrimSpace(items[i].AniListID)
		if aniID == "" {
			detail, err := a.ranobedb.GetDetail(ctx, "novel", items[i].SourceID)
			if err != nil {
				continue
			}
			aniID = strings.TrimSpace(detail.AniListID)
			items[i].AniListID = aniID
		}
		if aniID == targetAniListID {
			items[i].MatchedAniList = true
			if i > 0 {
				matched := items[i]
				copy(items[1:i+1], items[0:i])
				items[0] = matched
			}
			return
		}
	}
}

func (a *App) extractStoredRanobeDBAniListID(workUUID string) string {
	raw, err := withStoreVal(a, func(store *db.Store) (string, error) {
		return store.GetWorkSourceRawJSON(workUUID)
	})
	if err != nil || strings.TrimSpace(raw) == "" {
		return ""
	}
	var parsed struct {
		AniListID *int `json:"anilist_id"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed.AniListID == nil || *parsed.AniListID <= 0 {
		return ""
	}
	return strconv.Itoa(*parsed.AniListID)
}

func (a *App) promoteOrPrependAniListID(ctx context.Context, targetAniID string, items []sources.SearchItem) []sources.SearchItem {
	for i := range items {
		if items[i].SourceID == targetAniID {
			items[i].MatchedAniList = true
			if i > 0 {
				matched := items[i]
				copy(items[1:i+1], items[0:i])
				items[0] = matched
			}
			return items
		}
	}
	if a.anilist == nil || ctx.Err() != nil {
		return items
	}
	detail, err := a.anilist.GetDetail(ctx, "novel", targetAniID)
	if err != nil {
		return items
	}
	top := sources.SearchItem{
		Source:         "anilist",
		SourceType:     "novel",
		SourceID:       detail.SourceID,
		Title:          detail.Title,
		Year:           detail.Year,
		CoverURL:       detail.CoverURL,
		SiteURL:        detail.SiteURL,
		Total:          detail.Total,
		Unit:           detail.Unit,
		Format:         "NOVEL",
		MatchedAniList: true,
	}
	existingMap, _ := withStoreVal(a, func(store *db.Store) (map[string]bool, error) {
		return store.GetExistingSourceIDs("anilist", "novel", []string{top.SourceID})
	})
	top.AlreadyInDB = existingMap[top.SourceID]
	return append([]sources.SearchItem{top}, items...)
}

// buildAttachAutoQueries trích tối đa 3 từ khóa đại diện cho tên Nhật, Romaji và tiếng Anh
// từ tiêu đề và tên phụ hiện có của tác phẩm để tự tìm khi đổi nguồn.
func buildAttachAutoQueries(work db.WorkDetail) []string {
	var japanese, primaryLatin, secondaryLatin string
	seen := map[string]bool{}

	candidates := make([]string, 0, len(work.Aliases)+1)
	if t := strings.TrimSpace(work.Title); t != "" {
		candidates = append(candidates, t)
	}
	for _, al := range work.Aliases {
		if n := strings.TrimSpace(al.Name); n != "" {
			candidates = append(candidates, n)
		}
	}

	for _, c := range candidates {
		norm := strings.ToLower(c)
		if seen[norm] {
			continue
		}
		seen[norm] = true

		if containsJapaneseScript(c) {
			if japanese == "" {
				japanese = c
			}
			continue
		}
		if primaryLatin == "" {
			primaryLatin = c
		} else if secondaryLatin == "" && !strings.EqualFold(db.NormalizeSearch(c), db.NormalizeSearch(primaryLatin)) {
			secondaryLatin = c
		}
	}

	out := make([]string, 0, 3)
	for _, q := range []string{japanese, primaryLatin, secondaryLatin} {
		if q != "" {
			out = append(out, q)
		}
	}
	return out
}

func containsJapaneseScript(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
			return true
		}
	}
	return false
}
