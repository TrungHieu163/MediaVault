package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"mediavault/internal/db"
	"mediavault/internal/sources"
)

const (
	recommendationPageSize = 12
	recSessionTTL          = 10 * time.Minute
	recMaxSessions         = 24
	recMaxPagesPerClick    = 2
)

type relatedWorkFetcher interface {
	GetRelatedWorks(ctx context.Context, category, sourceID string) ([]sources.RecommendedItem, error)
}

type newestCreatorWorkFetcher interface {
	SearchCreatorWorksNewest(ctx context.Context, category, creator string, page int) (sources.CreatorWorksPage, error)
}

type recSession struct {
	source      string
	category    string
	creatorName string
	nextPage    int
	apiHasMore  bool
	buffer      []sources.RecommendedItem
	shownKeys   map[string]bool
	updatedAt   time.Time
}

// RecommendationsResponse là dữ liệu trả về khi người dùng bấm "Xem gợi ý" ở trang Chi tiết.
type RecommendationsResponse struct {
	Source         string                    `json:"source"`
	CreatorName    string                    `json:"creatorName"`
	CreatorLabel   string                    `json:"creatorLabel"`
	Related        []sources.RecommendedItem `json:"related"`
	CreatorWorks   []sources.RecommendedItem `json:"creatorWorks"`
	CreatorHasMore bool                      `json:"creatorHasMore"`
	Notice         string                    `json:"notice,omitempty"`
}

// LoadMoreRecommendationsResponse là dữ liệu trả về khi người dùng bấm "Xem thêm" ở nhóm Cùng tác giả/studio/hãng.
type LoadMoreRecommendationsResponse struct {
	Items   []sources.RecommendedItem `json:"items"`
	HasMore bool                      `json:"hasMore"`
	Notice  string                    `json:"notice,omitempty"`
}

func recItemKey(source, category, sourceID string) string {
	return strings.ToLower(strings.TrimSpace(source)) + ":" +
		strings.ToLower(strings.TrimSpace(category)) + ":" +
		strings.TrimSpace(sourceID)
}

func recCreatorHeading(category string) string {
	switch category {
	case "game":
		return "Cùng hãng phát triển"
	case "anime":
		return "Cùng Studio"
	default:
		return "Cùng tác giả"
	}
}

func gentleRecError(err error, sourceName string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, sources.ErrCreatorNotFound) {
		return sources.ErrCreatorNotFound.Error()
	}
	if errors.Is(err, sources.ErrMissingRAWGKey) {
		return "Chưa có RAWG API key — hãy dán API key miễn phí trong Cài đặt để xem gợi ý cho Game."
	}
	var rlErr *sources.RateLimitError
	if errors.As(err, &rlErr) {
		return rlErr.Message
	}
	msg := strings.TrimSpace(err.Error())
	low := strings.ToLower(msg)
	if strings.Contains(low, "không kết nối") || strings.Contains(low, "timeout") || strings.Contains(low, "deadline") {
		if sourceName != "" {
			return fmt.Sprintf("Không kết nối được tới %s (hãy kiểm tra kết nối mạng).", sourceDisplayName(sourceName))
		}
		return "Không có kết nối mạng để tải gợi ý."
	}
	return msg
}

func sourceDisplayName(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "anilist":
		return "AniList"
	case "ranobedb":
		return "RanobeDB"
	case "rawg":
		return "RAWG"
	default:
		return code
	}
}

