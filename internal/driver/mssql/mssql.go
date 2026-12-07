package mssql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-sql/sqlexp"
	mssqldb "github.com/microsoft/go-mssqldb"

	"quill/internal/driver"
	"quill/internal/splitter"
)

// minMajorVersion：SQL Server 2016 = 13。
const minMajorVersion = 13

const rowBatch = 500

func init() { driver.Register(Driver{}) }

// Driver 實作 driver.Driver。
type Driver struct{}

func (Driver) Name() string { return "mssql" }

// Open 連線到 SQL Server。失敗時回傳白話診斷（見 classifyConnErr）。
func (Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Session, error) {
	dsn, err := ConnString(cfg)
	if err != nil {
		return nil, err
	}
	connector, err := mssqldb.NewConnector(dsn)
	if err != nil {
		return nil, classifyConnErr(err, cfg)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, classifyConnErr(err, cfg)
	}
	var major sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT CAST(SERVERPROPERTY('ProductMajorVersion') AS int)").Scan(&major); err != nil {
		conn.Close()
		db.Close()
		return nil, classifyConnErr(err, cfg)
	}
	if !major.Valid || major.Int64 < minMajorVersion {
		conn.Close()
		db.Close()
		return nil, unsupportedVersion(fmt.Errorf("server major version %d", major.Int64))
	}
	return &Session{db: db, conn: conn, readOnly: cfg.ReadOnly}, nil
}

// Session 實作 driver.Session。查詢使用專屬連線（USE、交易、暫存表跨批次保留）；
// CountVerbs 估計各類語句的數目（用戶端統計資料）。
func (s *Session) CountVerbs(sqlText string) driver.VerbCounts {
	return splitter.CountVerbs(sqlText, splitter.MSSQL)
}

// 物件總管使用連線池中的其他連線，不會被執行中的查詢卡住。
type Session struct {
	db       *sql.DB
	conn     *sql.Conn
	readOnly bool
	mu       sync.Mutex // 保護 conn 上非 Execute 的短查詢
}

func (s *Session) ReadOnly() bool { return s.readOnly }

func (s *Session) Split(sqlText string) []driver.Statement {
	return splitter.Split(sqlText, splitter.MSSQL)
}

func (s *Session) HasWrites(sqlText string) bool {
	return splitter.WriteKeyword(sqlText, splitter.MSSQL) != ""
}

func (s *Session) UnfilteredWrites(sqlText string) []driver.UnfilteredWrite {
	return splitter.UnfilteredWrites(sqlText, splitter.MSSQL)
}

// EstimateRows 由 sys.partitions 取資料列數（不掃描資料表）。物件名稱以參數傳給 OBJECT_ID；
// 三段式名稱時改查該資料庫的目錄檢視（資料庫名稱以識別碼引用）。暫存資料表回傳 -1。
func (s *Session) EstimateRows(ctx context.Context, table []string) (int64, error) {
	if len(table) == 0 || len(table) > 3 || strings.HasPrefix(table[len(table)-1], "#") {
		return -1, nil
	}
	parts := make([]string, len(table))
	for i, p := range table {
		parts[i] = QuoteIdent(p)
	}
	catalog := "sys."
	if len(table) == 3 {
		catalog = cat(table[0])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n sql.NullInt64
	err := s.conn.QueryRowContext(ctx, `SELECT SUM(p.rows) FROM `+catalog+`partitions p
		WHERE p.object_id = OBJECT_ID(@p1) AND p.index_id IN (0, 1)`, strings.Join(parts, ".")).Scan(&n)
	if err != nil {
		return -1, err
	}
	if !n.Valid {
		return -1, nil
	}
	return n.Int64, nil
}

func (s *Session) StatementAt(sqlText string, offset int) (driver.Statement, bool) {
	return splitter.StatementAt(sqlText, splitter.MSSQL, offset)
}

func (s *Session) Close() error {
	err := s.conn.Close()
	if e := s.db.Close(); err == nil {
		err = e
	}
	return err
}

// Execute 執行一個 GO 批次。PRINT、影響列數、錯誤依伺服器送達的順序回報給 sink；
// 伺服器錯誤以訊息回報後繼續處理（同 SSMS），只有連線中斷或取消時回傳錯誤。
func (s *Session) Execute(ctx context.Context, st driver.Statement, sink driver.ResultSink) error {
	// 唯讀連線：在送到伺服器之前擋下寫入語句（不只靠前端停用按鈕，也不只靠 ApplicationIntent）
	if s.readOnly {
		if kw := splitter.WriteKeyword(st.Text, splitter.MSSQL); kw != "" {
			e := *driver.ErrReadOnly
			e.Err = fmt.Errorf("唯讀連線擋下 %s 語句", kw)
			e.Line = st.StartLine
			return &e
		}
	}
	retmsg := &sqlexp.ReturnMessage{}
	start := time.Now()
	last := start
	rows, err := s.conn.QueryContext(ctx, st.Text, append(driver.NamedArgs(st.Text, st.Args), retmsg)...)
	if err != nil {
		return s.execErr(ctx, err, st)
	}
	defer rows.Close()

	for active := true; active; {
		switch m := retmsg.Message(ctx).(type) {
		case sqlexp.MsgNotice:
			msg := driver.Message{Kind: driver.MsgInfo, Text: fmt.Sprint(m.Message)}
			if e, ok := m.Message.(mssqldb.Error); ok {
				msg = serverMessage(e, driver.MsgInfo, st)
			}
			sink.Message(msg)

		case sqlexp.MsgError:
			var me mssqldb.Error
			if errors.As(m.Error, &me) {
				sink.Message(serverMessage(me, driver.MsgError, st))
			} else if ctx.Err() == nil {
				sink.Message(driver.Message{Kind: driver.MsgError, Text: m.Error.Error(), Line: st.StartLine})
			}

		case sqlexp.MsgRowsAffected:
			now := time.Now()
			sink.Message(driver.Message{Kind: driver.MsgRowsAffected, RowsAffected: m.Count, Elapsed: now.Sub(last)})
			last = now

		case sqlexp.MsgNext:
			if err := s.readResultSet(ctx, rows, sink); err != nil {
				return s.execErr(ctx, err, st)
			}

		case sqlexp.MsgNextResultSet:
			active = rows.NextResultSet()
		}
	}
	if ctx.Err() != nil {
		return driver.AsUserError(ctx.Err())
	}
	return nil
}

func (s *Session) readResultSet(ctx context.Context, rows *sql.Rows, sink driver.ResultSink) error {
	types, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	cols := make([]driver.Column, len(types))
	infos := make([]colInfo, len(types))
	for i, t := range types {
		c := driver.Column{Name: t.Name(), DBType: strings.ToUpper(t.DatabaseTypeName()), Nullable: true}
		if n, ok := t.Nullable(); ok {
			c.Nullable = n
		}
		if l, ok := t.Length(); ok {
			c.Length = l
		}
		var scale int64
		if p, sc, ok := t.DecimalSize(); ok {
			c.Prec, c.Scale, scale = p, sc, sc
		}
		cols[i] = c
		infos[i] = classify(c.DBType, scale)
	}
	sink.BeginResultSet(cols)

	var count int64
	dest := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range dest {
		ptrs[i] = &dest[i]
	}
	batch := make([][]any, 0, rowBatch)
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			sink.EndResultSet(count)
			return err
		}
		row := make([]any, len(cols))
		for i, v := range dest {
			row[i] = convert(v, infos[i], cols[i].DBType)
		}
		batch = append(batch, row)
		count++
		if len(batch) == rowBatch {
			sink.Rows(batch)
			batch = make([][]any, 0, rowBatch)
		}
		if count%rowBatch == 0 && ctx.Err() != nil {
			break
		}
	}
	if len(batch) > 0 {
		sink.Rows(batch)
	}
	sink.EndResultSet(count)
	return nil
}

