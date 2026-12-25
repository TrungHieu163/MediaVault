package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"mediavault/internal/db"
	"mediavault/internal/sources"
)

const (
	// MaxBatchAddLines là giới hạn số dòng tối đa cho mỗi lần thêm hàng loạt.
	MaxBatchAddLines   = 50
	maxBatchCandidates = 8
)

var (
	batchAniListGap    = 2200 * time.Millisecond
	batchAniListLowGap = 5 * time.Second
	batchRanobeDBGap   = 1100 * time.Millisecond
	batchRAWGGap       = 350 * time.Millisecond
)

// BatchProgressEvent gửi tiến độ tìm kiếm hoặc thêm hàng loạt qua sự kiện Wails "batch:progress".
type BatchProgressEvent struct {
	Phase     string `json:"phase"` // "search" | "commit"
	Current   int    `json:"current"`
	Total     int    `json:"total"`
	Query     string `json:"query"`
	Message   string `json:"message"`
	Succeeded int    `json:"succeeded"`
	Skipped   int    `json:"skipped"`
	Failed    int    `json:"failed"`
}

// BatchSearchRow chứa kết quả tìm kiếm của 1 dòng tên người dùng dán vào.
type BatchSearchRow struct {
	Index       int                  `json:"index"`
	Query       string               `json:"query"`
	Results     []sources.SearchItem `json:"results"`
	SearchError string               `json:"searchError"`
	Canceled    bool                 `json:"canceled"`
}

// BatchSearchResponse là kết quả toàn bộ bước tìm kiếm hàng loạt để hiển thị bảng duyệt.
type BatchSearchResponse struct {
	Category string           `json:"category"`
	Source   string           `json:"source"`
	Total    int              `json:"total"`
	Canceled bool             `json:"canceled"`
	Rows     []BatchSearchRow `json:"rows"`
}

// BatchCommitRow mô tả lựa chọn cuối cùng của người dùng cho từng dòng trong bảng duyệt.
type BatchCommitRow struct {
	Index           int      `json:"index"`
	Query           string   `json:"query"`
	Action          string   `json:"action"` // "source" | "manual" | "skip"
	Category        string   `json:"category"`
	Status          string   `json:"status"`
	Source          string   `json:"source"`
	SourceID        string   `json:"sourceId"`
	Title           string   `json:"title"` // tên dùng cho chế độ "manual" (hoặc tên hiển thị báo cáo)
	PlayedPlatforms []string `json:"playedPlatforms"`
}

// BatchCommitRequest là danh sách các dòng đã duyệt người dùng bấm Xác nhận thêm.
type BatchCommitRequest struct {
	Category          string           `json:"category"`
	MarkCompletedFull bool             `json:"markCompletedFull"`
	Rows              []BatchCommitRow `json:"rows"`
}

// BatchCommitItemResult lưu kết quả thực tế của từng dòng sau khi thêm hàng loạt.
type BatchCommitItemResult struct {
	Index    int    `json:"index"`
	Query    string `json:"query"`
	Title    string `json:"title"`
	Outcome  string `json:"outcome"` // "added" | "skipped" | "failed"
	WorkUUID string `json:"workUuid"`
	Error    string `json:"error"`
}

// BatchCommitResult là báo cáo tổng kết cuối cùng: số thành công, bỏ qua, lỗi.
type BatchCommitResult struct {
	Total    int                     `json:"total"`
	Added    int                     `json:"added"`
	Skipped  int                     `json:"skipped"`
	Failed   int                     `json:"failed"`
	Canceled bool                    `json:"canceled"`
	Items    []BatchCommitItemResult `json:"items"`
}