// GetWorkRecommendations tải danh sách "Gợi ý" (chỉ gọi khi người dùng bấm "Xem gợi ý"):
// - Nhóm "Liên quan": theo quan hệ từ nguồn (bỏ CHARACTER và OTHER).
// - Nhóm "Cùng tác giả/studio/hãng": mới nhất trước, mỗi lần 12 bộ, không lặp nhóm Liên quan.
// - Luôn lọc bỏ tác phẩm đã có trong thư viện; không tải ảnh bìa vào data/covers/.
func (a *App) GetWorkRecommendations(workUUID string) (RecommendationsResponse, error) {
	work, err := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
		return store.GetWorkDetail(workUUID)
	})
	if err != nil {
		return RecommendationsResponse{}, err
	}

	resp := RecommendationsResponse{
		CreatorLabel: recCreatorHeading(work.Category),
		Related:      []sources.RecommendedItem{},
		CreatorWorks: []sources.RecommendedItem{},
	}

	creatorCandidates := make([]string, 0, len(work.Creators))
	seenCreators := map[string]bool{}
	for _, rawC := range work.Creators {
		c := strings.TrimSpace(rawC)
		if c == "" {
			continue
		}
		key := strings.ToLower(c)
		if seenCreators[key] {
			continue
		}
		seenCreators[key] = true
		creatorCandidates = append(creatorCandidates, c)
	}
	if len(creatorCandidates) > 0 {
		resp.CreatorName = creatorCandidates[0]
	}

	if work.Source == "" && len(creatorCandidates) == 0 {
		resp.Notice = "Tác phẩm nhập tay chưa gắn nguồn và chưa có Studio/tác giả để tìm gợi ý."
		return resp, nil
	}

	adapter, err := a.adapterFor(work.Category, work.Source)
	if err != nil {
		resp.Notice = gentleRecError(err, work.Source)
		return resp, nil
	}
	sourceName := adapter.Name()
	resp.Source = sourceName

	relFetcher, hasRelFetcher := adapter.(relatedWorkFetcher)
	creatorFetcher, hasCreatorFetcher := adapter.(newestCreatorWorkFetcher)
	if !hasRelFetcher && !hasCreatorFetcher {
		resp.Notice = fmt.Sprintf("Nguồn %s hiện chưa hỗ trợ gợi ý.", sourceDisplayName(sourceName))
		return resp, nil
	}

	existingKeys, aniListNovelMap, titleIndex, err := a.loadExistingLibraryKeys(sourceName)
	if err != nil {
		return RecommendationsResponse{}, err
	}
	if work.Source == sourceName && work.SourceID != "" {
		existingKeys[work.Category+":"+work.SourceID] = true
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 35*time.Second)
	defer cancel()

	var notices []string
	shownKeys := map[string]bool{}

	// 1. Nhóm "Liên quan" (chỉ khi tác phẩm đã gắn nguồn và nguồn hỗ trợ).
	ranobeAniListID := ""
	if work.Source != "" && work.SourceID != "" && hasRelFetcher {
		var (
			rawRelated []sources.RecommendedItem
			relErr     error
		)
		if sourceName == "ranobedb" && a.ranobedb != nil {
			rawRelated, ranobeAniListID, relErr = a.ranobedb.GetRelatedWorksWithAniListID(ctx, work.Category, work.SourceID)
		} else {
			rawRelated, relErr = relFetcher.GetRelatedWorks(ctx, work.Category, work.SourceID)
		}
		if relErr != nil {
			notices = append(notices, gentleRecError(relErr, sourceName))
		} else {
			for _, it := range rawRelated {
				if isItemAlreadyInLibrary(it, existingKeys, aniListNovelMap) {
					continue
				}
				k := recItemKey(it.Source, it.Category, it.SourceID)
				if shownKeys[k] {
					continue
				}
				shownKeys[k] = true
				annotatePossibleDuplicate(&it, titleIndex)
				resp.Related = append(resp.Related, it)
			}
		}

		// Với Novel từ RanobeDB: nếu series có anilist_id thì lấy thêm bản Anime, Manga từ AniList gộp vào nhóm Liên quan.
		// Nếu AniList lỗi thì chỉ báo nhẹ, vẫn giữ nguyên toàn bộ phần gợi ý của RanobeDB.
		if sourceName == "ranobedb" && a.anilist != nil {
			if ranobeAniListID == "" {
				ranobeAniListID = a.extractStoredRanobeDBAniListID(work.UUID)
			}
			if ranobeAniListID != "" {
				aniRelated, aniErr := a.anilist.GetRelatedWorks(ctx, "novel", ranobeAniListID)
				if aniErr != nil {
					notices = append(notices, "Không tải thêm được bản Anime/Manga từ AniList: "+gentleRecError(aniErr, "anilist"))
				} else if len(aniRelated) > 0 {
					aniExisting, _ := withStoreVal(a, func(store *db.Store) (map[string]bool, error) {
						return store.GetExistingSourceKeys("anilist")
					})
					for _, it := range aniRelated {
						// Chỉ gộp bản Anime và Manga từ AniList (Light Novel đã lấy từ RanobeDB để tránh trùng chéo).
						if it.Category != "anime" && it.Category != "manga" {
							continue
						}
						if aniExisting[it.Category+":"+it.SourceID] {
							continue
						}
						k := recItemKey(it.Source, it.Category, it.SourceID)
						if shownKeys[k] {
							continue
						}
						shownKeys[k] = true
						annotatePossibleDuplicate(&it, titleIndex)
						resp.Related = append(resp.Related, it)
					}
				}
			}
		}
	}

	// 2. Nhóm "Cùng tác giả/studio/hãng" (mới nhất trước, mỗi lần 12 bộ, không lặp nhóm Liên quan).
	// Nếu tác phẩm có nhiều đồng tác giả/studio và người đầu tiên không tìm thấy trên nguồn (ErrCreatorNotFound),
	// tự động thử lần lượt người kế tiếp trước khi báo không tìm thấy.
	if len(creatorCandidates) > 0 && hasCreatorFetcher {
		var (
			lastCreatorErr error
			matchedCreator bool
		)
		for idx, candName := range creatorCandidates {
			// Tôn trọng giới hạn AniList nếu số lượt còn lại thấp sau bước tải trước đó.
			if sourceName == "anilist" && a.anilist != nil && (idx > 0 || len(notices) == 0) {
				if rem := a.anilist.LastRateLimitRemaining(); rem >= 0 && rem <= 3 {
					_ = sleepWithContext(ctx, 2200*time.Millisecond)
				}
			}

			candShown := make(map[string]bool, len(shownKeys))
			for k, v := range shownKeys {
				candShown[k] = v
			}

			sess := &recSession{
				source:      sourceName,
				category:    work.Category,
				creatorName: candName,
				nextPage:    1,
				apiHasMore:  true,
				shownKeys:   candShown,
				updatedAt:   time.Now(),
			}

			items, hasMore, cErr := a.collectCreatorBatch(ctx, creatorFetcher, sess, existingKeys, aniListNovelMap)
			if cErr != nil {
				lastCreatorErr = cErr
				if errors.Is(cErr, sources.ErrCreatorNotFound) && idx < len(creatorCandidates)-1 {
					continue
				}
				break
			}

			for i := range items {
				annotatePossibleDuplicate(&items[i], titleIndex)
			}
			resp.CreatorName = candName
			resp.CreatorWorks = items
			resp.CreatorHasMore = hasMore
			a.saveRecSession(workUUID, sess)
			matchedCreator = true
			break
		}

		if !matchedCreator {
			a.deleteRecSession(workUUID)
			if lastCreatorErr != nil {
				notices = append(notices, gentleRecError(lastCreatorErr, sourceName))
			}
		}
	} else {
		a.deleteRecSession(workUUID)
	}

	if len(notices) > 0 {
		// Khử trùng thông báo lỗi giống nhau (vd cùng mất mạng ở cả 2 bước).
		seenNotice := map[string]bool{}
		uniq := make([]string, 0, len(notices))
		for _, n := range notices {
			if n != "" && !seenNotice[n] {
				seenNotice[n] = true
				uniq = append(uniq, n)
			}
		}
		resp.Notice = strings.Join(uniq, " ")
	}

	return resp, nil
}

