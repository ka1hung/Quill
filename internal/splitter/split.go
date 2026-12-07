package splitter

import (
	"strconv"
	"strings"

	"quill/internal/driver"
)

// Split 依方言把指令碼切成要送到資料庫執行的單位。
//   - SQLite：每個以分號結束的語句
//   - MSSQL：每個 GO 批次（批次內不再切分，整批送出，與 SSMS 相同）
//
// 只有空白或註解的片段會被略過。
func Split(sql string, d Dialect) []driver.Statement {
	if d == MSSQL {
		return splitGO(sql)
	}
	return splitSemicolons(sql, Tokenize(sql, SQLite), 0, len(sql), true)
}

// StatementAt 回傳游標（位元組位移）所在的語句，供「只執行游標所在語句」使用。
//   - SQLite：分號切句
//   - MSSQL：先找所在的 GO 批次，批次內再以分號或空白行（不在 BEGIN…END、CASE…END、括號內）切開
//
// 游標落在語句之間時，取前一個語句；在所有語句之前則取第一個。
func StatementAt(sql string, d Dialect, offset int) (driver.Statement, bool) {
	var stmts []driver.Statement
	if d == MSSQL {
		for _, b := range splitGO(sql) {
			if offset >= b.Start && offset <= b.End {
				stmts = splitParagraphs(sql, b)
				break
			}
		}
		if stmts == nil {
			stmts = splitGO(sql)
		}
	} else {
		stmts = Split(sql, d)
	}
	return pick(stmts, offset)
}

func pick(stmts []driver.Statement, offset int) (driver.Statement, bool) {
	if len(stmts) == 0 {
		return driver.Statement{}, false
	}
	best := -1
	for i, s := range stmts {
		if offset >= s.Start && offset <= s.End {
			return s, true
		}
		if s.Start <= offset {
			best = i
		}
	}
	if best < 0 {
		best = 0
	}
	return stmts[best], true
}

// lineAt 回傳位移所在的行號（從 1 起算）。
func lineAt(sql string, offset int) int {
	return strings.Count(sql[:offset], "\n") + 1
}

func makeStatement(sql string, start, end, stmtEnd int) driver.Statement {
	return driver.Statement{
		Text:      sql[start:end],
		StartLine: lineAt(sql, start),
		Start:     start,
		End:       stmtEnd,
	}
}

// splitSemicolons 以頂層分號切開 [from, to) 範圍；CREATE TRIGGER 本體（BEGIN…END）內的分號不切。
// trigger 為 false 時不辨識觸發程序（MSSQL 批次內使用）。
func splitSemicolons(sql string, toks []Token, from, to int, trigger bool) []driver.Statement {
	var out []driver.Statement
	textStart, lastSig := -1, -1 // 目前語句第一個非空白詞彙的起點、最後一個有效詞彙的終點
	var head []string            // 語句開頭幾個關鍵字，用來辨識 CREATE TRIGGER
	inTrigger := false
	depth := 0

	flush := func(stmtEnd int) {
		if lastSig > textStart && textStart >= 0 {
			out = append(out, makeStatement(sql, textStart, lastSig, stmtEnd))
		}
		textStart, lastSig = -1, -1
		head = head[:0]
		inTrigger, depth = false, 0
	}

	for _, t := range toks {
		if t.End <= from || t.Start >= to {
			continue
		}
		if t.Kind == TokWhitespace {
			continue
		}
		if textStart < 0 {
			textStart = t.Start
		}
		if t.Kind == TokComment {
			continue
		}
		if t.Kind == TokPunct && t.Text == ";" && depth == 0 {
			flush(t.End)
			continue
		}
		lastSig = t.End

		if t.Kind != TokWord {
			continue
		}
		w := t.Upper()
		if trigger && len(head) < 4 {
			head = append(head, w)
			if isCreateTrigger(head) {
				inTrigger = true
			}
		}
		if inTrigger {
			switch w {
			case "BEGIN":
				depth++
			case "CASE":
				if depth > 0 {
					depth++
				}
			case "END":
				if depth > 0 {
					depth--
				}
			}
		}
	}
	flush(to)
	return out
}

// isCreateTrigger 判斷開頭是否為 CREATE [TEMP|TEMPORARY] TRIGGER。
func isCreateTrigger(head []string) bool {
	if len(head) < 2 || head[0] != "CREATE" {
		return false
	}
	if head[1] == "TRIGGER" {
		return true
	}
	return len(head) >= 3 && (head[1] == "TEMP" || head[1] == "TEMPORARY") && head[2] == "TRIGGER"
}

