package splitter

import (
	"strings"

	"quill/internal/driver"
)

// Verb 回傳語句的主要動詞（大寫），例如 SELECT、INSERT、CREATE。
// 開頭的 WITH 通用資料表運算式會被略過，回傳其後真正的動詞；
// 找不到時回傳空字串。
func Verb(sql string, d Dialect) string {
	toks := Significant(Tokenize(sql, d))
	if len(toks) == 0 || toks[0].Kind != TokWord {
		return ""
	}
	first := toks[0].Upper()
	if first != "WITH" {
		return first
	}
	depth := 0
	for _, t := range toks[1:] {
		switch {
		case t.Kind == TokPunct && t.Text == "(":
			depth++
		case t.Kind == TokPunct && t.Text == ")":
			if depth > 0 {
				depth--
			}
		case t.Kind == TokWord && depth == 0:
			switch w := t.Upper(); w {
			case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE", "VALUES":
				return w
			}
		}
	}
	return "WITH"
}

// IsDML 表示動詞會修改資料列並回報影響列數。
func IsDML(verb string) bool {
	switch verb {
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
		return true
	}
	return false
}

// writeWords 是會修改資料或結構、或可能執行任意程式的 T-SQL 關鍵字。
var writeWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "TRUNCATE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "RENAME": true,
	"GRANT": true, "REVOKE": true, "DENY": true,
	"BACKUP": true, "RESTORE": true, "DBCC": true, "BULK": true,
	"EXEC": true, "EXECUTE": true, "SP_EXECUTESQL": true,
	"OPENROWSET": true, "OPENQUERY": true, "OPENDATASOURCE": true,
	"RECONFIGURE": true, "SHUTDOWN": true, "KILL": true,
	"WRITETEXT": true, "UPDATETEXT": true,
	"ENABLE": true, "DISABLE": true, "CHECKPOINT": true,
}

// readOnlyProcs 是唯讀連線允許的系統預存程序（只查詢，不修改；Alt+F1、Ctrl+1、Ctrl+2 等）。
var readOnlyProcs = map[string]bool{
	"SP_HELP": true, "SP_HELPTEXT": true, "SP_HELPINDEX": true, "SP_HELPDB": true, "SP_HELPCONSTRAINT": true,
	"SP_WHO": true, "SP_WHO2": true, "SP_LOCK": true, "SP_COLUMNS": true, "SP_TABLES": true,
	"SP_SPACEUSED": true, "SP_DEPENDS": true, "SP_PKEYS": true, "SP_FKEYS": true, "SP_STORED_PROCEDURES": true,
}

// WriteKeyword 檢查 T-SQL 批次是否含有會寫入的語句（唯讀連線在 Go 端擋下）。
// 回傳第一個命中的關鍵字；全部是查詢時回傳空字串。字串、註解與加引號的識別碼不算。
// EXEC 只放行 readOnlyProcs 中的系統預存程序；SELECT … INTO 也視為寫入（會建立資料表）。
func WriteKeyword(sql string, d Dialect) string {
	toks := Significant(Tokenize(sql, d))
	for i, t := range toks {
		if t.Kind != TokWord {
			continue
		}
		w := t.Upper()
		if w == "EXEC" || w == "EXECUTE" {
			if proc := execTarget(toks[i+1:]); readOnlyProcs[proc] {
				continue
			}
			return w
		}
		if w == "INTO" && precededBySelect(toks[:i]) {
			return "SELECT INTO"
		}
		// 欄位名稱等出現在 . 之後時不是關鍵字（例如 t.update）
		if i > 0 && toks[i-1].Kind == TokPunct && toks[i-1].Text == "." {
			continue
		}
		if writeWords[w] {
			return w
		}
	}
	return ""
}

