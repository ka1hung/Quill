//go:build integration

package mssql

import (
	"context"
	"strings"
	"testing"
	"time"

	"quill/internal/driver"
)

// 備份 QuillTest（完整＋差異，同一個檔案），還原成 QuillTest_Restore 後刪除（只刪除測試自己建立的資料庫）。
func TestIntegrationBackupRestore(t *testing.T) {
	s := open(t, testConfig(t))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	run(t, s, `IF DB_ID('QuillTest') IS NULL CREATE DATABASE QuillTest
GO
IF DB_ID('QuillTest_Restore') IS NOT NULL BEGIN ALTER DATABASE QuillTest_Restore SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE QuillTest_Restore END`)

	plan, err := s.BackupPlan(ctx, "QuillTest", "")
	if err != nil || !plan.ServerSide || !plan.CanBackup || plan.DefaultPath == "" {
		t.Fatalf("plan = %+v %v", plan, err)
	}
	t.Logf("plan: %+v", plan)
	path := plan.DefaultPath[:len(plan.DefaultPath)-len("QuillTest.bak")] + "QuillTest_quilltest.bak"

	var pcts []int
	if err := s.Backup(ctx, driver.BackupOptions{Database: "QuillTest", Path: path, Overwrite: true}, func(p int, _ string) { pcts = append(pcts, p) }); err != nil {
		t.Fatal(err)
	}
	if len(pcts) == 0 || pcts[len(pcts)-1] != 100 {
		t.Errorf("progress = %v", pcts)
	}
	if err := s.Backup(ctx, driver.BackupOptions{Database: "QuillTest", Path: path, Differential: true}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.BackupScript(driver.BackupOptions{Database: "QuillTest", Path: path}), "BACKUP DATABASE [QuillTest] TO DISK = N'") {
		t.Error("backup script")
	}

	h, err := s.ReadBackup(ctx, path, "QuillTest_Restore", 0)
	if err != nil || len(h.Sets) != 2 || h.Position != 2 || h.Sets[1].Kind != "differential" || h.Exists || len(h.Files) < 2 {
		t.Fatalf("header = %+v %v", h, err)
	}
	move := map[string]string{}
	for _, f := range h.Files {
		if !strings.Contains(f.Physical, "QuillTest_Restore") {
			t.Errorf("suggested path %q should use the new name", f.Physical)
		}
		move[f.Logical] = f.Physical
	}
	o := driver.RestoreOptions{Database: "QuillTest_Restore", Path: path, Position: h.Position, Move: move}
	if _, err := s.Restore(ctx, o, nil); err != nil { // 差異備份：先還原完整備份
		t.Fatal(err)
	}
	defer run(t, s, `IF DB_ID('QuillTest_Restore') IS NOT NULL BEGIN ALTER DATABASE QuillTest_Restore SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE QuillTest_Restore END`)

	// 已存在：沒有 Replace 就拒絕；有 Replace＋關閉連線就覆蓋
	if _, err := s.Restore(ctx, o, nil); err == nil {
		t.Error("restore over existing db without replace should fail")
	}
	o.Position, o.Replace, o.CloseConnections = 1, true, true
	if _, err := s.Restore(ctx, o, nil); err != nil {
		t.Fatal(err)
	}
	var state string
	s.db.QueryRowContext(ctx, `SELECT user_access_desc FROM sys.databases WHERE name = 'QuillTest_Restore'`).Scan(&state)
	if state != "MULTI_USER" {
		t.Errorf("user access = %q", state)
	}
	if !strings.Contains(s.RestoreScript(o), "SINGLE_USER") {
		t.Error("restore script")
	}
}

func TestIntegrationInsertRows(t *testing.T) {
	s := open(t, testConfig(t))
	run(t, s, `USE QuillTest
IF OBJECT_ID('dbo.imp') IS NOT NULL DROP TABLE dbo.imp
CREATE TABLE dbo.imp (id int IDENTITY PRIMARY KEY, name varchar(20) COLLATE Chinese_Taiwan_Stroke_CI_AS, n int, d date, amt decimal(10,2))`)
	defer run(t, s, `DROP TABLE QuillTest.dbo.imp`)
	rows := make([][]any, 2500)
	for i := range rows {
		rows[i] = []any{"中文名稱", "42", "2024-01-31", "12.50"}
	}
	n, err := s.InsertRows(context.Background(), driver.ObjectRef{Database: "QuillTest", Schema: "dbo", Name: "imp"}, []string{"name", "n", "d", "amt"}, rows, nil)
	if err != nil || n != 2500 {
		t.Fatalf("insert = %d %v", n, err)
	}
	out := run(t, s, `SELECT COUNT(*), SUM(n), MAX(name) FROM QuillTest.dbo.imp`)
	r := out.rows[len(out.rows)-1][0]
	if r[0] != int64(2500) || r[1] != int64(2500*42) || r[2] != "中文名稱" {
		t.Errorf("rows = %v", r)
	}
	// 型別錯誤：整批回滾
	if _, err := s.InsertRows(context.Background(), driver.ObjectRef{Database: "QuillTest", Schema: "dbo", Name: "imp"}, []string{"n"}, [][]any{{"1"}, {"abc"}}, nil); err == nil {
		t.Error("conversion error expected")
	}
}
