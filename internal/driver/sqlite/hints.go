package sqlite

import (
	"regexp"
	"strings"

	"quill/internal/driver"
)

// afterColon 取出「no such table: x (1)」這類訊息冒號後的名稱。
var afterColon = regexp.MustCompile(`:\s*([^\s(]+)`)

func nameAfter(msg, prefix string) string {
	i := strings.Index(msg, prefix)
	if i < 0 {
		return ""
	}
	if m := afterColon.FindStringSubmatch(msg[i:]); m != nil {
		return m[1]
	}
	return ""
}

// hintFor 依 SQLite 錯誤訊息給白話說明；不在清單內的錯誤回傳 nil。
func hintFor(msg string) *driver.Hint {
	switch {
	case strings.Contains(msg, "no such table"):
		return driver.NewHint(driver.HintObjectNotFound, nameAfter(msg, "no such table"))
	case strings.Contains(msg, "no such column"):
		return driver.NewHint(driver.HintColumnNotFound, nameAfter(msg, "no such column"))
	case strings.Contains(msg, "UNIQUE constraint failed"), strings.Contains(msg, "PRIMARY KEY must be unique"):
		return driver.NewHint(driver.HintDuplicateKey)
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return driver.NewHint(driver.HintForeignKey)
	case strings.Contains(msg, "CHECK constraint failed"):
		return driver.NewHint(driver.HintCheck)
	case strings.Contains(msg, "NOT NULL constraint failed"):
		col := nameAfter(msg, "NOT NULL constraint failed")
		if i := strings.LastIndex(col, "."); i >= 0 {
			col = col[i+1:]
		}
		return driver.NewHint(driver.HintNotNull, col)
	case strings.Contains(msg, "datatype mismatch"):
		return driver.NewHint(driver.HintConversion)
	case strings.Contains(msg, "integer overflow"):
		return driver.NewHint(driver.HintOverflow)
	case strings.Contains(msg, "syntax error"), strings.Contains(msg, "incomplete input"):
		return driver.NewHint(driver.HintSyntax)
	case strings.Contains(msg, "access permission denied"), strings.Contains(msg, "not authorized"):
		return driver.NewHint(driver.HintPermission)
	}
	return nil
}
