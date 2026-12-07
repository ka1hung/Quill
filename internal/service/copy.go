package service

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"quill/internal/driver"
	"quill/internal/sheetio"
)

// 方格複製格式。
const (
	CopyText     = "text"     // 同 SSMS：Tab 分隔、CRLF 換行
	CopyInsert   = "insert"   // INSERT 語句（值以該資料庫的常值寫法）
	CopyJSON     = "json"     // 物件陣列
	CopyMarkdown = "markdown" // Markdown 表格
)

// RowRange 是 [From, To) 的資料列範圍。
type RowRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// CopyRequest 描述方格中要複製的範圍：資料列範圍與欄位（依顯示順序）。
type CopyRequest struct {
	Index   int        `json:"index"` // 結果集
	Rows    []RowRange `json:"rows"`
	Cols    []int      `json:"cols"`
	Format  string     `json:"format"`
	Headers bool       `json:"headers"` // 連同標頭一起複製（只影響 text）
	// Table 是 INSERT 的目標資料表名稱（結果集不一定來自單一資料表，由使用者事後修改）。
	Table string `json:"table"`
}

// maxCopyCells 是一次複製的儲存格上限，避免把數百萬格塞進剪貼簿。
const maxCopyCells = 5_000_000

// CopyCells 依方格選取範圍產生要放進剪貼簿的文字。資料取自 Go 端保留的結果（不受前端已載入範圍限制）。
func (s *QueryService) CopyCells(windowID, runID string, req CopyRequest) (string, error) {
	w, err := s.window(windowID)
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	r := w.run
	w.mu.Unlock()
	if r == nil || r.id != runID {
		return "", driver.NewError(driver.CodeQuery, "這份結果已經過期。", "請重新執行查詢。", nil)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if req.Index < 0 || req.Index >= len(r.results) {
		return "", driver.NewError(driver.CodeQuery, "找不到這個結果集。", "", fmt.Errorf("result index %d", req.Index))
	}
	buf := r.results[req.Index]
	cols := make([]driver.Column, 0, len(req.Cols))
	for _, c := range req.Cols {
		if c < 0 || c >= len(buf.cols) {
			return "", driver.NewError(driver.CodeQuery, "選取的欄位不存在。", "", fmt.Errorf("column %d", c))
		}
		cols = append(cols, buf.cols[c])
	}
	var rows [][]any
	for _, rg := range req.Rows {
		from, to := max(rg.From, 0), min(rg.To, len(buf.rows))
		for i := from; i < to; i++ {
			row := make([]any, len(req.Cols))
			for j, c := range req.Cols {
				if c < len(buf.rows[i]) {
					row[j] = buf.rows[i][c]
				}
			}
			rows = append(rows, row)
		}
		if len(rows)*max(len(cols), 1) > maxCopyCells {
			return "", driver.NewError(driver.CodeQuery, "選取的範圍太大，無法複製到剪貼簿。", "請縮小範圍，或改用「另存結果」。", nil)
		}
	}
	switch req.Format {
	case CopyInsert:
		return insertText(w.sess, req.Table, cols, rows), nil
	case CopyJSON:
		return jsonText(cols, rows)
	case CopyMarkdown:
		return markdownText(cols, rows), nil
	default:
		return tsvText(cols, rows, req.Headers), nil
	}
}

// cellText 是複製用的儲存格文字（NULL 為 "NULL"、二進位為 0x…，同 SSMS 方格）。
func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case driver.Blob:
		return "0x" + x.Hex + blobMore(x)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

func blobMore(b driver.Blob) string {
	if b.Len*2 > len(b.Hex) {
		return "…"
	}
	return ""
}

func tsvText(cols []driver.Column, rows [][]any, headers bool) string {
	var sb strings.Builder
	if headers {
		for j, c := range cols {
			if j > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(c.Name)
		}
		sb.WriteString("\r\n")
	}
	for i, row := range rows {
		if i > 0 {
			sb.WriteString("\r\n")
		}
		for j, v := range row {
			if j > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(cellText(v))
		}
	}
	return sb.String()
}

var numericText = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][-+]?\d+)?$`)

func isNumericColumn(c driver.Column) bool {
	return isNumericTypeName(c.DBType)
}

func isNumericTypeName(t string) bool {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "TINYINT", "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY", "FLOAT", "REAL", "DOUBLE":
		return true
	}
	return false
}

// insertText 產生 INSERT 語句；識別碼與常值的寫法由該連線的 driver 決定（MSSQL N'…'、SQLite X'…' 等）。
// 過長而只保留預覽的二進位值無法完整還原，寫成 NULL 並加註解。
func insertText(sess driver.Session, table string, cols []driver.Column, rows [][]any) string {
	if table == "" {
		table = "Table"
	}
	names := make([]string, len(cols))
	for j, c := range cols {
		names[j] = sess.QuoteIdent(c.Name)
	}
	head := "INSERT INTO " + sess.QuoteIdent(table) + " (" + strings.Join(names, ", ") + ") VALUES ("
	var sb strings.Builder
	for i, row := range rows {
		if i > 0 {
			sb.WriteString("\r\n")
		}
		sb.WriteString(head)
		for j, v := range row {
			if j > 0 {
				sb.WriteString(", ")
			}
			switch x := v.(type) {
			case driver.Blob:
				if blobMore(x) != "" {
					sb.WriteString("NULL /* 二進位值過長，未複製 */")
					continue
				}
			case string:
				if isNumericColumn(cols[j]) && numericText.MatchString(x) {
					sb.WriteString(x)
					continue
				}
			}
			sb.WriteString(sess.Literal(v))
		}
		sb.WriteString(");")
	}
	return sb.String()
}

func jsonText(cols []driver.Column, rows [][]any) (string, error) {
	var sb strings.Builder
	sb.WriteString("[")
	for i, row := range rows {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString("\n  ")
		if err := writeJSONRow(&sb, cols, row); err != nil {
			return "", err
		}
	}
	if len(rows) > 0 {
		sb.WriteString("\n")
	}
	sb.WriteString("]")
	return sb.String(), nil
}

// writeJSONRow 把一列寫成 JSON 物件：數值欄位的精確小數（Go 端以字串保存）輸出成 JSON 數字，二進位為 "0x…"。
func writeJSONRow(w interface {
	WriteString(string) (int, error)
	Write([]byte) (int, error)
}, cols []driver.Column, row []any) error {
	w.WriteString("{")
	for j, v := range row {
		if j > 0 {
			w.WriteString(", ")
		}
		name := ""
		if j < len(cols) {
			name = cols[j].Name
		}
		k, _ := json.Marshal(name)
		w.Write(k)
		w.WriteString(": ")
		var val any = v
		switch x := v.(type) {
		case driver.Blob:
			val = cellText(x)
		case string:
			if j < len(cols) && isNumericColumn(cols[j]) && numericText.MatchString(x) {
				w.WriteString(x)
				continue
			}
		}
		b, err := json.Marshal(val)
		if err != nil {
			return err
		}
		w.Write(b)
	}
	w.WriteString("}")
	return nil
}

func markdownText(cols []driver.Column, rows [][]any) string {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "|", `\|`)
		return strings.NewReplacer("\r\n", "<br>", "\n", "<br>", "\r", "<br>").Replace(s)
	}
	var sb strings.Builder
	sb.WriteString("|")
	for _, c := range cols {
		sb.WriteString(" " + esc(c.Name) + " |")
	}
	sb.WriteString("\n|")
	for _, c := range cols {
		if isNumericColumn(c) {
			sb.WriteString(" ---: |")
		} else {
			sb.WriteString(" --- |")
		}
	}
	for _, row := range rows {
		sb.WriteString("\n|")
		for _, v := range row {
			sb.WriteString(" " + esc(cellText(v)) + " |")
		}
	}
	return sb.String()
}

// SaveResults 把一個結果集另存成檔案（方格右鍵「另存結果」）：.csv 以逗號分隔（必要時加引號），
// 其他副檔名以 Tab 分隔；UTF-8 含 BOM（Excel 開啟中文不會亂碼）、CRLF 換行、含標頭。
func (s *QueryService) SaveResults(windowID, runID string, index int, path string) error {
	w, err := s.window(windowID)
	if err != nil {
		return err
	}
	w.mu.Lock()
	r := w.run
	w.mu.Unlock()
	if r == nil || r.id != runID {
		return driver.NewError(driver.CodeQuery, "這份結果已經過期。", "請重新執行查詢。", nil)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if index < 0 || index >= len(r.results) {
		return driver.NewError(driver.CodeQuery, "找不到這個結果集。", "", fmt.Errorf("result index %d", index))
	}
	buf := r.results[index]
	tw, err := createTableFile(path, buf.cols)
	if err != nil {
		return err
	}
	for _, row := range buf.rows {
		tw.row(row)
	}
	return tw.close()
}

// tableFile 把結果集寫成檔案，格式依副檔名：
//   - .xlsx：Excel 活頁簿，第一列為粗體欄名，數值欄寫成數字（單一工作表上限 1,048,576 列）
//   - .json：物件陣列（UTF-8，無 BOM）
//   - .csv：逗號分隔（必要時加引號）；其他副檔名以 Tab 分隔
//
// 文字格式為 UTF-8 含 BOM（Excel 才能正確顯示中文）、CRLF 換行、第一列為標頭。
type tableFile struct {
	path    string
	f       *os.File
	bw      *bufio.Writer
	kind    string // csv、tsv、xlsx、json
	cols    []driver.Column
	xw      *sheetio.Writer
	numeric []bool
	err     error // 寫入失敗（例如超過工作表列數上限）；close 時回報
	rows    int64
}

func createTableFile(path string, cols []driver.Column) (*tableFile, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, driver.NewError(driver.CodeFileNotFound, "無法建立檔案："+path, "請確認資料夾存在且有寫入權限。", err)
	}
	tw := &tableFile{path: path, f: f, bw: bufio.NewWriter(f), cols: cols, kind: "tsv"}
	switch strings.ToLower(fileExt(path)) {
	case ".csv":
		tw.kind = "csv"
	case ".xlsx":
		tw.kind = "xlsx"
	case ".json":
		tw.kind = "json"
	}
	names := make([]any, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	switch tw.kind {
	case "xlsx":
		tw.xw = sheetio.NewWriter(tw.bw)
		tw.numeric = make([]bool, len(cols))
		head := make([]any, len(cols))
		for i, c := range cols {
			head[i] = sheetio.Bold(c.Name)
			tw.numeric[i] = isNumericColumn(c)
		}
		tw.err = tw.xw.NewSheet("Results")
		if tw.err == nil {
			tw.err = tw.xw.WriteRow(head)
		}
	case "json":
		tw.bw.WriteString("[")
	default:
		tw.bw.WriteString("\xef\xbb\xbf")
		tw.write(names)
	}
	return tw, nil
}

func (tw *tableFile) field(s string) string {
	if tw.kind == "csv" && strings.ContainsAny(s, ",\"\r\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

func (tw *tableFile) write(row []any) {
	for j, v := range row {
		if j > 0 {
			if tw.kind == "csv" {
				tw.bw.WriteByte(',')
			} else {
				tw.bw.WriteByte('\t')
			}
		}
		tw.bw.WriteString(tw.field(cellText(v)))
	}
	tw.bw.WriteString("\r\n")
}

func (tw *tableFile) row(row []any) {
	if tw.err != nil {
		return
	}
	switch tw.kind {
	case "xlsx":
		tw.err = tw.xw.WriteRow(xlsxValues(row, tw.numeric))
	case "json":
		if tw.rows > 0 {
			tw.bw.WriteString(",")
		}
		tw.bw.WriteString("\n  ")
		tw.err = writeJSONRow(tw.bw, tw.cols, row)
	default:
		tw.write(row)
	}
	tw.rows++
}

// abort 關閉並刪除寫到一半的檔案（取消或失敗時）。
func (tw *tableFile) abort() {
	tw.f.Close()
	os.Remove(tw.path)
}

func (tw *tableFile) close() error {
	if tw.err != nil {
		tw.abort()
		return sinkErr(tw.err)
	}
	var err error
	switch tw.kind {
	case "xlsx":
		err = tw.xw.Close()
	case "json":
		if tw.rows > 0 {
			tw.bw.WriteString("\n")
		}
		tw.bw.WriteString("]\n")
	}
	if err == nil {
		err = tw.bw.Flush()
	}
	if err != nil {
		tw.abort()
		return driver.NewError(driver.CodeFileNotFound, "寫入檔案時發生錯誤："+tw.path, "", err)
	}
	if err := tw.f.Close(); err != nil {
		return driver.NewError(driver.CodeFileNotFound, "寫入檔案時發生錯誤："+tw.path, "", err)
	}
	return nil
}

func fileExt(p string) string {
	if i := strings.LastIndexAny(p, `.\/`); i >= 0 && p[i] == '.' {
		return p[i:]
	}
	return ""
}
