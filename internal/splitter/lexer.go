// Package splitter 把 SQL 指令碼切成可執行的語句或批次。
//
//   - SQLite：以分號切句（略過字串、識別碼、註解、CREATE TRIGGER 本體內的分號）
//   - MSSQL：以獨立一行的 GO（可帶次數，如 GO 5）分批
//
// 另外提供 StatementAt（游標所在語句）與 Tokenize（供唯讀檢查、IntelliSense 使用）。
package splitter

import "strings"

// Dialect 是切句規則。
type Dialect int

const (
	SQLite Dialect = iota
	MSSQL
)

// TokenKind 是詞彙種類。
type TokenKind int

const (
	TokWhitespace  TokenKind = iota
	TokComment               // -- 或 /* */
	TokWord                  // 關鍵字或未加引號的識別碼
	TokQuotedIdent           // "x"、[x]、`x`
	TokString                // 'x'、N'x'、X'ab'
	TokNumber
	TokVariable // @x、@@x、:x、$x、?
	TokPunct    // 其他單一字元；分號也是 TokPunct
)

// Token 是一個詞彙，Start/End 為位元組位移 [Start, End)。
type Token struct {
	Kind  TokenKind
	Start int
	End   int
	Text  string
}

// Upper 回傳大寫的詞彙文字（只對 TokWord 有意義）。
func (t Token) Upper() string { return strings.ToUpper(t.Text) }

// Tokenize 把 SQL 切成詞彙。未結束的字串或註解會延伸到結尾，不會出錯。
func Tokenize(sql string, d Dialect) []Token {
	var toks []Token
	n := len(sql)
	i := 0
	emit := func(k TokenKind, start, end int) {
		toks = append(toks, Token{Kind: k, Start: start, End: end, Text: sql[start:end]})
	}
	for i < n {
		c := sql[i]
		start := i
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v':
			for i < n && isSpace(sql[i]) {
				i++
			}
			emit(TokWhitespace, start, i)

		case c == '-' && i+1 < n && sql[i+1] == '-':
			for i < n && sql[i] != '\n' {
				i++
			}
			emit(TokComment, start, i)

		case c == '/' && i+1 < n && sql[i+1] == '*':
			i = skipBlockComment(sql, i, d == MSSQL)
			emit(TokComment, start, i)

		case c == '\'':
			i = skipQuoted(sql, i, '\'')
			emit(TokString, start, i)

		case (c == 'N' || c == 'n' || c == 'X' || c == 'x') && i+1 < n && sql[i+1] == '\'':
			i = skipQuoted(sql, i+1, '\'')
			emit(TokString, start, i)

		case c == '"':
			i = skipQuoted(sql, i, '"')
			emit(TokQuotedIdent, start, i)

		case c == '`':
			i = skipQuoted(sql, i, '`')
			emit(TokQuotedIdent, start, i)

		case c == '[':
			i = skipQuoted(sql, i, ']')
			emit(TokQuotedIdent, start, i)

		case isDigit(c) || (c == '.' && i+1 < n && isDigit(sql[i+1])):
			i = skipNumber(sql, i)
			emit(TokNumber, start, i)

		case c == '@' || c == ':' || c == '$':
			i++
			for i < n && (isWordByte(sql[i]) || sql[i] == '@') {
				i++
			}
			if i == start+1 {
				emit(TokPunct, start, i)
			} else {
				emit(TokVariable, start, i)
			}

		case c == '?':
			i++
			for i < n && isDigit(sql[i]) {
				i++
			}
			emit(TokVariable, start, i)

		case isWordStart(c):
			for i < n && isWordByte(sql[i]) {
				i++
			}
			emit(TokWord, start, i)

		default:
			i++
			emit(TokPunct, start, i)
		}
	}
	return toks
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v'
}
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWordStart：ASCII 字母、底線、# （MSSQL 暫存表）或任何非 ASCII 位元組（中文識別碼）。
func isWordStart(c byte) bool {
	return c == '_' || c == '#' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
func isWordByte(c byte) bool { return isWordStart(c) || isDigit(c) || c == '$' }

// skipQuoted 從開頭引號 sql[i] 起跳過，連續兩個結尾引號視為跳脫。回傳結尾引號之後的位移。
func skipQuoted(sql string, i int, closer byte) int {
	n := len(sql)
	i++ // 開頭引號
	for i < n {
		if sql[i] == closer {
			if i+1 < n && sql[i+1] == closer {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return n
}

// skipBlockComment 跳過 /* */。MSSQL 支援巢狀註解，SQLite 不支援。
func skipBlockComment(sql string, i int, nested bool) int {
	n := len(sql)
	depth := 0
	for i < n {
		if i+1 < n && sql[i] == '/' && sql[i+1] == '*' {
			if depth == 0 || nested {
				depth++
			}
			i += 2
			continue
		}
		if i+1 < n && sql[i] == '*' && sql[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 {
				return i
			}
			continue
		}
		i++
	}
	return n
}

func skipNumber(sql string, i int) int {
	n := len(sql)
	if i+1 < n && sql[i] == '0' && (sql[i+1] == 'x' || sql[i+1] == 'X') {
		i += 2
		for i < n && isHex(sql[i]) {
			i++
		}
		return i
	}
	for i < n && (isDigit(sql[i]) || sql[i] == '.') {
		i++
	}
	if i < n && (sql[i] == 'e' || sql[i] == 'E') {
		j := i + 1
		if j < n && (sql[j] == '+' || sql[j] == '-') {
			j++
		}
		if j < n && isDigit(sql[j]) {
			i = j
			for i < n && isDigit(sql[i]) {
				i++
			}
		}
	}
	return i
}

func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// Significant 回傳去掉空白與註解後的詞彙。
func Significant(toks []Token) []Token {
	out := make([]Token, 0, len(toks))
	for _, t := range toks {
		if t.Kind != TokWhitespace && t.Kind != TokComment {
			out = append(out, t)
		}
	}
	return out
}
