package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quill/internal/store"
)

const samplePack = `{
  "name": "VAM 常用查詢",
  "driver": "mssql",
  "queries": [
    {
      "id": "card-today",
      "title": "查某張卡今天的刷卡紀錄",
      "params": [
        { "name": "CardNo", "label": "卡號", "type": "string", "required": true },
        { "name": "Day", "label": "日期", "type": "date", "default": "today" }
      ],
      "sql": "SELECT * FROM Swipe WHERE CardNo = @CardNo AND SwipeDate = @Day",
      "columns": { "CardNo": "卡號" }
    }
  ]
}`

func TestParsePack(t *testing.T) {
	p, err := ParsePack([]byte(samplePack))
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "VAM 常用查詢" || len(p.Queries) != 1 || p.Queries[0].Params[1].Default != "today" || p.Queries[0].Columns["CardNo"] != "卡號" {
		t.Fatalf("%+v", p)
	}
	bad := map[string]string{
		"json":     `{`,
		"driver":   `{"name":"x","driver":"mysql","queries":[{"id":"a","title":"a","sql":"SELECT 1"}]}`,
		"noquery":  `{"name":"x","driver":"mssql","queries":[]}`,
		"dupid":    `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT 1"},{"id":"a","title":"b","sql":"SELECT 2"}]}`,
		"param":    `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT @x","params":[{"name":"x; DROP","label":"x"}]}]}`,
		"unused":   `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT 1","params":[{"name":"x","label":"x"}]}]}`,
		"type":     `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT @x","params":[{"name":"x","label":"x","type":"blob"}]}]}`,
		"unknown":  `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT 1"}],"extra":1}`,
		"noname":   `{"driver":"mssql","queries":[{"id":"a","title":"a","sql":"SELECT 1"}]}`,
		"emptysql": `{"name":"x","driver":"mssql","queries":[{"id":"a","title":"a","sql":"  "}]}`,
	}
	for k, b := range bad {
		if _, err := ParsePack([]byte(b)); err == nil || !strings.Contains(err.Error(), "查詢包") {
			t.Errorf("%s: expected error, got %v", k, err)
		}
	}
}

func TestPackService(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "quill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewPackService(st)
	path := filepath.Join(dir, "vam.json")
	os.WriteFile(path, []byte(bom+samplePack), 0o644) // 記事本存的 UTF-8 檔有 BOM
	if _, err := s.Import(ctx, path); err != nil {
		t.Fatal(err)
	}
	// 同名再載入一次是取代，不會重複
	if _, err := s.Import(ctx, path); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
	body, err := s.Export(ctx, "VAM 常用查詢")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, "VAM 常用查詢"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx); len(list) != 0 {
		t.Fatal("not removed")
	}
	if _, err := s.ImportJSON(ctx, body); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx); len(list) != 1 {
		t.Fatal("not restored")
	}
}
