package mssql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-sql/sqlexp"
	mssqldb "github.com/microsoft/go-mssqldb"

	"quill/internal/driver"
)

// SQL Server 的進度訊息：「N percent processed.」（BACKUP／RESTORE WITH STATS）。
const msgPercent = 3211

var firstNumber = regexp.MustCompile(`\d+`)

// BackupPlan 檢查版本（Express 不支援壓縮）、權限、預設備份位置、資料庫大小與可用空間。
// 任何一項查不到都不算錯誤（以 -1 或空白表示），由對話框顯示「無法確認」。
func (s *Session) BackupPlan(ctx context.Context, database, path string) (driver.BackupPlan, error) {
	p := driver.BackupPlan{ServerSide: true, CanDifferential: true, SizeBytes: -1, FreeBytes: -1}
	var engine int
	var backupDir, dataDir string
	var canBackup, canRestore int
	err := s.db.QueryRowContext(ctx, `SELECT CAST(SERVERPROPERTY('EngineEdition') AS int),
		CAST(SERVERPROPERTY('Edition') AS nvarchar(256)),
		CAST(ISNULL(SERVERPROPERTY('InstanceDefaultBackupPath'), N'') AS nvarchar(4000)),
		CAST(ISNULL(SERVERPROPERTY('InstanceDefaultDataPath'), N'') AS nvarchar(4000)),
		ISNULL(HAS_PERMS_BY_NAME(@db, 'DATABASE', 'BACKUP DATABASE'), 0),
		ISNULL(HAS_PERMS_BY_NAME(NULL, NULL, 'CREATE ANY DATABASE'), 0)`,
		sql.Named("db", database)).Scan(&engine, &p.Edition, &backupDir, &dataDir, &canBackup, &canRestore)
	if err != nil {
		return p, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	p.CanCompress = engine != 4 // 4＝Express
	p.CanBackup = canBackup == 1
	p.CanRestore = canRestore == 1 && !s.readOnly
	if backupDir == "" {
		// SQL Server 2017 以前沒有 InstanceDefaultBackupPath：讀登錄（需要 sysadmin），失敗就用資料檔目錄
		var name, value sql.NullString
		if err := s.db.QueryRowContext(ctx, `EXEC master.dbo.xp_instance_regread N'HKEY_LOCAL_MACHINE',
			N'Software\Microsoft\MSSQLServer\MSSQLServer', N'BackupDirectory'`).Scan(&name, &value); err == nil && value.Valid {
			backupDir = value.String
		} else {
			backupDir = dataDir
		}
	}
	if backupDir != "" && database != "" {
		p.DefaultPath = joinServerPath(backupDir, database+".bak")
	}
	if database != "" {
		var size sql.NullInt64
		if err := s.db.QueryRowContext(ctx, `SELECT SUM(CAST(total_pages AS bigint)) * 8192 FROM `+cat(database)+`allocation_units`).Scan(&size); err == nil && size.Valid {
			p.SizeBytes = size.Int64
		}
	}
	target := path
	if target == "" {
		target = p.DefaultPath
	}
	if target != "" {
		p.FreeBytes = s.volumeFree(ctx, target)
	}
	return p, nil
}

// volumeFree 從資料庫檔案所在的磁碟區（sys.dm_os_volume_stats，需要 VIEW SERVER STATE）
// 找出包含 path 的那一個，回傳可用空間；找不到回傳 -1。
func (s *Session) volumeFree(ctx context.Context, path string) int64 {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT vs.volume_mount_point, vs.available_bytes
		FROM sys.master_files mf CROSS APPLY sys.dm_os_volume_stats(mf.database_id, mf.file_id) vs`)
	if err != nil {
		return -1
	}
	defer rows.Close()
	best, free := "", int64(-1)
	lower := strings.ToLower(path)
	for rows.Next() {
		var mount string
		var avail int64
		if rows.Scan(&mount, &avail) != nil {
			continue
		}
		if strings.HasPrefix(lower, strings.ToLower(mount)) && len(mount) > len(best) {
			best, free = mount, avail
		}
	}
	return free
}

// joinServerPath 以伺服器的路徑分隔字元（Windows 為 \，Linux 為 /）接上檔名。
func joinServerPath(dir, name string) string {
	sep := `\`
	if strings.Contains(dir, "/") && !strings.Contains(dir, `\`) {
		sep = "/"
	}
	return strings.TrimRight(dir, `\/`) + sep + name
}

func serverDir(p string) (string, string) {
	i := strings.LastIndexAny(p, `\/`)
	if i < 0 {
		return "", p
	}
	return p[:i], p[i+1:]
}

func backupName(o driver.BackupOptions) string {
	if o.Differential {
		return o.Database + "-差異 資料庫 備份"
	}
	return o.Database + "-完整 資料庫 備份"
}

func backupWith(o driver.BackupOptions, name, stats string) string {
	var with []string
	if o.Differential {
		with = append(with, "DIFFERENTIAL")
	}
	if o.CopyOnly {
		with = append(with, "COPY_ONLY")
	}
	if o.Overwrite {
		with = append(with, "INIT")
	} else {
		with = append(with, "NOINIT")
	}
	if o.Compression {
		with = append(with, "COMPRESSION")
	}
	with = append(with, "NAME = "+name, "STATS = "+stats)
	return strings.Join(with, ", ")
}

// BackupScript 回傳備份的 T-SQL（同 SSMS「指令碼」按鈕產生的樣子，值以常值呈現）。
func (s *Session) BackupScript(o driver.BackupOptions) string {
	return "BACKUP DATABASE " + QuoteIdent(o.Database) + " TO DISK = " + s.Literal(o.Path) +
		" WITH " + backupWith(o, s.Literal(backupName(o)), "10") + "\nGO\n"
}

// Backup 在獨立連線上執行 BACKUP DATABASE（資料庫名稱、路徑、名稱都以參數帶入），以 STATS 回報進度。
func (s *Session) Backup(ctx context.Context, o driver.BackupOptions, p driver.Progress) error {
	if o.Database == "" || strings.TrimSpace(o.Path) == "" {
		return driver.NewError(driver.CodeQuery, "請指定資料庫與備份檔的位置。", "", nil)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer conn.Close()
	text := "BACKUP DATABASE @db TO DISK = @path WITH " + backupWith(o, "@name", "5")
	return s.runProgress(ctx, conn, text, []any{sql.Named("db", o.Database), sql.Named("path", o.Path), sql.Named("name", backupName(o))}, p)
}

// runProgress 執行一個沒有結果集的語句，把 3211 進度訊息轉為百分比；第一個錯誤訊息當成錯誤回傳。
func (s *Session) runProgress(ctx context.Context, conn *sql.Conn, text string, args []any, p driver.Progress) error {
	retmsg := &sqlexp.ReturnMessage{}
	rows, err := conn.QueryContext(ctx, text, append(args, retmsg)...)
	if err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer rows.Close()
	var first error
	for active := true; active; {
		switch m := retmsg.Message(ctx).(type) {
		case sqlexp.MsgNotice:
			if e, ok := m.Message.(mssqldb.Error); ok && e.Number == msgPercent && p != nil {
				if n, err := strconv.Atoi(firstNumber.FindString(e.Message)); err == nil {
					p(n, "")
				}
			}
		case sqlexp.MsgError:
			if first == nil {
				first = m.Error
			}
		case sqlexp.MsgNext:
			for rows.Next() {
			}
		case sqlexp.MsgNextResultSet:
			active = rows.NextResultSet()
		}
	}
	if ctx.Err() != nil {
		return driver.AsUserError(ctx.Err())
	}
	if first != nil {
		return s.execErr(ctx, first, driver.Statement{StartLine: 1})
	}
	return nil
}

// scanByName 讀出目前列，依欄名（不分大小寫）回傳值。
func scanByName(rows *sql.Rows) (map[string]any, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(cols))
	for i, c := range cols {
		out[strings.ToLower(c)] = vals[i]
	}
	return out, nil
}

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case int16:
		return int64(x)
	case uint8:
		return int64(x)
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

func backupKind(t int64) string {
	switch t {
	case 1:
		return "full"
	case 5:
		return "differential"
	case 2:
		return "log"
	}
	return "other"
}

// ReadBackup 以 RESTORE HEADERONLY／FILELISTONLY 讀出備份組與檔案，並建議還原位置：
// 目標資料庫已存在時沿用現有檔案位置，否則放在伺服器預設的資料／記錄檔目錄，以新名稱命名。
func (s *Session) ReadBackup(ctx context.Context, path, database string, position int) (driver.BackupHeader, error) {
	h := driver.BackupHeader{Sets: []driver.BackupSet{}, Files: []driver.BackupFile{}}
	rows, err := s.db.QueryContext(ctx, `RESTORE HEADERONLY FROM DISK = @path`, sql.Named("path", path))
	if err != nil {
		return h, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	for rows.Next() {
		m, err := scanByName(rows)
		if err != nil {
			rows.Close()
			return h, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		h.Sets = append(h.Sets, driver.BackupSet{
			Position: int(asInt(m["position"])),
			Database: asString(m["databasename"]),
			Finished: asString(m["backupfinishdate"]),
			Kind:     backupKind(asInt(m["backuptype"])),
			Name:     asString(m["backupname"]),
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return h, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if len(h.Sets) == 0 {
		return h, driver.NewError(driver.CodeQuery, "這個檔案裡沒有備份。", "", nil)
	}
	// 預設：最新的完整或差異備份
	for _, st := range h.Sets {
		if st.Kind == "full" || st.Kind == "differential" {
			h.Position = st.Position
		}
	}
	if position > 0 {
		h.Position = position
	}
	if h.Position == 0 {
		h.Position = h.Sets[len(h.Sets)-1].Position
	}
	var source string
	for _, st := range h.Sets {
		if st.Position == h.Position {
			source = st.Database
		}
	}
	if database == "" {
		database = source
	}

	rows, err = s.db.QueryContext(ctx, `RESTORE FILELISTONLY FROM DISK = @path WITH FILE = @pos`,
		sql.Named("path", path), sql.Named("pos", h.Position))
	if err != nil {
		return h, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	for rows.Next() {
		m, err := scanByName(rows)
		if err != nil {
			rows.Close()
			return h, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		typ := "data"
		if strings.EqualFold(asString(m["type"]), "L") {
			typ = "log"
		}
		h.Files = append(h.Files, driver.BackupFile{
			Logical: asString(m["logicalname"]), Physical: asString(m["physicalname"]), Type: typ, Size: asInt(m["size"]),
		})
	}
	rows.Close()

	// 目標資料庫是否存在、現有檔案位置
	existing := map[string]string{}
	var id sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT DB_ID(@db)`, sql.Named("db", database)).Scan(&id); err == nil && id.Valid {
		h.Exists = true
		if rs, err := s.db.QueryContext(ctx, `SELECT name, physical_name FROM sys.master_files WHERE database_id = @id`, sql.Named("id", id.Int64)); err == nil {
			for rs.Next() {
				var n, p string
				if rs.Scan(&n, &p) == nil {
					existing[strings.ToLower(n)] = p
				}
			}
			rs.Close()
		}
	}
	var dataDir, logDir string
	s.db.QueryRowContext(ctx, `SELECT CAST(ISNULL(SERVERPROPERTY('InstanceDefaultDataPath'), N'') AS nvarchar(4000)),
		CAST(ISNULL(SERVERPROPERTY('InstanceDefaultLogPath'), N'') AS nvarchar(4000))`).Scan(&dataDir, &logDir)
	dataN := 0
	for i := range h.Files {
		f := &h.Files[i]
		if p, ok := existing[strings.ToLower(f.Logical)]; ok {
			f.Physical = p
			continue
		}
		if strings.EqualFold(database, source) && !h.Exists {
			continue // 還原成原名稱且不存在：沿用備份時的位置
		}
		dir, base := serverDir(f.Physical)
		ext := ""
		if i := strings.LastIndex(base, "."); i >= 0 {
			ext = base[i:]
		}
		var name string
		switch {
		case f.Type == "log":
			if logDir != "" {
				dir = logDir
			}
			name = database + "_log" + ext
		default:
			if dataDir != "" {
				dir = dataDir
			}
			if dataN == 0 {
				name = database + ext
			} else {
				name = database + "_" + strconv.Itoa(dataN) + ext
			}
			dataN++
		}
		if dir != "" {
			f.Physical = joinServerPath(dir, name)
		}
	}
	return h, nil
}

