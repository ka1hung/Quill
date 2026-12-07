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
`)
	if db, err := s.CurrentDatabase(context.Background()); err != nil || db != "QuillTest" {
		t.Fatalf("current db = %q %v", db, err)
	}
	info, err := s.Describe(context.Background(), driver.ObjectRef{Kind: driver.KindTable, Database: "QuillTest", Schema: "dbo", Name: "child"})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Columns) != 3 || info.Columns[2].Type != "decimal(18,2)" || len(info.PrimaryKey) != 1 || len(info.ForeignKeys) != 1 ||
		info.ForeignKeys[0].RefTable.Name != "parent" {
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
	if strings.Join(labels, ",") != "dbo.child,dbo.parent" {
		t.Errorf("tables = %v", labels)
	}
	dbs, err := s.ListObjects(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderDatabases})
	if err != nil || len(dbs) < 2 || dbs[0].Ref.Folder != driver.FolderSystemDatabases {
		t.Errorf("databases = %+v %v", dbs, err)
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
