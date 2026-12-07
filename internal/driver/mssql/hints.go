package mssql

import (
	"regexp"
	"strings"

	"quill/internal/driver"
)

// quoted 取出訊息中第一個以單引號括住的名稱（英文與中文版 SQL Server 訊息都用 '名稱'）。
var quoted = regexp.MustCompile(`'([^']*)'`)

func firstQuoted(msg string) string {
	if m := quoted.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return ""
}

// hintFor 依 SQL Server 錯誤號碼給白話說明；不在清單內的錯誤回傳 nil。
func hintFor(number int32, msg string) *driver.Hint {
	switch number {
	case 208, 2812, 4121, 3701: // 無效的物件名稱、找不到預存程序、找不到函數、無法卸除（不存在）
		return driver.NewHint(driver.HintObjectNotFound, firstQuoted(msg))
	case 207, 4104: // 無效的資料行名稱、無法繫結多部分識別碼
		return driver.NewHint(driver.HintColumnNotFound, firstQuoted(msg))
	case 229, 230, 262, 297, 300, 916, 15151, 15247, 1088:
		return driver.NewHint(driver.HintPermission)
	case 245, 8114, 241, 242, 295, 296, 8169, 257, 206, 529, 8116:
		return driver.NewHint(driver.HintConversion)
	case 8115, 220, 232, 248, 517:
		return driver.NewHint(driver.HintOverflow)
	case 1222:
		return driver.NewHint(driver.HintLockTimeout)
	case 1205:
		return driver.NewHint(driver.HintDeadlock)
	case 2627, 2601:
		return driver.NewHint(driver.HintDuplicateKey)
	case 547:
		if strings.Contains(strings.ToUpper(msg), "CHECK") {
			return driver.NewHint(driver.HintCheck)
		}
		return driver.NewHint(driver.HintForeignKey)
	case 515:
		return driver.NewHint(driver.HintNotNull, firstQuoted(msg))
	case 8152, 2628:
		return driver.NewHint(driver.HintTruncation)
	case 102, 156, 105, 170:
		return driver.NewHint(driver.HintSyntax)
	}
	return nil
}
