package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/driver"
)

func TestBackupRestore(t *testing.T) {
	ctx := context.Background()
	path := newDB(t, `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO t VALUES (1, '甲');`)
	s := open(t, path, false)

	plan, err := s.BackupPlan(ctx, "main", "")
	if err != nil || plan.ServerSide || plan.CanCompress || plan.CanDifferential || !plan.CanRestore || plan.SizeBytes <= 0 || plan.DefaultPath == "" {
		t.Fatalf("plan = %+v %v", plan, err)
	}
	bak := filepath.Join(t.TempDir(), "備份 #1.bak")
	if err := s.Backup(ctx, driver.BackupOptions{Database: "main", Path: bak}, nil); err != nil {
		t.Fatal(err)
	}
	// 已存在且沒有勾選覆寫：拒絕
	if err := s.Backup(ctx, driver.BackupOptions{Database: "main", Path: bak}, nil); err == nil {
		t.Error("backup over existing file without overwrite should fail")
	}
	if err := s.Backup(ctx, driver.BackupOptions{Database: "main", Path: bak, Overwrite: true}, nil); err != nil {
		t.Errorf("overwrite: %v", err)
	}
	h, err := s.ReadBackup(ctx, bak, "", 0)
	if err != nil || len(h.Sets) != 1 || len(h.Files) != 1 || h.Position != 1 {
		t.Fatalf("header = %+v %v", h, err)
	}

	// 改資料後還原：回到備份時的內容，並留下自動備份
	exec(t, s, `UPDATE t SET name = '乙'; INSERT INTO t VALUES (2, '丙')`)
	safety, err := s.Restore(ctx, driver.RestoreOptions{Database: "main", Path: bak, Position: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(safety); err != nil {
		t.Errorf("safety backup missing: %v", err)
	}
	sink, err := exec(t, s, `SELECT count(*), max(name) FROM t`)
	if err != nil || len(sink.rows) != 1 || sink.rows[0][0] != int64(1) || sink.rows[0][1] != "甲" {
		t.Errorf("after restore rows = %v %v", sink.rows, err)
	}
	// 另一條連線也看得到還原後的內容
	s2 := open(t, path, true)
	sink, _ = exec(t, s2, `SELECT name FROM t`)
	if len(sink.rows) != 1 || sink.rows[0][0] != "甲" {
		t.Errorf("other connection rows = %v", sink.rows)
	}

	// 自己不能當備份來源
	if _, err := s.Restore(ctx, driver.RestoreOptions{Path: path}, nil); err == nil {
		t.Error("restoring from itself should fail")
	}
	// 唯讀連線：可以備份，不能還原
	ro := open(t, path, true)
	if err := ro.Backup(ctx, driver.BackupOptions{Path: filepath.Join(t.TempDir(), "ro.bak")}, nil); err != nil {
		t.Errorf("read-only backup: %v", err)
	}
	var ue *driver.Error
	if _, err := ro.Restore(ctx, driver.RestoreOptions{Path: bak}, nil); !errors.As(err, &ue) || ue.Code != driver.CodeReadOnly {
		t.Errorf("read-only restore err = %v", err)
	}
}

func TestInsertRows(t *testing.T) {
	ctx := context.Background()
	path := newDB(t, `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, n INTEGER NOT NULL)`)
	s := open(t, path, false)
	rows := make([][]any, 1234)
	for i := range rows {
		rows[i] = []any{"名稱", "7"}
	}
	var last int
	n, err := s.InsertRows(ctx, driver.ObjectRef{Name: "t"}, []string{"name", "n"}, rows, func(d int) { last = d })
	if err != nil || n != 1234 || last != 1234 {
		t.Fatalf("insert = %d %v last=%d", n, err, last)
	}
	sink, _ := exec(t, s, `SELECT count(*), sum(n) FROM t`)
	if sink.rows[0][0] != int64(1234) || sink.rows[0][1] != int64(1234*7) {
		t.Errorf("rows = %v", sink.rows)
	}
	// 任何一批失敗就整個回滾
	bad := [][]any{{"a", "1"}, {"b", nil}}
	if _, err := s.InsertRows(ctx, driver.ObjectRef{Name: "t"}, []string{"name", "n"}, bad, nil); err == nil {
		t.Error("NOT NULL violation should fail")
	}
	sink, _ = exec(t, s, `SELECT count(*) FROM t`)
	if sink.rows[0][0] != int64(1234) {
		t.Errorf("partial insert not rolled back: %v", sink.rows)
	}
	ro := open(t, path, true)
	if _, err := ro.InsertRows(ctx, driver.ObjectRef{Name: "t"}, []string{"name", "n"}, rows[:1], nil); err == nil {
		t.Error("read-only insert should fail")
	}
}
