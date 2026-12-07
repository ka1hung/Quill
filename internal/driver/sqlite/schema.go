package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"quill/internal/driver"
)

// quoteIdent 以雙引號括住識別碼（"" 跳脫）。識別碼無法參數化；
// 本套件只用於資料庫（schema）名稱，其值來自 PRAGMA database_list。
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func folder(parent driver.ObjectRef, f driver.FolderKind) driver.Object {
	ref := parent
	if parent.Kind == driver.KindTable || parent.Kind == driver.KindView {
		ref.Table, ref.Name = parent.Name, ""
	}
	ref.Kind = driver.KindFolder
	ref.Folder = f
	return driver.Object{Ref: ref, HasChildren: true}
}

// ListObjects 列出物件總管節點的子節點，樹狀結構與 MSSQL 相同：
// 資料庫 › 資料表／檢視 › 資料行／索引鍵／觸發程序／索引。
func (s *Session) ListObjects(ctx context.Context, parent driver.ObjectRef) ([]driver.Object, error) {
	switch parent.Kind {
	case "", driver.KindServer:
		return []driver.Object{folder(driver.ObjectRef{}, driver.FolderDatabases)}, nil
	case driver.KindDatabase:
		return []driver.Object{folder(parent, driver.FolderTables), folder(parent, driver.FolderViews)}, nil
	case driver.KindTable:
		return []driver.Object{
			folder(parent, driver.FolderColumns),
			folder(parent, driver.FolderKeys),
			folder(parent, driver.FolderTriggers),
			folder(parent, driver.FolderIndexes),
		}, nil
	case driver.KindView:
		return []driver.Object{folder(parent, driver.FolderColumns), folder(parent, driver.FolderTriggers)}, nil
	case driver.KindFolder:
		objs, err := s.listFolder(ctx, parent)
		if err != nil {
			return nil, wrapErr(err)
		}
		return objs, nil
	}
	return nil, nil
}

func (s *Session) listFolder(ctx context.Context, p driver.ObjectRef) ([]driver.Object, error) {
	table := driver.ObjectRef{Database: p.Database, Name: p.Table}
	switch p.Folder {
	case driver.FolderDatabases:
		names, err := s.databases(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]driver.Object, len(names))
		for i, n := range names {
			out[i] = driver.Object{Ref: driver.ObjectRef{Kind: driver.KindDatabase, Database: n}, Label: n, HasChildren: true}
		}
		return out, nil

	case driver.FolderTables, driver.FolderViews:
		typ, kind := "table", driver.KindTable
		if p.Folder == driver.FolderViews {
			typ, kind = "view", driver.KindView
		}
		names, err := s.strings(ctx,
			`SELECT name FROM pragma_table_list WHERE schema = ? AND type = ? AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`,
			p.Database, typ)
		if err != nil {
			return nil, err
		}
		out := make([]driver.Object, len(names))
		for i, n := range names {
			out[i] = driver.Object{Ref: driver.ObjectRef{Kind: kind, Database: p.Database, Name: n}, Label: n, HasChildren: true}
		}
		return out, nil

	case driver.FolderColumns:
		info, err := s.describe(ctx, table)
		if err != nil {
			return nil, err
		}
		fkCols := map[string]bool{}
		for _, fk := range info.ForeignKeys {
			for _, c := range fk.Columns {
				fkCols[c] = true
			}
		}
		pk := map[string]bool{}
		for _, c := range info.PrimaryKey {
			pk[c] = true
		}
		out := make([]driver.Object, len(info.Columns))
		for i, c := range info.Columns {
			out[i] = driver.Object{
				Ref:    driver.ObjectRef{Kind: driver.KindColumn, Database: p.Database, Table: p.Table, Name: c.Name},
				Label:  c.Name,
				Column: &driver.ColumnBrief{Type: c.Type, Nullable: c.Nullable, PK: pk[c.Name], FK: fkCols[c.Name]},
			}
		}
		return out, nil

	case driver.FolderKeys:
		info, err := s.describe(ctx, table)
		if err != nil {
			return nil, err
		}
		var out []driver.Object
		if len(info.PrimaryKey) > 0 {
			out = append(out, driver.Object{
				Ref:   driver.ObjectRef{Kind: driver.KindKey, Database: p.Database, Table: p.Table, Name: "PK_" + p.Table},
				Label: "PK_" + p.Table,
			})
		}
		for _, fk := range info.ForeignKeys {
			out = append(out, driver.Object{
				Ref:   driver.ObjectRef{Kind: driver.KindKey, Database: p.Database, Table: p.Table, Name: fk.Name},
				Label: fk.Name,
			})
		}
		return out, nil

	case driver.FolderTriggers:
		names, err := s.strings(ctx,
			`SELECT name FROM `+quoteIdent(p.Database)+`.sqlite_schema WHERE type = 'trigger' AND tbl_name = ? ORDER BY name`,
			p.Table)
		if err != nil {
			return nil, err
		}
		out := make([]driver.Object, len(names))
		for i, n := range names {
			out[i] = driver.Object{Ref: driver.ObjectRef{Kind: driver.KindTrigger, Database: p.Database, Table: p.Table, Name: n}, Label: n}
		}
		return out, nil

	case driver.FolderIndexes:
		idx, err := s.indexes(ctx, table)
		if err != nil {
			return nil, err
		}
		out := make([]driver.Object, len(idx))
		for i, ix := range idx {
			out[i] = driver.Object{
				Ref:    driver.ObjectRef{Kind: driver.KindIndex, Database: p.Database, Table: p.Table, Name: ix.Name},
				Label:  ix.Name,
				Unique: ix.Unique,
			}
		}
		return out, nil
	}
	return nil, nil
}

