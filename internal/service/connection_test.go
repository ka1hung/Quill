package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/driver"
	"quill/internal/secret"
	"quill/internal/store"
)

func TestConnectionService(t *testing.T) {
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

	dbPath := filepath.Join(dir, "data.db")
	os.WriteFile(dbPath, nil, 0o644)
	c := store.Connection{Driver: "sqlite", FilePath: dbPath, Color: "#c00000", RememberPassword: true}
	info, err := cs.Connect(ctx, "w1", c, "pw1")
	if err != nil || info.Color != "#c00000" || info.Server != dbPath {
		t.Fatalf("connect = %+v %v", info, err)
	}
	list, err := cs.List(ctx)
	if err != nil || len(list) != 1 || !list[0].HasPassword {
		t.Fatalf("list = %+v %v", list, err)
	}
	id := list[0].ID
	if pw, ok, _ := secret.Get(ctx, id); !ok || pw != "pw1" {
		t.Errorf("password not remembered: %q", pw)
	}

	// 新增查詢沿用連線與色彩
	dup, err := q.Duplicate(ctx, "w1", "w2")
	if err != nil || dup.Color != "#c00000" || dup.Server != dbPath {
		t.Errorf("duplicate = %+v %v", dup, err)
	}

	// 取消「記住密碼」→ 刪除已存密碼
	c.RememberPassword = false
	if _, err := cs.Connect(ctx, "w1", c, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := secret.Get(ctx, id); ok {
		t.Error("password should be deleted")
	}
	if err := cs.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if list, _ := cs.List(ctx); len(list) != 0 {
		t.Errorf("after delete = %+v", list)
	}

	// 連線失敗不儲存
	if _, err := cs.Connect(ctx, "w3", store.Connection{Driver: "sqlite", FilePath: filepath.Join(dir, "missing.db")}, ""); err == nil {
		t.Error("missing file should fail")
	}
	if list, _ := cs.List(ctx); len(list) != 0 {
		t.Errorf("failed connect saved: %+v", list)
	}
}

func TestDefaultQueryOptions(t *testing.T) {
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
	dbPath := filepath.Join(dir, "data.db")
	os.WriteFile(dbPath, nil, 0o644)
	c := store.Connection{Driver: "sqlite", FilePath: dbPath}
	if _, err := cs.Connect(ctx, "w1", c, ""); err != nil {
		t.Fatal(err)
	}
	want := driver.QueryOptions{NoCount: true, ExecTimeoutSec: 30, LockTimeoutMs: 2000}
	if err := cs.SaveDefaultQueryOptions(ctx, "w1", want, false); err != nil {
		t.Fatal(err)
	}
	// 之後連到同一個連線的查詢視窗自動套用
	if _, err := cs.Connect(ctx, "w2", c, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.QueryOptions("w2"); got != want {
		t.Fatalf("w2 options %+v", got)
	}
	if err := cs.SaveDefaultQueryOptions(ctx, "w1", want, true); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Duplicate(ctx, "w1", "w3"); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.QueryOptions("w3"); got != driver.DefaultQueryOptions() {
		t.Fatalf("w3 options %+v", got)
	}
}
