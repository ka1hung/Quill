package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/secret"
	"quill/internal/store"
)

func TestHistoryAndReconnect(t *testing.T) {
	secret.UseMemoryBackend()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "quill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec := newRecorder()
	q := NewQueryService(rec)
	defer q.ServiceShutdown()
	h := NewHistoryService(st, q)
	cs := NewConnectionService(st, q)

	dbPath := filepath.Join(dir, "data.db")
	os.WriteFile(dbPath, nil, 0o644)
	if _, err := q.OpenFile(ctx, "w1", dbPath, false); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"SELECT 1", "SELECT 'PASSWORD = x'", "SELECT nope FROM missing"} {
		if _, err := q.Execute("w1", sql, 1); err != nil {
			t.Fatal(err)
		}
		rec.wait(t)
	}
	list, err := h.History(ctx, "", 0, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("history = %+v %v", list, err)
	}
	if list[0].OK || list[1].SQL != "SELECT 1" || !list[1].OK || list[1].Server != dbPath || list[1].Rows != 1 {
		t.Fatalf("entries = %+v", list)
	}
	// 關閉「不記錄含 PASSWORD 的語句」後照常記錄
	h.SetSkipPassword(false)
	q.Execute("w1", "SELECT 'PASSWORD = y'", 1)
	rec.wait(t)
	if list, _ = h.History(ctx, "PASSWORD", 0, 0); len(list) != 1 {
		t.Fatalf("with option off = %+v", list)
	}
	if err := h.ClearHistory(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ = h.History(ctx, "", 0, 0); len(list) != 0 {
		t.Fatalf("after clear = %+v", list)
	}

	// 還原：SQLite 沒有已存連線時直接開檔
	info, err := cs.Reconnect(ctx, "w2", "sqlite", dbPath, "", "main", true)
	if err != nil || !info.ReadOnly || info.Database != "main" {
		t.Fatalf("reconnect = %+v %v", info, err)
	}
	if _, err := cs.Reconnect(ctx, "w3", "mssql", "nowhere", "sa", "", false); err == nil {
		t.Fatal("want error without saved connection")
	}
}