// databases 回傳 main 與附加的資料庫（不含 temp）。
func (s *Session) databases(ctx context.Context) ([]string, error) {
	return s.strings(ctx, `SELECT name FROM pragma_database_list WHERE name <> 'temp' ORDER BY seq`)
}

func (s *Session) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Describe 讀取資料表或檢視的結構。
func (s *Session) Describe(ctx context.Context, obj driver.ObjectRef) (*driver.TableInfo, error) {
	info, err := s.describe(ctx, obj)
	if err != nil {
		return nil, wrapErr(err)
	}
	return info, nil
}

func (s *Session) describe(ctx context.Context, obj driver.ObjectRef) (*driver.TableInfo, error) {
	db := obj.Database
	if db == "" {
		db = "main"
	}
	ref := driver.ObjectRef{Kind: obj.Kind, Database: db, Name: obj.Name}
	if ref.Kind == "" {
		ref.Kind = driver.KindTable
	}
	info := &driver.TableInfo{Ref: ref}

	rows, err := s.db.QueryContext(ctx,
		`SELECT name, type, "notnull", dflt_value, pk, hidden FROM pragma_table_xinfo(?, ?) ORDER BY cid`, obj.Name, db)
	if err != nil {
		return nil, err
	}
	type pkCol struct {
		name string
		pos  int
	}
	var pks []pkCol
	for rows.Next() {
		var (
			name, typ   string
			notnull, pk int
			hidden      int
			dflt        sql.NullString
		)
		if err := rows.Scan(&name, &typ, &notnull, &dflt, &pk, &hidden); err != nil {
			rows.Close()
			return nil, err
		}
		if hidden == 1 { // 虛擬資料表的隱藏欄
			continue
		}
		info.Columns = append(info.Columns, driver.ColumnInfo{
			Name:     name,
			Type:     typ,
			Nullable: notnull == 0 && pk == 0,
			Default:  dflt.String,
			Computed: hidden == 2 || hidden == 3,
		})
		if pk > 0 {
			pks = append(pks, pkCol{name, pk})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(info.Columns) == 0 {
		return nil, driver.NewError(driver.CodeQuery, fmt.Sprintf("找不到資料表或檢視：%s", obj.Name), "請重新整理物件總管。", nil)
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].pos < pks[j].pos })
	for _, p := range pks {
		info.PrimaryKey = append(info.PrimaryKey, p.name)
	}
	// INTEGER PRIMARY KEY 是 rowid 別名，等同自動編號。
	if len(pks) == 1 {
		for i := range info.Columns {
			if info.Columns[i].Name == pks[0].name && strings.EqualFold(info.Columns[i].Type, "INTEGER") {
				info.Columns[i].Identity = true
			}
		}
	}

	if info.Indexes, err = s.indexes(ctx, ref); err != nil {
		return nil, err
	}
	for _, ix := range info.Indexes {
		if ix.Unique && !ix.Primary {
			info.UniqueKeys = append(info.UniqueKeys, ix.Columns)
		}
	}

	if info.ForeignKeys, err = s.foreignKeys(ctx, ref); err != nil {
		return nil, err
	}
	if info.Triggers, err = s.strings(ctx,
		`SELECT name FROM `+quoteIdent(db)+`.sqlite_schema WHERE type = 'trigger' AND tbl_name = ? ORDER BY name`, obj.Name); err != nil {
		return nil, err
	}
	return info, nil
}

