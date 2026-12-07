package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"

	"quill/internal/driver"
)

func TestApplyEditConflict(t *testing.T) {
	path := newDB(t, `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, note TEXT);
		INSERT INTO t VALUES (1, 'a', NULL), (2, 'b', 'x');`)
	s := open(t, path, false)
	ctx := context.Background()
	tbl := driver.ObjectRef{Kind: driver.KindTable, Name: "t"}

	// 正常修改：WHERE 帶主鍵＋原始值（含 NULL）
	_, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate,
		Key: map[string]any{"id": int64(1)}, Original: map[string]any{"name": "a", "note": nil},
		Values: map[string]any{"name": "A", "note": "n"}})
	if err != nil {
		t.Fatal(err)
	}
	// 原始值已過期（別人改過）→ 影響 0 列 → 衝突、回滾
	_, err = s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate,
		Key: map[string]any{"id": int64(1)}, Original: map[string]any{"name": "a"}, Values: map[string]any{"name": "Z"}})
	var ue *driver.Error
	if !errors.As(err, &ue) || ue.Code != driver.CodeConflict {
		t.Fatalf("want conflict, got %v", err)
	}
	// 主鍵不唯一時（影響 2 列）也要回滾：用非唯一的 Key 模擬
	exec(t, s, "UPDATE t SET note = 'same'")
	_, err = s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate,
		Key: map[string]any{"note": "same"}, Values: map[string]any{"name": "Q"}})
	if !errors.As(err, &ue) || ue.Code != driver.CodeConflict {
		t.Fatalf("want conflict for 2 rows, got %v", err)
	}
	r, _ := exec(t, s, "SELECT name FROM t ORDER BY id")
	if r.rows[0][0] != "A" || r.rows[1][0] != "b" {
		t.Errorf("rows after rollback = %v", r.rows)
	}

	if row, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditInsert, Values: map[string]any{"id": int64(3), "name": "c"}}); err != nil || row["id"] != int64(3) || row["note"] != nil {
		t.Fatalf("insert = %v %v", row, err)
	}
	// 自動編號：沒給 id 時回傳實際存入的值
	if row, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditInsert, Values: map[string]any{"name": "d"}}); err != nil || row["id"] != int64(4) {
		t.Fatalf("insert auto id = %v %v", row, err)
	}
	if _, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditDelete, Key: map[string]any{"id": int64(4)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditDelete, Key: map[string]any{"id": int64(2)}}); err != nil {
		t.Fatal(err)
	}
	r, _ = exec(t, s, "SELECT id FROM t ORDER BY id")
	if len(r.rows) != 2 || r.rows[1][0] != int64(3) {
		t.Errorf("rows = %v", r.rows)
	}
	if _, err := s.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditUpdate, Values: map[string]any{"name": "x"}}); err == nil {
		t.Error("edit without key must fail")
	}
	if got := s.EditScript(driver.RowEdit{Table: tbl, Op: driver.EditUpdate, Key: map[string]any{"id": int64(1)},
		Values: map[string]any{"name": "O'Neil"}}); got != `UPDATE "t" SET "name" = 'O''Neil' WHERE "id" = 1` {
		t.Errorf("preview = %s", got)
	}

	ro := open(t, path, true)
	if _, err := ro.ApplyEdit(ctx, driver.RowEdit{Table: tbl, Op: driver.EditDelete, Key: map[string]any{"id": int64(1)}}); !errors.Is(err, driver.ErrReadOnly) {
		t.Errorf("read-only edit = %v", err)
	}
}

func TestScript(t *testing.T) {
	path := newDB(t, `CREATE TABLE "客戶" (id INTEGER PRIMARY KEY, name TEXT); CREATE VIEW v AS SELECT id FROM "客戶";`)
	s := open(t, path, false)
	ctx := context.Background()
	tbl := driver.ObjectRef{Kind: driver.KindTable, Database: "main", Name: "客戶"}
	top, err := s.Script(ctx, tbl, driver.ScriptSelectTop)
	if err != nil || !strings.Contains(top, `FROM "客戶"`) || !strings.Contains(top, "LIMIT 1000") {
		t.Errorf("select top = %q %v", top, err)
	}
	create, _ := s.Script(ctx, tbl, driver.ScriptCreate)
	if !strings.HasPrefix(create, `CREATE TABLE "客戶"`) {
		t.Errorf("create = %q", create)
	}
	drop, _ := s.Script(ctx, driver.ObjectRef{Kind: driver.KindView, Name: "v"}, driver.ScriptDrop)
	if drop != `DROP VIEW "v";`+"\n" {
		t.Errorf("drop = %q", drop)
	}
	ins, _ := s.Script(ctx, tbl, driver.ScriptInsert)
	if !strings.Contains(ins, "<name, TEXT,>") {
		t.Errorf("insert = %q", ins)
	}
	if _, err := s.Script(ctx, tbl, driver.ScriptAlter); err == nil {
		t.Error("alter should be unsupported")
	}
}

func TestNamedArgs(t *testing.T) {
	path := newDB(t, `CREATE TABLE t (id INTEGER)`)
	s := open(t, path, false)
	sink := &recSink{}
	err := s.Execute(context.Background(), driver.Statement{Text: "SELECT @a + 1, @B", StartLine: 1,
		Args: map[string]any{"@a": int64(41), "b": "x", "unused": 1}}, sink)
	if err != nil || len(sink.rows) != 1 || sink.rows[0][0] != int64(42) || sink.rows[0][1] != "x" {
		t.Errorf("rows = %v err = %v", sink.rows, err)
	}
}

func TestScriptAsTemplates(t *testing.T) {
	s := open(t, newDB(t, `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, v REAL);
		CREATE VIEW vt AS SELECT id FROM t;`), false)
	defer s.Close()
	ctx := context.Background()
	tbl := driver.ObjectRef{Kind: driver.KindTable, Name: "t"}
	upd, err := s.Script(ctx, tbl, driver.ScriptUpdate)
	if err != nil || !strings.Contains(upd, "UPDATE \"t\"\n   SET \"id\" = <id, INTEGER,>\n      ,\"name\" = <name, TEXT,>") {
		t.Fatalf("update = %q %v", upd, err)
	}
	del, err := s.Script(ctx, tbl, driver.ScriptDelete)
	if err != nil || del != "DELETE FROM \"t\"\n      WHERE <Search Conditions,,>;\n" {
		t.Fatalf("delete = %q %v", del, err)
	}
	// 代入範本參數後可執行
	exec(t, s, strings.NewReplacer("<id, INTEGER,>", "id", "<name, TEXT,>", "name", "<v, REAL,>", "v", "<Search Conditions,,>", "1 = 0").Replace(upd))
	exec(t, s, strings.ReplaceAll(del, "<Search Conditions,,>", "1 = 0"))
	view := driver.ObjectRef{Kind: driver.KindView, Name: "vt"}
	dc, err := s.Script(ctx, view, driver.ScriptDropCreate)
	if err != nil || dc != "DROP VIEW \"vt\";\n\nCREATE VIEW vt AS SELECT id FROM t;\n" {
		t.Fatalf("drop and create = %q %v", dc, err)
	}
	if _, err := exec(t, s, dc); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Script(ctx, view, driver.ScriptCreateOrAlter); err == nil {
		t.Fatal("SQLite 不應支援 CREATE OR ALTER")
	}
}
