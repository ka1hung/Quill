package service

import (
	"context"
	"regexp"
	"sync/atomic"

	"quill/internal/driver"
	"quill/internal/store"
)

// HistoryService 提供查詢歷史與查詢視窗內容的自動保存。
type HistoryService struct {
	store *store.Store
	// keepPassword 為 true 時含 PASSWORD 的語句也記錄（預設不記錄；選項由前端設定）。
	keepPassword atomic.Bool
}

// passwordRe：含 PASSWORD 的語句（CREATE LOGIN … WITH PASSWORD 等）不寫入歷史，避免密碼落地。
var passwordRe = regexp.MustCompile(`(?i)\bPASSWORD\b`)

// maxHistorySQL：超過此長度的指令碼不記錄（大量 INSERT 腳本只會塞爆歷史）。
const maxHistorySQL = 1 << 20

// NewHistoryService 建立服務並掛上查詢執行結束的紀錄。
func NewHistoryService(st *store.Store, q *QueryService) *HistoryService {
	h := &HistoryService{store: st}
	q.onRun = h.record
	return h
}

func (h *HistoryService) record(r RunRecord) {
	if r.Canceled || len(r.SQL) > maxHistorySQL || (!h.keepPassword.Load() && passwordRe.MatchString(r.SQL)) {
		return
	}
	_ = h.store.AddHistory(context.Background(), store.HistoryEntry{
		Driver: r.Info.Driver, Server: r.Info.Server, User: r.Info.User, Database: r.Info.Database,
		SQL: r.SQL, ElapsedMs: r.Elapsed.Milliseconds(), Rows: r.Rows, OK: r.OK,
	})
}

// SetSkipPassword 設定選項「不記錄含 PASSWORD 的語句」（預設開啟）。
func (h *HistoryService) SetSkipPassword(on bool) { h.keepPassword.Store(!on) }

// History 搜尋查詢歷史（新的在前）。
func (h *HistoryService) History(ctx context.Context, query string, offset, limit int) ([]store.HistoryEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	out, err := h.store.History(ctx, query, offset, limit)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return out, nil
}

// ClearHistory 清除所有查詢歷史。
func (h *HistoryService) ClearHistory(ctx context.Context) error {
	if err := h.store.ClearHistory(ctx); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// SaveDraft 自動保存一個查詢視窗的內容。
func (h *HistoryService) SaveDraft(ctx context.Context, d store.Draft) error {
	if err := h.store.PutDraft(ctx, d); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// DeleteDraft 使用者關閉查詢視窗後刪除其自動保存的內容。
func (h *HistoryService) DeleteDraft(ctx context.Context, key string) error {
	if err := h.store.DeleteDraft(ctx, key); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// Drafts 回傳上次未關閉的查詢視窗內容（程式啟動時還原）。
func (h *HistoryService) Drafts(ctx context.Context) ([]store.Draft, error) {
	out, err := h.store.Drafts(ctx)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return out, nil
}
