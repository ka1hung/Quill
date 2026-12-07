//go:build integration

// 整合測試需要 SQL Server（Docker：mcr.microsoft.com/mssql/server）：
//
//	docker run -e ACCEPT_EULA=Y -e MSSQL_SA_PASSWORD=Quill_Test_1 -p 1433:1433 -d mcr.microsoft.com/mssql/server:2022-latest
//	QUILL_MSSQL_PASSWORD=Quill_Test_1 go test -tags integration ./internal/driver/mssql/
//
// 可用 QUILL_MSSQL_SERVER（預設 localhost,1433）、QUILL_MSSQL_USER（預設 sa）覆寫。
package mssql

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"quill/internal/driver"
)

type sink struct {
	cols  [][]driver.Column
	rows  [][][]any
	msgs  []driver.Message
	count []int64
}

func (s *sink) BeginResultSet(cols []driver.Column) {
	s.cols = append(s.cols, cols)
	s.rows = append(s.rows, nil)
}
func (s *sink) Rows(b [][]any)           { s.rows[len(s.rows)-1] = append(s.rows[len(s.rows)-1], b...) }
func (s *sink) Message(m driver.Message) { s.msgs = append(s.msgs, m) }
func (s *sink) EndResultSet(n int64)     { s.count = append(s.count, n) }

func testConfig(t *testing.T) driver.ConnConfig {
	pw := os.Getenv("QUILL_MSSQL_PASSWORD")
	if pw == "" {
		t.Skip("未設定 QUILL_MSSQL_PASSWORD")
	}
	server := os.Getenv("QUILL_MSSQL_SERVER")
	if server == "" {
		server = "localhost,1433"
	}
	user := os.Getenv("QUILL_MSSQL_USER")
	if user == "" {
		user = "sa"
	}
	return driver.ConnConfig{Driver: "mssql", Server: server, User: user, Password: pw, TrustServerCertificate: true}
}

func open(t *testing.T, cfg driver.ConnConfig) *Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := Driver{}.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s.(*Session)
}

func run(t *testing.T, s *Session, sqlText string) *sink {
	t.Helper()
	out := &sink{}
	for _, st := range s.Split(sqlText) {
		if err := s.Execute(context.Background(), st, out); err != nil {
			t.Fatalf("execute %q: %v", st.Text, err)
		}
	}
	return out
}

// runOK 同 run，但伺服器回報任何錯誤訊息就失敗（用來確認產生的指令碼能實際執行）。
func runOK(t *testing.T, s *Session, sqlText string) *sink {
	t.Helper()
	out := run(t, s, sqlText)
	for _, m := range out.msgs {
		if m.Kind == "error" {
			t.Fatalf("執行 %q 失敗：%s", sqlText, m.Text)
		}
	}
	return out
}

func TestIntegrationTypesAndMessages(t *testing.T) {
	s := open(t, testConfig(t))
	out := run(t, s, `
PRINT N'哈囉'
SELECT CAST(NULL AS int) AS n, CAST(12345678901234.5678 AS decimal(18,4)) AS d,
       CAST('01234567-89AB-CDEF-0123-456789ABCDEF' AS uniqueidentifier) AS g,
       CAST('2024-03-05 13:04:05.1234567' AS datetime2(7)) AS dt2,
       CAST(N'中文' COLLATE Chinese_Taiwan_Stroke_CI_AS AS varchar(10)) COLLATE Chinese_Taiwan_Stroke_CI_AS AS big5,
       CAST(0x0102 AS varbinary(10)) AS b
SELECT 1 AS a UNION ALL SELECT 2
GO
SELECT * FROM no_such_table
`)
	if len(out.rows) != 2 {
		t.Fatalf("result sets = %d", len(out.rows))
	}
	r := out.rows[0][0]
	if r[0] != nil || r[1] != "12345678901234.5678" || r[2] != "01234567-89AB-CDEF-0123-456789ABCDEF" ||
		r[3] != "2024-03-05 13:04:05.1234567" || r[4] != "中文" {
		t.Errorf("row = %#v", r)
	}
	if b, ok := r[5].(driver.Blob); !ok || b.Len != 2 {
		t.Errorf("blob = %#v", r[5])
	}
	var printed, errLine bool
	for _, m := range out.msgs {
		if m.Kind == driver.MsgInfo && m.Text == "哈囉" {
			printed = true
		}
		if m.Kind == driver.MsgError && m.Number == 208 && m.Line == 10 {
			errLine = true
		}
	}
	if !printed || !errLine {
		t.Errorf("messages = %+v", out.msgs)
	}
}