// execTarget 取 EXEC 後的程序名稱（略過 @ret = 與 schema／資料庫前綴，取最後一段），大寫。
// EXEC ('動態 SQL') 之類取不到名稱時回傳空字串（一律視為寫入）。
func execTarget(toks []Token) string {
	if len(toks) >= 2 && toks[0].Kind == TokVariable && toks[1].Text == "=" {
		toks = toks[2:]
	}
	name := ""
	for i := 0; i < len(toks); i += 2 {
		t := toks[i]
		if t.Kind != TokWord && t.Kind != TokQuotedIdent {
			break
		}
		name = strings.ToUpper(strings.Trim(t.Text, "[]\"`"))
		if i+1 >= len(toks) || toks[i+1].Text != "." {
			break
		}
	}
	return name
}

// precededBySelect：INTO 前面（同一層、到上一個分號為止）出現 SELECT 而不是 INSERT。
func precededBySelect(toks []Token) bool {
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		if t.Kind == TokPunct && t.Text == ";" {
			return false
		}
		if t.Kind == TokWord {
			switch t.Upper() {
			case "INSERT", "MERGE":
				return false
			case "SELECT":
				return true
			}
		}
	}
	return false
}

// UnfilteredWrite 見 driver.UnfilteredWrite。
type UnfilteredWrite = driver.UnfilteredWrite

// stmtStart 是在同一層出現時代表下一個語句開始的關鍵字（T-SQL 可不加分號連寫語句）。
var stmtStart = map[string]bool{
	"SELECT": true, "INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "EXEC": true, "EXECUTE": true,
	"DECLARE": true, "IF": true, "ELSE": true, "WHILE": true, "BEGIN": true, "END": true,
	"PRINT": true, "RETURN": true, "USE": true, "RAISERROR": true, "THROW": true, "GO": true,
	"COMMIT": true, "ROLLBACK": true, "SAVE": true,
}

// UnfilteredWrites 找出沒有 WHERE（也沒有 TOP／LIMIT）的 UPDATE、DELETE。
// CREATE／ALTER 開頭的語句（預存程序、觸發程序本體）不會立即執行，略過；
// MERGE 的 WHEN … THEN UPDATE／DELETE 與資料指標的 FOR UPDATE 不算。
func UnfilteredWrites(sql string, d Dialect) []UnfilteredWrite {
	toks := Significant(Tokenize(sql, d))
	if len(toks) > 0 && toks[0].Kind == TokWord {
		if w := toks[0].Upper(); w == "CREATE" || w == "ALTER" {
			return nil
		}
	}
	var out []UnfilteredWrite
	depth := 0
	for i, t := range toks {
		if t.Kind == TokPunct {
			switch t.Text {
			case "(":
				depth++
			case ")":
				depth = max(depth-1, 0)
			}
			continue
		}
		if t.Kind != TokWord || depth != 0 {
			continue
		}
		verb := t.Upper()
		if verb != "UPDATE" && verb != "DELETE" {
			continue
		}
		if i > 0 {
			prev := toks[i-1]
			if prev.Text == "." || prev.Kind == TokWord && (prev.Upper() == "THEN" || prev.Upper() == "FOR" || prev.Upper() == "ON") {
				continue
			}
		}
		if w, ok := scanWrite(toks, i, verb); ok {
			out = append(out, w)
		}
	}
	return out
}

