package driver

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BlobPreviewBytes 是 BLOB 在方格中顯示的位元組數。
const BlobPreviewBytes = 32

// Blob 是二進位值在方格中的呈現：前 32 bytes 十六進位＋總長度。
type Blob struct {
	Type string `json:"$t"` // 固定為 "blob"，讓前端辨識
	Hex  string `json:"hex"`
	Len  int    `json:"len"`
}

// NewBlob 從原始位元組建立 Blob 預覽。
func NewBlob(b []byte) Blob {
	n := len(b)
	if n > BlobPreviewBytes {
		b = b[:BlobPreviewBytes]
	}
	return Blob{Type: "blob", Hex: strings.ToUpper(hex.EncodeToString(b)), Len: n}
}

// maxSafeInt 是 JavaScript Number 可精確表示的最大整數（2^53-1）。
const maxSafeInt = 1<<53 - 1

// Normalize 把 driver 讀出的值轉成可安全以 JSON 傳給前端的形式：
//
//   - NULL → nil
//   - 整數：超出 ±2^53 時轉為字串，避免 JavaScript 失去精度
//   - DECIMAL／NUMERIC／MONEY 欄位：一律以字串傳遞
//   - 浮點數：NaN、Inf 轉為字串
//   - []byte → Blob（前 32 bytes 十六進位＋長度）
//   - time.Time → 字串（DATE 只顯示日期，其餘含毫秒）
//
// dbType 是欄位的資料庫型別名稱（Column.DBType），可為空。
// driver 特有的型別（uniqueidentifier、MSSQL decimal）應在呼叫前先轉換。
func Normalize(v any, dbType string) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return x
	case bool:
		return x
	case []byte:
		return NewBlob(x)
	case int64:
		return normInt(x, dbType)
	case int:
		return normInt(int64(x), dbType)
	case int32:
		return normInt(int64(x), dbType)
	case int16:
		return normInt(int64(x), dbType)
	case int8:
		return normInt(int64(x), dbType)
	case uint8:
		return normInt(int64(x), dbType)
	case uint16:
		return normInt(int64(x), dbType)
	case uint32:
		return normInt(int64(x), dbType)
	case uint64:
		if x > maxSafeInt || isDecimalType(dbType) {
			return strconv.FormatUint(x, 10)
		}
		return int64(x)
	case float64:
		return normFloat(x, 64, dbType)
	case float32:
		return normFloat(float64(x), 32, dbType)
	case time.Time:
		return FormatTime(x, dbType)
	case fmt.Stringer:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func normInt(x int64, dbType string) any {
	if x > maxSafeInt || x < -maxSafeInt || isDecimalType(dbType) {
		return strconv.FormatInt(x, 10)
	}
	return x
}

func normFloat(x float64, bits int, dbType string) any {
	if math.IsNaN(x) || math.IsInf(x, 0) || isDecimalType(dbType) {
		return strconv.FormatFloat(x, 'f', -1, bits)
	}
	return x
}

// isDecimalType 判斷是否為定點小數型別（需以字串傳遞以免失去精度）。
func isDecimalType(dbType string) bool {
	t := strings.ToUpper(dbType)
	return strings.HasPrefix(t, "DECIMAL") || strings.HasPrefix(t, "NUMERIC") ||
		strings.HasPrefix(t, "MONEY") || strings.HasPrefix(t, "SMALLMONEY")
}

// FormatTime 依欄位型別格式化時間：DATE 只顯示日期；TIME 只顯示時間；
// 其餘顯示到毫秒（有更細的小數時保留到 100 奈秒，對應 datetime2(7)）。
// 非 UTC 的時區（datetimeoffset）會附上 +hh:mm。
func FormatTime(t time.Time, dbType string) string {
	typ := strings.ToUpper(dbType)
	if typ == "DATE" {
		return t.Format("2006-01-02")
	}
	frac := ".000"
	if t.Nanosecond()%int(time.Millisecond) != 0 {
		frac = ".0000000"
	}
	if typ == "TIME" {
		return t.Format("15:04:05" + frac)
	}
	s := t.Format("2006-01-02 15:04:05" + frac)
	if _, off := t.Zone(); off != 0 || strings.Contains(typ, "OFFSET") {
		s += t.Format(" -07:00")
	}
	return s
}

// NamedArgs 把具名參數轉成 database/sql 的參數；只帶入 text 中有用到的 @名稱（不分大小寫）。
func NamedArgs(text string, args map[string]any) []any {
	if len(args) == 0 {
		return nil
	}
	lower := strings.ToLower(text)
	var out []any
	for _, k := range SortedKeys(args) {
		name := strings.TrimPrefix(k, "@")
		i := strings.Index(lower, "@"+strings.ToLower(name))
		if i < 0 {
			continue
		}
		// 使用指令碼中的拼法（SQLite 的參數名稱區分大小寫）
		out = append(out, sql.Named(text[i+1:i+1+len(name)], args[k]))
	}
	return out
}

// SortedKeys 回傳排序後的鍵，讓產生的 SQL 順序固定。
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// WhereSQL 組出編輯回寫的 WHERE：主鍵（或唯一索引）欄位＋被修改欄位的原始值；NULL 用 IS NULL。
// quote 引用欄位名稱，param 產生參數佔位符（或預覽用常值）。供各 driver 共用。
func WhereSQL(e RowEdit, quote func(string) string, param func(any) string) string {
	var conds []string
	add := func(k string, v any) {
		if v == nil {
			conds = append(conds, quote(k)+" IS NULL")
		} else {
			conds = append(conds, quote(k)+" = "+param(v))
		}
	}
	for _, k := range SortedKeys(e.Key) {
		add(k, e.Key[k])
	}
	for _, k := range SortedKeys(e.Original) {
		if _, isKey := e.Key[k]; !isKey {
			add(k, e.Original[k])
		}
	}
	return strings.Join(conds, " AND ")
}