func TestIntegrationSchemaAndUse(t *testing.T) {
	s := open(t, testConfig(t))
	run(t, s, `
IF DB_ID('QuillTest') IS NULL CREATE DATABASE QuillTest
GO
USE QuillTest
IF OBJECT_ID('dbo.child') IS NOT NULL DROP TABLE dbo.child
IF OBJECT_ID('dbo.parent') IS NOT NULL DROP TABLE dbo.parent
CREATE TABLE dbo.parent (id int IDENTITY PRIMARY KEY, name nvarchar(50) NOT NULL DEFAULT N'x')
CREATE TABLE dbo.child (id int PRIMARY KEY, parent_id int REFERENCES dbo.parent(id), amount decimal(18,2))
EXEC sp_addextendedproperty N'MS_Description', N'金額', N'SCHEMA', N'dbo', N'TABLE', N'child', N'COLUMN', N'amount'
`)
	if db, err := s.CurrentDatabase(context.Background()); err != nil || db != "QuillTest" {
		t.Fatalf("current db = %q %v", db, err)
	}
	info, err := s.Describe(context.Background(), driver.ObjectRef{Kind: driver.KindTable, Database: "QuillTest", Schema: "dbo", Name: "child"})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Columns) != 3 || info.Columns[2].Type != "decimal(18,2)" || info.Columns[2].Description != "金額" ||
		len(info.PrimaryKey) != 1 || len(info.ForeignKeys) != 1 || info.ForeignKeys[0].RefTable.Name != "parent" {
		t.Errorf("describe = %+v", info)
	}
	tables, err := s.ListObjects(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderTables, Database: "QuillTest"})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, o := range tables {
		labels = append(labels, o.Label)
	}
	if all := strings.Join(labels, ","); !strings.Contains(all, "dbo.child") || !strings.Contains(all, "dbo.parent") {
		t.Errorf("tables = %v", labels)
	}
	cols, err := s.ListObjects(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderColumns, Database: "QuillTest", Schema: "dbo", Table: "child"})
	if err != nil || len(cols) != 3 || cols[2].Column == nil || cols[2].Column.Description != "金額" {
		t.Errorf("columns = %+v %v", cols, err)
	}
	dbs, err := s.ListObjects(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderDatabases})
	if err != nil || len(dbs) < 2 || dbs[0].Ref.Folder != driver.FolderSystemDatabases {
		t.Errorf("databases = %+v %v", dbs, err)
	}
	catalog, err := s.Catalog(context.Background(), "QuillTest")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range catalog {
		if o.Schema == "dbo" && o.Name == "child" {
			found = o.Kind == driver.KindTable && len(o.Columns) == 3 && o.Columns[0].Type != "" &&
				o.Columns[2].Description == "金額" && o.Columns[0].Description == "" && !o.Columns[0].Text
		}
	}
	if !found {
		t.Errorf("catalog = %+v", catalog)
	}
	if n, err := s.EstimateRows(context.Background(), []string{"dbo", "child"}); err != nil || n < 0 {
		t.Errorf("estimate = %d %v", n, err)
	}
	if n, err := s.EstimateRows(context.Background(), []string{"QuillTest", "dbo", "child"}); err != nil || n < 0 {
		t.Errorf("estimate 3-part = %d %v", n, err)
	}
	if n, _ := s.EstimateRows(context.Background(), []string{"#tmp"}); n != -1 {
		t.Errorf("temp table estimate = %d", n)
	}
	if w := s.UnfilteredWrites("UPDATE dbo.child SET amount = 0"); len(w) != 1 {
		t.Errorf("unfiltered = %+v", w)
	}
}

func TestIntegrationCancel(t *testing.T) {
	s := open(t, testConfig(t))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := s.Execute(ctx, driver.Statement{Text: "WAITFOR DELAY '00:00:30'", StartLine: 1}, &sink{})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("cancel err=%v after %v", err, time.Since(start))
	}
	// 取消後連線仍可使用
	if n, err := s.OpenTranCount(context.Background()); err != nil || n != 0 {
		t.Errorf("after cancel: %d %v", n, err)
	}
}

func TestIntegrationLoginFailed(t *testing.T) {
	cfg := testConfig(t)
	cfg.Password = "wrong-password"
	_, err := Driver{}.Open(context.Background(), cfg)
	if ue, ok := err.(*driver.Error); !ok || ue.Code != driver.CodeLoginFailed {
		t.Errorf("err = %v", err)
	}
}

