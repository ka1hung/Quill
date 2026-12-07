package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"quill/internal/driver"
)

func qualified(r driver.ObjectRef, name string) string {
	db := r.Database
	if db == "" || db == "main" {
		return quoteIdent(name)
	}
	return quoteIdent(db) + "." + quoteIdent(name)
}

// Script 產生指令碼。SQLite 沒有 ALTER VIEW／預存程序；CREATE 取自 sqlite_master 的原始定義。
func (s *Session) Script(ctx context.Context, obj driver.ObjectRef, kind driver.ScriptKind) (string, error) {
	name := qualified(obj, obj.Name)
	switch kind {
	case driver.ScriptDropCreate:
		drop, err := s.Script(ctx, obj, driver.ScriptDrop)
		if err != nil {
			return "", err
		}
		create, err := s.Script(ctx, obj, driver.ScriptCreate)
		if err != nil {
			return "", err
		}
		return drop + "\n" + create, nil

	case driver.ScriptUpdate, driver.ScriptDelete:
		if kind == driver.ScriptDelete {
			return "DELETE FROM " + name + "\n      WHERE <Search Conditions,,>;\n", nil
		}
		info, err := s.describe(ctx, obj)
		if err != nil {
			return "", wrapErr(err)
		}
		var sets []string
		for _, c := range info.Columns {
			if c.Computed {
				continue
			}
			sets = append(sets, quoteIdent(c.Name)+" = <"+c.Name+", "+c.Type+",>")
		}
		return "UPDATE " + name + "\n   SET " + strings.Join(sets, "\n      ,") + "\n WHERE <Search Conditions,,>;\n", nil

	case driver.ScriptDrop:
		word := map[driver.ObjectKind]string{driver.KindView: "VIEW", driver.KindIndex: "INDEX", driver.KindTrigger: "TRIGGER"}[obj.Kind]
		if word == "" {
			word = "TABLE"
		}
		return "DROP " + word + " " + name + ";\n", nil

	case driver.ScriptCreate:
		db := obj.Database
		if db == "" {
			db = "main"
		}
		var def sql.NullString
		// 資料庫名稱只能以識別碼引用；物件名稱以參數傳遞
		err := s.db.QueryRowContext(ctx, `SELECT sql FROM `+quoteIdent(db)+`.sqlite_master WHERE name = ?`, obj.Name).Scan(&def)
		if err == sql.ErrNoRows || (err == nil && !def.Valid) {
			return "", driver.NewError(driver.CodeQuery, "找不到這個物件的定義。", "請重新整理物件總管。", err)
		}
		if err != nil {
			return "", wrapErr(err)
		}
		return def.String + ";\n", nil

	case driver.ScriptSelect, driver.ScriptSelectTop, driver.ScriptEditTop, driver.ScriptInsert:
		info, err := s.describe(ctx, obj)
		if err != nil {
			return "", wrapErr(err)
		}
		var cols, vals []string
		for _, c := range info.Columns {
			if kind == driver.ScriptInsert && c.Computed {
				continue
			}
			cols = append(cols, quoteIdent(c.Name))
			vals = append(vals, "<"+c.Name+", "+c.Type+",>")
		}
		switch kind {
		case driver.ScriptSelectTop:
			return "SELECT " + strings.Join(cols, "\n      ,") + "\n  FROM " + name + selectTopLimit, nil
		case driver.ScriptEditTop:
			return "SELECT " + strings.Join(cols, ", ") + " FROM " + name + " LIMIT 200", nil
		case driver.ScriptSelect:
			return "SELECT " + strings.Join(cols, "\n      ,") + "\n  FROM " + name + ";\n", nil
		}
		return "INSERT INTO " + name + "\n           (" + strings.Join(cols, "\n           ,") + ")\n     VALUES\n           (" +
			strings.Join(vals, "\n           ,") + ");\n", nil
	}
	return "", driver.NewError(driver.CodeQuery, "SQLite 不支援這種指令碼。", "", nil)
}

