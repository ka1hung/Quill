package mssql

import "strings"

// isText 判斷型別能否以 LIKE 搜尋（char、varchar、nchar、nvarchar、text、ntext）。
func isText(t string) bool {
	switch strings.ToLower(t) {
	case "char", "varchar", "nchar", "nvarchar", "text", "ntext", "sysname":
		return true
	}
	return false
}