// ParseBatchLines làm sạch danh sách dòng tên người dùng dán (bỏ dòng trống) và kiểm tra giới hạn 50 dòng.
func ParseBatchLines(rawLines []string) ([]string, error) {
	cleaned := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		// Hỗ trợ trường hợp chuỗi có chứa xuống dòng bên trong.
		for _, part := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
			line := strings.TrimSpace(part)
			if line != "" {
				cleaned = append(cleaned, line)
			}
		}
	}
	if len(cleaned) == 0 {
		return nil, fmt.Errorf("vui lòng dán ít nhất 1 tên tác phẩm (mỗi dòng một bộ)")
	}
	if len(cleaned) > MaxBatchAddLines {
		return nil, fmt.Errorf("chỉ hỗ trợ tối đa %d dòng mỗi lần (bạn đang nhập %d dòng)", MaxBatchAddLines, len(cleaned))
	}
	return cleaned, nil
}

// CancelBatchAdd hủy ngang tiến trình tìm kiếm hoặc thêm hàng loạt đang chạy (nếu có).
func (a *App) CancelBatchAdd() {
	a.batchMu.Lock()
	cancel := a.batchCancel
	a.batchMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) beginBatchTask() (context.Context, func(), error) {
	a.batchMu.Lock()
	if a.batchCancel != nil {
		a.batchMu.Unlock()
		return nil, nil, fmt.Errorf("đang có một tiến trình thêm hàng loạt đang chạy")
	}
	ctx, cancel := context.WithCancel(a.requestContext())
	a.batchCancel = cancel
	a.batchMu.Unlock()

	cleanup := func() {
		cancel()
		a.batchMu.Lock()
		a.batchCancel = nil
		a.batchMu.Unlock()
	}
	return ctx, cleanup, nil
}

func (a *App) emitBatchProgress(ev BatchProgressEvent) {
	if appCtx := a.getCtx(); appCtx != nil {
		runtime.EventsEmit(appCtx, "batch:progress", ev)
	}
}

func (a *App) waitForBatchRateLimit(
	ctx context.Context,
	sourceName string,
	lastCallAt time.Time,
	phase string,
	current int,
	total int,
	query string,
	succeeded, skipped, failed int,
) bool {
	if lastCallAt.IsZero() {
		return ctx.Err() == nil
	}

	minGap := batchRAWGGap
	waitMsg := "Đang giãn cách lượt gọi RAWG..."
	switch sourceName {
	case "anilist":
		minGap = batchAniListGap
		waitMsg = "Đang giãn cách lượt gọi AniList..."
		if a.anilist != nil {
			if rem := a.anilist.LastRateLimitRemaining(); rem >= 0 && rem <= 2 {
				minGap = batchAniListLowGap
			}
		}
	case "ranobedb":
		minGap = batchRanobeDBGap
		waitMsg = "Đang giãn cách lượt gọi RanobeDB..."
	}

	wait := minGap - time.Since(lastCallAt)
	if wait <= 0 {
		return ctx.Err() == nil
	}

	a.emitBatchProgress(BatchProgressEvent{
		Phase:     phase,
		Current:   current,
		Total:     total,
		Query:     query,
		Message:   waitMsg,
		Succeeded: succeeded,
		Skipped:   skipped,
		Failed:    failed,
	})
	return sleepWithContext(ctx, wait)
}

