package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyCells(t *testing.T) {
	s, rec := setup(t)
	id, _ := runSQL(t, s, rec, "SELECT 1 AS id, 'a|b' AS name, NULL AS memo, X'0A0B' AS bin, 1.5 AS price\nUNION ALL SELECT 2, 'it''s', 'x\ny', NULL, 2;", 1)
	all := []RowRange{{From: 0, To: 2}}
	cols := []int{0, 1, 2, 3, 4}

	got, err := s.CopyCells("w1", id, CopyRequest{Rows: all, Cols: []int{0, 1}, Format: CopyText, Headers: true})
	if err != nil || got != "id\tname\r\n1\ta|b\r\n2\tit's" {
		t.Fatalf("text = %q %v", got, err)
	}
	got, _ = s.CopyCells("w1", id, CopyRequest{Rows: []RowRange{{From: 1, To: 2}}, Cols: []int{2, 0}, Format: CopyText})
	if got != "x\ny\t2" {
		t.Fatalf("text subset = %q", got)
	}
	got, _ = s.CopyCells("w1", id, CopyRequest{Rows: all, Cols: cols, Format: CopyInsert, Table: "訂單"})
	want := "INSERT INTO \"訂單\" (\"id\", \"name\", \"memo\", \"bin\", \"price\") VALUES (1, 'a|b', NULL, X'0A0B', 1.5);\r\n" +
		"INSERT INTO \"訂單\" (\"id\", \"name\", \"memo\", \"bin\", \"price\") VALUES (2, 'it''s', 'x\ny', NULL, 2);"
	if got != want {
		t.Fatalf("insert =\n%s\nwant\n%s", got, want)
	}
	got, _ = s.CopyCells("w1", id, CopyRequest{Rows: all, Cols: []int{0, 1, 2}, Format: CopyJSON})
	if got != "[\n  {\"id\": 1, \"name\": \"a|b\", \"memo\": null},\n  {\"id\": 2, \"name\": \"it's\", \"memo\": \"x\\ny\"}\n]" {
		t.Fatalf("json = %q", got)
	}
	got, _ = s.CopyCells("w1", id, CopyRequest{Rows: all, Cols: []int{0, 1, 2}, Format: CopyMarkdown})
	if got != "| id | name | memo |\n| --- | --- | --- |\n| 1 | a\\|b | NULL |\n| 2 | it's | x<br>y |" {
		t.Fatalf("markdown = %q", got)
	}
	if _, err := s.CopyCells("w1", "old", CopyRequest{Rows: all, Cols: cols}); err == nil {
		t.Fatal("stale run should fail")
	}

	dir := t.TempDir()
	csv := filepath.Join(dir, "r.csv")
	if err := s.SaveResults("w1", id, 0, csv); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(csv)
	if string(b) != "\xef\xbb\xbfid,name,memo,bin,price\r\n1,a|b,NULL,0x0A0B,1.5\r\n2,it's,\"x\ny\",NULL,2\r\n" {
		t.Fatalf("csv = %q", b)
	}
	txt := filepath.Join(dir, "r.txt")
	s.SaveResults("w1", id, 0, txt)
	b, _ = os.ReadFile(txt)
	if string(b[:len("\xef\xbb\xbfid\tname")]) != "\xef\xbb\xbfid\tname" {
		t.Fatalf("txt = %q", b)
	}
}