func TestIntegrationScriptAndEdit(t *testing.T) {
	s := open(t, testConfig(t))
	ctx := context.Background()
	run(t, s, `
IF DB_ID('QuillTest') IS NULL CREATE DATABASE QuillTest
GO
USE QuillTest
IF OBJECT_ID('dbo.e') IS NOT NULL DROP TABLE dbo.e
CREATE TABLE dbo.e (id int PRIMARY KEY, name nvarchar(20) NULL, n int NULL)
INSERT dbo.e VALUES (1, N'甲', NULL), (2, N'乙', 5)
GO
CREATE OR ALTER PROCEDURE dbo.p_add @a int, @b int, @sum int OUTPUT AS BEGIN SET @sum = @a + @b; SELECT @a AS a; RETURN 7 END
`)
	tbl := driver.ObjectRef{Kind: driver.KindTable, Database: "QuillTest", Schema: "dbo", Name: "e"}
	top, err := s.Script(ctx, tbl, driver.ScriptSelectTop)
	if err != nil || !strings.Contains(top, "SELECT TOP (1000) [id]") || !strings.Contains(top, "FROM [QuillTest].[dbo].[e]") {
		t.Errorf("select top = %q %v", top, err)
	}
	// 方格篩選列：LIKE 以 ! 跳脫、值走參數
	fsql, err := s.FilteredSelect(ctx, tbl, "[name] LIKE @f1 ESCAPE '!' OR [n] > @f2", "[id] DESC")
	if err != nil {
		t.Fatal(err)
	}
	fs := &sink{}
	if err := s.Execute(ctx, driver.Statement{Text: fsql, StartLine: 1, Args: map[string]any{"f1": "%乙%", "f2": "100"}}, fs); err != nil || len(fs.rows) != 1 || len(fs.rows[0]) != 1 {
		t.Errorf("filtered select %q: %v %v", fsql, fs.rows, err)
	}
	create, err := s.Script(ctx, tbl, driver.ScriptCreate)
	if err != nil || !strings.Contains(create, "CREATE TABLE [dbo].[e]") || !strings.Contains(create, "[nvarchar](20) NULL") {
		t.Errorf("create = %q %v", create, err)
	}
	proc := driver.ObjectRef{Kind: driver.KindProcedure, Database: "QuillTest", Schema: "dbo", Name: "p_add"}
	alter, err := s.Script(ctx, proc, driver.ScriptAlter)
	if err != nil || !strings.Contains(strings.Join(strings.Fields(alter), " "), "ALTER PROCEDURE") {
		t.Errorf("alter = %q %v", alter, err)
	}
	params, err := s.Parameters(ctx, proc)
	if err != nil || len(params) != 3 || !params[2].Output || params[0].Name != "@a" {
		t.Errorf("params = %+v %v", params, err)
	}
	// SSMS「編寫為」其餘選項：產生的指令碼要能實際執行（範本先代入值）
	coa, err := s.Script(ctx, proc, driver.ScriptCreateOrAlter)
	if err != nil || !strings.Contains(strings.Join(strings.Fields(coa), " "), "CREATE OR ALTER PROCEDURE") {
		t.Errorf("create or alter = %q %v", coa, err)
	}
	runOK(t, s, coa)
	dc, err := s.Script(ctx, proc, driver.ScriptDropCreate)
	if err != nil || strings.Count(dc, "USE [QuillTest]") != 1 || !strings.Contains(strings.Join(strings.Fields(dc), " "), "DROP PROCEDURE [dbo].[p_add] GO CREATE PROCEDURE") {
		t.Errorf("drop and create = %q %v", dc, err)
	}
	runOK(t, s, dc)
	exeTo, err := s.Script(ctx, proc, driver.ScriptExecuteTo)
	if err != nil || !strings.Contains(exeTo, "EXECUTE @RC = [dbo].[p_add]") || !strings.Contains(exeTo, "@sum OUTPUT") {
		t.Errorf("execute to = %q %v", exeTo, err)
	}
	runOK(t, s, exeTo)
	upd, err := s.Script(ctx, tbl, driver.ScriptUpdate)
	if err != nil || !strings.Contains(upd, "UPDATE [QuillTest].[dbo].[e]\n   SET [id] = <id, int,>") {
		t.Errorf("update = %q %v", upd, err)
	}
	runOK(t, s, strings.NewReplacer("<id, int,>", "id", "<name, nvarchar(20),>", "name", "<n, int,>", "n", "<Search Conditions,,>", "1 = 0").Replace(upd))
	del, err := s.Script(ctx, tbl, driver.ScriptDelete)
	if err != nil || !strings.Contains(del, "DELETE FROM [QuillTest].[dbo].[e]") {
		t.Errorf("delete = %q %v", del, err)
	}
	runOK(t, s, strings.ReplaceAll(del, "<Search Conditions,,>", "1 = 0"))
	tdc, err := s.Script(ctx, tbl, driver.ScriptDropCreate)
	if err != nil || !strings.Contains(tdc, "DROP TABLE [dbo].[e]") || !strings.Contains(tdc, "CREATE TABLE [dbo].[e]") {
		t.Errorf("table drop and create = %q %v", tdc, err)
	}
	dbRef := driver.ObjectRef{Kind: driver.KindDatabase, Database: "QuillTest"}
	dbc, err := s.Script(ctx, dbRef, driver.ScriptCreate)
	if err != nil || !strings.Contains(dbc, "CREATE DATABASE [QuillTest]") || !strings.Contains(dbc, " ON  PRIMARY") ||
		!strings.Contains(dbc, " LOG ON ") || !strings.Contains(dbc, " COLLATE ") {
		t.Errorf("database create = %q %v", dbc, err)
	}
	// 換名稱與檔名後實際建立，確認語法正確，再刪除
	tmp := strings.NewReplacer("[QuillTest]", "[QuillTest_ScriptCheck]", "QuillTest.mdf", "QuillTest_ScriptCheck.mdf",
		"QuillTest_log.ldf", "QuillTest_ScriptCheck_log.ldf", "N'QuillTest'", "N'QuillTest_ScriptCheck'",
		"N'QuillTest_log'", "N'QuillTest_ScriptCheck_log'").Replace(dbc)
	runOK(t, s, tmp)
	run(t, s, "USE master\nGO\nDROP DATABASE QuillTest_ScriptCheck\nGO\nUSE QuillTest")
	if dd, _ := s.Script(ctx, dbRef, driver.ScriptDrop); !strings.Contains(dd, "DROP DATABASE [QuillTest]") {
		t.Errorf("database drop = %q", dd)
	}

	exe, _ := s.Script(ctx, proc, driver.ScriptExecute)
	out := &sink{}
	if err := s.Execute(ctx, driver.Statement{Text: exe, StartLine: 1, Args: map[string]any{"@a": 2, "@b": 3}}, out); err != nil {
		t.Fatal(err)
	}
	if len(out.rows) != 3 || out.rows[1][0][0] != int64(5) || out.rows[2][0][0] != int64(7) {
		t.Errorf("exec rows = %#v msgs = %+v", out.rows, out.msgs)
	}

	_, err = s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate, Key: map[string]any{"id": 1},
		Original: map[string]any{"name": "甲", "n": nil}, Values: map[string]any{"name": "丙", "n": "9"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate, Key: map[string]any{"id": 1},
		Original: map[string]any{"name": "甲"}, Values: map[string]any{"name": "丁"}})
	if ue, ok := err.(*driver.Error); !ok || ue.Code != driver.CodeConflict {
		t.Errorf("want conflict, got %v", err)
	}
	// IDENTITY 與預設值：新增後讀回實際存入的列
	parent := driver.ObjectRef{Kind: driver.KindTable, Database: "QuillTest", Schema: "dbo", Name: "parent"}
	row, err := s.ApplyEdit(ctx, driver.RowEdit{Table: parent, Op: driver.EditInsert, Values: map[string]any{}})
	if err != nil || row["id"] == nil || row["name"] != "x" {
		t.Errorf("insert identity = %v %v", row, err)
	}
	// 參數化新增（sp_executesql）也要讀得到 IDENTITY
	row2, err := s.ApplyEdit(ctx, driver.RowEdit{Table: parent, Op: driver.EditInsert, Values: map[string]any{"name": "新"}})
	if err != nil || row2["id"] == nil || row2["id"] == row["id"] || row2["name"] != "新" {
		t.Errorf("insert identity (params) = %v %v", row2, err)
	}
	chk := run(t, s, "SELECT name, n FROM QuillTest.dbo.e WHERE id = 1")
	if chk.rows[0][0][0] != "丙" || chk.rows[0][0][1] != int64(9) {
		t.Errorf("row = %v", chk.rows[0][0])
	}
}

