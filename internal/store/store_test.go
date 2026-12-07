package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quill/internal/driver"
)

func TestConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "quill.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.SaveConnection(ctx, Connection{Driver: "mssql", Server: `db01\SQLEXPRESS`, Auth: driver.AuthSQL, User: "sa", RememberPassword: true})
	if err != nil || a.ID == "" {
		t.Fatal(a, err)
	}
	time.Sleep(2 * time.Millisecond)
	b, _ := s.SaveConnection(ctx, Connection{Driver: "sqlite", FilePath: "/tmp/x.db"})
	time.Sleep(2 * time.Millisecond) // 最近使用時間要分得出先後
	// 同伺服器＋驗證＋登入（大小寫不同）沿用同一筆
	a2, _ := s.SaveConnection(ctx, Connection{Driver: "mssql", Server: `DB01\sqlexpress`, Auth: driver.AuthSQL, User: "SA", Database: "Sales"})
	if a2.ID != a.ID {
		t.Errorf("expected same id, got %s vs %s", a2.ID, a.ID)
	}
	list, err := s.Connections(ctx)
	if err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID || list[0].Database != "Sales" {
		t.Fatalf("list = %+v %v", list, err)
	}
	if err := s.DeleteConnection(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Connection(ctx, b.ID); ok {
		t.Error("deleted connection still present")
	}
	s.Close()

	// 重新開啟：migration 不重跑，資料仍在
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if c, ok, err := s.Connection(ctx, a.ID); !ok || err != nil || c.Server != `DB01\sqlexpress` {
		t.Errorf("reopen = %+v %v %v", c, ok, err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "password") && strings.Contains(string(raw), "p@ss") {
		t.Error("password must never be stored")
	}
}

func TestHistoryAndDrafts(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{"SELECT 1", "SELECT * FROM 訂單", "UPDATE t SET a = '50%'"} {
		if err := s.AddHistory(ctx, HistoryEntry{Driver: "mssql", Server: "srv", Database: "db", SQL: q, ElapsedMs: 5, Rows: 1, OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.History(ctx, "", 0, 10)
	if err != nil || len(all) != 3 || all[0].SQL != "UPDATE t SET a = '50%'" {
		t.Fatalf("history = %+v %v", all, err)
	}
	if got, _ := s.History(ctx, "訂單", 0, 10); len(got) != 1 {
		t.Fatalf("search = %+v", got)
	}
	if got, _ := s.History(ctx, "50%", 0, 10); len(got) != 1 {
		t.Fatalf("like escape = %+v", got)
	}
	if got, _ := s.History(ctx, "select srv", 0, 10); len(got) != 2 {
		t.Fatalf("multi word = %+v", got)
	}
	if err := s.ClearHistory(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.History(ctx, "", 0, 10); len(got) != 0 {
		t.Fatal("not cleared")
	}

	if err := s.PutDraft(ctx, Draft{Key: "b", Order: 2, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	s.PutDraft(ctx, Draft{Key: "a", Order: 1, Text: "y", Dirty: true, Driver: "mssql", Server: "srv"})
	s.PutDraft(ctx, Draft{Key: "b", Order: 2, Text: "x2"})
	ds, err := s.Drafts(ctx)
	if err != nil || len(ds) != 2 || ds[0].Key != "a" || !ds[0].Dirty || ds[1].Text != "x2" {
		t.Fatalf("drafts = %+v %v", ds, err)
	}
	s.DeleteDraft(ctx, "a")
	if ds, _ := s.Drafts(ctx); len(ds) != 1 {
		t.Fatalf("after delete = %+v", ds)
	}

	saved, _ := s.SaveConnection(ctx, Connection{Driver: "mssql", Server: "SRV", User: "sa"})
	if c, ok, err := s.FindConnectionFor(ctx, "mssql", "srv", "SA"); err != nil || !ok || c.ID != saved.ID {
		t.Fatalf("find = %+v %v %v", c, ok, err)
	}
	if _, ok, _ := s.FindConnectionFor(ctx, "mssql", "other", "sa"); ok {
		t.Fatal("should not find")
	}
}

func TestQueryOptionsDefault(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "quill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.SaveConnection(ctx, Connection{Driver: "mssql", Server: "srv", Auth: driver.AuthSQL, User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if o, ok, err := s.QueryOptions(ctx, c.ID); err != nil || ok || o.LockTimeoutMs != -1 {
		t.Fatalf("default %+v %v %v", o, ok, err)
	}
	want := driver.QueryOptions{NoCount: true, ExecTimeoutSec: 30, LockTimeoutMs: 5000, IsolationLevel: "SNAPSHOT"}
	if err := s.SetQueryOptions(ctx, c.ID, &want); err != nil {
		t.Fatal(err)
	}
	if o, ok, err := s.QueryOptions(ctx, c.ID); err != nil || !ok || o != want {
		t.Fatalf("saved %+v %v %v", o, ok, err)
	}
	// 重新儲存連線（例如再連一次）不會清掉預設查詢選項
	if _, err := s.SaveConnection(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.QueryOptions(ctx, c.ID); !ok {
		t.Fatal("options lost after SaveConnection")
	}
	if err := s.SetQueryOptions(ctx, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.QueryOptions(ctx, "missing"); ok {
		t.Fatal("missing conn")
	}
}
