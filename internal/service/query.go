// Package service 是綁定給前端（Wails）的服務層。只依賴 driver 介面，不判斷 driver 名稱。
package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"quill/internal/driver"
)

// 事件名稱。前端以 Events.On 訂閱。
const (
	EventResultSet = "query:resultset"
	EventRows      = "query:rows"
	EventMessage   = "query:message"
	EventDone      = "query:done"
	EventText      = "query:text"
)

const (
	// DefaultMaxRows 是每個結果集保留在記憶體中的列數上限。
	DefaultMaxRows = 100_000
	// FirstBatchRows：累積到這個列數就先通知前端顯示，不等查詢結束。
	FirstBatchRows = 1_000
	// rowsEventInterval 是之後「列數增加」事件的最短間隔。
	rowsEventInterval = 200 * time.Millisecond
	// MaxFetchRows 是 FetchRows 單次最多回傳的列數。
	MaxFetchRows = 5_000
)

// Emitter 把事件送到前端。正式環境包裝 Wails 的 app.Event.Emit，測試時可替換。
type Emitter interface {
	Emit(name string, data any)
}

// EmitterFunc 讓一般函式實作 Emitter。
type EmitterFunc func(name string, data any)

func (f EmitterFunc) Emit(name string, data any) { f(name, data) }

// ResultSetEvent：一個新的結果集開始。
type ResultSetEvent struct {
	WindowID string          `json:"windowId"`
	RunID    string          `json:"runId"`
	Index    int             `json:"index"`
	Columns  []driver.Column `json:"columns"`
}

// RowsEvent：結果集目前可取得的列數。Done 表示該結果集已讀完。
type RowsEvent struct {
	WindowID  string `json:"windowId"`
	RunID     string `json:"runId"`
	Index     int    `json:"index"`
	Available int    `json:"available"` // 可用 FetchRows 取得的列數（不超過上限）
	Total     int64  `json:"total"`     // 實際讀到的列數（可能超過上限）
	Done      bool   `json:"done"`
}

// MessageEvent：訊息分頁的一則訊息。
type MessageEvent struct {
	WindowID string         `json:"windowId"`
	RunID    string         `json:"runId"`
	Message  driver.Message `json:"message"`
}

// DoneEvent：整次執行結束。
type DoneEvent struct {
	WindowID  string        `json:"windowId"`
	RunID     string        `json:"runId"`
	Elapsed   time.Duration `json:"elapsed"`
	Canceled  bool          `json:"canceled"`
	HasErrors bool          `json:"hasErrors"`
	// RowCount 是所有結果集與影響列數的合計（狀態列「資料列數」）。
	RowCount int64 `json:"rowCount"`
	// Database 是執行後的目前資料庫（指令碼中的 USE 會改變它；工具列下拉與狀態列跟著更新）。
	Database string `json:"database,omitempty"`
	// TranCount 是執行後連線上未認可的交易數（狀態列顯示；關閉視窗時詢問是否認可）。
	TranCount int `json:"tranCount"`
	// Stats 是這次執行的用戶端統計資料（前端開啟「包括用戶端統計資料」時才顯示）。
	Stats ClientStats `json:"stats"`
}

// ClientStats 是一次執行的用戶端統計資料（Shift+Alt+S，照 SSMS 能在用戶端量到的項目）。
type ClientStats struct {
	Verbs        driver.VerbCounts `json:"verbs"`
	RowsAffected int64             `json:"rowsAffected"` // INSERT、DELETE 或 UPDATE 影響的資料列
	RowsReturned int64             `json:"rowsReturned"` // SELECT 傳回的資料列
	RoundTrips   int               `json:"roundTrips"`   // 用戶端與伺服器之間的往返次數（送出的批次數）
	// ServerWait 是送出批次後等到伺服器第一個回應的時間合計；ClientProcessing＝Total − ServerWait。
	ServerWait       time.Duration `json:"serverWait"`
	ClientProcessing time.Duration `json:"clientProcessing"`
	Total            time.Duration `json:"total"`
}

// statsSink 包住 runSink，量測伺服器回覆等候時間並區分 SELECT 傳回的列與 DML 影響的列。
type statsSink struct {
	driver.ResultSink
	st       *ClientStats
	start    time.Time
	answered bool
	afterSet bool // 剛結束一個結果集：緊接著的影響列數屬於該 SELECT
}