// restorePlan 回傳要依序還原的備份組：差異備份前面先還原它之前最新的完整備份（NORECOVERY）。
func (s *Session) restorePlan(ctx context.Context, o driver.RestoreOptions) ([]int, error) {
	h, err := s.ReadBackup(ctx, o.Path, o.Database, o.Position)
	if err != nil {
		return nil, err
	}
	var kind string
	for _, st := range h.Sets {
		if st.Position == h.Position {
			kind = st.Kind
		}
	}
	switch kind {
	case "full":
		return []int{h.Position}, nil
	case "differential":
		full := 0
		for _, st := range h.Sets {
			if st.Kind == "full" && st.Position < h.Position {
				full = st.Position
			}
		}
		if full == 0 {
			return nil, driver.NewError(driver.CodeQuery, "差異備份需要先還原完整備份，但這個檔案裡找不到它之前的完整備份。",
				"請選擇完整備份，或先還原完整備份（WITH NORECOVERY）後再還原差異備份。", nil)
		}
		return []int{full, h.Position}, nil
	}
	return nil, driver.NewError(driver.CodeQuery, "只能還原完整或差異備份。", "交易記錄備份請以指令碼還原。", nil)
}

func restoreText(o driver.RestoreOptions, position int, last bool, files []string, param func(i int, logical, physical string) (string, string), dbExpr, pathExpr, posExpr string) string {
	var with []string
	with = append(with, "FILE = "+posExpr)
	for i, l := range files {
		a, b := param(i, l, o.Move[l])
		with = append(with, "MOVE "+a+" TO "+b)
	}
	if !last {
		with = append(with, "NORECOVERY")
	}
	if o.Replace {
		with = append(with, "REPLACE")
	}
	with = append(with, "STATS = 5")
	return "RESTORE DATABASE " + dbExpr + " FROM DISK = " + pathExpr + " WITH " + strings.Join(with, ", ")
}

