package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"quill/internal/driver"
)

// recSink 記錄 ResultSink 收到的內容。
type recSink struct {
	mu   sync.Mutex
	cols [][]driver.Column
	rows [][]any
	msgs []driver.Message
	ends []int64
}

func (r *recSink) BeginResultSet(c []driver.Column) {
	r.mu.Lock()
	r.cols = append(r.cols, c)
	r.mu.Unlock()
}
func (r *recSink) Rows(b [][]any)           { r.mu.Lock(); r.rows = append(r.rows, b...); r.mu.Unlock() }
func (r *recSink) Message(m driver.Message) { r.mu.Lock(); r.msgs = append(r.msgs, m); r.mu.Unlock() }
func (r *recSink) EndResultSet(n int64)     { r.mu.Lock(); r.ends = append(r.ends, n); r.mu.Unlock() }

func newDB(t *testing.T, setup string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "測試 #1.db") // 中文、空白與 # 需正確編碼進 URI
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := open(t, path, false)
	defer s.Close()
	for _, st := range s.Split(setup) {
		if err := s.Execute(context.Background(), st, &recSink{}); err != nil {
			t.Fatalf("setup %q: %v", st.Text, err)
		}
	}
	return path
}

func open(t *testing.T, path string, ro bool) *Session {
	t.Helper()
	s, err := driver.Open(context.Background(), driver.ConnConfig{Driver: "sqlite", FilePath: path, ReadOnly: ro})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s.(*Session)
}

func exec(t *testing.T, s *Session, sql string) (*recSink, error) {
	t.Helper()
	sink := &recSink{}
	var err error
	for _, st := range s.Split(sql) {
		if err = s.Execute(context.Background(), st, sink); err != nil {
			break
		}
	}
	return sink, err
}

const schema = `
CREATE TABLE dept(id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE emp(
  id INTEGER PRIMARY KEY,
  dept_id INTEGER REFERENCES dept(id),
  name TEXT NOT NULL,
  salary DECIMAL(10,2),
  born DATE,
  photo BLOB,
  note TEXT DEFAULT 'n/a'
);
CREATE INDEX ix_emp_name ON emp(name);
CREATE VIEW v_emp AS SELECT id, name FROM emp;
CREATE TRIGGER trg_emp AFTER INSERT ON emp BEGIN UPDATE emp SET note = 'new; row' WHERE id = new.id; END;
INSERT INTO dept VALUES (1, '研發');
INSERT INTO emp(id, dept_id, name, salary, born, photo) VALUES (1, 1, '王小明', 1234.5, '1990-05-06', x'0102FF');
INSERT INTO emp(id, dept_id, name) VALUES (2, 1, 'NULL 測試');
`

func TestPragmas(t *testing.T) {
	s := open(t, newDB(t, "CREATE TABLE x(a)"), false)
	defer s.Close()
	sink, err := exec(t, s, "PRAGMA busy_timeout; PRAGMA foreign_keys")
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.rows) != 2 || sink.rows[0][0] != int64(5000) || sink.rows[1][0] != int64(1) {
		t.Fatalf("pragmas: %v", sink.rows)
	}
}

func TestDSN(t *testing.T) {
	// 反斜線只在 Windows 是路徑分隔字元（macOS 上是合法檔名字元，不轉換）
	if runtime.GOOS == "windows" {
		d := DSN(`C:\a b\x#y.db`, true, 0)
		if !strings.HasPrefix(d, "file:///C:/a%20b/x%23y.db?") || !strings.Contains(d, "mode=ro") {
			t.Fatalf("dsn: %s", d)
		}
	}
	if d := DSN("/a b/x#y.db", true, 0); !strings.HasPrefix(d, "file:///a%20b/x%23y.db?") ||
		!strings.Contains(d, "mode=ro") {
		t.Fatalf("dsn: %s", d)
	}
	if d := DSN("/tmp/x.db", false, 2*time.Second); !strings.HasPrefix(d, "file:///tmp/x.db?") ||
		!strings.Contains(d, "busy_timeout%282000%29") || !strings.Contains(d, "mode=rw") {
		t.Fatalf("dsn: %s", d)
	}
}

