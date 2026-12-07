package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"quill/internal/driver"
)

// SQLite 沒有帳號：每個帳號管理呼叫都回傳白話錯誤，不會 panic。
func TestSecurityUnsupported(t *testing.T) {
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
	id := e.Servers()[0].ID
	var ue *driver.Error
	if _, err := e.Login(ctx, id, ""); !errors.As(err, &ue) || ue.Message != "這個資料庫沒有帳號管理功能。" {
		t.Fatalf("login: %v", err)
	}
	if err := e.SaveUser(ctx, id, driver.UserChange{Name: "x"}); !errors.As(err, &ue) {
		t.Fatalf("save user: %v", err)
	}
}
