package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"quill/internal/driver"
	"quill/internal/sheetio"
)

// 維護工具（資料庫右鍵 › 工作）：備份、還原、匯入資料、匯出資料、產生指令碼。
// 長時間工作以 EventMaintenanceProgress 回報進度；前端取消 Wails 呼叫即取消 ctx。
// 都使用物件總管的伺服器連線（與 SSMS 相同，維護工具從物件總管開啟）。

// EventMaintenanceProgress 回報維護工作的進度。
const EventMaintenanceProgress = "maintenance:progress"

// MaintenanceProgress 是 EventMaintenanceProgress 的內容。
type MaintenanceProgress struct {
	Job     string `json:"job"`
	Percent int    `json:"percent"` // 0–100；-1 表示無法得知
	Text    string `json:"text,omitempty"`
}

// MaintenanceService 提供維護工具對話框使用的 API。
type MaintenanceService struct {
	emit     Emitter
	explorer *ExplorerService
}

// NewMaintenanceService 建立服務。
func NewMaintenanceService(emit Emitter, e *ExplorerService) *MaintenanceService {
	return &MaintenanceService{emit: emit, explorer: e}
}

func (m *MaintenanceService) progress(job string) driver.Progress {
	last := -2
	return func(p int, text string) {
		if p == last && text == "" {
			return
		}
		last = p
		if m.emit != nil && job != "" {
			m.emit.Emit(EventMaintenanceProgress, MaintenanceProgress{Job: job, Percent: p, Text: text})
		}
	}
}

func canceledErr(ctx context.Context, err error, what string) error {
	if ctx.Err() != nil {
		return driver.NewError(driver.CodeCanceled, "已取消"+what+"。", "", ctx.Err())
	}
	return driver.AsUserError(err)
}

// ---- 備份／還原 ----

// BackupPlan 檢查備份與還原的能力、權限、預設位置與可用空間（開啟對話框時呼叫；改路徑時重新檢查空間）。
func (m *MaintenanceService) BackupPlan(ctx context.Context, serverID, database, path string) (driver.BackupPlan, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return driver.BackupPlan{}, err
	}
	p, err := sess.BackupPlan(ctx, database, path)
	if err != nil {
		return p, driver.AsUserError(err)
	}
	return p, nil
}

// BackupScript 回傳備份的指令碼（對話框的「產生指令碼」）。
func (m *MaintenanceService) BackupScript(ctx context.Context, serverID string, o driver.BackupOptions) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	return sess.BackupScript(o), nil
}

// Backup 執行備份並回報進度；取消呼叫即中止。唯讀連線也可備份（不修改資料庫）。
func (m *MaintenanceService) Backup(ctx context.Context, serverID, job string, o driver.BackupOptions) error {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return err
	}
	if err := sess.Backup(ctx, o, m.progress(job)); err != nil {
		return canceledErr(ctx, err, "備份")
	}
	return nil
}

// ReadBackup 列出備份檔內的備份組與檔案（還原對話框）。
func (m *MaintenanceService) ReadBackup(ctx context.Context, serverID, path, database string, position int) (driver.BackupHeader, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return driver.BackupHeader{}, err
	}
	h, err := sess.ReadBackup(ctx, path, database, position)
	if err != nil {
		return h, driver.AsUserError(err)
	}
	return h, nil
}

// RestoreScript 回傳還原的指令碼。
func (m *MaintenanceService) RestoreScript(ctx context.Context, serverID string, o driver.RestoreOptions) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	return sess.RestoreScript(o), nil
}

// Restore 還原資料庫；回傳補充說明（SQLite：還原前自動備份的位置）。唯讀連線由 driver 拒絕。
func (m *MaintenanceService) Restore(ctx context.Context, serverID, job string, o driver.RestoreOptions) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	note, err := sess.Restore(ctx, o, m.progress(job))
	if err != nil {
		return note, canceledErr(ctx, err, "還原")
	}
	return note, nil
}

// ---- 匯入資料 ----

// ImportSource 描述要匯入的檔案（CSV／Tab 分隔文字／xlsx）。
type ImportSource struct {
	Path      string `json:"path"`
	Sheet     string `json:"sheet,omitempty"` // xlsx 的工作表；空白＝第一個
	HasHeader bool   `json:"hasHeader"`       // 第一列是欄位名稱
}

