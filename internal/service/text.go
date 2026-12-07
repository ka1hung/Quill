package service

import (
	"fmt"
	"strconv"
	"strings"

	"quill/internal/driver"
)

// TextLine 是「結果到文字」的一行。Msg 不為 nil 時是內嵌的訊息（前端依語系顯示）：
// Header 為 true 的那一行是錯誤標頭「訊息 N，層級 N，狀態 N，行 N」，Part 是多行訊息的第幾行（從 0 起算）。
type TextLine struct {
	Text   string          `json:"text"`
	Msg    *driver.Message `json:"msg,omitempty"`
	Header bool            `json:"header,omitempty"`
	Part   int             `json:"part,omitempty"`
}

// MaxTextColumnWidth 是每個資料行最多顯示的字元寬度（同 SSMS 預設 256）。
const MaxTextColumnWidth = 256

// textFormatter 把結果集排成 SSMS「結果到文字」的格式：
//
//	id          name
//	----------- ----------
//	          1 abc
//
//	(1 個資料列受到影響)
//
// 欄寬依資料型別決定（int 11、uniqueidentifier 36…）；型別沒有固定寬度時（SQLite、varchar(max)）
// 以第一批資料的最大寬度為準，之後較長的值照樣輸出（不截斷），超過 256 才截斷。數字靠右。
type textFormatter struct {
	emit func(TextLine)

	cols    []driver.Column
	widths  []int
	fixed   []bool
	numeric []bool
	started bool // 標頭已輸出
	open    bool // 有開啟中的結果集
	any     bool // 已輸出過任何內容（第二個結果集前空一行）
}

func (f *textFormatter) begin(cols []driver.Column) {
	f.end()
	f.cols = cols
	f.widths = make([]int, len(cols))
	f.fixed = make([]bool, len(cols))
	f.numeric = make([]bool, len(cols))
	for i, c := range cols {
		w, num := typeWidth(c)
		f.numeric[i] = num
		if w > 0 {
			f.widths[i] = max(min(w, MaxTextColumnWidth), displayWidth(c.Name))
			f.fixed[i] = true
		}
	}
	f.started, f.open = false, true
}

func (f *textFormatter) rows(batch [][]any) {
	if !f.open {
		return
	}
	if !f.started {
		for i := range f.cols {
			if f.fixed[i] {
				continue
			}
			w := displayWidth(f.cols[i].Name)
			for _, r := range batch {
				if i < len(r) {
					w = max(w, displayWidth(textValue(r[i])))
				}
			}
			f.widths[i] = min(w, MaxTextColumnWidth)
		}
		f.header()
	}
	for _, r := range batch {
		var b strings.Builder
		for i := range f.cols {
			var v any
			if i < len(r) {
				v = r[i]
			}
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(pad(truncateWidth(textValue(v), MaxTextColumnWidth), f.widths[i], f.numeric[i]))
		}
		f.emit(TextLine{Text: strings.TrimRight(b.String(), " ")})
	}
}

func (f *textFormatter) header() {
	if f.any {
		f.emit(TextLine{})
	}
	var h, d strings.Builder
	for i, c := range f.cols {
		if i > 0 {
			h.WriteByte(' ')
			d.WriteByte(' ')
		}
		h.WriteString(pad(truncateWidth(c.Name, f.widths[i]), f.widths[i], false))
		d.WriteString(strings.Repeat("-", f.widths[i]))
	}
	f.emit(TextLine{Text: strings.TrimRight(h.String(), " ")})
	f.emit(TextLine{Text: d.String()})
	f.started, f.any = true, true
}

// end 結束開啟中的結果集；沒有任何資料列時也要輸出標頭。
func (f *textFormatter) end() {
	if !f.open {
		return
	}
	if !f.started {
		for i := range f.cols {
			if !f.fixed[i] {
				f.widths[i] = min(displayWidth(f.cols[i].Name), MaxTextColumnWidth)
			}
		}
		f.header()
	}
	f.emit(TextLine{})
	f.open = false
}