// BatchSearchNames tìm kiếm lần lượt từng tên trong danh sách (tối đa 50 dòng), có giãn cách API,
// đẩy tiến độ qua sự kiện "batch:progress" và cho phép hủy giữa chừng. Không ghi gì vào database.
// Với mục Novel: sourceName trống hoặc "anilist" sẽ dùng AniList; truyền "ranobedb" để tìm trên RanobeDB.
func (a *App) BatchSearchNames(category, sourceName string, lines []string) (BatchSearchResponse, error) {
	cleaned, err := ParseBatchLines(lines)
	if err != nil {
		return BatchSearchResponse{}, err
	}

	// Kiểm tra adapter & API key ngay từ đầu (vd thiếu RAWG API key thì báo ngay, không chạy 50 dòng lỗi).
	adapter, err := a.adapterFor(category, sourceName)
	if err != nil {
		return BatchSearchResponse{}, err
	}
	resolvedSource := adapter.Name()

	ctx, cleanup, err := a.beginBatchTask()
	if err != nil {
		return BatchSearchResponse{}, err
	}
	defer cleanup()

	res := BatchSearchResponse{
		Category: category,
		Source:   resolvedSource,
		Total:    len(cleaned),
		Rows:     make([]BatchSearchRow, 0, len(cleaned)),
	}

	var lastCallAt time.Time
	foundCount := 0
	errCount := 0

	for i, q := range cleaned {
		if ctx.Err() != nil {
			res.Canceled = true
			break
		}

		if !a.waitForBatchRateLimit(ctx, resolvedSource, lastCallAt, "search", i, len(cleaned), q, foundCount, 0, errCount) {
			res.Canceled = true
			break
		}

		a.emitBatchProgress(BatchProgressEvent{
			Phase:     "search",
			Current:   i + 1,
			Total:     len(cleaned),
			Query:     q,
			Message:   "Đang tìm trên nguồn...",
			Succeeded: foundCount,
			Failed:    errCount,
		})

		itemCtx, itemCancel := context.WithTimeout(ctx, 25*time.Second)
		items, callErr := a.searchSourceCtx(itemCtx, category, resolvedSource, q, 1)
		itemCancel()

		// Nếu nguồn báo HTTP 429, chờ theo Retry-After rồi thử lại 1 lần.
		var rlErr *sources.RateLimitError
		if callErr != nil && errors.As(callErr, &rlErr) && ctx.Err() == nil {
			wait := rlErr.RetryAfter
			if wait < 3*time.Second {
				wait = 3 * time.Second
			}
			if wait > 65*time.Second {
				wait = 65 * time.Second
			}
			a.emitBatchProgress(BatchProgressEvent{
				Phase:     "search",
				Current:   i + 1,
				Total:     len(cleaned),
				Query:     q,
				Message:   fmt.Sprintf("Nguồn đang giới hạn lượt gọi, chờ %d giây rồi thử lại...", int(wait.Seconds())),
				Succeeded: foundCount,
				Failed:    errCount,
			})
			if !sleepWithContext(ctx, wait) {
				res.Canceled = true
				break
			}
			retryCtx, retryCancel := context.WithTimeout(ctx, 25*time.Second)
			items, callErr = a.searchSourceCtx(retryCtx, category, resolvedSource, q, 1)
			retryCancel()
		}

		lastCallAt = time.Now()

		if ctx.Err() != nil {
			res.Canceled = true
			break
		}

		row := BatchSearchRow{
			Index:   i,
			Query:   q,
			Results: []sources.SearchItem{},
		}
		if callErr != nil {
			row.SearchError = callErr.Error()
			errCount++
		} else {
			if len(items) > maxBatchCandidates {
				items = items[:maxBatchCandidates]
			}
			row.Results = items
			if len(items) > 0 {
				foundCount++
			}
		}
		res.Rows = append(res.Rows, row)

		a.emitBatchProgress(BatchProgressEvent{
			Phase:     "search",
			Current:   i + 1,
			Total:     len(cleaned),
			Query:     q,
			Succeeded: foundCount,
			Failed:    errCount,
		})
	}

	// Nếu người dùng hủy giữa chừng, giữ lại các dòng chưa kịp tìm với cờ Canceled=true
	// để bảng duyệt vẫn minh bạch (mặc định bỏ qua, người dùng vẫn có thể chọn thêm tay nếu muốn).
	if res.Canceled && len(res.Rows) < len(cleaned) {
		for i := len(res.Rows); i < len(cleaned); i++ {
			res.Rows = append(res.Rows, BatchSearchRow{
				Index:    i,
				Query:    cleaned[i],
				Results:  []sources.SearchItem{},
				Canceled: true,
			})
		}
	}

	return res, nil
}

