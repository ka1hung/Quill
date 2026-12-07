package splitter

import "testing"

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