// LoadMoreCreatorRecommendations tải thêm tối đa 12 bộ tiếp theo cho nhóm "Cùng tác giả/studio/hãng".
func (a *App) LoadMoreCreatorRecommendations(workUUID string) (LoadMoreRecommendationsResponse, error) {
	sess := a.getRecSession(workUUID)
	if sess == nil {
		return LoadMoreRecommendationsResponse{
			Items:   []sources.RecommendedItem{},
			HasMore: false,
		}, nil
	}

	adapter, err := a.adapterFor(sess.category, sess.source)
	if err != nil {
		return LoadMoreRecommendationsResponse{
			Items:   []sources.RecommendedItem{},
			HasMore: false,
			Notice:  gentleRecError(err, sess.source),
		}, nil
	}
	creatorFetcher, ok := adapter.(newestCreatorWorkFetcher)
	if !ok {
		return LoadMoreRecommendationsResponse{
			Items:   []sources.RecommendedItem{},
			HasMore: false,
			Notice:  fmt.Sprintf("Nguồn %s hiện chưa hỗ trợ tải thêm gợi ý.", sourceDisplayName(sess.source)),
		}, nil
	}

	existingKeys, aniListNovelMap, titleIndex, err := a.loadExistingLibraryKeys(sess.source)
	if err != nil {
		return LoadMoreRecommendationsResponse{}, err
	}

	ctx, cancel := context.WithTimeout(a.requestContext(), 30*time.Second)
	defer cancel()

	if sess.source == "anilist" && a.anilist != nil {
		if rem := a.anilist.LastRateLimitRemaining(); rem >= 0 && rem <= 2 {
			_ = sleepWithContext(ctx, 2200*time.Millisecond)
		}
	}

	items, hasMore, fetchErr := a.collectCreatorBatch(ctx, creatorFetcher, sess, existingKeys, aniListNovelMap)
	if fetchErr != nil && len(items) == 0 {
		return LoadMoreRecommendationsResponse{
			Items:   []sources.RecommendedItem{},
			HasMore: sess.apiHasMore || len(sess.buffer) > 0,
			Notice:  gentleRecError(fetchErr, sess.source),
		}, nil
	}
	sess.updatedAt = time.Now()
	a.saveRecSession(workUUID, sess)

	for i := range items {
		annotatePossibleDuplicate(&items[i], titleIndex)
	}

	out := LoadMoreRecommendationsResponse{
		Items:   items,
		HasMore: hasMore,
	}
	if fetchErr != nil {
		out.Notice = gentleRecError(fetchErr, sess.source)
	}
	return out, nil
}