// ImportPreview 是匯入檔案的預覽（欄位對應用）。
type ImportPreview struct {
	Sheets   []string   `json:"sheets,omitempty"`
	Columns  []string   `json:"columns"`
	Rows     [][]string `json:"rows"` // 前幾列
	Total    int        `json:"total"`
	Encoding string     `json:"encoding,omitempty"` // CSV 的編碼：UTF-8 或 Big5
}

// ImportMapping 是一個來源欄位 → 目標資料行。
type ImportMapping struct {
	Source int    `json:"source"` // 來源欄位索引
	Target string `json:"target"`
}

// ImportRequest 是「匯入資料」的設定。
type ImportRequest struct {
	Source ImportSource     `json:"source"`
	Table  driver.ObjectRef `json:"table"`
	// Create 建立新資料表（以文字欄位）；否則寫入現有資料表。
	Create  bool            `json:"create"`
	Mapping []ImportMapping `json:"mapping"`
}

// maxImportBytes 是匯入檔案的大小上限（整份讀進記憶體，在交易中寫入）。
const maxImportBytes = 512 << 20

const previewRows = 50

// loadImport 讀出檔案的所有列（空白列略過）。
func loadImport(src ImportSource) (header []string, rows [][]string, sheets []string, enc string, err error) {
	st, err := os.Stat(src.Path)
	if err != nil {
		return nil, nil, nil, "", driver.NewError(driver.CodeFileNotFound, "無法讀取檔案："+src.Path, "請確認檔案存在且有讀取權限。", err)
	}
	if st.Size() > maxImportBytes {
		return nil, nil, nil, "", driver.NewError(driver.CodeQuery, "檔案太大（超過 512 MB），無法匯入。", "請分成多個檔案後再匯入。", nil)
	}
	var all [][]string
	if strings.EqualFold(filepath.Ext(src.Path), ".xlsx") {
		wb, err := sheetio.Open(src.Path)
		if err != nil {
			return nil, nil, nil, "", driver.NewError(driver.CodeQuery, "無法讀取 Excel 檔案。", "請確認是 .xlsx 格式（舊版 .xls 請先另存為 .xlsx）。", err)
		}
		defer wb.Close()
		sheets = wb.Sheets()
		if err := wb.ReadSheet(src.Sheet, func(r []string) bool { all = append(all, r); return true }); err != nil {
			return nil, nil, nil, "", driver.NewError(driver.CodeQuery, "無法讀取 Excel 工作表。", "", err)
		}
	} else {
		b, err := os.ReadFile(src.Path)
		if err != nil {
			return nil, nil, nil, "", driver.NewError(driver.CodeFileNotFound, "無法讀取檔案："+src.Path, "", err)
		}
		enc = "UTF-8"
		if !bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) && !bytes.HasPrefix(b, []byte{0xFF, 0xFE}) && !utf8.Valid(b) {
			enc = "Big5"
		}
		text := DecodeText(b)
		r := csv.NewReader(strings.NewReader(text))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		first, _, _ := strings.Cut(text, "\n")
		if strings.EqualFold(filepath.Ext(src.Path), ".tsv") || strings.EqualFold(filepath.Ext(src.Path), ".txt") ||
			strings.Count(first, "\t") > strings.Count(first, ",") {
			r.Comma = '\t'
		}
		all, err = r.ReadAll()
		if err != nil {
			return nil, nil, nil, "", driver.NewError(driver.CodeQuery, "無法解析 CSV 檔案。", "請確認是以逗號或 Tab 分隔的文字檔。", err)
		}
	}
	for _, r := range all {
		empty := true
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if !empty {
			rows = append(rows, r)
		}
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	if src.HasHeader && len(rows) > 0 {
		header = append([]string{}, rows[0]...)
		rows = rows[1:]
	}
	for len(header) < width {
		header = append(header, "")
	}
	for i := range header {
		header[i] = strings.TrimSpace(header[i])
		if header[i] == "" {
			header[i] = "Column" + strconv.Itoa(i+1)
		}
	}
	return header, rows, sheets, enc, nil
}