// scanWrite 從 toks[i]（UPDATE／DELETE）往後看到語句結束，沒有 WHERE／TOP／LIMIT 時回傳 ok。
func scanWrite(toks []Token, i int, verb string) (UnfilteredWrite, bool) {
	w := UnfilteredWrite{Verb: verb, Start: toks[i].Start}
	j := i + 1
	word := func(k int) string {
		if k < len(toks) && toks[k].Kind == TokWord {
			return toks[k].Upper()
		}
		return ""
	}
	if word(j) == "TOP" {
		return w, false
	}
	if verb == "UPDATE" && word(j) == "OR" { // SQLite: UPDATE OR REPLACE t
		j += 2
	}
	if verb == "DELETE" && word(j) == "FROM" {
		j++
	}
	// 目標物件：識別碼以 . 連接
	for k := j; k < len(toks); k += 2 {
		t := toks[k]
		if t.Kind != TokWord && t.Kind != TokQuotedIdent {
			break
		}
		w.Table = append(w.Table, unquote(t.Text))
		if k+1 >= len(toks) || toks[k+1].Text != "." {
			break
		}
	}
	depth := 0
	for k := j; k < len(toks); k++ {
		t := toks[k]
		if t.Kind == TokPunct {
			switch t.Text {
			case "(":
				depth++
			case ")":
				depth--
			case ";":
				if depth <= 0 {
					return w, true
				}
			}
			if depth < 0 {
				return w, true
			}
			continue
		}
		if t.Kind != TokWord || depth != 0 {
			continue
		}
		switch u := t.Upper(); {
		case u == "WHERE" || u == "LIMIT":
			return w, false
		case u == "SET" && verb == "UPDATE":
		case stmtStart[u] && k > j:
			return w, true
		}
	}
	return w, true
}

func unquote(s string) string {
	if len(s) >= 2 {
		switch s[0] {
		case '[':
			return strings.ReplaceAll(s[1:len(s)-1], "]]", "]")
		case '"', '`':
			return strings.ReplaceAll(s[1:len(s)-1], s[:1]+s[:1], s[:1])
		}
	}
	return s
}

// CountVerbs 估計 SELECT／INSERT／UPDATE／DELETE 語句的數目：只看括號外的關鍵字；
// INSERT … SELECT、UNION SELECT、ON DELETE、FOR UPDATE 不另計。CREATE／ALTER 程序、函數、觸發程序、檢視之後是主體，
// 不再計算；其他 CREATE／ALTER（資料表、索引…）略過到下一個分號。
func CountVerbs(sql string, d Dialect) driver.VerbCounts {
	var c driver.VerbCounts
	toks := Significant(Tokenize(sql, d))
	depth := 0
	prev := ""     // 上一個括號外的詞彙；語句開頭為空
	lastVerb := "" // 目前語句的動詞（遇到分號清除）
	skip := false  // 略過 DDL 直到分號
	for i, t := range toks {
		if t.Kind == TokPunct {
			switch t.Text {
			case "(":
				depth++
			case ")":
				if depth > 0 {
					depth--
				}
			case ";":
				if depth == 0 {
					lastVerb, prev, skip = "", "", false
				}
			}
			continue
		}
		if t.Kind != TokWord || depth > 0 || skip {
			continue
		}
		w := t.Upper()
		switch w {
		case "CREATE", "ALTER":
			if lastVerb != "" && prev != "" {
				break // 例如 UPDATE … SET alter = 1 的欄位名稱
			}
			obj := ""
			for _, n := range toks[i+1:] {
				if n.Kind != TokWord {
					break
				}
				if u := n.Upper(); u != "OR" && u != "ALTER" && u != "TEMP" && u != "TEMPORARY" && u != "UNIQUE" &&
					u != "CLUSTERED" && u != "NONCLUSTERED" && u != "IF" && u != "NOT" && u != "EXISTS" {
					obj = u
					break
				}
			}
			switch obj {
			case "PROC", "PROCEDURE", "FUNCTION", "TRIGGER", "VIEW":
				return c
			}
			skip = true
			continue
		case "SELECT":
			switch {
			case prev == "UNION" || prev == "ALL" || prev == "EXCEPT" || prev == "INTERSECT":
			case lastVerb == "INSERT" && prev != "":
			default:
				c.Select++
				lastVerb = w
			}
		case "INSERT", "UPDATE", "DELETE":
			if prev == "ON" || prev == "FOR" || prev == "OF" {
				break
			}
			switch w {
			case "INSERT":
				c.Insert++
			case "UPDATE":
				c.Update++
			case "DELETE":
				c.Delete++
			}
			lastVerb = w
		}
		prev = w
	}
	return c
}
