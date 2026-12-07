package splitter

import (
	"reflect"
	"strings"
	"testing"

	"quill/internal/driver"
)

func texts(stmts []driver.Statement) []string {
	out := make([]string, len(stmts))
	for i, s := range stmts {
		out[i] = s.Text
	}
	return out
}

func TestSQLiteSemicolons(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want []string
	}{
		{"basic", "SELECT 1; SELECT 2;", []string{"SELECT 1", "SELECT 2"}},
		{"no trailing semicolon", "SELECT 1;\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"semicolon in string", "SELECT 'a;b'; SELECT 2", []string{"SELECT 'a;b'", "SELECT 2"}},
		{"escaped quote", "SELECT 'it''s;'; SELECT 2", []string{"SELECT 'it''s;'", "SELECT 2"}},
		{"semicolon in identifiers", `SELECT "a;b", [c;d], ` + "`e;f`" + ` FROM t; SELECT 2`,
			[]string{`SELECT "a;b", [c;d], ` + "`e;f`" + ` FROM t`, "SELECT 2"}},
		// 語句結尾的註解不屬於語句本身
		{"line comment", "SELECT 1 -- x; y\n; SELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"block comment", "SELECT /* ; */ 1; SELECT 2", []string{"SELECT /* ; */ 1", "SELECT 2"}},
		{"empty statements skipped", ";;  ; -- only comment\n;", nil},
		{"leading comment kept", "-- get\nSELECT 1;", []string{"-- get\nSELECT 1"}},
		{"unterminated string", "SELECT 'abc; SELECT 2", []string{"SELECT 'abc; SELECT 2"}},
		{"chinese identifiers", "SELECT 姓名 FROM 員工; SELECT 2", []string{"SELECT 姓名 FROM 員工", "SELECT 2"}},
		{"begin transaction is not trigger", "BEGIN; UPDATE t SET a=1; COMMIT;",
			[]string{"BEGIN", "UPDATE t SET a=1", "COMMIT"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := texts(Split(c.sql, SQLite))
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestSQLiteTrigger(t *testing.T) {
	trig := `CREATE TRIGGER trg AFTER INSERT ON t
BEGIN
  UPDATE t SET b = CASE WHEN new.a > 0 THEN 1 ELSE 0 END WHERE id = new.id;
  INSERT INTO log VALUES ('x;y');
END`
	sql := "SELECT 1;\n" + trig + ";\nSELECT 2;"
	got := texts(Split(sql, SQLite))
	want := []string{"SELECT 1", trig, "SELECT 2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}

	temp := "CREATE TEMP TRIGGER x BEFORE DELETE ON t BEGIN SELECT 1; SELECT 2; END; SELECT 3"
	got = texts(Split(temp, SQLite))
	want = []string{"CREATE TEMP TRIGGER x BEFORE DELETE ON t BEGIN SELECT 1; SELECT 2; END", "SELECT 3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("temp trigger: got %q", got)
	}
}

func TestSQLiteStartLine(t *testing.T) {
	sql := "SELECT 1;\n\n  SELECT\n 2;"
	st := Split(sql, SQLite)
	if st[0].StartLine != 1 || st[1].StartLine != 3 {
		t.Fatalf("start lines: %d %d", st[0].StartLine, st[1].StartLine)
	}
	if sql[st[1].Start:st[1].Start+6] != "SELECT" {
		t.Fatalf("bad start offset %d", st[1].Start)
	}
}

func TestGOBatches(t *testing.T) {
	sql := strings.Join([]string{
		"SELECT 1",
		"SELECT 2",
		"GO",
		"  go  ",
		"PRINT 'a'",
		"Go 5",
		"SELECT 3",
		"GO -- done",
		"SELECT 4",
	}, "\n")
	st := Split(sql, MSSQL)
	got := texts(st)
	want := []string{"SELECT 1\nSELECT 2", "PRINT 'a'", "SELECT 3", "SELECT 4"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if st[1].Repeat != 5 {
		t.Fatalf("GO 5 repeat = %d", st[1].Repeat)
	}
	if st[0].StartLine != 1 || st[1].StartLine != 5 || st[3].StartLine != 9 {
		t.Fatalf("start lines %d %d %d", st[0].StartLine, st[1].StartLine, st[3].StartLine)
	}
}

func TestGONotSeparator(t *testing.T) {
	cases := map[string]string{
		"in string":          "SELECT 'a\nGO\nb'",
		"in block comment":   "SELECT 1 /*\nGO\n*/",
		"in nested comment":  "SELECT 1 /* /* \n*/\nGO\n*/",
		"in bracket ident":   "SELECT [a\nGO\n]",
		"not alone on line":  "SELECT 1 GO",
		"GOTO":               "GOTO label",
		"identifier GO1":     "GO1",
		"in line comment":    "SELECT 1 -- GO\n",
		"N string":           "SELECT N'x\ngo\n'",
		"with trailing junk": "SELECT 1\nGO x",
	}
	for name, sql := range cases {
		t.Run(name, func(t *testing.T) {
			if n := len(Split(sql, MSSQL)); n != 1 {
				t.Fatalf("want 1 batch, got %d: %q", n, texts(Split(sql, MSSQL)))
			}
		})
	}
}

func TestGOSemicolonsStayInBatch(t *testing.T) {
	st := Split("SELECT 1; SELECT 2;\nGO\n", MSSQL)
	if len(st) != 1 || st[0].Text != "SELECT 1; SELECT 2;" {
		t.Fatalf("got %q", texts(st))
	}
}

func TestGOCRLF(t *testing.T) {
	st := Split("SELECT 1\r\nGO\r\nSELECT 2\r\n", MSSQL)
	if got := texts(st); !reflect.DeepEqual(got, []string{"SELECT 1", "SELECT 2"}) {
		t.Fatalf("got %q", got)
	}
}

func TestGOEmptyBatches(t *testing.T) {
	st := Split("GO\nGO\n-- note\nGO\n", MSSQL)
	if len(st) != 0 {
		t.Fatalf("want none, got %q", texts(st))
	}
}

func TestStatementAtSQLite(t *testing.T) {
	sql := "SELECT 1;\nSELECT 2;\n\nSELECT 3;"
	for offset, want := range map[int]string{
		0:            "SELECT 1",
		3:            "SELECT 1",
		12:           "SELECT 2",
		len(sql):     "SELECT 3",
		len(sql) - 3: "SELECT 3",
	} {
		st, ok := StatementAt(sql, SQLite, offset)
		if !ok || st.Text != want {
			t.Errorf("offset %d: got %q want %q", offset, st.Text, want)
		}
	}
	if _, ok := StatementAt("  ", SQLite, 0); ok {
		t.Fatal("empty script should have no statement")
	}
}

func TestStatementAtMSSQL(t *testing.T) {
	sql := strings.Join([]string{
		"SELECT 1", // line 1
		"",
		"SELECT 2", // line 3
		"FROM t",
		"",
		"IF 1 = 1",
		"BEGIN",
		"  SELECT 3",
		"",
		"  SELECT 4",
		"END",
		"GO",
		"SELECT 5; SELECT 6",
	}, "\n")
	at := func(needle string) driver.Statement {
		st, ok := StatementAt(sql, MSSQL, strings.Index(sql, needle))
		if !ok {
			t.Fatalf("no statement at %q", needle)
		}
		return st
	}
	if got := at("SELECT 1").Text; got != "SELECT 1" {
		t.Errorf("got %q", got)
	}
	if got := at("FROM t").Text; got != "SELECT 2\nFROM t" {
		t.Errorf("got %q", got)
	}
	if got := at("SELECT 4").Text; !strings.HasPrefix(got, "IF 1 = 1") || !strings.HasSuffix(got, "END") {
		t.Errorf("BEGIN…END block split: %q", got)
	}
	if got := at("SELECT 6").Text; got != "SELECT 6" {
		t.Errorf("got %q", got)
	}
	if got := at("SELECT 5").Text; got != "SELECT 5;" {
		t.Errorf("got %q", got)
	}
}

func TestTokenizeKinds(t *testing.T) {
	toks := Significant(Tokenize("SELECT @a, N'x', 0x1F, 1.5e3, [b] FROM #tmp", MSSQL))
	kinds := []TokenKind{}
	for _, tk := range toks {
		kinds = append(kinds, tk.Kind)
	}
	want := []TokenKind{TokWord, TokVariable, TokPunct, TokString, TokPunct, TokNumber, TokPunct, TokNumber, TokPunct, TokQuotedIdent, TokWord, TokWord}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds %v\nwant  %v", kinds, want)
	}
}