// PreviewImport 讀取匯入檔案，回傳欄位名稱與前幾列（欄位對應）。
func (m *MaintenanceService) PreviewImport(ctx context.Context, src ImportSource) (ImportPreview, error) {
	header, rows, sheets, enc, err := loadImport(src)
	if err != nil {
		return ImportPreview{}, err
	}
	p := ImportPreview{Sheets: sheets, Columns: header, Total: len(rows), Encoding: enc, Rows: [][]string{}}
	for i := 0; i < len(rows) && i < previewRows; i++ {
		p.Rows = append(p.Rows, rows[i])
	}
	return p, nil
}

func (r ImportRequest) targets() ([]string, error) {
	if len(r.Mapping) == 0 {
		return nil, driver.NewError(driver.CodeQuery, "沒有要匯入的欄位。", "請至少對應一個欄位。", nil)
	}
	seen := map[string]bool{}
	out := make([]string, len(r.Mapping))
	for i, mp := range r.Mapping {
		t := strings.TrimSpace(mp.Target)
		if t == "" || seen[strings.ToLower(t)] {
			return nil, driver.NewError(driver.CodeQuery, "目標資料行空白或重複："+t, "每個來源欄位只能對應到一個不同的資料行。", nil)
		}
		seen[strings.ToLower(t)] = true
		out[i] = t
	}
	if strings.TrimSpace(r.Table.Name) == "" {
		return nil, driver.NewError(driver.CodeQuery, "請指定目標資料表。", "", nil)
	}
	return out, nil
}

// ImportScript 回傳匯入對應的指令碼（新資料表的 CREATE TABLE＋參數化 INSERT 範本）。
func (m *MaintenanceService) ImportScript(ctx context.Context, serverID string, r ImportRequest) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	cols, err := r.targets()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if r.Create {
		b.WriteString(sess.CreateTableScript(r.Table, cols) + "\n")
		b.WriteString(sessGo(sess))
	}
	q := make([]string, len(cols))
	p := make([]string, len(cols))
	for i, c := range cols {
		q[i] = sess.QuoteIdent(c)
		p[i] = "@p" + strconv.Itoa(i+1)
	}
	b.WriteString("-- 每一列資料以參數 " + strings.Join(p, "、") + " 帶入（空白儲存格為 NULL）：\n")
	b.WriteString("INSERT INTO " + tableSource(r.Table, sess.QuoteIdent) + " (" + strings.Join(q, ", ") + ")\nVALUES (" + strings.Join(p, ", ") + ")\n")
	return b.String(), nil
}

// sessGo 回傳批次分隔：以 GO 分批的資料庫（MSSQL）回傳 "GO\n"，其他為空。
func sessGo(sess driver.Session) string {
	if len(sess.Split("SELECT 1\nGO\nSELECT 2")) == 2 && len(sess.Split("SELECT 1; SELECT 2")) == 1 {
		return "GO\n"
	}
	return ""
}

// ImportData 依欄位對應寫入資料（交易中進行，失敗整個回滾）；回傳寫入的列數。空白儲存格寫入 NULL。
func (m *MaintenanceService) ImportData(ctx context.Context, serverID, job string, r ImportRequest) (int64, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return 0, err
	}
	if sess.ReadOnly() {
		return 0, driver.ErrReadOnly
	}
	cols, err := r.targets()
	if err != nil {
		return 0, err
	}
	_, rows, _, _, err := loadImport(r.Source)
	if err != nil {
		return 0, err
	}
	data := make([][]any, len(rows))
	for i, row := range rows {
		vals := make([]any, len(r.Mapping))
		for j, mp := range r.Mapping {
			if mp.Source >= 0 && mp.Source < len(row) && row[mp.Source] != "" {
				vals[j] = row[mp.Source]
			}
		}
		data[i] = vals
	}
	prog := m.progress(job)
	prog(0, "")
	if r.Create {
		st := driver.Statement{Text: sess.CreateTableScript(r.Table, cols), StartLine: 1}
		sink := &collectSink{}
		if err := sess.Execute(ctx, st, sink); err != nil {
			return 0, canceledErr(ctx, err, "匯入")
		}
		if sink.err != nil {
			return 0, sink.err
		}
	}
	total := len(data)
	n, err := sess.InsertRows(ctx, r.Table, cols, data, func(done int) {
		if total > 0 {
			prog(done*100/total, "")
		}
	})
	if err != nil {
		return 0, canceledErr(ctx, err, "匯入")
	}
	return n, nil
}

// ---- 匯出資料 ----

