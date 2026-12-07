package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"quill/internal/driver"
)

// 「找這個值在哪裡」：搜尋整個資料庫的文字欄位。
//
// 前端先呼叫 SearchPlan 取得要搜尋的資料表與總列數（太大時先警告），
// 再逐一呼叫 SearchTable，可顯示進度並隨時取消。

// SearchLargeRows 是需要先警告的總資料列數。
const SearchLargeRows = 1_000_000

// SearchTarget 是一個要搜尋的資料表與其文字欄位。
type SearchTarget struct {
	Table   driver.ObjectRef `json:"table"`
	Label   string           `json:"label"`
	Columns []string         `json:"columns"`
	Rows    *int64           `json:"rows,omitempty"` // 估計的資料列數；未知時為 nil
}

// SearchPlanResult 是 SearchPlan 的結果。
type SearchPlanResult struct {
	Targets   []SearchTarget `json:"targets"`
	TotalRows int64          `json:"totalRows"`
	// Large 表示資料量大，搜尋前應先警告使用者。
	Large bool `json:"large"`
}

// SearchHit 是一個欄位中符合的資料列數。
type SearchHit struct {
	Column string `json:"column"`
	Count  int64  `json:"count"`
}

// SearchPlan 列出資料庫中有文字欄位的資料表（不含檢視，避免重複計算）與估計的資料列數。
func (e *ExplorerService) SearchPlan(ctx context.Context, serverID, database string) (SearchPlanResult, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return SearchPlanResult{}, err
	}
	cat, err := sess.Catalog(ctx, database)
	if err != nil {
		return SearchPlanResult{}, driver.AsUserError(err)
	}
	rows := map[string]*int64{}
	tables := driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderTables, Database: database}
	if objs, err := sess.Details(ctx, tables); err == nil {
		for _, o := range objs {
			rows[o.Ref.Schema+"\x00"+o.Ref.Name] = o.Rows
		}
	} else if errors.Is(err, context.Canceled) {
		return SearchPlanResult{}, driver.AsUserError(err)
	}
	out := SearchPlanResult{Targets: []SearchTarget{}}
	for _, o := range cat {
		if o.Kind != driver.KindTable {
			continue
		}
		var cols []string
		for _, c := range o.Columns {
			if c.Text {
				cols = append(cols, c.Name)
			}
		}
		if len(cols) == 0 {
			continue
		}
		label := o.Name
		if o.Schema != "" {
			label = o.Schema + "." + o.Name
		}
		t := SearchTarget{
			Table:   driver.ObjectRef{Kind: driver.KindTable, Database: database, Schema: o.Schema, Name: o.Name},
			Label:   label,
			Columns: cols,
			Rows:    rows[o.Schema+"\x00"+o.Name],
		}
		if t.Rows != nil {
			out.TotalRows += *t.Rows
		}
		out.Targets = append(out.Targets, t)
	}
	out.Large = out.TotalRows > SearchLargeRows
	return out, nil
}

// likePattern 把要找的值轉成 LIKE 樣式（跳脫字元為 \）：contains 時前後加 %。
// %、_、[ 與 \ 本身都加上跳脫，才會被當成一般字元。
func likePattern(value string, contains bool) string {
	var b strings.Builder
	if contains {
		b.WriteByte('%')
	}
	for _, r := range value {
		switch r {
		case '\\', '%', '_', '[':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	if contains {
		b.WriteByte('%')
	}
	return b.String()
}

// tableSource 以識別碼引用組出資料表的完整名稱（資料庫.結構描述.名稱，空的部分略過）。
func tableSource(t driver.ObjectRef, quote func(string) string) string {
	var parts []string
	for _, p := range []string{t.Database, t.Schema, t.Name} {
		if p != "" {
			parts = append(parts, quote(p))
		}
	}
	return strings.Join(parts, ".")
}

// buildSearchSQL 組出計算各欄位符合列數的 SELECT；值以 @v 參數帶入，識別碼一律引用。
func buildSearchSQL(t SearchTarget, quote func(string) string) string {
	sums := make([]string, len(t.Columns))
	conds := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		cond := quote(c) + ` LIKE @v ESCAPE '\'`
		conds[i] = cond
		sums[i] = "SUM(CASE WHEN " + cond + " THEN 1 ELSE 0 END)"
	}
	return "SELECT " + strings.Join(sums, ", ") + "\nFROM " + tableSource(t.Table, quote) +
		"\nWHERE " + strings.Join(conds, " OR ")
}

// SearchTable 搜尋一個資料表的文字欄位，回傳有符合資料的欄位與列數。
// contains 為 false 時只找完全相同的值。
func (e *ExplorerService) SearchTable(ctx context.Context, serverID string, t SearchTarget, value string, contains bool) ([]SearchHit, error) {
	if value == "" {
		return nil, driver.NewError(driver.CodeQuery, "請輸入要找的值。", "", nil)
	}
	if len(t.Columns) == 0 {
		return []SearchHit{}, nil
	}
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	sink := &collectSink{}
	st := driver.Statement{Text: buildSearchSQL(t, sess.QuoteIdent), StartLine: 1,
		Args: map[string]any{"v": likePattern(value, contains)}}
	if err := sess.Execute(ctx, st, sink); err != nil {
		return nil, driver.AsUserError(err)
	}
	if sink.err != nil {
		return nil, sink.err
	}
	hits := []SearchHit{}
	if len(sink.rows) == 0 {
		return hits, nil
	}
	for i, v := range sink.rows[0] {
		if n := toInt64(v); n > 0 && i < len(t.Columns) {
			hits = append(hits, SearchHit{Column: t.Columns[i], Count: n})
		}
	}
	return hits, nil
}

// SearchScript 產生列出符合資料列的 SELECT（開新查詢視窗執行；值以常值寫入，使用者看得到也能修改）。
func (e *ExplorerService) SearchScript(ctx context.Context, serverID string, t driver.ObjectRef, column, value string, contains bool) (string, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	return "SELECT *\nFROM " + tableSource(t, sess.QuoteIdent) + "\nWHERE " + sess.QuoteIdent(column) +
		" LIKE " + sess.Literal(likePattern(value, contains)) + ` ESCAPE '\'`, nil
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	case []byte:
		i, _ := strconv.ParseInt(string(n), 10, 64)
		return i
	}
	return 0
}

// collectSink 收集第一個結果集的資料列；錯誤訊息轉為錯誤。
type collectSink struct {
	rows [][]any
	sets int
	err  error
}

func (c *collectSink) BeginResultSet([]driver.Column) { c.sets++ }
func (c *collectSink) Rows(batch [][]any) {
	if c.sets == 1 {
		c.rows = append(c.rows, batch...)
	}
}
func (c *collectSink) Message(m driver.Message) {
	if m.Kind == driver.MsgError && c.err == nil {
		c.err = driver.NewError(driver.CodeQuery, m.Text, "", fmt.Errorf("%s", firstNonEmpty(m.Detail, m.Text)))
	}
}
func (c *collectSink) EndResultSet(int64) {}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