func moveKeys(o driver.RestoreOptions) []string {
	var keys []string
	for k := range o.Move {
		keys = append(keys, k)
	}
	// 固定順序，指令碼才穩定
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// RestoreScript 回傳還原的 T-SQL（值以常值呈現）。差異備份會先還原完整備份；位置不確定時以選定的備份組為準。
func (s *Session) RestoreScript(o driver.RestoreOptions) string {
	var b strings.Builder
	b.WriteString("USE [master]\n")
	if o.CloseConnections {
		b.WriteString("ALTER DATABASE " + QuoteIdent(o.Database) + " SET SINGLE_USER WITH ROLLBACK IMMEDIATE\n")
	}
	keys := moveKeys(o)
	pos := o.Position
	if pos == 0 {
		pos = 1
	}
	lit := func(_ int, l, p string) (string, string) { return s.Literal(l), s.Literal(p) }
	b.WriteString(restoreText(o, pos, true, keys, lit, QuoteIdent(o.Database), s.Literal(o.Path), strconv.Itoa(pos)) + "\n")
	if o.CloseConnections {
		b.WriteString("ALTER DATABASE " + QuoteIdent(o.Database) + " SET MULTI_USER\n")
	}
	b.WriteString("GO\n")
	return b.String()
}

// Restore 在獨立連線（master）上還原。目標資料庫已存在而沒有 Replace 時拒絕；
// CloseConnections 時先設為 SINGLE_USER（中斷其他連線），結束後一律設回 MULTI_USER。
func (s *Session) Restore(ctx context.Context, o driver.RestoreOptions, p driver.Progress) (string, error) {
	if s.readOnly {
		e := *driver.ErrReadOnly
		e.Err = errors.New("唯讀連線不能還原資料庫")
		return "", &e
	}
	if o.Database == "" || strings.TrimSpace(o.Path) == "" {
		return "", driver.NewError(driver.CodeQuery, "請指定備份檔與要還原成的資料庫。", "", nil)
	}
	positions, err := s.restorePlan(ctx, o)
	if err != nil {
		return "", err
	}
	var id sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT DB_ID(@db)`, sql.Named("db", o.Database)).Scan(&id); err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	exists := id.Valid
	if exists && !o.Replace {
		return "", driver.NewError(driver.CodeQuery, "資料庫「"+o.Database+"」已存在，沒有覆蓋。", "如要覆蓋，請勾選「覆寫現有的資料庫」並再次確認。", nil)
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "USE [master]"); err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if exists && o.CloseConnections {
		// ALTER DATABASE 不接受變數：名稱以 QuoteIdent 引用
		if _, err := conn.ExecContext(ctx, "ALTER DATABASE "+QuoteIdent(o.Database)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE"); err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		defer conn.ExecContext(context.WithoutCancel(ctx), "IF DB_ID(@db) IS NOT NULL ALTER DATABASE "+QuoteIdent(o.Database)+" SET MULTI_USER", sql.Named("db", o.Database))
	}
	keys := moveKeys(o)
	for i, pos := range positions {
		last := i == len(positions)-1
		args := []any{sql.Named("db", o.Database), sql.Named("path", o.Path), sql.Named("pos", pos)}
		param := func(k int, l, ph string) (string, string) {
			args = append(args, sql.Named("l"+strconv.Itoa(k), l), sql.Named("m"+strconv.Itoa(k), ph))
			return "@l" + strconv.Itoa(k), "@m" + strconv.Itoa(k)
		}
		text := restoreText(o, pos, last, keys, param, "@db", "@path", "@pos")
		step := p
		if len(positions) > 1 && p != nil {
			// 兩段還原：各佔一半進度
			base, n := i*100/len(positions), len(positions)
			step = func(pct int, t string) { p(base+pct/n, t) }
		}
		if err := s.runProgress(ctx, conn, text, args, step); err != nil {
			return "", err
		}
	}
	return "", nil
}

// InsertRows 在交易中以參數化多列 INSERT 寫入（SQL Server 一個語句最多 2100 個參數、VALUES 最多 1000 列）。
func (s *Session) InsertRows(ctx context.Context, table driver.ObjectRef, columns []string, rows [][]any, progress func(done int)) (int64, error) {
	if s.readOnly {
		e := *driver.ErrReadOnly
		e.Err = errors.New("唯讀連線不能匯入資料")
		return 0, &e
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	name := threePart(table)
	n, err := driver.InsertBatches(ctx, tx, QuoteIdent, name, columns, rows, 2000, 1000, progress)
	if err != nil {
		tx.Rollback()
		return 0, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if err := tx.Commit(); err != nil {
		return 0, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return n, nil
}

func threePart(t driver.ObjectRef) string {
	var parts []string
	for _, p := range []string{t.Database, t.Schema, t.Name} {
		if p != "" {
			parts = append(parts, QuoteIdent(p))
		}
	}
	if t.Schema == "" && t.Database != "" {
		// [db]..[t] 會用預設結構描述；明確寫 dbo 較清楚
		return QuoteIdent(t.Database) + ".[dbo]." + QuoteIdent(t.Name)
	}
	return strings.Join(parts, ".")
}

// CreateTableScript 以 nvarchar(max) 欄位建立新資料表（匯入資料到新資料表；型別之後可再調整）。
func (s *Session) CreateTableScript(table driver.ObjectRef, columns []string) string {
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = "    " + QuoteIdent(c) + " nvarchar(max) NULL"
	}
	return "CREATE TABLE " + threePart(table) + " (\n" + strings.Join(cols, ",\n") + "\n)"
}
