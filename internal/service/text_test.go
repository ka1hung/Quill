package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quill/internal/driver"
)

func TestTextFormatterSSMSLayout(t *testing.T) {
	var lines []string
	f := &textFormatter{emit: func(l TextLine) { lines = append(lines, l.Text) }}
	f.begin([]driver.Column{{Name: "id", DBType: "INT"}, {Name: "name", DBType: "NVARCHAR", Length: 10}, {Name: "note", DBType: "TEXT"}})
	f.rows([][]any{{int64(1), "abc", nil}, {int64(22), "中文", "long note"}})
	f.end()
	f.message(driver.Message{Kind: driver.MsgRowsAffected, RowsAffected: 2})
	f.begin([]driver.Column{{Name: "x", DBType: "BIT"}})
	f.end()

	want := []string{
		"id          name       note",
		"----------- ---------- ---------",
		"          1 abc        NULL",
		"         22 中文       long note",
		"",
		"(2 個資料列受到影響)",
		"",
		"x",
		"-",
		"",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestTextValueAndWidth(t *testing.T) {
	if got := textValue("a\r\nb\tc"); got != "a b c" {
		t.Errorf("newline: %q", got)
	}
	if got := textValue(driver.Blob{Hex: "0a0b", Len: 2}); got != "0x0A0B" {
		t.Errorf("blob: %q", got)
	}
	if displayWidth("中a") != 3 || truncateWidth("中文字", 5) != "中文" {
		t.Error("width")
	}
	long := strings.Repeat("x", 300)
	var lines []string
	f := &textFormatter{emit: func(l TextLine) { lines = append(lines, l.Text) }}
	f.begin([]driver.Column{{Name: "v", DBType: "TEXT"}})
	f.rows([][]any{{long}})
	if len(lines[2]) != MaxTextColumnWidth {
		t.Errorf("truncate to 256: %d", len(lines[2]))
	}
}

func TestRunToTextAndFile(t *testing.T) {
	s, rec := setup(t)
	id, err := s.Run("w1", "SELECT 1 AS a, 'x' AS b;", 1, RunOptions{Output: OutputText})
	if err != nil {
		t.Fatal(err)
	}
	rec.wait(t)
	lines, err := s.FetchText("w1", id, 0, 100)
	if err != nil || len(lines) < 4 || lines[0].Text != "a b" || lines[2].Text != "1 x" {
		t.Fatalf("text = %+v %v", lines, err)
	}
	if last := lines[len(lines)-1]; last.Msg == nil || last.Msg.Kind != driver.MsgRowsAffected {
		t.Errorf("last line should be rows affected: %+v", last)
	}
	if rows, _ := s.FetchRows("w1", id, 0, 0, 10); len(rows) != 0 {
		t.Error("text mode must not keep grid result sets")
	}

	path := filepath.Join(t.TempDir(), "out.rpt")
	if _, err := s.Run("w1", "SELECT 1 AS a;\nSELECT 2 AS b;", 1, RunOptions{Output: OutputFile, FilePath: path}); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.HasErrors {
		t.Fatalf("done %+v", d)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimPrefix(string(b), bom)
	if !strings.HasPrefix(string(b), bom) {
		t.Error("file must start with UTF-8 BOM")
	}
	if !strings.HasPrefix(got, "a\r\n-\r\n1\r\n\r\n(1 個資料列受到影響)\r\n\r\nb\r\n") {
		t.Errorf("file = %q", got)
	}
	if _, err := s.Run("w1", "SELECT 1", 1, RunOptions{Output: OutputFile}); err == nil {
		t.Error("file output without path must fail")
	}
}

const bom = "\xef\xbb\xbf"

func TestDatabases(t *testing.T) {
	s, _ := setup(t)
	dbs, err := s.Databases(context.Background(), "w1")
	if err != nil || len(dbs) == 0 || dbs[0] != "main" {
		t.Fatalf("databases = %v %v", dbs, err)
	}
	info, err := s.UseDatabase(context.Background(), "w1", "main")
	if err != nil || info.Database != "main" {
		t.Fatalf("use = %+v %v", info, err)
	}
}

func TestCatalog(t *testing.T) {
	s, rec := setup(t)
	runSQL(t, s, rec, "CREATE TABLE orders(id INTEGER PRIMARY KEY, 客戶 TEXT);\nCREATE VIEW v AS SELECT id FROM orders;", 1)
	objs, err := s.Catalog(context.Background(), "w1", "")
	if err != nil || len(objs) != 2 {
		t.Fatalf("catalog = %+v %v", objs, err)
	}
	if objs[0].Name != "orders" || objs[0].Kind != driver.KindTable || len(objs[0].Columns) != 2 || objs[0].Columns[1].Name != "客戶" || objs[0].Columns[1].Type != "TEXT" {
		t.Fatalf("orders = %+v", objs[0])
	}
	if objs[1].Name != "v" || objs[1].Kind != driver.KindView || len(objs[1].Columns) != 1 {
		t.Fatalf("v = %+v", objs[1])
	}
}

func TestDoneReportsDatabase(t *testing.T) {
	s, rec := setup(t)
	_, done := runSQL(t, s, rec, "SELECT 1", 1)
	if done.Database != "main" {
		t.Fatalf("database = %q", done.Database)
	}
}

func TestStatementAt(t *testing.T) {
	s, _ := setup(t)
	text := "SELECT '中文😀';\nSELECT 2;"
	// UTF-16 位移：第二句的 S（中文 2 個單位、emoji 2 個單位）
	off := len([]rune("SELECT '中文")) + 2 + len("';\n")
	st, ok, err := s.StatementAt("w1", text, off)
	if err != nil || !ok || st.Text != "SELECT 2" || st.StartLine != 2 {
		t.Fatalf("got %+v %v %v", st, ok, err)
	}
	if got := utf16ToByte("a😀b", 3); got != len("a😀") {
		t.Fatalf("utf16ToByte = %d", got)
	}
}

func TestCheckWrites(t *testing.T) {
	s, rec := setup(t)
	runSQL(t, s, rec, "CREATE TABLE t(a INTEGER);\nINSERT INTO t VALUES (1),(2),(3);", 1)
	ws, err := s.CheckWrites(context.Background(), "w1", "SELECT 1;\nDELETE FROM t;\nUPDATE t SET a = 1 WHERE a = 2;\nUPDATE \"t\" SET a = 0;", 10)
	if err != nil || len(ws) != 2 {
		t.Fatalf("warnings = %+v %v", ws, err)
	}
	if ws[0].Verb != "DELETE" || ws[0].Table != "t" || ws[0].Rows != 3 || ws[0].Line != 11 {
		t.Fatalf("first = %+v", ws[0])
	}
	if ws[1].Verb != "UPDATE" || ws[1].Line != 13 || ws[1].Rows != 3 {
		t.Fatalf("second = %+v", ws[1])
	}
	if ws, _ := s.CheckWrites(context.Background(), "w1", "DELETE FROM missing", 1); len(ws) != 1 || ws[0].Rows != -1 {
		t.Fatalf("missing table = %+v", ws)
	}
}

func TestTransactions(t *testing.T) {
	s, rec := setup(t)
	ctx := context.Background()
	runSQL(t, s, rec, "CREATE TABLE t(a INTEGER);", 1)
	_, done := runSQL(t, s, rec, "BEGIN; INSERT INTO t VALUES (1);", 1)
	if done.TranCount != 1 {
		t.Fatalf("tranCount = %d", done.TranCount)
	}
	if n, _ := s.TranCount(ctx, "w1"); n != 1 {
		t.Fatalf("TranCount = %d", n)
	}
	if err := s.EndTransactions(ctx, "w1", false); err != nil {
		t.Fatal(err)
	}
	_, done = runSQL(t, s, rec, "SELECT count(*) FROM t;", 1)
	if done.TranCount != 0 || done.RowCount != 1 {
		t.Fatalf("after rollback = %+v", done)
	}
	runSQL(t, s, rec, "BEGIN; INSERT INTO t VALUES (2);", 1)
	if err := s.EndTransactions(ctx, "w1", true); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.TranCount(ctx, "w1"); n != 0 {
		t.Fatalf("after commit = %d", n)
	}
	if n, err := s.TranCount(ctx, "nope"); n != 0 || err != nil {
		t.Fatal("unknown window should be 0")
	}
}
