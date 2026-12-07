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
