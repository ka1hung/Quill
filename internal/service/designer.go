package service

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"quill/internal/driver"
)

// DesignTable 是查詢設計工具中加入的資料表；Alias 在設計中唯一（同一資料表加兩次時為 T1、T2…）。
type DesignTable struct {
	Alias  string `json:"alias"`
	Schema string `json:"schema,omitempty"`
	Name   string `json:"name"`
}

// DesignJoin 是兩個資料表之間的關聯（拖線建立）。Type：inner、left（保留 Left 的所有資料列）、right、full。
type DesignJoin struct {
	Left        string `json:"left"`
	LeftColumn  string `json:"leftColumn"`
	Right       string `json:"right"`
	RightColumn string `json:"rightColumn"`
	Type        string `json:"type"`
}

// DesignColumn 是準則窗格的一列。
type DesignColumn struct {
	Table     string `json:"table"` // 資料表別名
	Column    string `json:"column"`
	Alias     string `json:"alias,omitempty"`
	Output    bool   `json:"output"`
	SortType  string `json:"sortType,omitempty"` // asc、desc
	SortOrder int    `json:"sortOrder,omitempty"`
	FilterOp  string `json:"filterOp,omitempty"` // =、<>、>、>=、<、<=、LIKE、NOT LIKE、IS NULL、IS NOT NULL
	Filter    string `json:"filter,omitempty"`   // 篩選值（以常值寫入，數字不加引號）
}

// QueryDesign 是查詢設計工具的內容。
type QueryDesign struct {
	Tables   []DesignTable  `json:"tables"`
	Joins    []DesignJoin   `json:"joins,omitempty"`
	Columns  []DesignColumn `json:"columns,omitempty"`
	Distinct bool           `json:"distinct,omitempty"`
}

var (
	designOps = map[string]bool{"=": true, "<>": true, ">": true, ">=": true, "<": true, "<=": true,
		"LIKE": true, "NOT LIKE": true, "IS NULL": true, "IS NOT NULL": true}
	numberLit = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
)

func designErr(msg string) error {
	return driver.NewError(driver.CodeQuery, msg, "", nil)
}