func (s *Session) execErr(ctx context.Context, err error, st driver.Statement) error {
	if ctx.Err() != nil {
		return driver.AsUserError(ctx.Err())
	}
	var me mssqldb.Error
	if errors.As(err, &me) {
		ue := driver.NewError(driver.CodeQuery, me.Message, "", err)
		ue.Hint = hintFor(me.Number, me.Message)
		if me.LineNo > 0 {
			ue.Line = st.StartLine + int(me.LineNo) - 1
		}
		return ue
	}
	if errors.Is(err, sql.ErrConnDone) || errors.Is(err, sqldriver.ErrBadConn) {
		return driver.NewError(driver.CodeHostUnreachable, "與伺服器的連線已中斷。", "請重新連線後再執行。", err)
	}
	return driver.AsUserError(err)
}

// UseDatabase 切換執行連線的目前資料庫（工具列「可用的資料庫」）。
func (s *Session) UseDatabase(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.conn.ExecContext(ctx, "USE "+QuoteIdent(name)); err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return nil
}

func (s *Session) CurrentDatabase(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var name string
	err := s.conn.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&name)
	return name, err
}

func (s *Session) OpenTranCount(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	err := s.conn.QueryRowContext(ctx, "SELECT @@TRANCOUNT").Scan(&n)
	return n, err
}

// EndTransactions 認可時逐層 COMMIT 到 @@TRANCOUNT = 0（巢狀交易）；回復時一次 ROLLBACK 全部。
func (s *Session) EndTransactions(ctx context.Context, commit bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := "IF @@TRANCOUNT > 0 ROLLBACK TRANSACTION"
	if commit {
		q = "WHILE @@TRANCOUNT > 0 COMMIT TRANSACTION"
	}
	if _, err := s.conn.ExecContext(ctx, q); err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return nil
}

// QuoteIdent 以方括號括住識別碼（] 跳脫為 ]]），等同 T-SQL QUOTENAME。
// 識別碼無法參數化；值一律使用參數。
func QuoteIdent(s string) string {
	return "[" + strings.ReplaceAll(s, "]", "]]") + "]"
}

// ApplyOptions 以 SET 指令套用查詢選項。數值已由 Validate 檢查範圍、隔離等級只允許清單內的關鍵字；
// SET LOCK_TIMEOUT 不接受變數，且以參數執行（sp_executesql）時 SET 在批次結束後就會還原，所以這裡組成常值批次。
func (s *Session) ApplyOptions(ctx context.Context, o driver.QueryOptions) error {
	if err := o.Validate(); err != nil {
		return err
	}
	onOff := func(b bool) string {
		if b {
			return "ON"
		}
		return "OFF"
	}
	iso := o.IsolationLevel
	if iso == "" {
		iso = "READ COMMITTED"
	}
	batch := "SET NOCOUNT " + onOff(o.NoCount) +
		"; SET ROWCOUNT " + strconv.Itoa(o.RowCount) +
		"; SET TRANSACTION ISOLATION LEVEL " + iso +
		"; SET LOCK_TIMEOUT " + strconv.Itoa(o.LockTimeoutMs) +
		"; SET STATISTICS TIME " + onOff(o.StatisticsTime) +
		"; SET STATISTICS IO " + onOff(o.StatisticsIO)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.conn.ExecContext(ctx, batch); err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return nil
}