// ExportRequest 是「匯出資料」的設定：每個資料表一個 CSV 檔，或 xlsx 一個工作表。
type ExportRequest struct {
	Tables []driver.ObjectRef `json:"tables"`
	Format string             `json:"format"` // csv、json（每個資料表一個檔案）或 xlsx
	// Folder 是輸出資料夾（CSV）；Path 是輸出檔案（xlsx，所有資料表在同一個活頁簿）。
	Folder string `json:"folder,omitempty"`
	Path   string `json:"path,omitempty"`
}

// ExportScript 回傳匯出時執行的 SELECT。
func (m *MaintenanceService) ExportScript(ctx context.Context, serverID string, r ExportRequest) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, t := range r.Tables {
		b.WriteString("SELECT * FROM " + tableSource(t, sess.QuoteIdent) + "\n" + sessGo(sess))
	}
	return b.String(), nil
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, s)
}

func tableLabel(t driver.ObjectRef) string {
	if t.Schema != "" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

// ExportData 匯出資料表；回傳寫出的檔案。取消時刪除寫到一半的檔案。
func (m *MaintenanceService) ExportData(ctx context.Context, serverID, job string, r ExportRequest) ([]string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	if len(r.Tables) == 0 {
		return nil, driver.NewError(driver.CodeQuery, "請選擇要匯出的資料表。", "", nil)
	}
	prog := m.progress(job)
	files := []string{}
	if r.Format == "xlsx" {
		if strings.TrimSpace(r.Path) == "" {
			return nil, driver.NewError(driver.CodeQuery, "請指定匯出的檔案。", "", nil)
		}
		f, err := os.Create(r.Path)
		if err != nil {
			return nil, driver.NewError(driver.CodeFileNotFound, "無法建立檔案："+r.Path, "請確認資料夾存在且有寫入權限。", err)
		}
		xw := sheetio.NewWriter(f)
		for i, t := range r.Tables {
			prog(i*100/len(r.Tables), tableLabel(t))
			if err := xw.NewSheet(tableLabel(t)); err != nil {
				f.Close()
				os.Remove(r.Path)
				return nil, driver.AsUserError(err)
			}
			sink := &xlsxSink{w: xw}
			if err := runSelect(ctx, sess, t, sink); err != nil {
				f.Close()
				os.Remove(r.Path)
				return nil, canceledErr(ctx, err, "匯出")
			}
			if sink.err != nil {
				f.Close()
				os.Remove(r.Path)
				return nil, sinkErr(sink.err)
			}
		}
		if err := xw.Close(); err != nil {
			f.Close()
			return nil, driver.AsUserError(err)
		}
		if err := f.Close(); err != nil {
			return nil, driver.AsUserError(err)
		}
		prog(100, "")
		return []string{r.Path}, nil
	}
	if strings.TrimSpace(r.Folder) == "" {
		return nil, driver.NewError(driver.CodeQuery, "請指定匯出的資料夾。", "", nil)
	}
	for i, t := range r.Tables {
		prog(i*100/len(r.Tables), tableLabel(t))
		ext := ".csv"
		if r.Format == "json" {
			ext = ".json"
		}
		path := filepath.Join(r.Folder, safeFileName(tableLabel(t))+ext)
		sink := &csvTableSink{path: path}
		err := runSelect(ctx, sess, t, sink)
		if err == nil {
			err = sink.err
		}
		if err == nil && sink.tw != nil {
			err = sink.tw.close()
		}
		if err != nil {
			if sink.tw != nil {
				sink.tw.abort()
			}
			return files, canceledErr(ctx, err, "匯出")
		}
		files = append(files, path)
	}
	prog(100, "")
	return files, nil
}

func sinkErr(err error) error {
	if errors.Is(err, sheetio.ErrTooManyRows) {
		return driver.NewError(driver.CodeQuery, "資料列超過 Excel 工作表的上限（1,048,576 列）。", "請改匯出成 CSV。", err)
	}
	return driver.AsUserError(err)
}

func runSelect(ctx context.Context, sess driver.Session, t driver.ObjectRef, sink driver.ResultSink) error {
	st := driver.Statement{Text: "SELECT * FROM " + tableSource(t, sess.QuoteIdent), StartLine: 1}
	errs := &errSink{ResultSink: sink}
	if err := sess.Execute(ctx, st, errs); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errs.err
}

// errSink 把錯誤訊息轉為錯誤（其餘轉交給內層 sink）。
type errSink struct {
	driver.ResultSink
	err error
}

func (e *errSink) Message(m driver.Message) {
	if m.Kind == driver.MsgError && e.err == nil {
		e.err = driver.NewError(driver.CodeQuery, m.Text, "", nil)
	}
}

type csvTableSink struct {
	path string
	tw   *tableFile
	err  error
}

func (c *csvTableSink) BeginResultSet(cols []driver.Column) {
	if c.tw == nil && c.err == nil {
		c.tw, c.err = createTableFile(c.path, cols)
	}
}
func (c *csvTableSink) Rows(batch [][]any) {
	if c.tw == nil {
		return
	}
	for _, r := range batch {
		c.tw.row(r)
	}
}
func (c *csvTableSink) Message(driver.Message) {}
func (c *csvTableSink) EndResultSet(int64)     {}

// xlsxSink 把結果集寫成工作表：第一列為粗體欄名；數值欄的文字（decimal）轉成數字，NULL 留空。
type xlsxSink struct {
	w       *sheetio.Writer
	numeric []bool
	err     error
}

func (x *xlsxSink) BeginResultSet(cols []driver.Column) {
	x.numeric = make([]bool, len(cols))
	head := make([]any, len(cols))
	for i, c := range cols {
		head[i] = sheetio.Bold(c.Name)
		x.numeric[i] = isNumericTypeName(c.DBType)
	}
	if x.err == nil {
		x.err = x.w.WriteRow(head)
	}
}

func (x *xlsxSink) Rows(batch [][]any) {
	for _, r := range batch {
		if x.err != nil {
			return
		}
		x.err = x.w.WriteRow(xlsxValues(r, x.numeric))
	}
}
func (x *xlsxSink) Message(driver.Message) {}
func (x *xlsxSink) EndResultSet(int64)     {}

// ---- 產生指令碼 ----

// GenerateScriptsRequest 是「產生指令碼」的設定：依序產生所選物件的 CREATE。
type GenerateScriptsRequest struct {
	Objects []driver.ObjectRef `json:"objects"`
	// DropFirst 在每個 CREATE 前加上 DROP（同 SSMS「編寫 DROP 和 CREATE 的指令碼」）。
	DropFirst bool `json:"dropFirst"`
}

// GenerateScripts 產生所選物件的指令碼：資料表依外鍵相依排序（被參考的在前），接著檢視、函數、預存程序。
// DropFirst 時先以相反順序 DROP 全部物件，再依序 CREATE（同 SSMS）。
func (m *MaintenanceService) GenerateScripts(ctx context.Context, serverID, job string, r GenerateScriptsRequest) (string, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return "", err
	}
	if len(r.Objects) == 0 {
		return "", driver.NewError(driver.CodeQuery, "請選擇要編寫指令碼的物件。", "", nil)
	}
	objs, err := scriptOrder(ctx, sess, r.Objects)
	if err != nil {
		return "", driver.AsUserError(err)
	}
	prog := m.progress(job)
	sep := sessGo(sess)
	var b strings.Builder
	b.WriteString("-- 產生時間：" + time.Now().Format("2006-01-02 15:04:05") + "\n")
	lastUse := ""
	write := func(text string) {
		text = strings.TrimRight(text, "\r\n\t ")
		// 每個物件的指令碼都以 USE [db] GO 開頭；同一個資料庫只寫一次
		if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(strings.ToUpper(first), "USE ") {
			if strings.TrimSpace(first) == lastUse {
				if after, ok := strings.CutPrefix(strings.TrimLeft(rest, "\r\n"), "GO"); ok {
					text = strings.TrimLeft(after, "\r\n")
				}
			} else {
				lastUse = strings.TrimSpace(first)
			}
		}
		b.WriteString(text + "\n")
		if sep != "" && !strings.HasSuffix(strings.ToUpper(text), "\nGO") && strings.ToUpper(text) != "GO" {
			b.WriteString(sep)
		}
		b.WriteString("\n")
	}
	steps := len(objs)
	if r.DropFirst {
		steps *= 2
	}
	done := 0
	script := func(o driver.ObjectRef, kind driver.ScriptKind) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		prog(done*100/steps, tableLabel(o))
		done++
		text, err := sess.Script(ctx, o, kind)
		if err != nil {
			return err
		}
		write(text)
		return nil
	}
	if r.DropFirst {
		for i := len(objs) - 1; i >= 0; i-- {
			if err := script(objs[i], driver.ScriptDrop); err != nil {
				return "", canceledErr(ctx, err, "產生指令碼")
			}
		}
	}
	for _, o := range objs {
		if err := script(o, driver.ScriptCreate); err != nil {
			return "", canceledErr(ctx, err, "產生指令碼")
		}
	}
	prog(100, "")
	return b.String(), nil
}

