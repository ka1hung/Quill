package splitter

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
