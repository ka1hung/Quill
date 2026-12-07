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