func (a *App) loadExistingLibraryKeys(sourceName string) (map[string]bool, map[string]string, map[string]map[string]string, error) {
	existingKeys, err := withStoreVal(a, func(store *db.Store) (map[string]bool, error) {
		return store.GetExistingSourceKeys(sourceName)
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if sourceName == "anilist" {
		if rdbAniIDs, err := withStoreVal(a, func(store *db.Store) (map[string]bool, error) {
			return store.GetRanobeDBAniListIDs()
		}); err == nil {
			for aniID := range rdbAniIDs {
				existingKeys["novel:"+aniID] = true
			}
		}
	}
	var aniListNovelMap map[string]string
	if sourceName == "ranobedb" {
		aniListNovelMap, _ = withStoreVal(a, func(store *db.Store) (map[string]string, error) {
			return store.GetAniListNovelMap()
		})
	}
	titleIndex, err := withStoreVal(a, func(store *db.Store) (map[string]map[string]string, error) {
		return store.GetNormalizedTitleIndex()
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return existingKeys, aniListNovelMap, titleIndex, nil
}

func annotatePossibleDuplicate(it *sources.RecommendedItem, titleIndex map[string]map[string]string) {
	if it == nil || len(titleIndex) == 0 {
		return
	}
	catMap := titleIndex[it.Category]
	if len(catMap) == 0 {
		return
	}
	norm := db.NormalizeSearch(it.Title)
	if norm == "" {
		return
	}
	if matchTitle, ok := catMap[norm]; ok {
		it.PossibleDuplicateOf = matchTitle
	}
}

func isItemAlreadyInLibrary(it sources.RecommendedItem, existingKeys map[string]bool, aniListNovelMap map[string]string) bool {
	if existingKeys[it.Category+":"+it.SourceID] {
		return true
	}
	if it.Source == "ranobedb" && it.AniListID != "" && aniListNovelMap != nil {
		if _, exists := aniListNovelMap[it.AniListID]; exists {
			return true
		}
	}
	return false
}

func (a *App) collectCreatorBatch(
	ctx context.Context,
	fetcher newestCreatorWorkFetcher,
	sess *recSession,
	existingKeys map[string]bool,
	aniListNovelMap map[string]string,
) ([]sources.RecommendedItem, bool, error) {
	batch := make([]sources.RecommendedItem, 0, recommendationPageSize)

	// 1. Lấy từ buffer còn dư của lần tải trước (luôn lọc lại đề phòng người dùng mới thêm vào kho).
	if len(sess.buffer) > 0 {
		remaining := make([]sources.RecommendedItem, 0, len(sess.buffer))
		for _, it := range sess.buffer {
			k := recItemKey(it.Source, it.Category, it.SourceID)
			if sess.shownKeys[k] || isItemAlreadyInLibrary(it, existingKeys, aniListNovelMap) {
				continue
			}
			if len(batch) < recommendationPageSize {
				sess.shownKeys[k] = true
				batch = append(batch, it)
			} else {
				remaining = append(remaining, it)
			}
		}
		sess.buffer = remaining
	}

	// 2. Nếu chưa đủ 12 bộ và nguồn còn trang tiếp theo, gọi tối đa recMaxPagesPerClick trang.
	var lastErr error
	pagesFetched := 0
	for len(batch) < recommendationPageSize && sess.apiHasMore && pagesFetched < recMaxPagesPerClick {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		pageRes, err := fetcher.SearchCreatorWorksNewest(ctx, sess.category, sess.creatorName, sess.nextPage)
		if err != nil {
			lastErr = err
			break
		}
		pagesFetched++
		sess.nextPage++
		sess.apiHasMore = pageRes.HasMore

		// Đảm bảo sắp xếp mới nhất trước trong từng trang (năm giảm dần, thiếu năm xếp sau).
		sorted := append([]sources.RecommendedItem(nil), pageRes.Items...)
		sort.SliceStable(sorted, func(i, j int) bool {
			yi, yj := sorted[i].Year, sorted[j].Year
			if yi == nil && yj == nil {
				return false
			}
			if yi == nil {
				return false
			}
			if yj == nil {
				return true
			}
			return *yi > *yj
		})

		for _, it := range sorted {
			k := recItemKey(it.Source, it.Category, it.SourceID)
			if sess.shownKeys[k] || isItemAlreadyInLibrary(it, existingKeys, aniListNovelMap) {
				continue
			}
			if len(batch) < recommendationPageSize {
				sess.shownKeys[k] = true
				batch = append(batch, it)
			} else {
				sess.buffer = append(sess.buffer, it)
			}
		}
	}

	hasMore := len(sess.buffer) > 0 || sess.apiHasMore
	return batch, hasMore, lastErr
}

func (a *App) getRecSession(workUUID string) *recSession {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.recSessions == nil {
		return nil
	}
	sess, ok := a.recSessions[workUUID]
	if !ok {
		return nil
	}
	if time.Since(sess.updatedAt) >= recSessionTTL {
		delete(a.recSessions, workUUID)
		return nil
	}
	// Trả bản sao nông để caller dùng an toàn ngoài lock.
	cp := *sess
	cp.buffer = append([]sources.RecommendedItem(nil), sess.buffer...)
	cp.shownKeys = make(map[string]bool, len(sess.shownKeys))
	for k, v := range sess.shownKeys {
		cp.shownKeys[k] = v
	}
	return &cp
}

func (a *App) saveRecSession(workUUID string, sess *recSession) {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.recSessions == nil {
		a.recSessions = map[string]*recSession{}
	}
	now := time.Now()
	for k, v := range a.recSessions {
		if now.Sub(v.updatedAt) >= recSessionTTL {
			delete(a.recSessions, k)
		}
	}
	if len(a.recSessions) >= recMaxSessions {
		if _, exists := a.recSessions[workUUID]; !exists {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range a.recSessions {
				if oldestKey == "" || v.updatedAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.updatedAt
				}
			}
			if oldestKey != "" {
				delete(a.recSessions, oldestKey)
			}
		}
	}
	a.recSessions[workUUID] = sess
}

func (a *App) deleteRecSession(workUUID string) {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.recSessions != nil {
		delete(a.recSessions, workUUID)
	}
}
