package sheetio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestColumnName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if got := ColumnName(i); got != want {
			t.Errorf("ColumnName(%d) = %s, want %s", i, got, want)
		}
		if got, ok := columnIndex(want + "12"); !ok || got != i {
			t.Errorf("columnIndex(%s) = %d", want, got)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.xlsx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriter(f)
	if err := w.NewSheet("客戶/清單"); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, 1, 31, 0, 0, 0, 0, time.Local)
	at := time.Date(2024, 1, 31, 13, 45, 6, 0, time.Local)
	rows := [][]any{
		{Bold("編號"), Bold("名稱"), Bold("金額"), Bold("啟用"), Bold("日期"), Bold("時間")},
		{int64(1), "王小明 <a&b>", 12.5, true, day, at},
		{int64(2), nil, int64(-3), false, nil, "  前後空白  "},
		{int64(3), "控制\x01字元\n換行"},
	}
	for _, r := range rows {
		if err := w.WriteRow(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.NewSheet("客戶/清單"); err != nil { // 同名會自動加序號
		t.Fatal(err)
	}
	w.WriteRow([]any{"第二頁"})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	wb, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer wb.Close()
	if got := strings.Join(wb.Sheets(), "|"); got != "客戶_清單|客戶_清單(2)" {
		t.Fatalf("sheets = %s", got)
	}
	var got [][]string
	if err := wb.ReadSheet("客戶_清單", func(r []string) bool { got = append(got, r); return true }); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"編號", "名稱", "金額", "啟用", "日期", "時間"},
		{"1", "王小明 <a&b>", "12.5", "TRUE", "2024-01-31", "2024-01-31 13:45:06"},
		{"2", "", "-3", "FALSE", "", "  前後空白  "},
		{"3", "控制字元\n換行"},
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d = %q, want %q", i, got[i], want[i])
		}
	}
	var second [][]string
	wb.ReadSheet("客戶_清單(2)", func(r []string) bool { second = append(second, r); return true })
	if len(second) != 1 || second[0][0] != "第二頁" {
		t.Errorf("second = %q", second)
	}
}

func TestOpenNotXLSX(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.xlsx")
	os.WriteFile(path, []byte("a,b\n1,2\n"), 0o644)
	if _, err := Open(path); err == nil {
		t.Error("expected error")
	}
}

func TestIsDateFormat(t *testing.T) {
	for code, want := range map[string]bool{"yyyy/mm/dd": true, "0.00": false, "#,##0": false, `[$-404]e/m/d`: true, `"元"0`: false, "hh:mm": true} {
		if isDateFormat(code) != want {
			t.Errorf("isDateFormat(%q) != %v", code, want)
		}
	}
}