// message 把訊息內嵌在結果文字中（同 SSMS 結果到文字／檔案）。
func (f *textFormatter) message(m driver.Message) {
	if m.Code == "completionTime" {
		return
	}
	f.end()
	mm := m
	head, text := messageText(m)
	if head != "" {
		f.emit(TextLine{Text: head, Msg: &mm, Header: true})
	}
	// 多行訊息（例如 PRINT 含換行）拆成多行，前端每行固定高度
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		f.emit(TextLine{Text: line, Msg: &mm, Part: i})
	}
	f.any = true
}

// messageText 是訊息寫進檔案時的文字（zh-TW）。錯誤依 SSMS 格式另有標頭「訊息 N，層級 N，狀態 N，行 N」。
func messageText(m driver.Message) (head, text string) {
	text = m.Text
	if m.Kind == driver.MsgRowsAffected && text == "" {
		text = fmt.Sprintf("(%d 個資料列受到影響)", m.RowsAffected)
	}
	if m.Number != 0 && (m.Kind == driver.MsgError || m.Severity > 10) {
		head = fmt.Sprintf("訊息 %d，層級 %d，狀態 %d", m.Number, m.Severity, m.State)
		if m.Line > 0 {
			head += fmt.Sprintf("，行 %d", m.Line)
		}
	}
	return head, text
}

// typeWidth 回傳型別的顯示寬度（0 表示沒有固定寬度）與是否為數字（靠右對齊）。
func typeWidth(c driver.Column) (int, bool) {
	t := strings.ToUpper(c.DBType)
	switch t {
	case "INT":
		return 11, true
	case "BIGINT":
		return 20, true
	case "SMALLINT":
		return 6, true
	case "TINYINT":
		return 3, true
	case "BIT":
		return 1, true
	case "DECIMAL", "NUMERIC":
		if c.Prec > 0 {
			return int(c.Prec) + 2, true
		}
		return 0, true
	case "MONEY":
		return 21, true
	case "SMALLMONEY":
		return 12, true
	case "FLOAT":
		return 24, true
	case "REAL":
		return 14, true
	case "INTEGER", "DOUBLE":
		return 0, true
	case "DATETIME":
		return 23, false
	case "SMALLDATETIME":
		return 19, false
	case "DATE":
		return 10, false
	case "DATETIME2":
		if c.Scale > 0 {
			return 20 + int(c.Scale), false
		}
		return 19, false
	case "TIME":
		if c.Scale > 0 {
			return 9 + int(c.Scale), false
		}
		return 8, false
	case "DATETIMEOFFSET":
		if c.Scale > 0 {
			return 27 + int(c.Scale), false
		}
		return 26, false
	case "UNIQUEIDENTIFIER":
		return 36, false
	case "CHAR", "VARCHAR", "NCHAR", "NVARCHAR":
		if c.Length > 0 && c.Length <= 8000 {
			return int(c.Length), false
		}
	case "BINARY", "VARBINARY":
		if c.Length > 0 && c.Length <= 8000 {
			return 2 + 2*int(c.Length), false
		}
	}
	return 0, false
}

// textValue 是一個值的文字形式（NULL 顯示為 NULL，二進位為 0x…；換行改為空白以免破壞版面）。
func textValue(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		s = x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case driver.Blob:
		return "0x" + strings.ToUpper(x.Hex)
	default:
		s = fmt.Sprint(v)
	}
	if strings.ContainsAny(s, "\r\n\t") {
		s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	}
	return s
}

// displayWidth 以等寬字型計算寬度：中日韓全形字算 2 格。
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6, r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}

func truncateWidth(s string, w int) string {
	if len(s) <= w || displayWidth(s) <= w {
		return s
	}
	n := 0
	for i, r := range s {
		rw := runeWidth(r)
		if n+rw > w {
			return s[:i]
		}
		n += rw
	}
	return s
}

func pad(s string, w int, right bool) string {
	gap := w - displayWidth(s)
	if gap <= 0 {
		return s
	}
	if right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}
