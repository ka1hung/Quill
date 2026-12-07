package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportResults(t *testing.T) {
	s, rec := setup(t)
	ctx := context.Background()
	runSQL(t, s, rec, "CREATE TABLE n(i INTEGER, s TEXT);\n"+
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 2500) INSERT INTO n SELECT x, 'v,'||x FROM c;", 1)
	s.SetMaxRows(1000)
	dir := t.TempDir()

	// 超過上限：重新執行該語句串流寫檔，取得全部資料列；只匯出指定的結果集
	id, _ := runSQL(t, s, rec, "SELECT 1 AS a;\nSELECT i, s FROM n ORDER BY i;", 1)
	p := filepath.Join(dir, "all.csv")
	n, err := s.ExportResults(ctx, "w1", id, 1, p)
	if err != nil || n != 2500 {
		t.Fatalf("export = %d %v", n, err)
	}
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSuffix(string(b), "\r\n"), "\r\n")
	if len(lines) != 2501 || lines[0] != "\xef\xbb\xbfi,s" || lines[2500] != `2500,"v,2500"` {
		t.Fatalf("csv lines %d: %q … %q", len(lines), lines[0], lines[len(lines)-1])
	}

	// 未超過上限：直接寫出記憶體中的結果（不重新執行）
	n, err = s.ExportResults(ctx, "w1", id, 0, filepath.Join(dir, "one.txt"))
	if err != nil || n != 1 {
		t.Fatalf("small export = %d %v", n, err)
	}

	// 會修改資料的批次不重新執行
	id, _ = runSQL(t, s, rec, "UPDATE n SET s = s RETURNING i;", 1)
	bad := filepath.Join(dir, "bad.csv")
	if _, err := s.ExportResults(ctx, "w1", id, 0, bad); err == nil {
		t.Fatal("export of a write batch should be refused")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("refused export should not create a file")
	}
}