func (k *statsSink) begin() { k.start, k.answered, k.afterSet = time.Now(), false, false }

func (k *statsSink) respond() {
	if !k.answered {
		k.answered = true
		k.st.ServerWait += time.Since(k.start)
	}
}

func (k *statsSink) end() {
	k.respond()
	k.st.RoundTrips++
}

func (k *statsSink) BeginResultSet(cols []driver.Column) {
	k.respond()
	k.afterSet = false
	k.ResultSink.BeginResultSet(cols)
}

func (k *statsSink) EndResultSet(n int64) {
	k.st.RowsReturned += n
	k.afterSet = true
	k.ResultSink.EndResultSet(n)
}

func (k *statsSink) Message(m driver.Message) {
	k.respond()
	if m.Kind == driver.MsgRowsAffected && !k.afterSet {
		k.st.RowsAffected += m.RowsAffected
	}
	k.afterSet = false
	k.ResultSink.Message(m)
}

// TextEvent：「結果到文字」目前可取得的行數。
type TextEvent struct {
	WindowID string `json:"windowId"`
	RunID    string `json:"runId"`
	Lines    int    `json:"lines"`
}

// 結果輸出方式（工具列「結果到方格／文字／檔案」，Ctrl+D／Ctrl+T／Ctrl+Shift+F）。
const (
	OutputGrid = "grid"
	OutputText = "text"
	OutputFile = "file"
)

// RunOptions 是執行查詢的選項。
type RunOptions struct {
	// Args 是具名參數（@名稱 → 值），例如「執行預存程序」對話框填入的值。值不會拼進 SQL。
	Args map[string]any `json:"args,omitempty"`
	// Output 是 grid（預設）、text 或 file。
	Output string `json:"output,omitempty"`
	// FilePath 是「結果到檔案」的檔案路徑（前端以存檔對話框取得）。
	FilePath string `json:"filePath,omitempty"`
}

// ConnInfo 描述查詢視窗目前的連線，供分頁標題與狀態列使用。
type ConnInfo struct {
	WindowID string `json:"windowId"`
	Driver   string `json:"driver"`
	Server   string `json:"server"` // MSSQL 伺服器名稱或 SQLite 檔案路徑
	User     string `json:"user,omitempty"`
	Database string `json:"database"`
	ReadOnly bool   `json:"readOnly"`
	Color    string `json:"color,omitempty"` // 連線的「使用自訂色彩」
}

// RunRecord 是一次執行的摘要（寫入查詢歷史）。
type RunRecord struct {
	Info     ConnInfo
	SQL      string
	Elapsed  time.Duration
	Rows     int64
	OK       bool
	Canceled bool
}

// QueryService 管理查詢視窗的連線與執行。
type QueryService struct {
	emit    Emitter
	maxRows atomic.Int64
	seq     atomic.Int64

	mu      sync.Mutex
	windows map[string]*window

	// onConnected 在查詢視窗連線成功後呼叫（物件總管據此加入伺服器）。
	onConnected func(cfg driver.ConnConfig, color string)
	// onRun 在每次執行結束後呼叫（查詢歷史）。
	onRun func(RunRecord)
	// defaultOptions 回傳連線存好的預設查詢選項（ConnectionService 提供）；沒有時 ok 為 false。
	defaultOptions func(ctx context.Context, cfg driver.ConnConfig) (driver.QueryOptions, bool)
}

type window struct {
	id   string
	sess driver.Session
	info ConnInfo
	cfg  driver.ConnConfig   // 新增查詢時沿用；密碼只在記憶體中
	opts driver.QueryOptions // 查詢選項（連線時套用連線預設）

	mu     sync.Mutex
	cancel context.CancelFunc // 執行中才有值
	run    *run               // 最近一次執行（保留結果供 FetchRows）
}

type run struct {
	id      string
	mu      sync.RWMutex
	results []*resultBuf
	text    []TextLine // 結果到文字
}

type resultBuf struct {
	cols  []driver.Column
	rows  [][]any
	total int64
	done  bool
	// stmt 與 ordinal 記錄這個結果集來自哪個語句的第幾個結果集（匯出時重新執行用）。
	stmt    driver.Statement
	ordinal int
}

// NewQueryService 建立服務。
func NewQueryService(emit Emitter) *QueryService {
	s := &QueryService{emit: emit, windows: map[string]*window{}}
	s.maxRows.Store(DefaultMaxRows)
	return s
}

