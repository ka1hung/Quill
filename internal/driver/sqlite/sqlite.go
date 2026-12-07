// Package sqlite 是 SQLite 的 driver 實作（modernc.org/sqlite，純 Go，不需 CGO）。
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	msqlite "modernc.org/sqlite"

	"quill/internal/driver"
	"quill/internal/splitter"
)

// DefaultBusyTimeout 是 busy_timeout 的預設值。
const DefaultBusyTimeout = 5000 * time.Millisecond

// rowBatch 是每次交給 ResultSink 的列數。
const rowBatch = 500

// SQLite 主要錯誤碼（sqlite3.h）。
const (
	codeBusy      = 5
	codeReadOnly  = 8
	codeInterrupt = 9
	codeCantOpen  = 14
	codeNotADB    = 26
)

func init() { driver.Register(Driver{}) }

// Driver 實作 driver.Driver。
type Driver struct{}

func (Driver) Name() string { return "sqlite" }

// DSN 組出 modernc.org/sqlite 的連線字串。唯讀時使用 mode=ro，由 SQLite 引擎擋下寫入。
func DSN(path string, readOnly bool, busy time.Duration) string {
	if busy <= 0 {
		busy = DefaultBusyTimeout
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // Windows：C:/x → /C:/x，產生 file:///C:/x
	}
	u := url.URL{Scheme: "file", Path: p}
	q := url.Values{}
	if readOnly {
		q.Set("mode", "ro")
	} else {
		q.Set("mode", "rw") // 不自動建立不存在的檔案
	}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()
	return u.String()
}

// Open 開啟 SQLite 檔案。
func (Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Session, error) {
	path := cfg.FilePath
	if path == "" {
		return nil, driver.NewError(driver.CodeFileNotFound, "請指定 SQLite 檔案。", "", nil)
	}
	if st, err := os.Stat(path); err != nil {
		return nil, driver.NewError(driver.CodeFileNotFound, "找不到檔案："+path, "請確認路徑是否正確、檔案是否已被移動或刪除。", err)
	} else if st.IsDir() {
		return nil, driver.NewError(driver.CodeFileNotFound, "這是資料夾，不是 SQLite 檔案："+path, "請選擇 .db、.sqlite 等資料庫檔案。", nil)
	}

	db, err := sql.Open("sqlite", DSN(path, cfg.ReadOnly, cfg.BusyTimeout))
	if err != nil {
		return nil, wrapErr(err)
	}
	// 執行用連線固定一條，交易與暫存表才能跨語句保留；其餘給物件總管讀取結構。
	db.SetMaxOpenConns(4)
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, wrapOpenErr(err, path)
	}
	var v int
	if err := conn.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&v); err != nil {
		conn.Close()
		db.Close()
		return nil, wrapOpenErr(err, path)
	}
	return &Session{db: db, conn: conn, readOnly: cfg.ReadOnly, current: "main"}, nil
}

// CountVerbs 估計各類語句的數目（用戶端統計資料）。
func (s *Session) CountVerbs(sqlText string) driver.VerbCounts {
	return splitter.CountVerbs(sqlText, splitter.SQLite)
}

// Session 實作 driver.Session。
type Session struct {
	db       *sql.DB
	conn     *sql.Conn // 執行查詢專用
	readOnly bool

	mu      sync.Mutex
	current string

	noCount atomic.Bool // 查詢選項 SET NOCOUNT：不回報影響列數
}

func (s *Session) ReadOnly() bool { return s.readOnly }

func (s *Session) Split(sqlText string) []driver.Statement {
	return splitter.Split(sqlText, splitter.SQLite)
}

func (s *Session) HasWrites(sqlText string) bool {
	return splitter.WriteKeyword(sqlText, splitter.SQLite) != ""
}

func (s *Session) UnfilteredWrites(sqlText string) []driver.UnfilteredWrite {
	return splitter.UnfilteredWrites(sqlText, splitter.SQLite)
}