// splitGO 以 GO 分批。GO 必須獨立一行（前後可有空白，後面可接次數與 -- 註解），
// 且該行開頭不在字串、識別碼或區塊註解之內。
func splitGO(sql string) []driver.Statement {
	toks := Tokenize(sql, MSSQL)
	var out []driver.Statement

	batchFrom := 0
	ti := 0 // 目前檢查到的詞彙索引（詞彙依位移遞增）
	lineStart := 0
	for lineStart <= len(sql) {
		lineEnd := strings.IndexByte(sql[lineStart:], '\n')
		next := len(sql) + 1
		if lineEnd < 0 {
			lineEnd = len(sql)
		} else {
			lineEnd += lineStart
			next = lineEnd + 1
		}

		for ti < len(toks) && toks[ti].End <= lineStart {
			ti++
		}
		inside := ti < len(toks) && toks[ti].Start < lineStart &&
			(toks[ti].Kind == TokString || toks[ti].Kind == TokQuotedIdent || toks[ti].Kind == TokComment)

		if !inside {
			if repeat, ok := parseGOLine(sql[lineStart:lineEnd]); ok {
				if st, ok := trimRange(sql, toks, batchFrom, lineStart); ok {
					st.Repeat = repeat
					st.End = lineStart // 批次範圍不含 GO 那一行
					out = append(out, st)
				}
				batchFrom = next
				if batchFrom > len(sql) {
					batchFrom = len(sql)
				}
			}
		}
		lineStart = next
	}
	if st, ok := trimRange(sql, toks, batchFrom, len(sql)); ok {
		out = append(out, st)
	}
	return out
}

// parseGOLine 判斷一行是否為 GO 分隔行，並回傳執行次數。
func parseGOLine(line string) (int, bool) {
	s := strings.TrimSpace(line)
	if len(s) < 2 || !strings.EqualFold(s[:2], "GO") {
		return 0, false
	}
	rest := s[2:]
	if rest != "" && !isSpace(rest[0]) && !strings.HasPrefix(rest, "--") {
		return 0, false // 例如 GOTO、GO1
	}
	if i := strings.Index(rest, "--"); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return 1, true
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	if n == 0 {
		n = 1
	}
	return n, true
}

// trimRange 把 [from, to) 去掉前後空白後做成一個 Statement；沒有有效詞彙時回傳 false。
func trimRange(sql string, toks []Token, from, to int) (driver.Statement, bool) {
	start, end := -1, -1
	hasCode := false
	for _, t := range toks {
		if t.End <= from || t.Start >= to {
			continue
		}
		if t.Kind == TokWhitespace {
			continue
		}
		s, e := max(t.Start, from), min(t.End, to)
		if start < 0 {
			start = s
		}
		end = e
		if t.Kind != TokComment {
			hasCode = true
		}
	}
	if !hasCode {
		return driver.Statement{}, false
	}
	return makeStatement(sql, start, end, to), true
}

// splitParagraphs 把一個 MSSQL 批次切成語句：頂層分號，或空白行（不在 BEGIN…END、CASE…END、括號內）。
func splitParagraphs(sql string, batch driver.Statement) []driver.Statement {
	toks := Tokenize(sql, MSSQL)
	var out []driver.Statement
	from := batch.Start
	depth := 0
	cut := func(at, next int) {
		if st, ok := trimRange(sql, toks, from, at); ok {
			st.End = at
			out = append(out, st)
		}
		from = next
	}
	for _, t := range toks {
		if t.End <= batch.Start || t.Start >= batch.End {
			continue
		}
		switch t.Kind {
		case TokWord:
			switch t.Upper() {
			case "BEGIN", "CASE":
				depth++
			case "END":
				if depth > 0 {
					depth--
				}
			}
		case TokPunct:
			switch t.Text {
			case "(":
				depth++
			case ")":
				if depth > 0 {
					depth--
				}
			case ";":
				if depth == 0 {
					cut(t.End, t.End)
				}
			}
		case TokWhitespace:
			if depth == 0 && strings.Count(t.Text, "\n") >= 2 {
				cut(t.Start, t.End)
			}
		}
	}
	cut(batch.End, batch.End)
	return out
}
