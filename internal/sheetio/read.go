package sheetio

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

// Workbook 是開啟中的 .xlsx 活頁簿（讀取用）。
type Workbook struct {
	zr      *zip.ReadCloser
	files   map[string]*zip.File
	shared  []string
	dateFmt map[int]bool // 儲存格樣式索引 → 是否為日期格式
	sheets  []sheetRef
}

type sheetRef struct {
	Name string
	Path string
}

// ErrNotXLSX 表示檔案不是 Excel 活頁簿（.xlsx）。
var ErrNotXLSX = errors.New("sheetio: 不是 Excel 活頁簿（.xlsx）")

// Open 開啟 .xlsx 檔案。
func Open(name string) (*Workbook, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, ErrNotXLSX
	}
	wb := &Workbook{zr: zr, files: map[string]*zip.File{}, dateFmt: map[int]bool{}}
	for _, f := range zr.File {
		wb.files[strings.TrimPrefix(f.Name, "/")] = f
	}
	if err := wb.load(); err != nil {
		zr.Close()
		return nil, err
	}
	return wb, nil
}

// Close 關閉檔案。
func (wb *Workbook) Close() error { return wb.zr.Close() }

// Sheets 回傳工作表名稱（依活頁簿順序）。
func (wb *Workbook) Sheets() []string {
	out := make([]string, len(wb.sheets))
	for i, s := range wb.sheets {
		out[i] = s.Name
	}
	return out
}