// EstimateRows 以 count(*) 計算資料列數（識別碼加引號，不接受外部 SQL 片段）。
func (s *Session) EstimateRows(ctx context.Context, table []string) (int64, error) {
	if len(table) == 0 || len(table) > 2 {
		return -1, nil
	}
	parts := make([]string, len(table))
	for i, p := range table {
		parts[i] = quoteIdent(p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	if err := s.conn.QueryRowContext(ctx, `SELECT count(*) FROM `+strings.Join(parts, ".")).Scan(&n); err != nil {
		return -1, err
	}
	return n, nil
}

func (s *Session) StatementAt(sqlText string, offset int) (driver.Statement, bool) {
	return splitter.StatementAt(sqlText, splitter.SQLite, offset)
}

func (s *Session) Close() error {
	err := s.conn.Close()
	if e := s.db.Close(); err == nil {
		err = e
	}
	return err
}

// Execute 執行一個語句並把結果串流給 sink。
func (s *Session) Execute(ctx context.Context, st driver.Statement, sink driver.ResultSink) error {
	start := time.Now()
	rows, err := s.conn.QueryContext(ctx, st.Text, driver.NamedArgs(st.Text, st.Args)...)
	if err != nil {
		return s.stmtErr(ctx, err, st)
	}
	defer rows.Close()

	types, err := rows.ColumnTypes()
	if err != nil {
		return s.stmtErr(ctx, err, st)
	}

	if len(types) == 0 {
		// 非查詢語句：讀到結尾確保語句已執行完畢。DML 回報影響列數。
		for rows.Next() {
		}
		if err := rows.Err(); err != nil {
			return s.stmtErr(ctx, err, st)
		}
		rows.Close()
		if splitter.IsDML(splitter.Verb(st.Text, splitter.SQLite)) {
			var n int64
			if err := s.conn.QueryRowContext(ctx, "SELECT changes()").Scan(&n); err == nil {
				if !s.noCount.Load() {
					sink.Message(driver.Message{Kind: driver.MsgRowsAffected, RowsAffected: n, Elapsed: time.Since(start)})
				}
			}
		}
		return nil
	}

	cols := make([]driver.Column, len(types))
	for i, t := range types {
		cols[i] = driver.Column{Name: t.Name(), DBType: strings.ToUpper(t.DatabaseTypeName()), Nullable: true}
		if n, ok := t.Nullable(); ok {
			cols[i].Nullable = n
		}
	}
	sink.BeginResultSet(cols)

	var count int64
	batch := make([][]any, 0, rowBatch)
	dest := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range dest {
		ptrs[i] = &dest[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			sink.EndResultSet(count)
			return s.stmtErr(ctx, err, st)
		}
		row := make([]any, len(cols))
		for i, v := range dest {
			row[i] = driver.Normalize(v, cols[i].DBType)
		}
		batch = append(batch, row)
		count++
		if len(batch) == rowBatch {
			sink.Rows(batch)
			batch = make([][]any, 0, rowBatch)
		}
	}
	if len(batch) > 0 {
		sink.Rows(batch)
	}
	sink.EndResultSet(count)
	if err := rows.Err(); err != nil {
		return s.stmtErr(ctx, err, st)
	}
	if !s.noCount.Load() {
		sink.Message(driver.Message{Kind: driver.MsgRowsAffected, RowsAffected: count, Elapsed: time.Since(start)})
	}
	return nil
}

// ApplyOptions 套用查詢選項中 SQLite 有對應的項目：NOCOUNT、鎖定逾時（busy_timeout）。
// 其餘（ROWCOUNT、隔離等級、STATISTICS）SQLite 沒有對應，略過；介面上也不提供。
func (s *Session) ApplyOptions(ctx context.Context, o driver.QueryOptions) error {
	if err := o.Validate(); err != nil {
		return err
	}
	s.noCount.Store(o.NoCount)
	ms := o.LockTimeoutMs
	if ms < 0 {
		ms = 1<<31 - 1 // 無限等待
	}
	// PRAGMA 不接受參數；ms 是已檢查範圍的整數
	if _, err := s.conn.ExecContext(ctx, "PRAGMA busy_timeout = "+strconv.Itoa(ms)); err != nil {
		return wrapErr(err)
	}
	return nil
}

// stmtErr 把語句錯誤包成使用者錯誤，行號定位到語句開頭（SQLite 不回報行號）。
func (s *Session) stmtErr(ctx context.Context, err error, st driver.Statement) error {
	if ctx.Err() != nil {
		return driver.AsUserError(ctx.Err())
	}
	ue := wrapErr(err)
	ue.Line = st.StartLine
	return ue
}

// UseDatabase：SQLite 沒有「目前資料庫」的概念，只接受 main。
func (s *Session) UseDatabase(ctx context.Context, name string) error {
	if !strings.EqualFold(name, "main") {
		return driver.NewError(driver.CodeQuery, "SQLite 無法切換目前的資料庫。",
			"附加的資料庫請以「資料庫名稱.資料表」的方式指定。", nil)
	}
	s.mu.Lock()
	s.current = "main"
	s.mu.Unlock()
	return nil
}

func (s *Session) CurrentDatabase(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current, nil
}

// OpenTranCount 回傳執行連線上未認可的交易數（SQLite 最多 1）。
// 以 BEGIN 探測：已在交易中時 SQLite 會拒絕；成功則立即 ROLLBACK，不影響狀態。
func (s *Session) OpenTranCount(ctx context.Context) (int, error) {
	if _, err := s.conn.ExecContext(ctx, "BEGIN"); err != nil {
		if strings.Contains(err.Error(), "within a transaction") {
			return 1, nil
		}
		return 0, wrapErr(err)
	}
	if _, err := s.conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		return 0, wrapErr(err)
	}
	return 0, nil
}

// EndTransactions 認可或回復未認可的交易（SQLite 最多一層）。
func (s *Session) EndTransactions(ctx context.Context, commit bool) error {
	n, err := s.OpenTranCount(ctx)
	if err != nil || n == 0 {
		return err
	}
	q := "ROLLBACK"
	if commit {
		q = "COMMIT"
	}
	if _, err := s.conn.ExecContext(ctx, q); err != nil {
		return wrapErr(err)
	}
	return nil
}

// wrapErr 把 SQLite 錯誤轉為白話錯誤。
func wrapErr(err error) *driver.Error {
	var se *msqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case codeReadOnly:
			e := *driver.ErrReadOnly
			e.Err = err
			return &e
		case codeBusy:
			return driver.NewError(driver.CodeQuery, "資料庫檔案正被其他程式鎖定。",
				"請稍後再試，或關閉正在寫入這個檔案的程式。", err)
		case codeInterrupt:
			return driver.NewError(driver.CodeCanceled, "查詢已取消。", "", err)
		case codeNotADB:
			return driver.NewError(driver.CodeNotADatabase, "這個檔案不是 SQLite 資料庫，或已損毀。",
				"請確認選擇的是正確的資料庫檔案。", err)
		}
		ue := driver.NewError(driver.CodeQuery, se.Error(), "", err)
		ue.Hint = hintFor(se.Error())
		return ue
	}
	return driver.AsUserError(err)
}

func wrapOpenErr(err error, path string) *driver.Error {
	var se *msqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == codeCantOpen {
		return driver.NewError(driver.CodeFileNotFound, "無法開啟檔案："+path,
			"請確認檔案存在，且您有讀取（及寫入）這個檔案與所在資料夾的權限。", err)
	}
	return wrapErr(err)
}
