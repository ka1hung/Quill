package splitter

import (
	"quill/internal/driver"
	"strings"
	"testing"
)

func TestVerb(t *testing.T) {
	cases := map[string]string{
		"select 1":                             "SELECT",
		"  -- c\n/* x */ Update t set a=1":     "UPDATE",
		"WITH a AS (SELECT 1) SELECT * FROM a": "SELECT",
		"WITH a(x) AS (SELECT 1), b AS (SELECT 2) DELETE FROM t WHERE id IN (SELECT x FROM a)":        "DELETE",
		"WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c) INSERT INTO t SELECT n FROM c": "INSERT",
		"":             "",
		"(SELECT 1)":   "",
		"create table": "CREATE",
	}
	for sql, want := range cases {
		if got := Verb(sql, SQLite); got != want {
			t.Errorf("Verb(%q) = %q, want %q", sql, got, want)
		}
	}
	if !IsDML("DELETE") || IsDML("SELECT") {
		t.Fatal("IsDML")
	}
}

func TestWriteKeyword(t *testing.T) {
	cases := map[string]string{
		"SELECT * FROM t": "",
		"SELECT [update], t.delete FROM t -- DROP x":    "",
		"SELECT 'DELETE FROM t'":                        "",
		"WITH c AS (SELECT 1 a) SELECT * FROM c":        "",
		"DECLARE @a int = 1; SET NOCOUNT ON; SELECT @a": "",
		"EXEC sp_help N'dbo.t'":                         "",
		"EXEC @r = master.dbo.sp_who":                   "",
		"EXECUTE [sp_lock]":                             "",
		"USE master; SELECT 1":                          "",
		"SELECT 1; DELETE FROM t":                       "DELETE",
		"WITH c AS (SELECT 1 a) DELETE FROM c":          "DELETE",
		"update t set a = 1":                            "UPDATE",
		"SELECT * INTO #x FROM t":                       "SELECT INTO",
		"INSERT INTO t SELECT * FROM s":                 "INSERT",
		"EXEC p_add 1":                                  "EXEC",
		"EXEC ('DROP TABLE t')":                         "EXEC",
		"TRUNCATE TABLE t":                              "TRUNCATE",
		"CREATE TABLE t(a int)":                         "CREATE",
	}
	for sql, want := range cases {
		if got := WriteKeyword(sql, MSSQL); got != want {
			t.Errorf("%q: got %q want %q", sql, got, want)
		}
	}
}

func TestUnfilteredWrites(t *testing.T) {
	type want struct {
		verb  string
		table string
	}
	cases := []struct {
		sql  string
		d    Dialect
		want []want
	}{
		{"DELETE FROM dbo.Orders", MSSQL, []want{{"DELETE", "dbo.Orders"}}},
		{"delete [dbo].[My]]T]", MSSQL, []want{{"DELETE", "dbo.My]T"}}},
		{"UPDATE t SET a = 1 WHERE id = 2", MSSQL, nil},
		{"UPDATE t SET a = (SELECT max(b) FROM s WHERE s.x = 1)", MSSQL, []want{{"UPDATE", "t"}}},
		{"UPDATE t SET a = 1\nSELECT * FROM t WHERE 1 = 1", MSSQL, []want{{"UPDATE", "t"}}},
		{"DELETE TOP (10) FROM t", MSSQL, nil},
		{"UPDATE t SET a = 1; DELETE FROM s WHERE 1=1; DELETE FROM u", MSSQL, []want{{"UPDATE", "t"}, {"DELETE", "u"}}},
		{"CREATE PROCEDURE p AS DELETE FROM t", MSSQL, nil},
		{"MERGE t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET a = 1 WHEN NOT MATCHED BY SOURCE THEN DELETE;", MSSQL, nil},
		{"SELECT 'DELETE FROM t' -- UPDATE x SET", MSSQL, nil},
		{"UPDATE OR REPLACE \"t\" SET a = 1", SQLite, []want{{"UPDATE", "t"}}},
		{"DELETE FROM t LIMIT 5", SQLite, nil},
	}
	for _, c := range cases {
		got := UnfilteredWrites(c.sql, c.d)
		if len(got) != len(c.want) {
			t.Errorf("%q: got %+v", c.sql, got)
			continue
		}
		for i, g := range got {
			if g.Verb != c.want[i].verb || strings.Join(g.Table, ".") != c.want[i].table {
				t.Errorf("%q #%d: got %+v", c.sql, i, g)
			}
		}
	}
}

func TestCountVerbs(t *testing.T) {
	cases := []struct {
		sql  string
		want driver.VerbCounts
	}{
		{"SELECT 1; SELECT (SELECT 2)", driver.VerbCounts{Select: 2}},
		{"INSERT INTO t SELECT * FROM s; UPDATE t SET a = 1", driver.VerbCounts{Insert: 1, Update: 1}},
		{"SELECT 1 UNION ALL SELECT 2", driver.VerbCounts{Select: 1}},
		{"DELETE FROM t WHERE id IN (SELECT id FROM s)\nSELECT 'DELETE'", driver.VerbCounts{Delete: 1, Select: 1}},
		{"WITH x AS (SELECT 1 a) SELECT * FROM x", driver.VerbCounts{Select: 1}},
		{"CREATE TABLE p (id int REFERENCES q(id) ON DELETE CASCADE)", driver.VerbCounts{}},
		{"CREATE TRIGGER tr ON t AFTER INSERT AS SELECT 1", driver.VerbCounts{}},
		{"-- SELECT\nUPDATE t SET a = 1 /* DELETE */", driver.VerbCounts{Update: 1}},
	}
	for _, c := range cases {
		if got := CountVerbs(c.sql, MSSQL); got != c.want {
			t.Errorf("%q: got %+v want %+v", c.sql, got, c.want)
		}
	}
}
