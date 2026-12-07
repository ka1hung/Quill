package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeDriver struct{ name string }

func (f fakeDriver) Name() string { return f.name }
func (f fakeDriver) Open(context.Context, ConnConfig) (Session, error) {
	return nil, errors.New("opened " + f.name)
}

func TestRegistryOpen(t *testing.T) {
	Register(fakeDriver{name: "fake-test"})
	_, err := Open(context.Background(), ConnConfig{Driver: "fake-test"})
	if err == nil || err.Error() != "opened fake-test" {
		t.Fatalf("Open dispatched wrongly: %v", err)
	}

	_, err = Open(context.Background(), ConnConfig{Driver: "nope"})
	var ue *Error
	if !errors.As(err, &ue) || ue.Code != CodeUnknownDriver {
		t.Fatalf("want CodeUnknownDriver, got %v", err)
	}
}

func TestRegisterDuplicatePanics(t *testing.T) {
	Register(fakeDriver{name: "dup-test"})
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on duplicate Register")
		}
	}()
	Register(fakeDriver{name: "dup-test"})
}

func TestPasswordNeverSerialized(t *testing.T) {
	b, err := json.Marshal(ConnConfig{Driver: "mssql", User: "sa", Password: "s3cret!"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "s3cret!") {
		t.Fatalf("password leaked into JSON: %s", b)
	}
}

func TestAsUserError(t *testing.T) {
	if AsUserError(nil) != nil {
		t.Fatal("nil should stay nil")
	}

	raw := errors.New("boom")
	ue := AsUserError(raw)
	if ue.Code != CodeUnknown || ue.Detail() != "boom" || !errors.Is(ue, raw) {
		t.Fatalf("unexpected wrap: %+v", ue)
	}

	wrapped := fmt.Errorf("exec: %w", context.Canceled)
	if got := AsUserError(wrapped).Code; got != CodeCanceled {
		t.Fatalf("canceled: got %s", got)
	}

	inner := NewError(CodeReadOnly, "唯讀", "", nil)
	if AsUserError(fmt.Errorf("x: %w", inner)) != inner {
		t.Fatal("existing *Error should be returned as-is")
	}
	if inner.Detail() != "" {
		t.Fatal("Detail without Err should be empty")
	}
}

func TestErrorJSON(t *testing.T) {
	b, err := json.Marshal(NewError(CodeQuery, "查詢失敗", "檢查語法", errors.New("near x")))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"code":"query","message":"查詢失敗","suggestion":"檢查語法","detail":"near x"}`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
}