func TestExecuteTypes(t *testing.T) {
	s := open(t, newDB(t, schema), false)
	defer s.Close()

	sink, err := exec(t, s, "SELECT id, name, salary, born, photo, note, dept_id FROM emp ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.cols) != 1 || len(sink.rows) != 2 || sink.ends[0] != 2 {
		t.Fatalf("result: cols=%d rows=%d", len(sink.cols), len(sink.rows))
	}
	if sink.cols[0][2].DBType != "DECIMAL(10,2)" {
		t.Errorf("dbtype %q", sink.cols[0][2].DBType)
	}
	r := sink.rows[0]
	if r[0] != int64(1) || r[1] != "王小明" || r[2] != "1234.5" || r[3] != "1990-05-06" {
		t.Errorf("row0: %#v", r)
	}
	if b, ok := r[4].(driver.Blob); !ok || b.Hex != "0102FF" || b.Len != 3 {
		t.Errorf("blob: %#v", r[4])
	}
	if r[5] != "new; row" {
		t.Errorf("trigger did not fire: %#v", r[5])
	}
	if sink.rows[1][2] != nil || sink.rows[1][4] != nil {
		t.Errorf("NULLs: %#v", sink.rows[1])
	}
	last := sink.msgs[len(sink.msgs)-1]
	if last.Kind != driver.MsgRowsAffected || last.RowsAffected != 2 {
		t.Errorf("rows affected msg: %+v", last)
	}
}

func TestRowsAffected(t *testing.T) {
	s := open(t, newDB(t, schema), false)
	defer s.Close()
	sink, err := exec(t, s, "UPDATE emp SET note = 'x'")
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.msgs) != 1 || sink.msgs[0].RowsAffected != 2 {
		t.Fatalf("update msgs: %+v", sink.msgs)
	}
	sink, _ = exec(t, s, "WITH d AS (SELECT 2 AS id) DELETE FROM emp WHERE id IN (SELECT id FROM d)")
	if len(sink.msgs) != 1 || sink.msgs[0].RowsAffected != 1 {
		t.Fatalf("cte delete msgs: %+v", sink.msgs)
	}
	sink, _ = exec(t, s, "CREATE TABLE z(a)")
	if len(sink.msgs) != 0 {
		t.Fatalf("DDL should not report rows: %+v", sink.msgs)
	}
}

func TestReadOnlyBlocksWrites(t *testing.T) {
	path := newDB(t, schema)
	s := open(t, path, true)
	defer s.Close()
	if !s.ReadOnly() {
		t.Fatal("ReadOnly() false")
	}
	for _, q := range []string{"UPDATE emp SET note='x'", "INSERT INTO dept VALUES (9,'x')", "CREATE TABLE q(a)", "DROP TABLE emp"} {
		_, err := exec(t, s, q)
		var ue *driver.Error
		if !errors.As(err, &ue) || ue.Code != driver.CodeReadOnly {
			t.Errorf("%s: want readOnly error, got %v", q, err)
		}
	}
	if _, err := exec(t, s, "SELECT count(*) FROM emp"); err != nil {
		t.Fatalf("select on ro: %v", err)
	}
}

func TestErrorLine(t *testing.T) {
	s := open(t, newDB(t, schema), false)
	defer s.Close()
	sts := s.Split("SELECT 1;\n\nSELECT * FROM nope;")
	err := s.Execute(context.Background(), sts[1], &recSink{})
	var ue *driver.Error
	if !errors.As(err, &ue) || ue.Line != 3 || !strings.Contains(ue.Detail(), "no such table") {
		t.Fatalf("error: %#v", err)
	}
}

