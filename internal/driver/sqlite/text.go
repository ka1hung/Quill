package sqlite

import "strings"

// isText 判斷欄位是否可能存文字：依 SQLite 型別親和性規則（含 CHAR、CLOB、TEXT 為文字），
// 未宣告型別的欄位也可能存文字，一併納入。
func isText(t string) bool {
	u := strings.ToUpper(t)
	return u == "" || strings.Contains(u, "CHAR") || strings.Contains(u, "CLOB") || strings.Contains(u, "TEXT")
}