// SetMaxRows 設定每個結果集保留的列數上限（設定畫面使用）。
func (s *QueryService) SetMaxRows(n int) {
	if n < FirstBatchRows {
		n = FirstBatchRows
	}
	s.maxRows.Store(int64(n))
}

// MaxRows 回傳目前的列數上限。
func (s *QueryService) MaxRows() int { return int(s.maxRows.Load()) }

// Connect 為查詢視窗開啟連線；視窗原有的連線會先關閉。
func (s *QueryService) Connect(ctx context.Context, windowID string, cfg driver.ConnConfig) (ConnInfo, error) {
	return s.connect(ctx, windowID, cfg, "")
}

func (s *QueryService) connect(ctx context.Context, windowID string, cfg driver.ConnConfig, color string) (ConnInfo, error) {
	sess, err := driver.Open(ctx, cfg)
	if err != nil {
		return ConnInfo{}, driver.AsUserError(err)
	}
	db, _ := sess.CurrentDatabase(ctx)
	info := ConnInfo{WindowID: windowID, Driver: cfg.Driver, Database: db, ReadOnly: sess.ReadOnly(), User: cfg.User, Color: color}
	if info.User == "" && cfg.Auth == driver.AuthWindows {
		info.User = osUserName()
	}
	info.Server = cfg.Server
	if info.Server == "" {
		info.Server = cfg.FilePath
	}

	opts := driver.DefaultQueryOptions()
	if s.defaultOptions != nil {
		if o, ok := s.defaultOptions(ctx, cfg); ok {
			if err := sess.ApplyOptions(ctx, o); err == nil {
				opts = o
			}
		}
	}

	s.mu.Lock()
	old := s.windows[windowID]
	s.windows[windowID] = &window{id: windowID, sess: sess, info: info, cfg: cfg, opts: opts}
	s.mu.Unlock()
	if old != nil {
		old.close()
	}
	if s.onConnected != nil {
		s.onConnected(cfg, color)
	}
	return info, nil
}

// Duplicate 以來源查詢視窗的連線設定（含目前的資料庫）為另一個查詢視窗開新連線（「新增查詢」）。
func (s *QueryService) Duplicate(ctx context.Context, fromWindowID, toWindowID string) (ConnInfo, error) {
	w, err := s.window(fromWindowID)
	if err != nil {
		return ConnInfo{}, err
	}
	w.mu.Lock()
	cfg, color := w.cfg, w.info.Color
	w.mu.Unlock()
	if db, err := w.sess.CurrentDatabase(ctx); err == nil && db != "" {
		cfg.Database = db
	}
	return s.connect(ctx, toWindowID, cfg, color)
}

// OpenFile 以 SQLite 檔案為查詢視窗開啟連線（拖曳檔案、檔案關聯使用）。
func (s *QueryService) OpenFile(ctx context.Context, windowID, path string, readOnly bool) (ConnInfo, error) {
	return s.Connect(ctx, windowID, driver.ConnConfig{Driver: "sqlite", FilePath: path, ReadOnly: readOnly})
}

// Disconnect 關閉查詢視窗的連線並釋放結果。
func (s *QueryService) Disconnect(windowID string) {
	s.mu.Lock()
	w := s.windows[windowID]
	delete(s.windows, windowID)
	s.mu.Unlock()
	if w != nil {
		w.close()
	}
}

// ServiceShutdown 關閉所有連線（Wails 在程式結束時呼叫，不會綁定給前端）。
func (s *QueryService) ServiceShutdown() error {
	s.mu.Lock()
	ws := s.windows
	s.windows = map[string]*window{}
	s.mu.Unlock()
	for _, w := range ws {
		w.close()
	}
	return nil
}

func (w *window) close() {
	w.mu.Lock()
	if w.cancel != nil {
		w.cancel()
	}
	w.run = nil
	w.mu.Unlock()
	w.sess.Close()
}

func (s *QueryService) window(windowID string) (*window, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.windows[windowID]
	if w == nil {
		return nil, driver.NewError(driver.CodeQuery, "這個查詢視窗尚未連線。", "請先連接到伺服器或開啟 SQLite 檔案。", nil)
	}
	return w, nil
}