func TestCancel(t *testing.T) {
	s := open(t, newDB(t, "CREATE TABLE x(a)"), false)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	st := s.Split("WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c) SELECT count(*) FROM c")[0]
	start := time.Now()
	err := s.Execute(ctx, st, &recSink{})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	var ue *driver.Error
	if !errors.As(err, &ue) || ue.Code != driver.CodeCanceled {
		t.Fatalf("want canceled, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("cancel took %v", time.Since(start))
	}
	// 連線取消後仍可使用
	if _, err := exec(t, s, "SELECT 1"); err != nil {
		t.Fatalf("after cancel: %v", err)
	}
}

func TestOpenErrors(t *testing.T) {
	_, err := driver.Open(context.Background(), driver.ConnConfig{Driver: "sqlite", FilePath: filepath.Join(t.TempDir(), "missing.db")})
	var ue *driver.Error
	if !errors.As(err, &ue) || ue.Code != driver.CodeFileNotFound {
		t.Fatalf("missing: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad.db")
	os.WriteFile(bad, []byte(strings.Repeat("not a database at all ", 100)), 0o644)
	_, err = driver.Open(context.Background(), driver.ConnConfig{Driver: "sqlite", FilePath: bad})
	if !errors.As(err, &ue) || ue.Code != driver.CodeNotADatabase {
		t.Fatalf("not a db: %v", err)
	}
}

func TestOpenTranCount(t *testing.T) {
	s := open(t, newDB(t, schema), false)
	defer s.Close()
	ctx := context.Background()
	if n, err := s.OpenTranCount(ctx); err != nil || n != 0 {
		t.Fatalf("idle: %d %v", n, err)
	}
	exec(t, s, "BEGIN; UPDATE emp SET note='t';")
	if n, _ := s.OpenTranCount(ctx); n != 1 {
		t.Fatalf("in tran: %d", n)
	}
	exec(t, s, "ROLLBACK")
	if n, _ := s.OpenTranCount(ctx); n != 0 {
		t.Fatalf("after rollback: %d", n)
	}
}

func TestSchema(t *testing.T) {
	s := open(t, newDB(t, schema), false)
	defer s.Close()
	ctx := context.Background()

	names := func(objs []driver.Object) []string {
		var out []string
		for _, o := range objs {
			if o.Ref.Kind == driver.KindFolder {
				out = append(out, string(o.Ref.Folder))
			} else {
				out = append(out, o.Label)
			}
		}
		return strings.Split(strings.Join(out, ","), ",")
	}
	list := func(ref driver.ObjectRef) []driver.Object {
		objs, err := s.ListObjects(ctx, ref)
		if err != nil {
			t.Fatalf("ListObjects(%+v): %v", ref, err)
		}
		return objs
	}

	root := list(driver.ObjectRef{})
	dbs := list(root[0].Ref)
	if got := names(dbs); got[0] != "main" {
		t.Fatalf("dbs %v", got)
	}
	folders := list(dbs[0].Ref)
	tables := list(folders[0].Ref)
	if got := strings.Join(names(tables), ","); got != "dept,emp" {
		t.Fatalf("tables %s", got)
	}
	if got := strings.Join(names(list(folders[1].Ref)), ","); got != "v_emp" {
		t.Fatalf("views %s", got)
	}
	emp := tables[1].Ref
	sub := list(emp)
	if got := strings.Join(names(sub), ","); got != "columns,keys,triggers,indexes" {
		t.Fatalf("table folders %s", got)
	}
	cols := list(sub[0].Ref)
	if len(cols) != 7 || !cols[0].Column.PK || cols[0].Column.Nullable || !cols[1].Column.FK || cols[2].Column.Nullable {
		t.Fatalf("columns %+v %+v %+v", cols[0].Column, cols[1].Column, cols[2].Column)
	}
	if got := strings.Join(names(list(sub[1].Ref)), ","); got != "PK_emp,FK_emp_dept" {
		t.Fatalf("keys %s", got)
	}
	if got := strings.Join(names(list(sub[2].Ref)), ","); got != "trg_emp" {
		t.Fatalf("triggers %s", got)
	}
	if got := strings.Join(names(list(sub[3].Ref)), ","); got != "ix_emp_name" {
		t.Fatalf("indexes %s", got)
	}

	info, err := s.Describe(ctx, emp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(info.PrimaryKey, ",") != "id" || !info.Columns[0].Identity || info.Columns[6].Default != "'n/a'" {
		t.Fatalf("describe emp %+v", info)
	}
	if len(info.ForeignKeys) != 1 || info.ForeignKeys[0].RefTable.Name != "dept" || info.ForeignKeys[0].RefColumns[0] != "id" {
		t.Fatalf("fks %+v", info.ForeignKeys)
	}
	dept, _ := s.Describe(ctx, tables[0].Ref)
	if len(dept.UniqueKeys) != 1 || dept.UniqueKeys[0][0] != "name" {
		t.Fatalf("unique keys %+v", dept.UniqueKeys)
	}
	if _, err := s.Describe(ctx, driver.ObjectRef{Kind: driver.KindTable, Database: "main", Name: "nope"}); err == nil {
		t.Fatal("describe missing table should fail")
	}
}

func TestDetailsRowCounts(t *testing.T) {
	s := open(t, newDB(t, schema), true)
	objs, err := s.Details(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderTables, Database: "main"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, o := range objs {
		if o.Rows == nil {
			t.Fatalf("%s 沒有資料列數", o.Label)
		}
		got[o.Label] = *o.Rows
	}
	if got["dept"] != 1 || got["emp"] != 2 {
		t.Fatalf("rows %v", got)
	}
	views, err := s.Details(context.Background(), driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderViews, Database: "main"})
	if err != nil || len(views) != 1 || views[0].Rows != nil {
		t.Fatalf("views %+v %v", views, err)
	}
}