// scriptOrder 排出建立順序：資料表（依外鍵相依，被參考的在前；循環參考維持原順序）、檢視、函數、預存程序。
func scriptOrder(ctx context.Context, sess driver.Session, in []driver.ObjectRef) ([]driver.ObjectRef, error) {
	order := map[driver.ObjectKind]int{driver.KindTable: 0, driver.KindView: 1, driver.KindFunction: 2, driver.KindProcedure: 3}
	objs := append([]driver.ObjectRef{}, in...)
	sort.SliceStable(objs, func(i, j int) bool { return order[objs[i].Kind] < order[objs[j].Kind] })
	key := func(o driver.ObjectRef) string { return strings.ToLower(o.Schema + "." + o.Name) }
	var tables []driver.ObjectRef
	for _, o := range objs {
		if o.Kind == driver.KindTable {
			tables = append(tables, o)
		}
	}
	if len(tables) < 2 {
		return objs, nil
	}
	selected := map[string]bool{}
	for _, t := range tables {
		selected[key(t)] = true
	}
	deps := map[string][]string{}
	for _, t := range tables {
		info, err := sess.Describe(ctx, t)
		if err != nil {
			return nil, err
		}
		if info == nil {
			continue
		}
		for _, fk := range info.ForeignKeys {
			ref := fk.RefTable
			if ref.Schema == "" {
				ref.Schema = t.Schema
			}
			if k := key(ref); selected[k] && k != key(t) {
				deps[key(t)] = append(deps[key(t)], k)
			}
		}
	}
	// 深度優先：先放它參考的資料表
	placed := map[string]bool{}
	visiting := map[string]bool{}
	byKey := map[string]driver.ObjectRef{}
	for _, t := range tables {
		byKey[key(t)] = t
	}
	var sorted []driver.ObjectRef
	var visit func(k string)
	visit = func(k string) {
		if placed[k] || visiting[k] {
			return
		}
		visiting[k] = true
		for _, d := range deps[k] {
			visit(d)
		}
		visiting[k] = false
		placed[k] = true
		sorted = append(sorted, byKey[k])
	}
	for _, t := range tables {
		visit(key(t))
	}
	return append(sorted, objs[len(tables):]...), nil
}

