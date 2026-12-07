package service

import (
	"context"
	"fmt"

	"quill/internal/driver"
)

// ExportResults 把一個結果集匯出成 CSV（或 Tab 分隔文字），回傳寫入的資料列數。
// 結果完整保留在記憶體時直接寫出；超過方格列數上限時，重新執行產生這個結果集的批次並串流寫檔，
// 不受上限限制。會修改資料的批次不重新執行（避免重複寫入）。
func (s *QueryService) ExportResults(ctx context.Context, windowID, runID string, index int, path string) (int64, error) {
	w, err := s.window(windowID)
	if err != nil {
		return 0, err
	}
	w.mu.Lock()
	r := w.run
	busy := w.cancel != nil
	w.mu.Unlock()
	if r == nil || r.id != runID {
		return 0, driver.NewError(driver.CodeQuery, "這份結果已經過期。", "請重新執行查詢。", nil)
	}
	r.mu.RLock()
	if index < 0 || index >= len(r.results) {
		r.mu.RUnlock()
		return 0, driver.NewError(driver.CodeQuery, "找不到這個結果集。", "", fmt.Errorf("result index %d", index))
	}
	buf := r.results[index]
	complete := buf.done && buf.total == int64(len(buf.rows))
	if complete {
		defer r.mu.RUnlock()
		tw, err := createTableFile(path, buf.cols)
		if err != nil {
			return 0, err
		}
		for _, row := range buf.rows {
			tw.row(row)
		}
		return tw.rows, tw.close()
	}
	stmt, ordinal, cols := buf.stmt, buf.ordinal, buf.cols
	r.mu.RUnlock()

	if busy {
		return 0, driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請等待目前的查詢完成，或先取消執行查詢，再匯出。", nil)
	}
	if w.sess.HasWrites(stmt.Text) {
		return 0, driver.NewError(driver.CodeQuery, "這個結果來自會修改資料的批次，無法重新執行來匯出全部資料列。",
			"請把 SELECT 單獨放在一個批次（以 GO 分隔）執行後再匯出，或用「另存結果」儲存已讀取的資料列。", nil)
	}

	// 匯出期間視為執行中：可用「取消執行查詢」中止，也擋住同時執行其他查詢
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w.mu.Lock()
	if w.cancel != nil {
		w.mu.Unlock()
		return 0, driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請等待目前的查詢完成，或先取消執行查詢，再匯出。", nil)
	}
	w.cancel = cancel
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.cancel = nil
		w.mu.Unlock()
	}()

	tw, err := createTableFile(path, cols)
	if err != nil {
		return 0, err
	}
	sink := &exportSink{want: ordinal, tw: tw}
	err = w.sess.Execute(ctx, stmt, sink)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil && !sink.found {
		err = driver.NewError(driver.CodeQuery, "重新執行時沒有產生這個結果集。", "資料或指令碼可能已變更，請重新執行查詢後再匯出。", nil)
	}
	if err != nil {
		tw.abort()
		if ctx.Err() != nil {
			return 0, driver.NewError(driver.CodeCanceled, "已取消匯出。", "", ctx.Err())
		}
		return 0, driver.AsUserError(err)
	}
	return tw.rows, tw.close()
}

// exportSink 只把第 want 個結果集寫入檔案，其他結果集與訊息略過。
type exportSink struct {
	want  int
	seen  int
	cur   bool
	found bool
	tw    *tableFile
}

func (e *exportSink) BeginResultSet([]driver.Column) {
	e.cur = e.seen == e.want
	if e.cur {
		e.found = true
	}
	e.seen++
}

func (e *exportSink) Rows(batch [][]any) {
	if !e.cur {
		return
	}
	for _, row := range batch {
		e.tw.row(row)
	}
}

func (e *exportSink) Message(driver.Message) {}

func (e *exportSink) EndResultSet(int64) { e.cur = false }