// Info 回傳查詢視窗目前的連線資訊。
func (s *QueryService) Info(ctx context.Context, windowID string) (ConnInfo, error) {
	w, err := s.window(windowID)
	if err != nil {
		return ConnInfo{}, err
	}
	if db, err := w.sess.CurrentDatabase(ctx); err == nil {
		w.mu.Lock()
		w.info.Database = db
		w.mu.Unlock()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.info, nil
}

// Execute 在背景執行 SQL，立即回傳執行編號；結果以事件推送。
// baseLine 是 sqlText 在編輯器中的起始行（執行選取範圍時），用來把錯誤行號對回編輯器。
func (s *QueryService) Execute(windowID, sqlText string, baseLine int) (string, error) {
	return s.ExecuteWithArgs(windowID, sqlText, baseLine, nil)
}

// ExecuteWithArgs 與 Execute 相同，另以具名參數（@名稱 → 值）參數化執行，
// 例如「執行預存程序」對話框填入的值。值不會拼進 SQL。
func (s *QueryService) ExecuteWithArgs(windowID, sqlText string, baseLine int, args map[string]any) (string, error) {
	return s.Run(windowID, sqlText, baseLine, RunOptions{Args: args})
}

// Run 執行 SQL，可指定結果輸出到方格、文字或檔案。
func (s *QueryService) Run(windowID, sqlText string, baseLine int, opt RunOptions) (string, error) {
	w, err := s.window(windowID)
	if err != nil {
		return "", err
	}
	if baseLine < 1 {
		baseLine = 1
	}
	var file *os.File
	if opt.Output == OutputFile {
		if opt.FilePath == "" {
			return "", driver.NewError(driver.CodeQuery, "請選擇要儲存結果的檔案。", "", nil)
		}
		if file, err = os.Create(opt.FilePath); err != nil {
			return "", driver.NewError(driver.CodeQuery, "無法建立結果檔案。", "請確認資料夾存在且有寫入權限。", err)
		}
	}

	w.mu.Lock()
	if w.cancel != nil {
		w.mu.Unlock()
		if file != nil {
			file.Close()
		}
		return "", driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請等待目前的查詢完成，或先取消執行查詢。", nil)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if sec := w.opts.ExecTimeoutSec; sec > 0 {
		// 查詢選項「執行逾時」：期限到了就像取消一樣中止，訊息改為逾時
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(sec)*time.Second)
	}
	r := &run{id: strconv.FormatInt(s.seq.Add(1), 10)}
	w.cancel = cancel
	w.run = r // 釋放上一次的結果
	w.mu.Unlock()

	go s.execute(ctx, w, r, sqlText, baseLine, opt, file)
	return r.id, nil
}

