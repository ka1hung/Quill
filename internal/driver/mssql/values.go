package mssql

import (
	"strings"
	"time"

	mssqldb "github.com/microsoft/go-mssqldb"

	"quill/internal/driver"
)

// colKind 是需要特別轉換的 SQL Server 型別。
type colKind int

const (
	kindOther colKind = iota
	kindGUID
	kindDecimal // DECIMAL、NUMERIC、MONEY、SMALLMONEY：driver 回傳 []byte 數字字串
	kindDate
	kindTime
	kindDateTime      // DATETIME：顯示到毫秒
	kindSmallDateTime // SMALLDATETIME：顯示到秒
	kindDateTime2
	kindDateTimeOffset
)

// colInfo 是欄位轉換所需的資訊。
type colInfo struct {
	kind  colKind
	scale int
}

func classify(dbType string, scale int64) colInfo {
	switch strings.ToUpper(dbType) {
	case "UNIQUEIDENTIFIER":
		return colInfo{kind: kindGUID}
	case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
		return colInfo{kind: kindDecimal}
	case "DATE":
		return colInfo{kind: kindDate}
	case "TIME":
		return colInfo{kind: kindTime, scale: int(scale)}
	case "DATETIME":
		return colInfo{kind: kindDateTime}
	case "SMALLDATETIME":
		return colInfo{kind: kindSmallDateTime}
	case "DATETIME2":
		return colInfo{kind: kindDateTime2, scale: int(scale)}
	case "DATETIMEOFFSET":
		return colInfo{kind: kindDateTimeOffset, scale: int(scale)}
	}
	return colInfo{}
}

// convert 把 go-mssqldb 讀出的值轉為前端呈現形式（與 SSMS 方格一致）：
//   - uniqueidentifier → 標準 GUID 字串（大寫，同 SSMS）
//   - decimal／money → 字串，保留精度
//   - datetime → 毫秒；datetime2／time／datetimeoffset → 依小數位數；smalldatetime → 秒
//   - varchar 中文已由 driver 依定序的字碼頁（如 Big5／cp950）解碼為字串
func convert(v any, ci colInfo, dbType string) any {
	if v == nil {
		return nil
	}
	switch ci.kind {
	case kindGUID:
		if b, ok := v.([]byte); ok && len(b) == 16 {
			var u mssqldb.UniqueIdentifier
			if err := u.Scan(b); err == nil {
				return u.String()
			}
		}
	case kindDecimal:
		switch x := v.(type) {
		case []byte:
			return string(x)
		case string:
			return x
		}
	}
	if t, ok := v.(time.Time); ok {
		return formatTime(t, ci)
	}
	return driver.Normalize(v, dbType)
}

func fraction(scale int) string {
	if scale <= 0 {
		return ""
	}
	if scale > 7 {
		scale = 7
	}
	return "." + strings.Repeat("0", scale)
}

func formatTime(t time.Time, ci colInfo) string {
	switch ci.kind {
	case kindDate:
		return t.Format("2006-01-02")
	case kindTime:
		return t.Format("15:04:05" + fraction(ci.scale))
	case kindSmallDateTime:
		return t.Format("2006-01-02 15:04:05")
	case kindDateTime:
		return t.Format("2006-01-02 15:04:05.000")
	case kindDateTime2:
		return t.Format("2006-01-02 15:04:05" + fraction(ci.scale))
	case kindDateTimeOffset:
		return t.Format("2006-01-02 15:04:05" + fraction(ci.scale) + " -07:00")
	}
	return driver.FormatTime(t, "")
}
