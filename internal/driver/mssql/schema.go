package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"quill/internal/driver"
)

// systemDBMaxID：database_id 1–4 是 master、tempdb、model、msdb。
const systemDBMaxID = 4

func folder(parent driver.ObjectRef, f driver.FolderKind) driver.Object {
	ref := parent
	if parent.Kind == driver.KindTable || parent.Kind == driver.KindView {
		ref.Table, ref.Name = parent.Name, ""
	}
	ref.Kind = driver.KindFolder
	ref.Folder = f
	return driver.Object{Ref: ref, HasChildren: true}
}

// fullName 組出 [db].[schema].[name]，作為 OBJECT_ID() 的參數值（以參數傳遞，不拼進 SQL）。
func fullName(r driver.ObjectRef, name string) string {
	schema := r.Schema
	if schema == "" {
		schema = "dbo"
	}
	return QuoteIdent(r.Database) + "." + QuoteIdent(schema) + "." + QuoteIdent(name)
}

// cat 回傳指定資料庫的目錄檢視前綴，例如 [Sales].sys.。資料庫名稱只能以識別碼引用。
func cat(db string) string { return QuoteIdent(db) + ".sys." }

// ListObjects 列出物件總管節點的子節點，結構與 SSMS 相同：
// 資料庫（含系統資料庫資料夾）› 資料表／檢視／可程式性（預存程序、函數）› 資料行／索引鍵／條件約束／觸發程序／索引。
func (s *Session) ListObjects(ctx context.Context, parent driver.ObjectRef) ([]driver.Object, error) {
	switch parent.Kind {
	case "", driver.KindServer:
		return []driver.Object{folder(driver.ObjectRef{}, driver.FolderDatabases), folder(driver.ObjectRef{}, driver.FolderSecurity)}, nil
	case driver.KindDatabase:
		return []driver.Object{
			folder(parent, driver.FolderTables),
			folder(parent, driver.FolderViews),
			folder(parent, driver.FolderProgrammability),
			folder(parent, driver.FolderSecurity),
		}, nil
	case driver.KindTable:
		return []driver.Object{
			folder(parent, driver.FolderColumns),
			folder(parent, driver.FolderKeys),
			folder(parent, driver.FolderConstraints),
			folder(parent, driver.FolderTriggers),
			folder(parent, driver.FolderIndexes),
		}, nil
	case driver.KindView:
		return []driver.Object{
			folder(parent, driver.FolderColumns),
			folder(parent, driver.FolderTriggers),
			folder(parent, driver.FolderIndexes),
		}, nil
	case driver.KindFolder:
		objs, err := s.listFolder(ctx, parent)
		if err != nil {
			return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		return objs, nil
	}
	return nil, nil
}

func (s *Session) listFolder(ctx context.Context, p driver.ObjectRef) ([]driver.Object, error) {
	switch p.Folder {
	case driver.FolderDatabases, driver.FolderSystemDatabases:
		system := p.Folder == driver.FolderSystemDatabases
		rows, err := s.db.QueryContext(ctx,
			`SELECT name FROM sys.databases WHERE HAS_DBACCESS(name) = 1 AND state = 0 AND
			 ((@p1 = 1 AND database_id <= @p2) OR (@p1 = 0 AND database_id > @p2)) ORDER BY name`,
			boolInt(system), systemDBMaxID)
		if err != nil {
			return nil, err
		}
		names, err := scanStrings(rows)
		if err != nil {
			return nil, err
		}
		var out []driver.Object
		if !system {
			out = append(out, folder(driver.ObjectRef{}, driver.FolderSystemDatabases))
		}
		for _, n := range names {
			out = append(out, driver.Object{Ref: driver.ObjectRef{Kind: driver.KindDatabase, Database: n}, Label: n, HasChildren: true})
		}
		return out, nil

	case driver.FolderTables:
		return s.schemaObjects(ctx, p.Database, "tables", "", driver.KindTable, true)
	case driver.FolderViews:
		return s.schemaObjects(ctx, p.Database, "views", "", driver.KindView, true)
	case driver.FolderProgrammability:
		return []driver.Object{folder(p, driver.FolderProcedures), folder(p, driver.FolderFunctions)}, nil
	case driver.FolderProcedures:
		return s.schemaObjects(ctx, p.Database, "procedures", "", driver.KindProcedure, false)
	case driver.FolderFunctions:
		return s.schemaObjects(ctx, p.Database, "objects", ` AND o.type IN ('FN','IF','TF','FS','FT')`, driver.KindFunction, false)

	case driver.FolderColumns:
		info, err := s.describe(ctx, driver.ObjectRef{Database: p.Database, Schema: p.Schema, Name: p.Table})
		if err != nil {
			return nil, err
		}
		pk := map[string]bool{}
		for _, c := range info.PrimaryKey {
			pk[c] = true
		}
		fk := map[string]bool{}
		for _, f := range info.ForeignKeys {
			for _, c := range f.Columns {
				fk[c] = true
			}
		}
		out := make([]driver.Object, len(info.Columns))
		for i, c := range info.Columns {
			out[i] = driver.Object{
				Ref:    driver.ObjectRef{Kind: driver.KindColumn, Database: p.Database, Schema: p.Schema, Table: p.Table, Name: c.Name},
				Label:  c.Name,
				Column: &driver.ColumnBrief{Type: c.Type, Nullable: c.Nullable, PK: pk[c.Name], FK: fk[c.Name], Description: c.Description},
			}
		}
		return out, nil

	case driver.FolderKeys:
		return s.childNames(ctx, p, driver.KindKey,
			`SELECT name FROM `+cat(p.Database)+`key_constraints WHERE parent_object_id = OBJECT_ID(@p1)
			 UNION ALL SELECT name FROM `+cat(p.Database)+`foreign_keys WHERE parent_object_id = OBJECT_ID(@p1) ORDER BY name`)
	case driver.FolderConstraints:
		return s.childNames(ctx, p, driver.KindConstraint,
			`SELECT name FROM `+cat(p.Database)+`check_constraints WHERE parent_object_id = OBJECT_ID(@p1)
			 UNION ALL SELECT name FROM `+cat(p.Database)+`default_constraints WHERE parent_object_id = OBJECT_ID(@p1) ORDER BY name`)
	case driver.FolderTriggers:
		return s.childNames(ctx, p, driver.KindTrigger,
			`SELECT name FROM `+cat(p.Database)+`triggers WHERE parent_id = OBJECT_ID(@p1) ORDER BY name`)
	case driver.FolderIndexes:
		idx, err := s.indexes(ctx, driver.ObjectRef{Database: p.Database, Schema: p.Schema, Name: p.Table})
		if err != nil {
			return nil, err
		}
		out := make([]driver.Object, len(idx))
		for i, ix := range idx {
			out[i] = driver.Object{
				Ref:    driver.ObjectRef{Kind: driver.KindIndex, Database: p.Database, Schema: p.Schema, Table: p.Table, Name: ix.Name},
				Label:  ix.Name,
				Unique: ix.Unique,
			}
		}
		return out, nil

	case driver.FolderSecurity:
		if p.Database == "" {
			return []driver.Object{folder(p, driver.FolderLogins), folder(p, driver.FolderServerRoles)}, nil
		}
		return []driver.Object{folder(p, driver.FolderUsers), folder(p, driver.FolderRoles)}, nil
	case driver.FolderRoles:
		return []driver.Object{folder(p, driver.FolderDatabaseRoles)}, nil
	case driver.FolderLogins:
		return s.principals(ctx, `SELECT name, is_disabled FROM sys.server_principals
			WHERE type IN ('S', 'U', 'G', 'C', 'K') AND name NOT LIKE N'##%' ORDER BY name`, driver.KindLogin, "")
	case driver.FolderServerRoles:
		return s.principals(ctx, `SELECT name, CAST(0 AS bit) FROM sys.server_principals WHERE type = 'R' ORDER BY name`, driver.KindServerRole, "")
	case driver.FolderUsers:
		// 同 SSMS：guest 沒有 CONNECT 權限時標示為停用
		return s.principals(ctx, `SELECT p.name, CAST(CASE WHEN p.name = N'guest' AND NOT EXISTS (
				SELECT 1 FROM `+cat(p.Database)+`database_permissions dp WHERE dp.grantee_principal_id = p.principal_id
				AND dp.type = 'CO' AND dp.state IN ('G', 'W')) THEN 1 ELSE 0 END AS bit)
			FROM `+cat(p.Database)+`database_principals p WHERE p.type NOT IN ('R', 'A') AND p.principal_id > 0 ORDER BY p.name`, driver.KindUser, p.Database)
	case driver.FolderDatabaseRoles:
		return s.principals(ctx, `SELECT name, CAST(0 AS bit) FROM `+cat(p.Database)+`database_principals WHERE type = 'R' ORDER BY name`, driver.KindRole, p.Database)
	}
	return nil, nil
}

// principals 列出登入／使用者／角色節點（查詢回傳名稱與是否停用）。
func (s *Session) principals(ctx context.Context, query string, kind driver.ObjectKind, database string) ([]driver.Object, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []driver.Object{}
	for rows.Next() {
		var o driver.Object
		if err := rows.Scan(&o.Label, &o.Disabled); err != nil {
			return nil, err
		}
		o.Ref = driver.ObjectRef{Kind: kind, Database: database, Name: o.Label}
		out = append(out, o)
	}
	return out, rows.Err()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func scanStrings(rows *sql.Rows) ([]string, error) {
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

// schemaObjects 列出「結構描述.名稱」形式的物件。view 是 sys 目錄檢視名稱，extra 是額外條件（皆為程式內常數，不含使用者輸入）。
func (s *Session) schemaObjects(ctx context.Context, db, view, extra string, kind driver.ObjectKind, children bool) ([]driver.Object, error) {
	c := cat(db)
	rows, err := s.db.QueryContext(ctx, `SELECT sc.name, o.name FROM `+c+view+` o JOIN `+c+`schemas sc ON sc.schema_id = o.schema_id
		WHERE o.is_ms_shipped = 0`+extra+` ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []driver.Object
	for rows.Next() {
		var schema sql.NullString
		var name string
		if err := rows.Scan(&schema, &name); err != nil {
			return nil, err
		}
		out = append(out, driver.Object{
			Ref:         driver.ObjectRef{Kind: kind, Database: db, Schema: schema.String, Name: name},
			Label:       schema.String + "." + name,
			HasChildren: children,
		})
	}
	return out, rows.Err()
}

func (s *Session) childNames(ctx context.Context, p driver.ObjectRef, kind driver.ObjectKind, q string) ([]driver.Object, error) {
	rows, err := s.db.QueryContext(ctx, q, fullName(p, p.Table))
	if err != nil {
		return nil, err
	}
	names, err := scanStrings(rows)
	if err != nil {
		return nil, err
	}
	out := make([]driver.Object, len(names))
	for i, n := range names {
		out[i] = driver.Object{Ref: driver.ObjectRef{Kind: kind, Database: p.Database, Schema: p.Schema, Table: p.Table, Name: n}, Label: n}
	}
	return out, nil
}

// Describe 讀取資料表或檢視的結構（欄位含 MS_Description）。
func (s *Session) Describe(ctx context.Context, obj driver.ObjectRef) (*driver.TableInfo, error) {
	info, err := s.describe(ctx, obj)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return info, nil
}

func (s *Session) describe(ctx context.Context, obj driver.ObjectRef) (*driver.TableInfo, error) {
	if obj.Database == "" {
		db, err := s.CurrentDatabase(ctx)
		if err != nil {
			return nil, err
		}
		obj.Database = db
	}
	if obj.Schema == "" {
		obj.Schema = "dbo"
	}
	full := fullName(obj, obj.Name)
	c := cat(obj.Database)
	info := &driver.TableInfo{Ref: obj}
	if info.Ref.Kind == "" {
		info.Ref.Kind = driver.KindTable
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT c.name, ty.name, c.max_length, c.precision, c.scale, c.is_nullable, c.is_identity, c.is_computed,
       ISNULL(dc.definition, N''), CAST(ISNULL(ep.value, N'') AS nvarchar(4000))
FROM `+c+`columns c
JOIN `+c+`types ty ON ty.user_type_id = c.user_type_id
LEFT JOIN `+c+`default_constraints dc ON dc.object_id = c.default_object_id
LEFT JOIN `+c+`extended_properties ep ON ep.class = 1 AND ep.major_id = c.object_id AND ep.minor_id = c.column_id AND ep.name = N'MS_Description'
WHERE c.object_id = OBJECT_ID(@p1)
ORDER BY c.column_id`, full)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var (
			ci                 driver.ColumnInfo
			typ                string
			maxLen             int
			prec, scale        int
			nullable, identity bool
			computed           bool
			dflt, description  string
		)
		if err := rows.Scan(&ci.Name, &typ, &maxLen, &prec, &scale, &nullable, &identity, &computed, &dflt, &description); err != nil {
			rows.Close()
			return nil, err
		}
		ci.Type = TypeString(typ, maxLen, prec, scale)
		ci.Nullable, ci.Identity, ci.Computed, ci.Default, ci.Description = nullable, identity, computed, dflt, description
		info.Columns = append(info.Columns, ci)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(info.Columns) == 0 {
		return nil, driver.NewError(driver.CodeQuery, "找不到資料表或檢視："+obj.Schema+"."+obj.Name, "請重新整理物件總管。", nil)
	}

	if info.Indexes, err = s.indexes(ctx, obj); err != nil {
		return nil, err
	}
	for _, ix := range info.Indexes {
		if ix.Primary {
			info.PrimaryKey = ix.Columns
		} else if ix.Unique {
			info.UniqueKeys = append(info.UniqueKeys, ix.Columns)
		}
	}
	if info.ForeignKeys, err = s.foreignKeys(ctx, obj); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT name FROM `+c+`triggers WHERE parent_id = OBJECT_ID(@p1) ORDER BY name`, full)
	if err != nil {
		return nil, err
	}
	if info.Triggers, err = scanStrings(rows); err != nil {
		return nil, err
	}
	return info, nil
}

func (s *Session) indexes(ctx context.Context, t driver.ObjectRef) ([]driver.IndexInfo, error) {
	c := cat(t.Database)
	rows, err := s.db.QueryContext(ctx, `
SELECT i.name, i.is_unique, i.is_primary_key, col.name
FROM `+c+`indexes i
JOIN `+c+`index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id AND ic.is_included_column = 0
JOIN `+c+`columns col ON col.object_id = ic.object_id AND col.column_id = ic.column_id
WHERE i.object_id = OBJECT_ID(@p1) AND i.type > 0 AND i.is_hypothetical = 0
ORDER BY i.name, ic.key_ordinal`, fullName(t, t.Name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []driver.IndexInfo
	for rows.Next() {
		var name, col string
		var unique, primary bool
		if err := rows.Scan(&name, &unique, &primary, &col); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != name {
			out = append(out, driver.IndexInfo{Name: name, Unique: unique, Primary: primary})
		}
		ix := &out[len(out)-1]
		ix.Columns = append(ix.Columns, col)
	}
	return out, rows.Err()
}

func (s *Session) foreignKeys(ctx context.Context, t driver.ObjectRef) ([]driver.ForeignKey, error) {
	c := cat(t.Database)
	rows, err := s.db.QueryContext(ctx, `
SELECT fk.name, pc.name, rs.name, rt.name, rc.name
FROM `+c+`foreign_keys fk
JOIN `+c+`foreign_key_columns fkc ON fkc.constraint_object_id = fk.object_id
JOIN `+c+`columns pc ON pc.object_id = fkc.parent_object_id AND pc.column_id = fkc.parent_column_id
JOIN `+c+`objects rt ON rt.object_id = fkc.referenced_object_id
JOIN `+c+`schemas rs ON rs.schema_id = rt.schema_id
JOIN `+c+`columns rc ON rc.object_id = fkc.referenced_object_id AND rc.column_id = fkc.referenced_column_id
WHERE fk.parent_object_id = OBJECT_ID(@p1)
ORDER BY fk.name, fkc.constraint_column_id`, fullName(t, t.Name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []driver.ForeignKey
	for rows.Next() {
		var name, col, refSchema, refTable, refCol string
		if err := rows.Scan(&name, &col, &refSchema, &refTable, &refCol); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != name {
			out = append(out, driver.ForeignKey{
				Name:     name,
				RefTable: driver.ObjectRef{Kind: driver.KindTable, Database: t.Database, Schema: refSchema, Name: refTable},
			})
		}
		fk := &out[len(out)-1]
		fk.Columns = append(fk.Columns, col)
		fk.RefColumns = append(fk.RefColumns, refCol)
	}
	return out, rows.Err()
}

// TypeString 依 sys.columns 的資訊組出 SSMS 顯示的型別，例如 nvarchar(50)、decimal(18,2)、varchar(max)。
func TypeString(name string, maxLen, prec, scale int) string {
	switch strings.ToLower(name) {
	case "varchar", "char", "varbinary", "binary":
		if maxLen == -1 {
			return name + "(max)"
		}
		return fmt.Sprintf("%s(%d)", name, maxLen)
	case "nvarchar", "nchar":
		if maxLen == -1 {
			return name + "(max)"
		}
		return fmt.Sprintf("%s(%d)", name, maxLen/2)
	case "decimal", "numeric":
		return fmt.Sprintf("%s(%d,%d)", name, prec, scale)
	case "datetime2", "time", "datetimeoffset":
		return fmt.Sprintf("%s(%d)", name, scale)
	}
	return name
}

// Catalog 一次讀出資料庫內使用者物件與資料行（IntelliSense）。資料庫名稱以識別碼引用，其餘無外部輸入。
func (s *Session) Catalog(ctx context.Context, database string) ([]driver.CatalogObject, error) {
	c := cat(database)
	q := `SELECT sc.name, o.name, RTRIM(o.type), ISNULL(col.name, ''), ISNULL(t.name, ''), ISNULL(CAST(ep.value AS nvarchar(4000)), N'')
	FROM ` + c + `objects o
	JOIN ` + c + `schemas sc ON sc.schema_id = o.schema_id
	LEFT JOIN ` + c + `columns col ON col.object_id = o.object_id AND o.type IN ('U', 'V', 'IF', 'TF')
	LEFT JOIN ` + c + `types t ON t.user_type_id = col.user_type_id
	LEFT JOIN ` + c + `extended_properties ep ON ep.class = 1 AND ep.major_id = col.object_id AND ep.minor_id = col.column_id AND ep.name = N'MS_Description'
	WHERE o.type IN ('U', 'V', 'P', 'FN', 'IF', 'TF') AND o.is_ms_shipped = 0
	ORDER BY sc.name, o.name, col.column_id`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer rows.Close()
	var out []driver.CatalogObject
	for rows.Next() {
		var schema, name, typ, col, colType, desc string
		if err := rows.Scan(&schema, &name, &typ, &col, &colType, &desc); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].Schema != schema || out[n-1].Name != name {
			kind := driver.KindFunction
			switch typ {
			case "U":
				kind = driver.KindTable
			case "V":
				kind = driver.KindView
			case "P":
				kind = driver.KindProcedure
			}
			out = append(out, driver.CatalogObject{Schema: schema, Name: name, Kind: kind})
		}
		if col != "" {
			last := &out[len(out)-1]
			last.Columns = append(last.Columns, driver.CatalogColumn{Name: col, Type: colType, Text: isText(colType), Description: desc})
		}
	}
	return out, rows.Err()
}

// Details 同 ListObjects，另附建立日期與資料表的資料列數（取自 sys.partitions，與 SSMS 相同，不掃描資料表）。
func (s *Session) Details(ctx context.Context, parent driver.ObjectRef) ([]driver.Object, error) {
	objs, err := s.ListObjects(ctx, parent)
	if err != nil || parent.Kind != driver.KindFolder {
		return objs, err
	}
	type stat struct {
		created time.Time
		rows    sql.NullInt64
	}
	stats := map[string]stat{}
	var rows *sql.Rows
	switch parent.Folder {
	case driver.FolderDatabases, driver.FolderSystemDatabases:
		rows, err = s.db.QueryContext(ctx, `SELECT N'', name, create_date, CAST(NULL AS bigint) FROM sys.databases`)
	case driver.FolderTables, driver.FolderViews, driver.FolderProcedures, driver.FolderFunctions:
		c := cat(parent.Database)
		rows, err = s.db.QueryContext(ctx, `SELECT sc.name, o.name, o.create_date,
			CASE WHEN o.type = 'U' THEN (SELECT SUM(p.rows) FROM `+c+`partitions p WHERE p.object_id = o.object_id AND p.index_id IN (0, 1)) END
			FROM `+c+`objects o JOIN `+c+`schemas sc ON sc.schema_id = o.schema_id WHERE o.is_ms_shipped = 0`)
	default:
		return objs, nil
	}
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer rows.Close()
	for rows.Next() {
		var schema, name string
		var st stat
		if err := rows.Scan(&schema, &name, &st.created, &st.rows); err != nil {
			return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		stats[schema+"\x00"+name] = st
	}
	if err := rows.Err(); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	for i := range objs {
		r := objs[i].Ref
		key := r.Schema + "\x00" + r.Name
		if r.Kind == driver.KindDatabase {
			key = "\x00" + r.Database
		}
		st, ok := stats[key]
		if !ok {
			continue
		}
		objs[i].Created = st.created.Format(time.RFC3339)
		if st.rows.Valid {
			n := st.rows.Int64
			objs[i].Rows = &n
		}
	}
	return objs, nil
}
