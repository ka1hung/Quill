package service

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

func TestPendingFiles(t *testing.T) {
	rec := newRecorder()
	a := NewAppService(rec)
	a.OpenFiles([]string{"a.db", " ", "b.sql"})
	if len(rec.events) != 0 {
		t.Fatal("should queue before frontend is ready")
	}
	if got := a.TakePendingFiles(); !reflect.DeepEqual(got, []string{"a.db", "b.sql"}) {
		t.Fatalf("pending %v", got)
	}
	a.OpenFiles([]string{"c.db"})
	if len(rec.events) != 1 || !reflect.DeepEqual(rec.events[0].(OpenFilesEvent).Paths, []string{"c.db"}) {
		t.Fatalf("events %v", rec.events)
	}
}

func TestFileKind(t *testing.T) {
	dir := t.TempDir()
	noext := filepath.Join(dir, "data")
	os.WriteFile(noext, []byte("SQLite format 3\x00rest"), 0o644)
	a := NewAppService(newRecorder())
	for path, want := range map[string]string{"x.DB": "sqlite", "x.sqlite3": "sqlite", "q.sql": "sql", noext: "sqlite"} {
		if got := a.FileKind(path); got != want {
			t.Errorf("FileKind(%s) = %s, want %s", path, got, want)
		}
	}
}

func TestDecodeText(t *testing.T) {
	want := "SELECT N'中文' -- 註解"
	big5, _ := traditionalchinese.Big5.NewEncoder().String(want)
	u16, _ := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().String(want)
	u16be, _ := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewEncoder().String(want)
	for name, in := range map[string][]byte{
		"utf8":    []byte(want),
		"utf8bom": append([]byte{0xEF, 0xBB, 0xBF}, want...),
		"utf16le": []byte(u16),
		"utf16be": []byte(u16be),
		"big5":    []byte(big5),
	} {
		if got := DecodeText(in); got != want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestWriteTextFile(t *testing.T) {
	a := NewAppService(newRecorder())
	p := filepath.Join(t.TempDir(), "q.sql")
	if err := a.WriteTextFile(context.Background(), p, "SELECT 1;\n-- 中文\r\nGO"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "\xef\xbb\xbfSELECT 1;\r\n-- 中文\r\nGO" {
		t.Fatalf("got %q", b)
	}
	if got, _ := a.ReadTextFile(context.Background(), p); got != "SELECT 1;\r\n-- 中文\r\nGO" {
		t.Fatalf("round trip %q", got)
	}
	if err := a.WriteTextFile(context.Background(), filepath.Join(p, "x", "y.sql"), "x"); err == nil {
		t.Fatal("want error for bad path")
	}
}

func TestSetZoomClamps(t *testing.T) {
	var got []float64
	a := NewAppService(nil)
	a.SetZoom(1.25) // ZoomFunc 未設定時不應 panic
	a.ZoomFunc = func(f float64) { got = append(got, f) }
	for _, f := range []float64{1.25, 0.1, 10, 0, -1, math.NaN()} {
		a.SetZoom(f)
	}
	want := []float64{1.25, MinZoom, MaxZoom, 1, 1, 1}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