func (s *Session) indexes(ctx context.Context, t driver.ObjectRef) ([]driver.IndexInfo, error) {
	db := t.Database
	if db == "" {
		db = "main"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, "unique", origin, partial FROM pragma_index_list(?, ?) ORDER BY name`, t.Name, db)
	if err != nil {
		return nil, err
	}
	var out []driver.IndexInfo
	for rows.Next() {
		var (
			name, origin    string
			unique, partial int
		)
		if err := rows.Scan(&name, &unique, &origin, &partial); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, driver.IndexInfo{Name: name, Unique: unique == 1 && partial == 0, Primary: origin == "pk"})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		cols, err := s.strings(ctx, `SELECT name FROM pragma_index_info(?, ?) ORDER BY seqno`, out[i].Name, db)
		if err != nil {
			return nil, err
		}
		out[i].Columns = cols
	}
	return out, nil
}

func (s *Session) foreignKeys(ctx context.Context, t driver.ObjectRef) ([]driver.ForeignKey, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, "table", "from", "to" FROM pragma_foreign_key_list(?, ?) ORDER BY id, seq`, t.Name, t.Database)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []driver.ForeignKey
	last := -1
	seen := map[string]int{} // SQLite 外鍵沒有名稱；同一參照資料表出現多次時加序號
	for rows.Next() {
		var (
			id        int
			ref, from string
			to        sql.NullString
		)
		if err := rows.Scan(&id, &ref, &from, &to); err != nil {
			return nil, err
		}
		if id != last {
			name := fmt.Sprintf("FK_%s_%s", t.Name, ref)
			if seen[ref]++; seen[ref] > 1 {
				name = fmt.Sprintf("%s_%d", name, seen[ref])
			}
			out = append(out, driver.ForeignKey{
				Name:     name,
				RefTable: driver.ObjectRef{Kind: driver.KindTable, Database: t.Database, Name: ref},
			})
			last = id
		}
		fk := &out[len(out)-1]
		fk.Columns = append(fk.Columns, from)
		fk.RefColumns = append(fk.RefColumns, to.String) // 空字串表示參照對方主鍵
	}
	return out, rows.Err()
}

// Catalog 一次讀出資料表與檢視的資料行（IntelliSense）。
func (s *Session) Catalog(ctx context.Context, database string) ([]driver.CatalogObject, error) {
	if database == "" {
		database = "main"
	}
	q := `SELECT m.name, m.type, ifnull(p.name, ''), ifnull(p.type, '')
	FROM ` + quoteIdent(database) + `.sqlite_master m
	LEFT JOIN pragma_table_info(m.name, ?) p
	WHERE m.type IN ('table', 'view') AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\'
	ORDER BY m.name, p.cid`
	rows, err := s.db.QueryContext(ctx, q, database)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()
	var out []driver.CatalogObject
	for rows.Next() {
		var name, typ, col, colType string
		if err := rows.Scan(&name, &typ, &col, &colType); err != nil {
			return nil, wrapErr(err)
		}
		if n := len(out); n == 0 || out[n-1].Name != name {
			kind := driver.KindTable
			if typ == "view" {
				kind = driver.KindView
			}
			out = append(out, driver.CatalogObject{Name: name, Kind: kind})
		}
		if col != "" {
			last := &out[len(out)-1]
			last.Columns = append(last.Columns, driver.CatalogColumn{Name: col, Type: colType, Text: isText(colType)})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return out, nil
}

// Details 同 ListObjects，另附資料表的資料列數（SQLite 不記錄建立日期）。
// 資料列數以 COUNT(*) 計算，大型資料表較慢，ctx 取消時中止。
func (s *Session) Details(ctx context.Context, parent driver.ObjectRef) ([]driver.Object, error) {
	objs, err := s.ListObjects(ctx, parent)
	if err != nil || parent.Kind != driver.KindFolder || parent.Folder != driver.FolderTables {
		return objs, err
	}
	for i := range objs {
		r := objs[i].Ref
		var n int64
		// 識別碼無法參數化：名稱來自 pragma_table_list，以 quoteIdent 引用
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM `+quoteIdent(r.Database)+`.`+quoteIdent(r.Name)).Scan(&n); err != nil {
			return nil, wrapErr(err)
		}
		objs[i].Rows = &n
	}
	return objs, nil
}
