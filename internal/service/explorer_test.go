package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/driver"
)

func TestExplorer(t *testing.T) {
	ctx := context.Background()
	rec := newRecorder()
	q := NewQueryService(rec)
	e := NewExplorerService(rec, q)
	defer q.ServiceShutdown()
	defer e.ServiceShutdown()

	path := filepath.Join(t.TempDir(), "x.db")
	os.WriteFile(path, nil, 0o644)
	if _, err := q.OpenFile(ctx, "w1", path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := q.OpenFile(ctx, "w2", path, false); err != nil {
		t.Fatal(err)
	}
	servers := e.Servers()
	if len(servers) != 1 || servers[0].Label != "x.db" {
		t.Fatalf("servers = %+v", servers)
	}
	id := servers[0].ID

	runSQL(t, q, rec, "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT)", 1)
	root, err := e.Children(ctx, id, driver.ObjectRef{})
	if err != nil || len(root) != 1 || root[0].Ref.Folder != driver.FolderDatabases {
		t.Fatalf("root = %+v %v", root, err)
	}
	dbs, _ := e.Children(ctx, id, root[0].Ref)
	if len(dbs) != 1 {
		t.Fatalf("dbs = %+v", dbs)
	}
	folders, _ := e.Children(ctx, id, dbs[0].Ref)
	tables, err := e.Children(ctx, id, folders[0].Ref)
	if err != nil || len(tables) != 1 || tables[0].Ref.Name != "t" {
		t.Fatalf("tables = %+v %v", tables, err)
	}
	info, err := e.Describe(ctx, id, tables[0].Ref)
	if err != nil || len(info.Columns) != 2 {
		t.Fatalf("describe = %+v %v", info, err)
	}

	conn, err := e.OpenQuery(ctx, id, "w3", "")
	if err != nil || conn.Server != path {
		t.Errorf("open query = %+v %v", conn, err)
	}
	e.Disconnect(id)
	if len(e.Servers()) != 0 {
		t.Error("disconnect did not remove server")
	}
	if _, err := e.Children(ctx, id, driver.ObjectRef{}); err == nil {
		t.Error("children after disconnect should fail")
	}
}