func (wb *Workbook) decode(name string, v any) error {
	f, ok := wb.files[name]
	if !ok {
		return fmt.Errorf("%w：缺少 %s", ErrNotXLSX, name)
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	return xml.NewDecoder(r).Decode(v)
}

func (wb *Workbook) load() error {
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := wb.decode("xl/workbook.xml", &book); err != nil {
		return err
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := wb.decode("xl/_rels/workbook.xml.rels", &rels); err != nil {
		return err
	}
	targets := map[string]string{}
	for _, r := range rels.Rels {
		t := r.Target
		if strings.HasPrefix(t, "/") {
			t = strings.TrimPrefix(t, "/")
		} else {
			t = path.Join("xl", t)
		}
		targets[r.ID] = t
	}
	for _, s := range book.Sheets {
		if p, ok := targets[s.RID]; ok {
			wb.sheets = append(wb.sheets, sheetRef{Name: s.Name, Path: p})
		}
	}
	if len(wb.sheets) == 0 {
		return fmt.Errorf("%w：沒有工作表", ErrNotXLSX)
	}

	// 共用字串（可省略）
	if _, ok := wb.files["xl/sharedStrings.xml"]; ok {
		var sst struct {
			SI []richText `xml:"si"`
		}
		if err := wb.decode("xl/sharedStrings.xml", &sst); err != nil {
			return err
		}
		wb.shared = make([]string, len(sst.SI))
		for i, si := range sst.SI {
			wb.shared[i] = si.String()
		}
	}

	// 樣式：找出日期格式，讀取時把日期序號轉回日期文字
	if _, ok := wb.files["xl/styles.xml"]; ok {
		var st struct {
			NumFmts []struct {
				ID   int    `xml:"numFmtId,attr"`
				Code string `xml:"formatCode,attr"`
			} `xml:"numFmts>numFmt"`
			Xfs []struct {
				NumFmtID int `xml:"numFmtId,attr"`
			} `xml:"cellXfs>xf"`
		}
		if err := wb.decode("xl/styles.xml", &st); err == nil {
			custom := map[int]bool{}
			for _, f := range st.NumFmts {
				custom[f.ID] = isDateFormat(f.Code)
			}
			for i, x := range st.Xfs {
				id := x.NumFmtID
				wb.dateFmt[i] = (id >= 14 && id <= 22) || (id >= 45 && id <= 47) || custom[id]
			}
		}
	}
	return nil
}

// isDateFormat 判斷自訂數值格式是否為日期／時間（去掉引號與 [] 內的文字後看有沒有 y、m、d、h、s）。
func isDateFormat(code string) bool {
	var b strings.Builder
	inQuote, inBracket := false, false
	for _, r := range strings.ToLower(code) {
		switch {
		case r == '"':
			inQuote = !inQuote
		case inQuote:
		case r == '[':
			inBracket = true
		case r == ']':
			inBracket = false
		case inBracket:
		default:
			b.WriteRune(r)
		}
	}
	s := b.String()
	return strings.ContainsAny(s, "ydhs") || (strings.Contains(s, "m") && !strings.Contains(s, "0"))
}

type richText struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r richText) String() string {
	if len(r.R) == 0 {
		return r.T
	}
	var b strings.Builder
	b.WriteString(r.T)
	for _, x := range r.R {
		b.WriteString(x.T)
	}
	return b.String()
}

// ReadSheet 逐列讀出工作表的儲存格文字；fn 回傳 false 時停止。
// 空白列也會回報（長度 0），列中缺少的儲存格補空字串。數字以最短的十進位寫法表示，日期轉為 yyyy-mm-dd[ hh:mm:ss]。
func (wb *Workbook) ReadSheet(name string, fn func(row []string) bool) error {
	var ref *sheetRef
	for i := range wb.sheets {
		if wb.sheets[i].Name == name {
			ref = &wb.sheets[i]
			break
		}
	}
	if ref == nil {
		if name != "" {
			return fmt.Errorf("sheetio: 找不到工作表 %q", name)
		}
		ref = &wb.sheets[0]
	}
	f, ok := wb.files[ref.Path]
	if !ok {
		return fmt.Errorf("%w：缺少 %s", ErrNotXLSX, ref.Path)
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	dec := xml.NewDecoder(r)
	lastRow := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "row" {
			continue
		}
		var row struct {
			R     int `xml:"r,attr"`
			Cells []struct {
				R  string   `xml:"r,attr"`
				T  string   `xml:"t,attr"`
				S  int      `xml:"s,attr"`
				V  string   `xml:"v"`
				IS richText `xml:"is"`
			} `xml:"c"`
		}
		if err := dec.DecodeElement(&row, &se); err != nil {
			return err
		}
		if row.R == 0 {
			row.R = lastRow + 1
		}
		// 跳過的列以空白列回報，讓列號對得上
		for lastRow+1 < row.R {
			lastRow++
			if !fn(nil) {
				return nil
			}
		}
		lastRow = row.R
		var out []string
		next := 0
		for _, c := range row.Cells {
			col := next
			if c.R != "" {
				if i, ok := columnIndex(c.R); ok {
					col = i
				}
			}
			for len(out) < col {
				out = append(out, "")
			}
			var v string
			switch c.T {
			case "s":
				if i, err := strconv.Atoi(c.V); err == nil && i >= 0 && i < len(wb.shared) {
					v = wb.shared[i]
				}
			case "inlineStr":
				v = c.IS.String()
			case "b":
				if c.V == "1" {
					v = "TRUE"
				} else {
					v = "FALSE"
				}
			case "str", "e":
				v = c.V
			default:
				v = c.V
				if v != "" && wb.dateFmt[c.S] {
					if f, err := strconv.ParseFloat(v, 64); err == nil {
						v = serialToText(f)
					}
				}
			}
			out = append(out, v)
			next = col + 1
		}
		if !fn(out) {
			return nil
		}
	}
}

// columnIndex 把儲存格參照（例如 "AB12"）轉為從 0 起算的欄索引。
func columnIndex(ref string) (int, bool) {
	n := 0
	i := 0
	for ; i < len(ref); i++ {
		c := ref[i]
		if c < 'A' || c > 'Z' {
			break
		}
		n = n*26 + int(c-'A'+1)
	}
	if i == 0 {
		return 0, false
	}
	return n - 1, true
}

func serialToText(f float64) string {
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	days := math.Floor(f)
	secs := math.Round((f - days) * 86400)
	t := base.AddDate(0, 0, int(days)).Add(time.Duration(secs) * time.Second)
	if secs == 0 {
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04:05")
}