// QueryOptions 回傳查詢視窗目前的查詢選項。
func (s *QueryService) QueryOptions(windowID string) (driver.QueryOptions, error) {
	w, err := s.window(windowID)
	if err != nil {
		return driver.QueryOptions{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.opts, nil
}

// SetQueryOptions 在查詢視窗的連線上套用查詢選項（「查詢選項」對話框按確定）。
func (s *QueryService) SetQueryOptions(ctx context.Context, windowID string, o driver.QueryOptions) error {
	w, err := s.window(windowID)
	if err != nil {
		return err
	}
	w.mu.Lock()
	busy := w.cancel != nil
	w.mu.Unlock()
	if busy {
		return driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請等待目前的查詢完成，或先取消執行查詢。", nil)
	}
	if err := w.sess.ApplyOptions(ctx, o); err != nil {
		return driver.AsUserError(err)
	}
	w.mu.Lock()
	w.opts = o
	w.mu.Unlock()
	return nil
}

// Cancel 取消查詢視窗正在執行的查詢；沒有執行中的查詢時不做任何事。
func (s *QueryService) Cancel(windowID string) {
	w, err := s.window(windowID)
	if err != nil {
		return
	}
	w.mu.Lock()
	if w.cancel != nil {
		w.cancel()
	}
	w.mu.Unlock()
}

// FetchRows 取得結果集 [offset, offset+limit) 的資料列（捲動時分段取用）。
func (s *QueryService) FetchRows(windowID, runID string, index, offset, limit int) ([][]any, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	r := w.run
	w.mu.Unlock()
	if r == nil || r.id != runID {
		return nil, driver.NewError(driver.CodeQuery, "這份結果已經過期。", "請重新執行查詢。", nil)
	}
	if limit <= 0 || limit > MaxFetchRows {
		limit = MaxFetchRows
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if index < 0 || index >= len(r.results) {
		return nil, driver.NewError(driver.CodeQuery, "找不到這個結果集。", "", fmt.Errorf("result index %d", index))
	}
	rows := r.results[index].rows
	if offset < 0 || offset >= len(rows) {
		return [][]any{}, nil
	}
	end := min(offset+limit, len(rows))
	out := make([][]any, end-offset)
	copy(out, rows[offset:end])
	return out, nil
}

// FetchText 取得「結果到文字」[offset, offset+limit) 的行。
func (s *QueryService) FetchText(windowID, runID string, offset, limit int) ([]TextLine, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	r := w.run
	w.mu.Unlock()
	if r == nil || r.id != runID {
		return nil, driver.NewError(driver.CodeQuery, "這份結果已經過期。", "請重新執行查詢。", nil)
	}
	if limit <= 0 || limit > MaxFetchRows {
		limit = MaxFetchRows
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if offset < 0 || offset >= len(r.text) {
		return []TextLine{}, nil
	}
	end := min(offset+limit, len(r.text))
	out := make([]TextLine, end-offset)
	copy(out, r.text[offset:end])
	return out, nil
}

// TranCount 回傳查詢視窗連線上未認可的交易數；未連線時為 0。
func (s *QueryService) TranCount(ctx context.Context, windowID string) (int, error) {
	w, err := s.window(windowID)
	if err != nil {
		return 0, nil
	}
	n, err := w.sess.OpenTranCount(ctx)
	if err != nil {
		return 0, driver.AsUserError(err)
	}
	return n, nil
}

// EndTransactions 認可（commit = true）或回復查詢視窗連線上所有未認可的交易。
func (s *QueryService) EndTransactions(ctx context.Context, windowID string, commit bool) error {
	w, err := s.window(windowID)
	if err != nil {
		return err
	}
	w.mu.Lock()
	running := w.cancel != nil
	w.mu.Unlock()
	if running {
		return driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請先取消執行中的查詢。", nil)
	}
	if err := w.sess.EndTransactions(ctx, commit); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// WriteWarning 是執行前要確認的一個沒有 WHERE 的 UPDATE／DELETE。
type WriteWarning struct {
	Verb  string `json:"verb"`
	Table string `json:"table"`
	Line  int    `json:"line"` // 編輯器行號（已加上 baseLine）
	Rows  int64  `json:"rows"` // 預估影響列數；-1 表示無法估計
}

// CheckWrites 找出指令碼中沒有 WHERE 的 UPDATE／DELETE，並估計影響列數（執行前確認用）。
func (s *QueryService) CheckWrites(ctx context.Context, windowID, sqlText string, baseLine int) ([]WriteWarning, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	if baseLine < 1 {
		baseLine = 1
	}
	out := []WriteWarning{}
	for _, st := range w.sess.Split(sqlText) {
		for _, u := range w.sess.UnfilteredWrites(st.Text) {
			rows, err := w.sess.EstimateRows(ctx, u.Table)
			if err != nil {
				rows = -1
			}
			line := st.StartLine + strings.Count(st.Text[:u.Start], "\n") + baseLine - 1
			out = append(out, WriteWarning{Verb: u.Verb, Table: strings.Join(u.Table, "."), Line: line, Rows: rows})
		}
	}
	return out, nil
}

// StatementAt 回傳游標所在的語句（Ctrl+Shift+E）。offset 是編輯器的 UTF-16 位移。
// 找不到語句時 ok 為 false。
func (s *QueryService) StatementAt(windowID, sqlText string, offset int) (st driver.Statement, ok bool, err error) {
	w, err := s.window(windowID)
	if err != nil {
		return driver.Statement{}, false, err
	}
	st, ok = w.sess.StatementAt(sqlText, utf16ToByte(sqlText, offset))
	return st, ok, nil
}

// utf16ToByte 把 JavaScript 字串位移（UTF-16 單位）換成 Go 字串的位元組位移。
func utf16ToByte(s string, units int) int {
	n := 0
	for i, r := range s {
		if n >= units {
			return i
		}
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return len(s)
}

// Catalog 回傳查詢視窗指定資料庫（空字串＝目前資料庫）的物件與資料行，供 IntelliSense 使用（Ctrl+Shift+R 重新讀取）。
func (s *QueryService) Catalog(ctx context.Context, windowID, db string) ([]driver.CatalogObject, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	if db == "" {
		w.mu.Lock()
		db = w.info.Database
		w.mu.Unlock()
	}
	objs, err := w.sess.Catalog(ctx, db)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	return objs, nil
}

// Databases 列出查詢視窗的連線上可用的資料庫（工具列「可用的資料庫」下拉，含系統資料庫），依名稱排序。
func (s *QueryService) Databases(ctx context.Context, windowID string) ([]string, error) {
	w, err := s.window(windowID)
	if err != nil {
		return nil, err
	}
	var names []string
	var walk func(parent driver.ObjectRef, depth int) error
	walk = func(parent driver.ObjectRef, depth int) error {
		objs, err := w.sess.ListObjects(ctx, parent)
		if err != nil {
			return err
		}
		for _, o := range objs {
			switch {
			case o.Ref.Kind == driver.KindDatabase:
				names = append(names, o.Ref.Database)
			case o.Ref.Kind == driver.KindFolder && depth < 2 &&
				(o.Ref.Folder == driver.FolderDatabases || o.Ref.Folder == driver.FolderSystemDatabases):
				if err := walk(o.Ref, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(driver.ObjectRef{}, 0); err != nil {
		return nil, driver.AsUserError(err)
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	return names, nil
}

// UseDatabase 切換查詢視窗目前的資料庫（工具列下拉，等同執行 USE）。
func (s *QueryService) UseDatabase(ctx context.Context, windowID, name string) (ConnInfo, error) {
	w, err := s.window(windowID)
	if err != nil {
		return ConnInfo{}, err
	}
	w.mu.Lock()
	busy := w.cancel != nil
	w.mu.Unlock()
	if busy {
		return ConnInfo{}, driver.NewError(driver.CodeQuery, "查詢正在執行中。", "請等待目前的查詢完成，或先取消執行查詢。", nil)
	}
	if err := w.sess.UseDatabase(ctx, name); err != nil {
		return ConnInfo{}, driver.AsUserError(err)
	}
	return s.Info(ctx, windowID)
}

func (s *QueryService) execute(ctx context.Context, w *window, r *run, sqlText string, baseLine int, opt RunOptions, file *os.File) {
	start := time.Now()
	sink := &runSink{s: s, w: w, r: r, maxRows: int(s.maxRows.Load()), lineOffset: baseLine - 1, index: -1}
	var fileErr error
	switch {
	case file != nil:
		// 結果到檔案：串流寫入（UTF-8 含 BOM，記事本可直接開），不受方格列數上限限制
		bw := bufio.NewWriter(file)
		bw.WriteString("\uFEFF")
		sink.text = &textFormatter{emit: func(l TextLine) {
			if fileErr == nil {
				_, fileErr = bw.WriteString(strings.ReplaceAll(l.Text, "\n", "\r\n") + "\r\n")
			}
		}}
		defer func() {
			if err := bw.Flush(); fileErr == nil {
				fileErr = err
			}
			if err := file.Close(); fileErr == nil {
				fileErr = err
			}
		}()
	case opt.Output == OutputText:
		sink.text = &textFormatter{emit: sink.appendText}
	}
	args := opt.Args
	// 查詢歷史記錄執行「前」所在的資料庫（指令碼中的 USE 會改變它），重跑時才會回到同一處
	w.mu.Lock()
	startInfo := w.info
	w.mu.Unlock()
	// 執行結束：在送出完成事件「之前」清掉執行中狀態，前端收到完成後立刻再執行才不會被擋
	finished := false
	finish := func() {
		if finished {
			return
		}
		finished = true
		w.mu.Lock()
		w.cancel = nil
		w.mu.Unlock()
	}
	defer finish()

	canceled := false
	stats := ClientStats{Verbs: w.sess.CountVerbs(sqlText)}
	timed := &statsSink{ResultSink: sink, st: &stats}
	for _, st := range w.sess.Split(sqlText) {
		st.Args = args
		if ctx.Err() != nil {
			canceled = true
			break
		}
		repeat := max(st.Repeat, 1)
		if repeat > 1 {
			sink.Message(driver.Message{Kind: driver.MsgInfo, Code: "loopBegin", Text: "開始執行迴圈"})
		}
		for i := 0; i < repeat; i++ {
			sink.stmt, sink.stmtSets = st, 0
			timed.begin()
			err := w.sess.Execute(ctx, st, timed)
			timed.end()
			sink.finishResultSet()
			if err == nil {
				continue
			}
			ue := driver.AsUserError(err)
			if ue.Code == driver.CodeCanceled && ctx.Err() != nil {
				canceled = true
				break
			}
			msg := driver.Message{Kind: driver.MsgError, Text: ue.Message, Line: ue.Line, Hint: ue.Hint}
			if d := ue.Detail(); d != "" && d != ue.Message {
				msg.Detail = d
			}
			if msg.Line == 0 {
				msg.Line = st.StartLine
			}
			sink.Message(msg)
		}
		if canceled {
			break
		}
		if repeat > 1 {
			sink.Message(driver.Message{Kind: driver.MsgInfo, Code: "loopDone", Args: []string{strconv.Itoa(repeat)}, Text: fmt.Sprintf("批次執行已完成 %d 次。", repeat)})
		}
	}

	if canceled && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		sec := strconv.Itoa(w.opts.ExecTimeoutSec)
		sink.Message(driver.Message{Kind: driver.MsgError, Code: "execTimeout", Args: []string{sec}, Text: "已超過執行逾時 " + sec + " 秒，查詢已中止。"})
	} else if canceled {
		sink.Message(driver.Message{Kind: driver.MsgError, Code: "canceledByUser", Text: "使用者已取消查詢。"})
	} else if sink.messages == 0 {
		sink.Message(driver.Message{Kind: driver.MsgInfo, Code: "commandsCompleted", Text: "命令已順利完成。"})
	}
	if sink.text != nil {
		sink.text.end()
		sink.flushText(true)
	}
	if fileErr != nil {
		sink.Message(driver.Message{Kind: driver.MsgError, Text: "寫入結果檔案時發生錯誤。", Detail: fileErr.Error()})
	}
	now := time.Now().Format("2006-01-02T15:04:05.0000000-07:00")
	sink.Message(driver.Message{Kind: driver.MsgInfo, Code: "completionTime", Args: []string{now}, Text: "完成時間: " + now})

	elapsed := time.Since(start)
	stats.Total = elapsed
	stats.ClientProcessing = max(elapsed-stats.ServerWait, 0)
	var dbName string
	if db, err := w.sess.CurrentDatabase(context.WithoutCancel(ctx)); err == nil {
		dbName = db
		w.mu.Lock()
		w.info.Database = db
		w.mu.Unlock()
	}
	tranCount, _ := w.sess.OpenTranCount(context.WithoutCancel(ctx))
	finish()
	if s.onRun != nil {
		s.onRun(RunRecord{Info: startInfo, SQL: sqlText, Elapsed: elapsed, Rows: sink.rowCount, OK: sink.errors == 0 && !canceled, Canceled: canceled})
	}
	s.emit.Emit(EventDone, DoneEvent{
		WindowID:  w.id,
		RunID:     r.id,
		Elapsed:   elapsed,
		Canceled:  canceled,
		HasErrors: sink.errors > 0,
		RowCount:  sink.rowCount,
		Database:  dbName,
		TranCount: tranCount,
		Stats:     stats,
	})
}

// runSink 把 driver 的結果寫入 run 緩衝並推送事件。只在執行 goroutine 中使用。
type runSink struct {
	s          *QueryService
	w          *window
	r          *run
	maxRows    int
	lineOffset int

	index     int // 目前結果集索引；-1 表示沒有開啟中的結果集
	stmt      driver.Statement
	stmtSets  int // 目前語句已產生的結果集數
	open      bool
	lastEmit  time.Time
	notified  bool // 是否已送出第一次列數事件
	capWarned bool
	messages  int
	errors    int
	rowCount  int64

	// text 不為 nil 時結果輸出為文字（結果到文字／檔案），不建立方格結果集
	text       *textFormatter
	textCapped bool
	textEmit   time.Time
}

// appendText 把一行加入「結果到文字」的緩衝；超過列數上限時停止保留並提示一次。
func (k *runSink) appendText(l TextLine) {
	k.r.mu.Lock()
	if len(k.r.text) >= k.maxRows {
		k.r.mu.Unlock()
		if !k.textCapped {
			k.textCapped = true
			k.s.emit.Emit(EventMessage, MessageEvent{WindowID: k.w.id, RunID: k.r.id, Message: driver.Message{Kind: driver.MsgWarning, Code: "rowCap",
				Args: []string{strconv.Itoa(k.maxRows)}, Text: fmt.Sprintf("結果超過 %d 列的顯示上限，只保留前 %d 列。如需全部資料請使用匯出。", k.maxRows, k.maxRows)}})
		}
		return
	}
	k.r.text = append(k.r.text, l)
	k.r.mu.Unlock()
	k.flushText(false)
}

// flushText 通知前端可取得的文字行數（節流）。
func (k *runSink) flushText(force bool) {
	if k.text == nil {
		return
	}
	now := time.Now()
	if !force && now.Sub(k.textEmit) < rowsEventInterval {
		return
	}
	k.textEmit = now
	k.r.mu.RLock()
	n := len(k.r.text)
	k.r.mu.RUnlock()
	k.s.emit.Emit(EventText, TextEvent{WindowID: k.w.id, RunID: k.r.id, Lines: n})
}

func (k *runSink) BeginResultSet(cols []driver.Column) {
	if k.text != nil {
		k.text.begin(cols)
		return
	}
	k.finishResultSet()
	k.r.mu.Lock()
	k.r.results = append(k.r.results, &resultBuf{cols: cols, stmt: k.stmt, ordinal: k.stmtSets})
	k.stmtSets++
	k.index = len(k.r.results) - 1
	k.r.mu.Unlock()
	k.open, k.notified, k.capWarned = true, false, false
	k.s.emit.Emit(EventResultSet, ResultSetEvent{WindowID: k.w.id, RunID: k.r.id, Index: k.index, Columns: cols})
}

func (k *runSink) Rows(batch [][]any) {
	if k.text != nil {
		k.text.rows(batch)
		return
	}
	if !k.open {
		return
	}
	k.r.mu.Lock()
	buf := k.r.results[k.index]
	buf.total += int64(len(batch))
	if room := k.maxRows - len(buf.rows); room > 0 {
		if len(batch) > room {
			batch = batch[:room]
		}
		buf.rows = append(buf.rows, batch...)
	}
	available, total := len(buf.rows), buf.total
	k.r.mu.Unlock()

	if total > int64(k.maxRows) && !k.capWarned {
		k.capWarned = true
		k.Message(driver.Message{Kind: driver.MsgWarning, Code: "rowCap", Args: []string{strconv.Itoa(k.maxRows)},
			Text: fmt.Sprintf("結果超過 %d 列的顯示上限，只保留前 %d 列。如需全部資料請使用匯出。", k.maxRows, k.maxRows)})
	}
	now := time.Now()
	if (!k.notified && available >= FirstBatchRows) || (k.notified && now.Sub(k.lastEmit) >= rowsEventInterval) {
		k.notified, k.lastEmit = true, now
		k.s.emit.Emit(EventRows, RowsEvent{WindowID: k.w.id, RunID: k.r.id, Index: k.index, Available: available, Total: total})
	}
}

func (k *runSink) EndResultSet(rowCount int64) {
	if k.text != nil {
		k.text.end()
		return
	}
	if !k.open {
		return
	}
	k.finishResultSet()
}

// finishResultSet 結束開啟中的結果集並送出最終列數。
func (k *runSink) finishResultSet() {
	if !k.open {
		return
	}
	k.open = false
	k.r.mu.Lock()
	buf := k.r.results[k.index]
	buf.done = true
	available, total := len(buf.rows), buf.total
	k.r.mu.Unlock()
	k.s.emit.Emit(EventRows, RowsEvent{WindowID: k.w.id, RunID: k.r.id, Index: k.index, Available: available, Total: total, Done: true})
}

func (k *runSink) Message(m driver.Message) {
	k.messages++
	switch m.Kind {
	case driver.MsgError:
		k.errors++
	case driver.MsgRowsAffected:
		k.rowCount += m.RowsAffected
	}
	if m.Line > 0 {
		m.Line += k.lineOffset
	}
	if k.text != nil {
		k.text.message(m)
	}
	k.s.emit.Emit(EventMessage, MessageEvent{WindowID: k.w.id, RunID: k.r.id, Message: m})
}

// osUserName 回傳目前的作業系統帳號（Windows 為「網域\帳號」），用於 Windows 驗證時的狀態列與分頁標題。
func osUserName() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}