func TestIntegrationReadOnlyBlocksWrites(t *testing.T) {
	cfg := testConfig(t)
	cfg.ReadOnly = true
	s := open(t, cfg)
	if got := run(t, s, "SELECT 1 AS a; EXEC sp_who"); len(got.rows) != 2 {
		t.Fatalf("reads should pass: %+v", got.rows)
	}
	for _, q := range []string{"CREATE TABLE #t(a int)", "SELECT 1 AS a INTO #x", "EXEC ('SELECT 1')", "SELECT 1; DELETE FROM sys.objects WHERE 1 = 0"} {
		err := s.Execute(context.Background(), driver.Statement{Text: q, StartLine: 3}, &sink{})
		var ue *driver.Error
		if !errors.As(err, &ue) || ue.Code != driver.CodeReadOnly || ue.Line != 3 {
			t.Errorf("%q: want read-only error, got %v", q, err)
		}
	}
}

func TestIntegrationEndTransactions(t *testing.T) {
	s := open(t, testConfig(t))
	ctx := context.Background()
	run(t, s, "BEGIN TRAN; BEGIN TRAN; CREATE TABLE #t(a int)")
	if n, _ := s.OpenTranCount(ctx); n != 2 {
		t.Fatalf("trancount = %d", n)
	}
	if err := s.EndTransactions(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.OpenTranCount(ctx); n != 0 {
		t.Fatalf("after commit = %d", n)
	}
	run(t, s, "BEGIN TRAN")
	if err := s.EndTransactions(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.OpenTranCount(ctx); n != 0 {
		t.Fatalf("after rollback = %d", n)
	}
}

func TestIntegrationDetails(t *testing.T) {
	s := open(t, testConfig(t))
	run(t, s, `
IF DB_ID('QuillTest') IS NULL CREATE DATABASE QuillTest
GO
USE QuillTest
IF OBJECT_ID('dbo.det') IS NOT NULL DROP TABLE dbo.det
CREATE TABLE dbo.det (id int PRIMARY KEY)
INSERT dbo.det VALUES (1), (2), (3)
`)
	ctx := context.Background()
	objs, err := s.Details(ctx, driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderTables, Database: "QuillTest"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range objs {
		if o.Ref.Name == "det" {
			found = true
			if o.Rows == nil || *o.Rows != 3 || o.Created == "" {
				t.Fatalf("det %+v", o)
			}
		}
	}
	if !found {
		t.Fatal("det not listed")
	}
	dbs, err := s.Details(ctx, driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderDatabases})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range dbs {
		if o.Ref.Database == "QuillTest" && (o.Created == "" || o.Rows != nil) {
			t.Fatalf("db %+v", o)
		}
	}
}

func TestIntegrationApplyOptions(t *testing.T) {
	s := open(t, testConfig(t))
	ctx := context.Background()
	if err := s.ApplyOptions(ctx, driver.QueryOptions{NoCount: true, RowCount: 2, IsolationLevel: "SERIALIZABLE", LockTimeoutMs: 1500}); err != nil {
		t.Fatal(err)
	}
	// 1 = NOCOUNT 之外的檢查：sys.dm_exec_sessions 記錄隔離等級與鎖定逾時；@@OPTIONS 512 = NOCOUNT
	k := run(t, s, `SELECT transaction_isolation_level, lock_timeout, @@OPTIONS & 512 FROM sys.dm_exec_sessions WHERE session_id = @@SPID
SELECT name FROM sys.objects`)
	row := k.rows[0][0]
	if fmt.Sprint(row[0]) != "4" || fmt.Sprint(row[1]) != "1500" || fmt.Sprint(row[2]) != "512" {
		t.Fatalf("session %v", row)
	}
	if len(k.rows[1]) != 2 {
		t.Fatalf("ROWCOUNT 2 returned %d rows", len(k.rows[1]))
	}
	if err := s.ApplyOptions(ctx, driver.DefaultQueryOptions()); err != nil {
		t.Fatal(err)
	}
	k = run(t, s, `SELECT transaction_isolation_level, lock_timeout FROM sys.dm_exec_sessions WHERE session_id = @@SPID`)
	if row := k.rows[0][0]; fmt.Sprint(row[0]) != "2" || fmt.Sprint(row[1]) != "-1" {
		t.Fatalf("reset %v", row)
	}
}
