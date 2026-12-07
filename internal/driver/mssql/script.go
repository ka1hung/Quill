package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"quill/internal/driver"
)

// twoPart 回傳 [schema].[name]。
func twoPart(r driver.ObjectRef) string {
	schema := r.Schema
	if schema == "" {
		schema = "dbo"
	}
	return QuoteIdent(schema) + "." + QuoteIdent(r.Name)
}

// definition 讀取檢視、預存程序、函數、觸發程序的原始定義。
func (s *Session) definition(ctx context.Context, obj driver.ObjectRef) (string, error) {
	var def sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT definition FROM `+cat(obj.Database)+`sql_modules WHERE object_id = OBJECT_ID(@p1)`,
		fullName(obj, obj.Name)).Scan(&def)
	if err == sql.ErrNoRows {
		err = nil
	}
	if err != nil {
		return "", err
	}
	if !def.Valid {
		return "", driver.NewError(driver.CodeQuery, "無法讀取這個物件的定義（可能已加密或沒有權限）。", "", nil)
	}
	return strings.TrimSpace(def.String), nil
}

var createRe = regexp.MustCompile(`(?is)^((?:\s|--[^\n]*\n|/\*.*?\*/)*)CREATE\b`)

// objectTypeWord 是 DROP／ALTER 使用的物件類型。
func objectTypeWord(k driver.ObjectKind) string {
	switch k {
	case driver.KindView:
		return "VIEW"
	case driver.KindProcedure:
		return "PROCEDURE"
	case driver.KindFunction:
		return "FUNCTION"
	case driver.KindTrigger:
		return "TRIGGER"
	case driver.KindIndex:
		return "INDEX"
	}
	return "TABLE"
}

// Script 產生與 SSMS 相同格式的指令碼。
func (s *Session) Script(ctx context.Context, obj driver.ObjectRef, kind driver.ScriptKind) (string, error) {
	switch obj.Kind {
	case driver.KindLogin, driver.KindUser, driver.KindRole:
		return s.securityScript(ctx, obj, kind)
	}
	if obj.Database == "" {
		db, err := s.CurrentDatabase(ctx)
		if err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		obj.Database = db
	}
	if obj.Kind == driver.KindDatabase {
		return s.databaseScript(ctx, obj.Database, kind)
	}
	use := "USE " + QuoteIdent(obj.Database) + "\nGO\n\n"
	if kind == driver.ScriptDropCreate {
		drop, err := s.Script(ctx, obj, driver.ScriptDrop)
		if err != nil {
			return "", err
		}
		create, err := s.Script(ctx, obj, driver.ScriptCreate)
		if err != nil {
			return "", err
		}
		return drop + "\n" + strings.TrimPrefix(create, use), nil
	}
	name := twoPart(obj)
	if obj.Kind == driver.KindTrigger || obj.Kind == driver.KindIndex {
		name = twoPart(driver.ObjectRef{Schema: obj.Schema, Name: obj.Name})
	}

	switch kind {
	case driver.ScriptDrop:
		if obj.Kind == driver.KindIndex {
			return use + "DROP INDEX " + QuoteIdent(obj.Name) + " ON " + twoPart(driver.ObjectRef{Schema: obj.Schema, Name: obj.Table}) + "\nGO\n", nil
		}
		return use + "DROP " + objectTypeWord(obj.Kind) + " " + name + "\nGO\n", nil

	case driver.ScriptCreate, driver.ScriptAlter, driver.ScriptCreateOrAlter:
		if obj.Kind == driver.KindTable {
			if kind != driver.ScriptCreate {
				return "", driver.NewError(driver.CodeQuery, "資料表沒有 ALTER 指令碼。", "請使用 CREATE 指令碼或直接撰寫 ALTER TABLE。", nil)
			}
			info, err := s.describe(ctx, obj)
			if err != nil {
				return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
			}
			return use + createTable(obj, info) + "GO\n", nil
		}
		def, err := s.definition(ctx, obj)
		if err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		switch kind {
		case driver.ScriptAlter:
			def = createRe.ReplaceAllString(def, "${1}ALTER")
		case driver.ScriptCreateOrAlter:
			def = createRe.ReplaceAllString(def, "${1}CREATE OR ALTER")
		}
		return use + def + "\nGO\n", nil

	case driver.ScriptUpdate, driver.ScriptDelete:
		info, err := s.describe(ctx, obj)
		if err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		three := QuoteIdent(obj.Database) + "." + name
		if kind == driver.ScriptDelete {
			return use + "DELETE FROM " + three + "\n      WHERE <Search Conditions,,>\nGO\n", nil
		}
		var sets []string
		for _, c := range info.Columns {
			if c.Identity || c.Computed || strings.EqualFold(c.Type, "timestamp") || strings.EqualFold(c.Type, "rowversion") {
				continue
			}
			sets = append(sets, QuoteIdent(c.Name)+" = <"+c.Name+", "+c.Type+",>")
		}
		return use + "UPDATE " + three + "\n   SET " + strings.Join(sets, "\n      ,") + "\n WHERE <Search Conditions,,>\nGO\n", nil

	case driver.ScriptExecuteTo:
		params, err := s.Parameters(ctx, obj)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		b.WriteString(use + "DECLARE @RC int\n")
		var args []string
		for _, p := range params {
			b.WriteString("DECLARE " + p.Name + " " + p.Type + "\n")
			a := p.Name
			if p.Output {
				a += " OUTPUT"
			}
			args = append(args, a)
		}
		b.WriteString("\n-- TODO: 在此設定參數值。\n\nEXECUTE @RC = " + name)
		if len(args) > 0 {
			b.WriteString(" \n   " + strings.Join(args, "\n  ,"))
		}
		b.WriteString("\nGO\n")
		return b.String(), nil

	case driver.ScriptSelect, driver.ScriptSelectTop, driver.ScriptEditTop, driver.ScriptInsert:
		info, err := s.describe(ctx, obj)
		if err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		three := QuoteIdent(obj.Database) + "." + name
		var cols []string
		for _, c := range info.Columns {
			if kind == driver.ScriptInsert && (c.Identity || c.Computed || strings.EqualFold(c.Type, "timestamp") || strings.EqualFold(c.Type, "rowversion")) {
				continue
			}
			cols = append(cols, QuoteIdent(c.Name))
		}
		switch kind {
		case driver.ScriptSelectTop:
			return "/****** Script for SelectTopNRows command from SSMS  ******/\nSELECT TOP (1000) " + strings.Join(cols, "\n      ,") + "\n  FROM " + three, nil
		case driver.ScriptEditTop:
			return "SELECT TOP (200) " + strings.Join(cols, ", ") + " FROM " + three, nil
		case driver.ScriptSelect:
			return use + "SELECT " + strings.Join(cols, "\n      ,") + "\n  FROM " + three + "\nGO\n", nil
		}
		var vals []string
		for _, c := range info.Columns {
			if c.Identity || c.Computed || strings.EqualFold(c.Type, "timestamp") || strings.EqualFold(c.Type, "rowversion") {
				continue
			}
			vals = append(vals, "<"+c.Name+", "+c.Type+",>")
		}
		return use + "INSERT INTO " + three + "\n           (" + strings.Join(cols, "\n           ,") + ")\n     VALUES\n           (" +
			strings.Join(vals, "\n           ,") + ")\nGO\n", nil

	case driver.ScriptExecute:
		params, err := s.Parameters(ctx, obj)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		b.WriteString("DECLARE @return_value int\n")
		var outs, assigns []string
		for _, p := range params {
			if p.Output {
				b.WriteString("DECLARE " + p.Name + " " + p.Type + "\n")
				outs = append(outs, p.Name)
				assigns = append(assigns, p.Name+" = "+p.Name+" OUTPUT")
			} else {
				assigns = append(assigns, p.Name+" = "+p.Name)
			}
		}
		b.WriteString("\nEXEC @return_value = " + name)
		if len(assigns) > 0 {
			b.WriteString("\n     " + strings.Join(assigns, ",\n     "))
		}
		b.WriteString("\n\n")
		for _, o := range outs {
			b.WriteString("SELECT " + o + " AS N'" + strings.ReplaceAll(o, "'", "''") + "'\n")
		}
		b.WriteString("SELECT 'Return Value' = @return_value\n")
		return b.String(), nil
	}
	return "", driver.NewError(driver.CodeQuery, "不支援的指令碼種類。", "", nil)
}

// createTable 依資料表結構產生 CREATE TABLE（欄位、IDENTITY、預設值、主鍵、唯一、外鍵）。
func createTable(obj driver.ObjectRef, info *driver.TableInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s(\n", twoPart(obj))
	var lines []string
	for _, c := range info.Columns {
		l := "\t" + QuoteIdent(c.Name) + " " + typeSQL(c.Type)
		if c.Identity {
			l += " IDENTITY(1,1)"
		}
		if c.Nullable {
			l += " NULL"
		} else {
			l += " NOT NULL"
		}
		if c.Default != "" {
			l += " DEFAULT " + c.Default
		}
		lines = append(lines, l)
	}
	quoteAll := func(cols []string) string {
		q := make([]string, len(cols))
		for i, c := range cols {
			q[i] = QuoteIdent(c)
		}
		return strings.Join(q, ", ")
	}
	for _, ix := range info.Indexes {
		if ix.Primary {
			lines = append(lines, " CONSTRAINT "+QuoteIdent(ix.Name)+" PRIMARY KEY ("+quoteAll(ix.Columns)+")")
		}
	}
	for _, fk := range info.ForeignKeys {
		lines = append(lines, " CONSTRAINT "+QuoteIdent(fk.Name)+" FOREIGN KEY ("+quoteAll(fk.Columns)+") REFERENCES "+
			twoPart(fk.RefTable)+" ("+quoteAll(fk.RefColumns)+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n)\n")
	for _, ix := range info.Indexes {
		if ix.Primary {
			continue
		}
		u := ""
		if ix.Unique {
			u = "UNIQUE "
		}
		fmt.Fprintf(&b, "GO\nCREATE %sINDEX %s ON %s (%s)\n", u, QuoteIdent(ix.Name), twoPart(obj), quoteAll(ix.Columns))
	}
	return b.String()
}

// typeSQL 把 nvarchar(50) 寫成 [nvarchar](50)（SSMS 的寫法）。
func typeSQL(t string) string {
	if i := strings.IndexByte(t, '('); i > 0 {
		return QuoteIdent(t[:i]) + t[i:]
	}
	return QuoteIdent(t)
}

// Parameters 讀取預存程序或函數的參數（不含函數的傳回值）。
func (s *Session) Parameters(ctx context.Context, obj driver.ObjectRef) ([]driver.Parameter, error) {
	c := cat(obj.Database)
	rows, err := s.db.QueryContext(ctx, `
SELECT p.name, ty.name, p.max_length, p.precision, p.scale, p.is_output
FROM `+c+`parameters p JOIN `+c+`types ty ON ty.user_type_id = p.user_type_id
WHERE p.object_id = OBJECT_ID(@p1) AND p.parameter_id > 0
ORDER BY p.parameter_id`, fullName(obj, obj.Name))
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer rows.Close()
	out := []driver.Parameter{}
	for rows.Next() {
		var p driver.Parameter
		var typ string
		var maxLen, prec, scale int
		if err := rows.Scan(&p.Name, &typ, &maxLen, &prec, &scale, &p.Output); err != nil {
			return nil, err
		}
		p.Type = TypeString(typ, maxLen, prec, scale)
		out = append(out, p)
	}
	return out, rows.Err()
}

// editSQL 組出參數化的 UPDATE／INSERT／DELETE。欄位名稱以 QuoteIdent 引用，值一律為參數。
// literal 為 true 時改以常值呈現（只用於預覽）。
func editSQL(e driver.RowEdit, literal bool) (string, []any) {
	var args []any
	param := func(v any) string {
		if literal {
			return literalSQL(v)
		}
		args = append(args, v)
		return fmt.Sprintf("@p%d", len(args))
	}
	where := func() string {
		return driver.WhereSQL(e, QuoteIdent, param)
	}
	table := QuoteIdent(e.Table.Database) + "." + twoPart(e.Table)
	if e.Table.Database == "" {
		table = twoPart(e.Table)
	}
	switch e.Op {
	case driver.EditInsert:
		var cols, vals []string
		for _, k := range driver.SortedKeys(e.Values) {
			cols = append(cols, QuoteIdent(k))
			vals = append(vals, param(e.Values[k]))
		}
		if len(cols) == 0 {
			return "INSERT INTO " + table + " DEFAULT VALUES", args
		}
		return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")", args
	case driver.EditDelete:
		return "DELETE FROM " + table + " WHERE " + where(), args
	default:
		var sets []string
		for _, k := range driver.SortedKeys(e.Values) {
			sets = append(sets, QuoteIdent(k)+" = "+param(e.Values[k]))
		}
		set := strings.Join(sets, ", ")
		return "UPDATE " + table + " SET " + set + " WHERE " + where(), args
	}
}

func (s *Session) QuoteIdent(name string) string { return QuoteIdent(name) }

// FilteredSelect 在「選取前 1000 個資料列」後加上 WHERE／ORDER BY（方格篩選列）。
func (s *Session) FilteredSelect(ctx context.Context, obj driver.ObjectRef, where, orderBy string) (string, error) {
	base, err := s.Script(ctx, obj, driver.ScriptSelectTop)
	if err != nil {
		return "", err
	}
	if where != "" {
		base += "\n WHERE " + where
	}
	if orderBy != "" {
		base += "\n ORDER BY " + orderBy
	}
	return base, nil
}

func (s *Session) Literal(v any) string { return literalSQL(v) }

func literalSQL(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case driver.Blob:
		return "0x" + x.Hex
	case bool:
		if x {
			return "1"
		}
		return "0"
	case float64, int, int64:
		return fmt.Sprint(x)
	}
	return "N'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
}

// EditScript 回傳預覽用的 SQL。
func (s *Session) EditScript(e driver.RowEdit) string {
	q, _ := editSQL(e, true)
	return q
}

// ApplyEdit 在交易中執行一筆變更；UPDATE／DELETE 影響列數 ≠ 1 時回滾（他人已修改或刪除）。
// 新增時在同一批次讀回剛存入的列（IDENTITY 用 SCOPE_IDENTITY()，否則用主鍵），讓方格顯示實際值。
func (s *Session) ApplyEdit(ctx context.Context, e driver.RowEdit) (map[string]any, error) {
	if s.readOnly {
		return nil, driver.ErrReadOnly
	}
	if e.Op != driver.EditInsert && len(e.Key) == 0 {
		return nil, driver.NewError(driver.CodeNoKey, "這個資料表沒有主鍵或唯一索引，無法安全地修改。", "請改用 UPDATE 語句，或為資料表加上主鍵。", nil)
	}
	fail := func(err error) (map[string]any, error) {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	q, args := editSQL(e, false)
	var readBack string
	if e.Op == driver.EditInsert {
		// SCOPE_IDENTITY() 只在同一個範圍有效；參數化語句由 sp_executesql 執行，所以讀回要放在同一批次
		var extra []any
		var err error
		if readBack, extra, err = s.insertedSelect(ctx, e, len(args)); err != nil {
			return fail(err)
		}
		args = append(args, extra...)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	var row map[string]any
	if readBack != "" {
		if row, err = queryRow(ctx, tx, q+";\n"+readBack, args); err != nil {
			return fail(err)
		}
	} else {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return fail(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fail(err)
		}
		if n != 1 {
			return nil, driver.ErrConflict(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return row, nil
}

// insertedSelect 產生讀回新增列的 SELECT（參數編號接在 INSERT 之後）；沒有 IDENTITY 也沒有完整主鍵時回傳空字串。
func (s *Session) insertedSelect(ctx context.Context, e driver.RowEdit, offset int) (string, []any, error) {
	info, err := s.describe(ctx, e.Table)
	if err != nil {
		return "", nil, err
	}
	table := twoPart(e.Table)
	if e.Table.Database != "" {
		table = QuoteIdent(e.Table.Database) + "." + table
	}
	for _, c := range info.Columns {
		if c.Identity {
			return "SELECT TOP (1) * FROM " + table + " WHERE " + QuoteIdent(c.Name) + " = SCOPE_IDENTITY()", nil, nil
		}
	}
	if len(info.PrimaryKey) == 0 {
		return "", nil, nil
	}
	var conds []string
	var args []any
	for _, k := range info.PrimaryKey {
		v, ok := e.Values[k]
		if !ok {
			return "", nil, nil // 主鍵由預設值產生（例如 NEWID()），無法讀回
		}
		args = append(args, v)
		conds = append(conds, QuoteIdent(k)+fmt.Sprintf(" = @p%d", offset+len(args)))
	}
	return "SELECT TOP (1) * FROM " + table + " WHERE " + strings.Join(conds, " AND "), args, nil
}

// queryRow 執行語句並讀取第一個結果集的第一列（欄位名稱 → 值）。
func queryRow(ctx context.Context, tx *sql.Tx, q string, args []any) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		return nil, rows.Err()
	}
	dest := make([]any, len(types))
	ptrs := make([]any, len(types))
	for i := range dest {
		ptrs[i] = &dest[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(types))
	for i, t := range types {
		dbType := strings.ToUpper(t.DatabaseTypeName())
		var scale int64
		if _, sc, ok := t.DecimalSize(); ok {
			scale = sc
		}
		out[t.Name()] = convert(dest[i], classify(dbType, scale), dbType)
	}
	for rows.NextResultSet() {
	}
	return out, rows.Err()
}

// databaseScript 產生「編寫資料庫的指令碼為」CREATE／DROP／DROP 和 CREATE（同 SSMS 格式，含檔案與定序）。
func (s *Session) databaseScript(ctx context.Context, db string, kind driver.ScriptKind) (string, error) {
	const use = "USE [master]\nGO\n\n"
	header := "/****** Object:  Database " + QuoteIdent(db) + " ******/\n"
	drop := header + "DROP DATABASE " + QuoteIdent(db) + "\nGO\n"
	switch kind {
	case driver.ScriptDrop:
		return use + drop, nil
	case driver.ScriptCreate, driver.ScriptDropCreate:
	default:
		return "", driver.NewError(driver.CodeQuery, "資料庫不支援這種指令碼。", "", nil)
	}
	// 資料庫名稱只能以識別碼引用（目錄檢視前綴）；其餘以參數傳遞
	rows, err := s.db.QueryContext(ctx, `SELECT df.name, df.physical_name, df.type, df.size, df.max_size, df.growth,
		df.is_percent_growth, ISNULL(fg.name, N''), ISNULL(fg.is_default, 0)
		FROM `+cat(db)+`database_files df LEFT JOIN `+cat(db)+`filegroups fg ON fg.data_space_id = df.data_space_id
		WHERE df.type IN (0, 1) ORDER BY df.type, fg.data_space_id, df.file_id`)
	if err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	defer rows.Close()
	type file struct {
		name, path, group string
		typ               int
		size, max, growth int64
		percent, def      bool
	}
	var files []file
	for rows.Next() {
		var f file
		if err := rows.Scan(&f.name, &f.path, &f.typ, &f.size, &f.max, &f.growth, &f.percent, &f.group, &f.def); err != nil {
			return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	var collation sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT CONVERT(nvarchar(128), DATABASEPROPERTYEX(@p1, 'Collation'))`, db).Scan(&collation); err != nil {
		return "", s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	lit := func(v string) string { return "N'" + strings.ReplaceAll(v, "'", "''") + "'" }
	spec := func(f file) string {
		max := "UNLIMITED"
		switch {
		case f.max == 268435456 && f.typ == 1:
			max = "2048GB"
		case f.max >= 0:
			max = fmt.Sprintf("%dKB", f.max*8)
		}
		growth := fmt.Sprintf("%dKB", f.growth*8)
		if f.percent {
			growth = fmt.Sprintf("%d%%", f.growth)
		}
		return fmt.Sprintf("( NAME = %s, FILENAME = %s , SIZE = %dKB , MAXSIZE = %s, FILEGROWTH = %s )",
			lit(f.name), lit(f.path), f.size*8, max, growth)
	}
	var b strings.Builder
	b.WriteString(use)
	if kind == driver.ScriptDropCreate {
		b.WriteString(drop + "\n")
	}
	b.WriteString(header + "CREATE DATABASE " + QuoteIdent(db) + "\n CONTAINMENT = NONE\n ON ")
	group := ""
	first := true
	var logs []string
	for _, f := range files {
		if f.typ == 1 {
			logs = append(logs, spec(f))
			continue
		}
		if first || f.group != group {
			if !first {
				b.WriteString(", \n")
			}
			if f.group == "PRIMARY" || f.group == "" {
				b.WriteString(" PRIMARY \n")
			} else {
				b.WriteString(" FILEGROUP " + QuoteIdent(f.group))
				if f.def {
					b.WriteString(" DEFAULT")
				}
				b.WriteString(" \n")
			}
			group, first = f.group, false
		} else {
			b.WriteString(",\n")
		}
		b.WriteString(spec(f))
	}
	b.WriteString("\n LOG ON \n" + strings.Join(logs, ",\n"))
	if collation.Valid && collation.String != "" {
		b.WriteString("\n COLLATE " + collation.String)
	}
	b.WriteString("\nGO\n")
	return b.String(), nil
}
