package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"quill/internal/driver"
)

// 方格篩選列的條件運算子。
const (
	FilterEquals   = "eq"       // 等於
	FilterContains = "contains" // 包含
	FilterGreater  = "gt"       // 大於
	FilterBetween  = "between"  // 介於
	FilterIsNull   = "null"     // 是空的（NULL）
	// 儲存格右鍵「排除這個值」：不等於（NULL 的列保留）、不是空的
	FilterNotEquals = "ne"
	FilterNotNull   = "notnull"
)

// FilterCond 是一欄的篩選條件。值一律以參數傳入，不拼進 SQL。
type FilterCond struct {
	Column string `json:"column"`
	Op     string `json:"op"`
	Value  string `json:"value"`
	Value2 string `json:"value2"` // 介於的上限
}

// FilterSort 是排序欄位（點欄標題）。
type FilterSort struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc"`
}

// FilterRequest 描述「選取前 1000 個資料列」結果上方篩選列的狀態。
type FilterRequest struct {
	Object driver.ObjectRef `json:"object"`
	Conds  []FilterCond     `json:"conds"`
	Sort   []FilterSort     `json:"sort"`
}

// FilterQuery 是篩選列產生的語句與參數（前端可展開檢視 SQL，再以參數執行）。
type FilterQuery struct {
	SQL  string         `json:"sql"`
	Args map[string]any `json:"args"`
}

// likeEscape 跳脫 LIKE 的萬用字元（以 ! 為跳脫字元，MSSQL 與 SQLite 都適用）。
func likeEscape(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_", "[", "![")
	return r.Replace(s)
}

// buildFilter 組出 WHERE 與 ORDER BY；識別碼一律經 quote，值以 @f1、@f2… 參數傳入。
func buildFilter(quote func(string) string, conds []FilterCond, sorts []FilterSort) (where, orderBy string, args map[string]any, err error) {
	args = map[string]any{}
	n := 0
	param := func(v string) string {
		n++
		name := "f" + strconv.Itoa(n)
		args[name] = v
		return "@" + name
	}
	var parts []string
	for _, c := range conds {
		if c.Column == "" {
			continue
		}
		col := quote(c.Column)
		switch c.Op {
		case FilterEquals:
			parts = append(parts, col+" = "+param(c.Value))
		case FilterContains:
			parts = append(parts, col+" LIKE "+param("%"+likeEscape(c.Value)+"%")+" ESCAPE '!'")
		case FilterGreater:
			parts = append(parts, col+" > "+param(c.Value))
		case FilterBetween:
			parts = append(parts, col+" BETWEEN "+param(c.Value)+" AND "+param(c.Value2))
		case FilterIsNull:
			parts = append(parts, col+" IS NULL")
		case FilterNotEquals:
			parts = append(parts, "("+col+" <> "+param(c.Value)+" OR "+col+" IS NULL)")
		case FilterNotNull:
			parts = append(parts, col+" IS NOT NULL")
		default:
			return "", "", nil, driver.NewError(driver.CodeQuery, "不支援這個篩選條件。", "", fmt.Errorf("filter op %q", c.Op))
		}
	}
	var ords []string
	for _, s := range sorts {
		if s.Column == "" {
			continue
		}
		o := quote(s.Column)
		if s.Desc {
			o += " DESC"
		}
		ords = append(ords, o)
	}
	return strings.Join(parts, "\n   AND "), strings.Join(ords, ", "), args, nil
}

// FilterQuery 依篩選列的條件改寫「選取前 1000 個資料列」的 WHERE／ORDER BY。
func (s *QueryService) FilterQuery(ctx context.Context, windowID string, req FilterRequest) (FilterQuery, error) {
	w, err := s.window(windowID)
	if err != nil {
		return FilterQuery{}, err
	}
	where, orderBy, args, err := buildFilter(w.sess.QuoteIdent, req.Conds, req.Sort)
	if err != nil {
		return FilterQuery{}, err
	}
	text, err := w.sess.FilteredSelect(ctx, req.Object, where, orderBy)
	if err != nil {
		return FilterQuery{}, driver.AsUserError(err)
	}
	return FilterQuery{SQL: text, Args: args}, nil
}