// BatchCommitAdd thêm hàng loạt các dòng đã được người dùng duyệt và xác nhận.
// Dùng lại hoàn toàn logic AddWorkFromSource (tải chi tiết + ảnh bìa) và CreateManualWork hiện có.
// Lỗi ở một dòng không bao giờ làm hỏng hoặc dừng các dòng khác.
func (a *App) BatchCommitAdd(req BatchCommitRequest) (BatchCommitResult, error) {
	if len(req.Rows) == 0 {
		return BatchCommitResult{}, fmt.Errorf("không có dòng nào để thêm")
	}
	if len(req.Rows) > MaxBatchAddLines {
		return BatchCommitResult{}, fmt.Errorf("vượt quá giới hạn %d dòng mỗi lần", MaxBatchAddLines)
	}

	ctx, cleanup, err := a.beginBatchTask()
	if err != nil {
		return BatchCommitResult{}, err
	}
	defer cleanup()

	res := BatchCommitResult{
		Total: len(req.Rows),
		Items: make([]BatchCommitItemResult, 0, len(req.Rows)),
	}

	var lastSourceCallAt time.Time

	for i, row := range req.Rows {
		if ctx.Err() != nil {
			res.Canceled = true
			break
		}

		cat := strings.ToLower(strings.TrimSpace(row.Category))
		if cat == "" {
			cat = strings.ToLower(strings.TrimSpace(req.Category))
		}
		displayTitle := strings.TrimSpace(row.Title)
		if displayTitle == "" {
			displayTitle = strings.TrimSpace(row.Query)
		}

		switch strings.ToLower(strings.TrimSpace(row.Action)) {
		case "", "skip":
			res.Skipped++
			res.Items = append(res.Items, BatchCommitItemResult{
				Index:   row.Index,
				Query:   row.Query,
				Title:   displayTitle,
				Outcome: "skipped",
			})
			a.emitBatchProgress(BatchProgressEvent{
				Phase:     "commit",
				Current:   i + 1,
				Total:     len(req.Rows),
				Query:     displayTitle,
				Message:   "Bỏ qua",
				Succeeded: res.Added,
				Skipped:   res.Skipped,
				Failed:    res.Failed,
			})

		case "manual":
			a.emitBatchProgress(BatchProgressEvent{
				Phase:     "commit",
				Current:   i + 1,
				Total:     len(req.Rows),
				Query:     displayTitle,
				Message:   "Đang thêm thủ công...",
				Succeeded: res.Added,
				Skipped:   res.Skipped,
				Failed:    res.Failed,
			})

			detail, addErr := withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
				return store.CreateManualWork(db.CreateManualWorkInput{
					Category:  cat,
					Status:    row.Status,
					Title:     displayTitle,
					Platforms: row.PlayedPlatforms,
				})
			})
			if addErr != nil {
				res.Failed++
				res.Items = append(res.Items, BatchCommitItemResult{
					Index:   row.Index,
					Query:   row.Query,
					Title:   displayTitle,
					Outcome: "failed",
					Error:   addErr.Error(),
				})
			} else {
				var markErr error
				if req.MarkCompletedFull && row.Status == "completed" && cat != "game" {
					var marked db.WorkDetail
					marked, markErr = withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
						return store.MarkWorkProgressComplete(detail.UUID)
					})
					if markErr == nil {
						detail = marked
					}
				}
				res.Added++
				itemRes := BatchCommitItemResult{
					Index:    row.Index,
					Query:    row.Query,
					Title:    detail.Title,
					Outcome:  "added",
					WorkUUID: detail.UUID,
				}
				if markErr != nil {
					itemRes.Error = fmt.Sprintf("Đã thêm nhưng không đánh dấu tiến độ hết được: %v", markErr)
				}
				res.Items = append(res.Items, itemRes)
			}

		case "source":
			rowSource := strings.ToLower(strings.TrimSpace(row.Source))
			if rowSource == "" {
				if cat == "game" {
					rowSource = "rawg"
				} else {
					rowSource = "anilist"
				}
			}

			if !a.waitForBatchRateLimit(ctx, rowSource, lastSourceCallAt, "commit", i, len(req.Rows), displayTitle, res.Added, res.Skipped, res.Failed) {
				res.Canceled = true
				break
			}

			a.emitBatchProgress(BatchProgressEvent{
				Phase:     "commit",
				Current:   i + 1,
				Total:     len(req.Rows),
				Query:     displayTitle,
				Message:   "Đang tải chi tiết và ảnh bìa...",
				Succeeded: res.Added,
				Skipped:   res.Skipped,
				Failed:    res.Failed,
			})

			addReq := AddFromSourceRequest{
				Category:        cat,
				Status:          row.Status,
				Source:          rowSource,
				SourceID:        strings.TrimSpace(row.SourceID),
				PlayedPlatforms: row.PlayedPlatforms,
			}

			itemCtx, itemCancel := context.WithTimeout(ctx, 30*time.Second)
			detail, addErr := a.addWorkFromSourceCtx(itemCtx, addReq)
			itemCancel()

			// Xử lý HTTP 429 cho AniList bằng Retry-After (thử lại 1 lần).
			var rlErr *sources.RateLimitError
			if addErr != nil && errors.As(addErr, &rlErr) && ctx.Err() == nil {
				wait := rlErr.RetryAfter
				if wait < 3*time.Second {
					wait = 3 * time.Second
				}
				if wait > 65*time.Second {
					wait = 65 * time.Second
				}
				a.emitBatchProgress(BatchProgressEvent{
					Phase:     "commit",
					Current:   i + 1,
					Total:     len(req.Rows),
					Query:     displayTitle,
					Message:   fmt.Sprintf("AniList giới hạn lượt gọi, chờ %d giây rồi thử lại...", int(wait.Seconds())),
					Succeeded: res.Added,
					Skipped:   res.Skipped,
					Failed:    res.Failed,
				})
				if !sleepWithContext(ctx, wait) {
					res.Canceled = true
					break
				}
				retryCtx, retryCancel := context.WithTimeout(ctx, 30*time.Second)
				detail, addErr = a.addWorkFromSourceCtx(retryCtx, addReq)
				retryCancel()
			}

			lastSourceCallAt = time.Now()

			// Nếu đã thêm thành công vào DB (addErr == nil), phải hoàn tất MarkWorkProgressComplete
			// và ghi nhận vào res.Items TRƯỚC khi kiểm tra ctx.Err() để thoát vòng lặp.
			if addErr == nil {
				var markErr error
				if req.MarkCompletedFull && row.Status == "completed" && cat != "game" {
					var marked db.WorkDetail
					marked, markErr = withStoreVal(a, func(store *db.Store) (db.WorkDetail, error) {
						return store.MarkWorkProgressComplete(detail.UUID)
					})
					if markErr == nil {
						detail = marked
					}
				}
				res.Added++
				itemRes := BatchCommitItemResult{
					Index:    row.Index,
					Query:    row.Query,
					Title:    detail.Title,
					Outcome:  "added",
					WorkUUID: detail.UUID,
				}
				if markErr != nil {
					itemRes.Error = fmt.Sprintf("Đã thêm nhưng không đánh dấu tiến độ hết được: %v", markErr)
				}
				res.Items = append(res.Items, itemRes)
				if ctx.Err() != nil {
					res.Canceled = true
				}
			} else if ctx.Err() != nil {
				res.Canceled = true
				break
			} else {
				res.Failed++
				res.Items = append(res.Items, BatchCommitItemResult{
					Index:   row.Index,
					Query:   row.Query,
					Title:   displayTitle,
					Outcome: "failed",
					Error:   addErr.Error(),
				})
			}

		default:
			res.Failed++
			res.Items = append(res.Items, BatchCommitItemResult{
				Index:   row.Index,
				Query:   row.Query,
				Title:   displayTitle,
				Outcome: "failed",
				Error:   fmt.Sprintf("hành động không hợp lệ: %q", row.Action),
			})
		}

		if res.Canceled {
			break
		}

		a.emitBatchProgress(BatchProgressEvent{
			Phase:     "commit",
			Current:   i + 1,
			Total:     len(req.Rows),
			Query:     displayTitle,
			Succeeded: res.Added,
			Skipped:   res.Skipped,
			Failed:    res.Failed,
		})
	}

	return res, nil
}
