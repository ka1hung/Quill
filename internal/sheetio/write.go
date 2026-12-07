// Package sheetio 讀寫 Excel 活頁簿（.xlsx）。只實作 Quill 需要的部分：
// 寫入時逐列串流（字串以 inlineStr 寫入，不需要先收集共用字串）；讀取時取出儲存格文字。
package sheetio

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxRows 是 Excel 一個工作表的列數上限（含標題列）。
const MaxRows = 1_048_576

// MaxCols 是 Excel 一個工作表的欄數上限。
const MaxCols = 16_384

// ErrTooManyRows 表示超過工作表列數上限。
var ErrTooManyRows = errors.New("sheetio: 超過 Excel 工作表的列數上限 1,048,576")

// Writer 逐列寫入 .xlsx。依序呼叫 NewSheet、WriteRow…，最後 Close。
type Writer struct {
	zw     *zip.Writer
	sheets []string
	cur    *bufio.Writer
	row    int
	closed bool
}

// NewWriter 建立寫入器；w 通常是 *os.File。
func NewWriter(w io.Writer) *Writer {
	return &Writer{zw: zip.NewWriter(w)}
}

// sheetName 依 Excel 規則清理工作表名稱：去掉 []:*?/\、最多 31 字、不可重複。
func (w *Writer) sheetName(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" {
		name = "Sheet"
	}
	if utf8.RuneCountInString(name) > 31 {
		name = string([]rune(name)[:31])
	}
	base := name
	for i := 2; ; i++ {
		dup := false
		for _, s := range w.sheets {
			if strings.EqualFold(s, name) {
				dup = true
				break
			}
		}
		if !dup {
			return name
		}
		suffix := "(" + strconv.Itoa(i) + ")"
		r := []rune(base)
		if len(r)+len([]rune(suffix)) > 31 {
			r = r[:31-len([]rune(suffix))]
		}
		name = string(r) + suffix
	}
}

// NewSheet 開始一個新的工作表。
func (w *Writer) NewSheet(name string) error {
	if err := w.endSheet(); err != nil {
		return err
	}
	w.sheets = append(w.sheets, w.sheetName(name))
	f, err := w.zw.Create(fmt.Sprintf("xl/worksheets/sheet%d.xml", len(w.sheets)))
	if err != nil {
		return err
	}
	w.cur = bufio.NewWriterSize(f, 64<<10)
	w.row = 0
	_, err = w.cur.WriteString(xml.Header + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	return err
}

func (w *Writer) endSheet() error {
	if w.cur == nil {
		return nil
	}
	if _, err := w.cur.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	err := w.cur.Flush()
	w.cur = nil
	return err
}

// Bold 包住的值以粗體寫出（標題列）。
type Bold string

// WriteRow 寫入一列。值可以是 nil、string、Bold、bool、整數、浮點數、time.Time；其他型別以 fmt 轉為文字。
func (w *Writer) WriteRow(values []any) error {
	if w.cur == nil {
		if err := w.NewSheet("Sheet1"); err != nil {
			return err
		}
	}
	if w.row >= MaxRows {
		return ErrTooManyRows
	}
	w.row++
	b := w.cur
	b.WriteString(`<row r="`)
	b.WriteString(strconv.Itoa(w.row))
	b.WriteString(`">`)
	for i, v := range values {
		if i >= MaxCols {
			break
		}
		if v == nil {
			continue
		}
		ref := ColumnName(i) + strconv.Itoa(w.row)
		switch x := v.(type) {
		case string:
			writeInline(b, ref, x, 0)
		case Bold:
			writeInline(b, ref, string(x), 1)
		case bool:
			n := "0"
			if x {
				n = "1"
			}
			b.WriteString(`<c r="` + ref + `" t="b"><v>` + n + `</v></c>`)
		case int:
			writeNumber(b, ref, strconv.Itoa(x), 0)
		case int64:
			writeNumber(b, ref, strconv.FormatInt(x, 10), 0)
		case int32:
			writeNumber(b, ref, strconv.FormatInt(int64(x), 10), 0)
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				writeInline(b, ref, strconv.FormatFloat(x, 'g', -1, 64), 0)
			} else {
				writeNumber(b, ref, strconv.FormatFloat(x, 'g', -1, 64), 0)
			}
		case time.Time:
			style := 2 // 日期時間
			if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
				style = 3 // 只有日期
			}
			writeNumber(b, ref, strconv.FormatFloat(excelSerial(x), 'f', -1, 64), style)
		default:
			writeInline(b, ref, fmt.Sprint(x), 0)
		}
	}
	_, err := b.WriteString(`</row>`)
	return err
}