// xlsxValues 把一列轉成工作表的儲存格值：數值欄的文字（decimal、money）在不失精度時轉成數字。
func xlsxValues(r []any, numeric []bool) []any {
	out := make([]any, len(r))
	for i, v := range r {
		switch x := v.(type) {
		case string:
			out[i] = x
			if i < len(numeric) && numeric[i] && numericText.MatchString(x) && len(strings.TrimLeft(strings.ReplaceAll(strings.TrimPrefix(x, "-"), ".", ""), "0")) <= 15 {
				if f, err := strconv.ParseFloat(x, 64); err == nil {
					out[i] = f
				}
			}
		case driver.Blob:
			out[i] = "0x" + strings.ToUpper(x.Hex)
		case nil, bool, int64, float64, time.Time:
			out[i] = x
		default:
			out[i] = textValue(v)
		}
	}
	return out
}

// Objects 列出資料庫中的資料表、檢視、函數與預存程序（匯出資料、產生指令碼的物件清單）。
func (m *MaintenanceService) Objects(ctx context.Context, serverID, database string) ([]driver.ObjectRef, error) {
	sess, err := m.explorer.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	cat, err := sess.Catalog(ctx, database)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	out := make([]driver.ObjectRef, 0, len(cat))
	for _, o := range cat {
		out = append(out, driver.ObjectRef{Kind: o.Kind, Database: database, Schema: o.Schema, Name: o.Name})
	}
	return out, nil
}
