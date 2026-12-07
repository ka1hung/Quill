package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/traditionalchinese"

	"quill/internal/driver"
	"quill/internal/sheetio"
)

func TestMaintenance(t *testing.T) {
	ctx := context.Background()
	rec := newRecorder()
	q := NewQueryService(rec)
	e := NewExplorerService(rec, q)
	m := NewMaintenanceService(rec, e)
	defer q.ServiceShutdown()
	defer e.ServiceShutdown()

	dir := t.TempDir()
	path := filepath.Join(dir, "m.db")
	os.WriteFile(path, nil, 0o644)
	if _, err := q.OpenFile(ctx, "w1", path, false); err != nil {
		t.Fatal(err)
	}
	id := e.Servers()[0].ID
	runSQL(t, q, rec, `CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT, price NUMERIC)`, 1)

	// Big5 CSV（Excel 繁中預設存法），第一列為欄位名稱
	big5, _ := traditionalchinese.Big5.NewEncoder().String("品名,單價,備註\r\n蘋果,12.5,\r\n\r\n香蕉,8,\"有,逗號\"\r\n")
	csvPath := filepath.Join(dir, "in.csv")
	os.WriteFile(csvPath, []byte(big5), 0o644)
	src := ImportSource{Path: csvPath, HasHeader: true}
	p, err := m.PreviewImport(ctx, src)
	if err != nil || p.Encoding != "Big5" || strings.Join(p.Columns, ",") != "品名,單價,備註" || p.Total != 2 || p.Rows[1][2] != "有,逗號" {
		t.Fatalf("preview = %+v %v", p, err)
	}

	table := driver.ObjectRef{Kind: driver.KindTable, Database: "main", Name: "item"}
	req := ImportRequest{Source: src, Table: table, Mapping: []ImportMapping{{Source: 0, Target: "name"}, {Source: 1, Target: "price"}}}
	n, err := m.ImportData(ctx, id, "j1", req)
	if err != nil || n != 2 {
		t.Fatalf("import = %d %v", n, err)
	}
	// 新資料表：空白儲存格寫入 NULL
	req2 := ImportRequest{Source: src, Table: driver.ObjectRef{Kind: driver.KindTable, Database: "main", Name: "匯入"}, Create: true,
		Mapping: []ImportMapping{{Source: 0, Target: "品名"}, {Source: 2, Target: "備註"}}}
	if s, err := m.ImportScript(ctx, id, req2); err != nil || !strings.Contains(s, `CREATE TABLE "main"."匯入"`) || !strings.Contains(s, "@p2") {
		t.Errorf("import script = %q %v", s, err)
	}
	if n, err := m.ImportData(ctx, id, "j2", req2); err != nil || n != 2 {
		t.Fatalf("import create = %d %v", n, err)
	}
	sess, _ := e.sessionFor(ctx, id)
	nulls := &collectSink{}
	sess.Execute(ctx, driver.Statement{Text: `SELECT COUNT(*) FROM "匯入" WHERE "備註" IS NULL`}, nulls)
	if len(nulls.rows) != 1 || toInt64(nulls.rows[0][0]) != 1 {
		t.Errorf("null cells = %v", nulls.rows)
	}
	if _, err := m.ImportData(ctx, id, "j3", ImportRequest{Source: src, Table: table, Mapping: []ImportMapping{{Source: 0, Target: "name"}, {Source: 1, Target: "NAME"}}}); err == nil {
		t.Error("duplicate target accepted")
	}

	// 匯出 CSV 與 xlsx
	exp := ExportRequest{Tables: []driver.ObjectRef{table, req2.Table}, Format: "csv", Folder: dir}
	files, err := m.ExportData(ctx, id, "j4", exp)
	if err != nil || len(files) != 2 {
		t.Fatalf("export csv = %v %v", files, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "item.csv"))
	if !strings.Contains(string(b), "蘋果") {
		t.Errorf("csv = %q", b)
	}
	exp = ExportRequest{Tables: []driver.ObjectRef{table, req2.Table}, Format: "xlsx", Path: filepath.Join(dir, "out.xlsx")}
	if _, err := m.ExportData(ctx, id, "j5", exp); err != nil {
		t.Fatal(err)
	}
	wb, err := sheetio.Open(exp.Path)
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(wb.Sheets(), ","); s != "item,匯入" {
		t.Errorf("sheets = %s", s)
	}
	var rows [][]string
	wb.ReadSheet("item", func(r []string) bool { rows = append(rows, r); return true })
	wb.Close()
	if len(rows) != 3 || strings.Join(rows[0], ",") != "id,name,price" || rows[1][1] != "蘋果" || rows[1][2] != "12.5" {
		t.Errorf("xlsx rows = %v", rows)
	}
	// xlsx 也能匯入
	p, err = m.PreviewImport(ctx, ImportSource{Path: exp.Path, Sheet: "匯入", HasHeader: true})
	if err != nil || len(p.Sheets) != 2 || p.Total != 2 || p.Columns[0] != "品名" {
		t.Errorf("xlsx preview = %+v %v", p, err)
	}

	if objs, err := m.Objects(ctx, id, "main"); err != nil || len(objs) != 2 {
		t.Errorf("objects = %v %v", objs, err)
	}
	// 產生指令碼：資料表排在檢視前
	runSQL(t, q, rec, `CREATE VIEW v_item AS SELECT name FROM item`, 1)
	s, err := m.GenerateScripts(ctx, id, "j6", GenerateScriptsRequest{Objects: []driver.ObjectRef{
		{Kind: driver.KindView, Database: "main", Name: "v_item"}, table}})
	if err != nil || strings.Index(s, "CREATE TABLE") < 0 || strings.Index(s, "CREATE TABLE") > strings.Index(s, "CREATE VIEW") {
		t.Errorf("scripts = %q %v", s, err)
	}

	// 外鍵相依：被參考的資料表先建立；DROP 依相反順序全部在前
	runSQL(t, q, rec, `CREATE TABLE a_child (id INTEGER PRIMARY KEY, p INTEGER REFERENCES z_parent(id));
CREATE TABLE z_parent (id INTEGER PRIMARY KEY)`, 1)
	s, err = m.GenerateScripts(ctx, id, "j6b", GenerateScriptsRequest{DropFirst: true, Objects: []driver.ObjectRef{
		{Kind: driver.KindTable, Database: "main", Name: "a_child"}, {Kind: driver.KindTable, Database: "main", Name: "z_parent"}}})
	cp, cc := strings.Index(s, "CREATE TABLE z_parent"), strings.Index(s, "CREATE TABLE a_child")
	dp, dc := strings.Index(s, `DROP TABLE "z_parent"`), strings.Index(s, `DROP TABLE "a_child"`)
	if err != nil || cp < 0 || cc < cp || dc < 0 || dp < dc || dp > cp {
		t.Errorf("dependency order = %q %v", s, err)
	}

	// 備份與還原
	bak := filepath.Join(dir, "m.bak")
	if err := m.Backup(ctx, id, "j7", driver.BackupOptions{Database: "main", Path: bak}); err != nil {
		t.Fatal(err)
	}
	runSQL(t, q, rec, `DELETE FROM item`, 1)
	h, err := m.ReadBackup(ctx, id, bak, "main", 0)
	if err != nil || !h.Exists {
		t.Fatalf("header = %+v %v", h, err)
	}
	note, err := m.Restore(ctx, id, "j8", driver.RestoreOptions{Database: "main", Path: bak, Replace: true})
	if err != nil || note == "" {
		t.Fatalf("restore = %q %v", note, err)
	}
	cnt := &collectSink{}
	sess.Execute(ctx, driver.Statement{Text: "SELECT COUNT(*) FROM item"}, cnt)
	if len(cnt.rows) != 1 || toInt64(cnt.rows[0][0]) != 2 {
		t.Errorf("after restore rows = %v", cnt.rows)
	}
	progress := 0
	rec.mu.Lock()
	for _, ev := range rec.events {
		if _, ok := ev.(MaintenanceProgress); ok {
			progress++
		}
	}
	rec.mu.Unlock()
	if progress == 0 {
		t.Error("no progress events")
	}
}
