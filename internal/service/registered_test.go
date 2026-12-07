package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/secret"
	"quill/internal/store"
)

func TestRegisteredServers(t *testing.T) {
	secret.UseMemoryBackend()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "quill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q := NewQueryService(newRecorder())
	defer q.ServiceShutdown()
	cs := NewConnectionService(st, q)
	rs := NewRegisteredService(st, cs)

	dbPath := filepath.Join(dir, "site.db")
	os.WriteFile(dbPath, nil, 0o644)
	if _, err := cs.Connect(ctx, "w1", store.Connection{Driver: "sqlite", FilePath: dbPath}, ""); err != nil {
		t.Fatal(err)
	}
	list, _ := cs.List(ctx)
	if len(list) != 1 {
		t.Fatalf("saved = %+v", list)
	}

	if err := rs.AddGroup(ctx, "台北案場"); err != nil {
		t.Fatal(err)
	}
	if err := rs.AddGroup(ctx, " 台北案場 "); err == nil {
		t.Fatal("duplicate group should fail")
	}
	if err := rs.AddGroup(ctx, "  "); err == nil {
		t.Fatal("empty group name should fail")
	}
	r, err := rs.Register(ctx, store.Registration{ConnID: list[0].ID, Group: "台北案場"})
	if err != nil || r.Name != dbPath {
		t.Fatalf("register = %+v %v", r, err)
	}
	if _, err := rs.Register(ctx, store.Registration{ConnID: "nope"}); err == nil {
		t.Fatal("unknown connection should fail")
	}
	// 新群組隨註冊建立
	if _, err := rs.Register(ctx, store.Registration{ConnID: list[0].ID, Name: "備援", Group: "台中案場"}); err != nil {
		t.Fatal(err)
	}
	tree, err := rs.Tree(ctx)
	if err != nil || len(tree.Groups) != 2 || len(tree.Servers) != 2 || tree.Servers[0].Driver != "sqlite" || tree.Servers[0].Server != dbPath {
		t.Fatalf("tree = %+v %v", tree, err)
	}

	if err := rs.RenameGroup(ctx, "台北案場", "台中案場"); err == nil {
		t.Fatal("rename onto existing group should fail")
	}
	if err := rs.RenameGroup(ctx, "台北案場", "新北案場"); err != nil {
		t.Fatal(err)
	}
	tree, _ = rs.Tree(ctx)
	found := false
	for _, s := range tree.Servers {
		if s.ID == r.ID && s.Group == "新北案場" {
			found = true
		}
	}
	if !found {
		t.Fatalf("registration should follow renamed group: %+v", tree)
	}

	// 雙擊連線
	info, err := rs.Connect(ctx, "w2", r.ID)
	if err != nil || info.Server != dbPath {
		t.Fatalf("connect = %+v %v", info, err)
	}

	// 刪除群組：群組內的註冊一併刪除，已儲存的連線保留
	if err := rs.DeleteGroup(ctx, "新北案場"); err != nil {
		t.Fatal(err)
	}
	tree, _ = rs.Tree(ctx)
	if len(tree.Groups) != 1 || len(tree.Servers) != 1 {
		t.Fatalf("after delete group = %+v", tree)
	}
	if list, _ = cs.List(ctx); len(list) != 1 {
		t.Fatal("saved connection should remain")
	}
	if err := rs.Unregister(ctx, tree.Servers[0].ID); err != nil {
		t.Fatal(err)
	}
	// 連線刪除後註冊不再列出
	rs.Register(ctx, store.Registration{ConnID: list[0].ID})
	cs.Delete(ctx, list[0].ID)
	if tree, _ = rs.Tree(ctx); len(tree.Servers) != 0 {
		t.Fatalf("orphan registration listed: %+v", tree)
	}
}