// Parameters：SQLite 沒有預存程序。
func (s *Session) Parameters(context.Context, driver.ObjectRef) ([]driver.Parameter, error) {
	return []driver.Parameter{}, nil
}

func editSQL(e driver.RowEdit, literal bool) (string, []any) {
	var args []any
	param := func(v any) string {
		if literal {
			return literalSQL(v)
		}
		args = append(args, v)
		return "?"
	}
	table := qualified(e.Table, e.Table.Name)
	switch e.Op {
	case driver.EditInsert:
		var cols, vals []string
		for _, k := range driver.SortedKeys(e.Values) {
			cols = append(cols, quoteIdent(k))
			vals = append(vals, param(e.Values[k]))
		}
		if len(cols) == 0 {
			return "INSERT INTO " + table + " DEFAULT VALUES", args
		}
		return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")", args
	case driver.EditDelete:
		return "DELETE FROM " + table + " WHERE " + driver.WhereSQL(e, quoteIdent, param), args
	}
	var sets []string
	for _, k := range driver.SortedKeys(e.Values) {
		sets = append(sets, quoteIdent(k)+" = "+param(e.Values[k]))
	}
	set := strings.Join(sets, ", ")
	return "UPDATE " + table + " SET " + set + " WHERE " + driver.WhereSQL(e, quoteIdent, param), args
}

const selectTopLimit = "\n LIMIT 1000"

func (s *Session) QuoteIdent(name string) string { return quoteIdent(name) }

// FilteredSelect 在「選取前 1000 個資料列」加上 WHERE／ORDER BY（方格篩選列）；LIMIT 留在最後。
func (s *Session) FilteredSelect(ctx context.Context, obj driver.ObjectRef, where, orderBy string) (string, error) {
	base, err := s.Script(ctx, obj, driver.ScriptSelectTop)
	if err != nil {
		return "", err
	}
	base = strings.TrimSuffix(base, selectTopLimit)
	if where != "" {
		base += "\n WHERE " + where
	}
	if orderBy != "" {
		base += "\n ORDER BY " + orderBy
	}
	return base + selectTopLimit, nil
}

func (s *Session) Literal(v any) string { return literalSQL(v) }

func literalSQL(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case driver.Blob:
		return "X'" + x.Hex + "'"
	case bool:
		if x {
			return "1"
		}
		return "0"
	case float64, int, int64:
		return fmt.Sprint(x)
	}
	return "'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
}

// EditScript 回傳預覽用的 SQL。
func (s *Session) EditScript(e driver.RowEdit) string {
	q, _ := editSQL(e, true)
	return q
}

// ApplyEdit 在交易中執行一筆變更；UPDATE／DELETE 影響列數 ≠ 1 時回滾。
// 新增時以 RETURNING * 讀回實際存入的列（含自動編號與預設值）。
func (s *Session) ApplyEdit(ctx context.Context, e driver.RowEdit) (map[string]any, error) {
	if s.readOnly {
		return nil, driver.ErrReadOnly
	}
	if e.Op != driver.EditInsert && len(e.Key) == 0 {
		return nil, driver.NewError(driver.CodeNoKey, "這個資料表沒有主鍵或唯一索引，無法安全地修改。", "請改用 UPDATE 語句，或為資料表加上主鍵。", nil)
	}
	q, args := editSQL(e, false)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer tx.Rollback()
	var row map[string]any
	if e.Op == driver.EditInsert {
		if row, err = returningRow(ctx, tx, q+" RETURNING *", args); err != nil {
			return nil, wrapErr(err)
		}
	} else {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return nil, wrapErr(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, wrapErr(err)
		}
		if n != 1 {
			return nil, driver.ErrConflict(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, wrapErr(err)
	}
	return row, nil
}

func returningRow(ctx context.Context, tx *sql.Tx, q string, args []any) (map[string]any, error) {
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
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, driver.ErrConflict(0)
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
		out[t.Name()] = driver.Normalize(dest[i], strings.ToUpper(t.DatabaseTypeName()))
	}
	if rows.Next() {
		return nil, driver.ErrConflict(2)
	}
	return out, rows.Err()
}