// Rows 回傳目前工作表已寫入的列數。
func (w *Writer) Rows() int { return w.row }

func writeNumber(b *bufio.Writer, ref, n string, style int) {
	b.WriteString(`<c r="` + ref + `"`)
	if style > 0 {
		b.WriteString(` s="` + strconv.Itoa(style) + `"`)
	}
	b.WriteString(`><v>` + n + `</v></c>`)
}

func writeInline(b *bufio.Writer, ref, s string, style int) {
	b.WriteString(`<c r="` + ref + `" t="inlineStr"`)
	if style > 0 {
		b.WriteString(` s="` + strconv.Itoa(style) + `"`)
	}
	b.WriteString(`><is><t xml:space="preserve">`)
	xmlEscape(b, s)
	b.WriteString(`</t></is></c>`)
}

// xmlEscape 寫出 XML 文字；XML 1.0 不允許的控制字元略過。
func xmlEscape(b *bufio.Writer, s string) {
	for _, r := range s {
		switch {
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '&':
			b.WriteString("&amp;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteRune(r)
		case r < 0x20 || r == 0xFFFE || r == 0xFFFF || r == utf8.RuneError:
			// 略過
		default:
			b.WriteRune(r)
		}
	}
}

// excelSerial 把時間轉為 Excel 的日期序號（1900 日期系統）。
func excelSerial(t time.Time) float64 {
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	return t.Sub(base).Hours() / 24
}

// ColumnName 把從 0 起算的欄索引轉為 A、B、…、Z、AA…。
func ColumnName(i int) string {
	var s []byte
	for i++; i > 0; i = (i - 1) / 26 {
		s = append([]byte{byte('A' + (i-1)%26)}, s...)
	}
	return string(s)
}

// Close 寫入活頁簿的其餘部分並結束 zip。
func (w *Writer) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	if len(w.sheets) == 0 {
		if err := w.NewSheet("Sheet1"); err != nil {
			return err
		}
	}
	if err := w.endSheet(); err != nil {
		return err
	}
	var ct, wb, rels strings.Builder
	ct.WriteString(xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	wb.WriteString(xml.Header + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	rels.WriteString(xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, name := range w.sheets {
		n := strconv.Itoa(i + 1)
		ct.WriteString(`<Override PartName="/xl/worksheets/sheet` + n + `.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`)
		var esc strings.Builder
		xml.EscapeText(&esc, []byte(name))
		wb.WriteString(`<sheet name="` + strings.ReplaceAll(esc.String(), `"`, "&quot;") + `" sheetId="` + n + `" r:id="rId` + n + `"/>`)
		rels.WriteString(`<Relationship Id="rId` + n + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet` + n + `.xml"/>`)
	}
	ct.WriteString(`</Types>`)
	wb.WriteString(`</sheets></workbook>`)
	stylesID := strconv.Itoa(len(w.sheets) + 1)
	rels.WriteString(`<Relationship Id="rId` + stylesID + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)

	// 樣式：0 一般、1 粗體（標題列）、2 日期時間、3 日期
	styles := xml.Header + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<numFmts count="1"><numFmt numFmtId="164" formatCode="yyyy-mm-dd hh:mm:ss"/></numFmts>` +
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="4"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
		`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
		`<xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs>` +
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
		`</styleSheet>`

	files := []struct{ name, body string }{
		{"[Content_Types].xml", ct.String()},
		{"_rels/.rels", xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", wb.String()},
		{"xl/_rels/workbook.xml.rels", rels.String()},
		{"xl/styles.xml", styles},
	}
	for _, f := range files {
		zf, err := w.zw.Create(f.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(zf, f.body); err != nil {
			return err
		}
	}
	return w.zw.Close()
}