// BuildDesignSQL 依設計產生 SELECT 語句。識別碼以 quote 引用；篩選值以 literal 寫成常值
// （產生的是給使用者檢視、可修改後再執行的文字，不是在背後執行的查詢）。
// 沒有關聯到其他資料表的資料表以 CROSS JOIN 加入（同 SSMS）。
func BuildDesignSQL(d QueryDesign, quote func(string) string, literal func(any) string) (string, error) {
	if len(d.Tables) == 0 {
		return "", nil
	}
	tables := map[string]DesignTable{}
	for _, t := range d.Tables {
		if t.Alias == "" || t.Name == "" || tables[t.Alias].Name != "" {
			return "", designErr("資料表別名空白或重複。")
		}
		tables[t.Alias] = t
	}
	multi := len(d.Tables) > 1
	ref := func(alias, col string) string {
		if multi {
			return quote(alias) + "." + quote(col)
		}
		return quote(col)
	}
	source := func(t DesignTable) string {
		s := quote(t.Name)
		if t.Schema != "" {
			s = quote(t.Schema) + "." + s
		}
		if t.Alias != t.Name {
			s += " AS " + quote(t.Alias)
		}
		return s
	}

	// SELECT 清單
	var sel []string
	for _, c := range d.Columns {
		if _, ok := tables[c.Table]; !ok {
			return "", designErr("資料行參考了不存在的資料表。")
		}
		if !c.Output {
			continue
		}
		s := ref(c.Table, c.Column)
		if c.Alias != "" && c.Alias != c.Column {
			s += " AS " + quote(c.Alias)
		}
		sel = append(sel, s)
	}
	var b strings.Builder
	b.WriteString("SELECT ")
	if d.Distinct {
		b.WriteString("DISTINCT ")
	}
	if len(sel) == 0 {
		b.WriteString("*")
	} else {
		b.WriteString(strings.Join(sel, ", "))
	}

	// FROM：從第一個資料表開始，逐一加入與已加入資料表有關聯的資料表
	for _, j := range d.Joins {
		if _, ok := tables[j.Left]; !ok {
			return "", designErr("關聯參考了不存在的資料表。")
		}
		if _, ok := tables[j.Right]; !ok {
			return "", designErr("關聯參考了不存在的資料表。")
		}
	}
	in := map[string]bool{d.Tables[0].Alias: true}
	used := make([]bool, len(d.Joins))
	b.WriteString("\nFROM " + source(d.Tables[0]))
	for len(in) < len(d.Tables) {
		next, kind := "", ""
		var conds []string
		for i, j := range d.Joins {
			if used[i] {
				continue
			}
			var t string
			typ := j.Type
			switch {
			case in[j.Left] && !in[j.Right]:
				t = j.Right
			case in[j.Right] && !in[j.Left]:
				t = j.Left
				// 新加入的是左邊：LEFT／RIGHT 對調
				switch typ {
				case "left":
					typ = "right"
				case "right":
					typ = "left"
				}
			default:
				continue
			}
			if next == "" {
				next, kind = t, typ
			}
			if t != next {
				continue
			}
			used[i] = true
			conds = append(conds, ref(j.Left, j.LeftColumn)+" = "+ref(j.Right, j.RightColumn))
		}
		if next == "" {
			// 沒有關聯：依加入順序 CROSS JOIN 下一個資料表
			for _, t := range d.Tables {
				if !in[t.Alias] {
					next = t.Alias
					break
				}
			}
			b.WriteString("\nCROSS JOIN " + source(tables[next]))
			in[next] = true
			continue
		}
		b.WriteString("\n" + joinKeyword(kind) + " " + source(tables[next]) + " ON " + strings.Join(conds, " AND "))
		in[next] = true
	}
	// 兩端都已加入、還沒用到的關聯（例如兩個資料表之間有兩條線）併入 WHERE
	var where []string
	for i, j := range d.Joins {
		if !used[i] {
			where = append(where, ref(j.Left, j.LeftColumn)+" = "+ref(j.Right, j.RightColumn))
		}
	}

	// WHERE：篩選
	for _, c := range d.Columns {
		if c.FilterOp == "" {
			continue
		}
		op := strings.ToUpper(c.FilterOp)
		if !designOps[op] {
			return "", designErr("不支援的篩選運算子。")
		}
		s := ref(c.Table, c.Column) + " " + op
		if op != "IS NULL" && op != "IS NOT NULL" {
			s += " " + filterLiteral(c.Filter, literal)
		}
		where = append(where, s)
	}
	if len(where) > 0 {
		b.WriteString("\nWHERE " + strings.Join(where, "\n  AND "))
	}

	// ORDER BY：依排序順序
	var sorts []DesignColumn
	for _, c := range d.Columns {
		if c.SortType == "asc" || c.SortType == "desc" {
			sorts = append(sorts, c)
		}
	}
	sort.SliceStable(sorts, func(i, k int) bool { return sorts[i].SortOrder < sorts[k].SortOrder })
	if len(sorts) > 0 {
		var parts []string
		for _, c := range sorts {
			s := ref(c.Table, c.Column)
			if c.SortType == "desc" {
				s += " DESC"
			}
			parts = append(parts, s)
		}
		b.WriteString("\nORDER BY " + strings.Join(parts, ", "))
	}
	return b.String(), nil
}

func joinKeyword(t string) string {
	switch t {
	case "left":
		return "LEFT OUTER JOIN"
	case "right":
		return "RIGHT OUTER JOIN"
	case "full":
		return "FULL OUTER JOIN"
	}
	return "INNER JOIN"
}

// filterLiteral 把篩選值寫成常值：看起來是數字就不加引號，其餘為字串。
func filterLiteral(v string, literal func(any) string) string {
	v = strings.TrimSpace(v)
	if numberLit.MatchString(v) {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return literal(n)
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return literal(f)
		}
	}
	return literal(v)
}

// DesignSQL 以查詢視窗連線的寫法（識別碼引用、常值）產生查詢設計工具的 SELECT。
func (s *QueryService) DesignSQL(windowID string, d QueryDesign) (string, error) {
	w, err := s.window(windowID)
	if err != nil {
		return "", err
	}
	return BuildDesignSQL(d, w.sess.QuoteIdent, w.sess.Literal)
}

// Describe 讀取查詢視窗目前資料庫中資料表的結構（查詢設計工具依外鍵自動建立關聯）。
func (s *QueryService) Describe(ctx context.Context, windowID string, obj driver.ObjectRef) (*driver.TableInfo, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	if obj.Database == "" {
		w.mu.Lock()
		obj.Database = w.info.Database
		w.mu.Unlock()
	}
	info, err := w.sess.Describe(ctx, obj)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return info, nil
}
