package sqlite

import (
	"context"
	"errors"
	"testing"

	"quill/internal/driver"
)

func TestErrorHints(t *testing.T) {
	path := newDB(t, `PRAGMA foreign_keys = ON;
CREATE TABLE p (id INTEGER PRIMARY KEY);
CREATE TABLE c (id INTEGER PRIMARY KEY, p_id INTEGER REFERENCES p(id), name TEXT NOT NULL, n INTEGER CHECK (n > 0));
INSERT INTO p VALUES (1);
INSERT INTO c VALUES (1, 1, 'a', 1);`)
	s := open(t, path, false)
	cases := []struct {
		sql  string
		code string
		arg  string
	}{
		{"SELECT * FROM nope", driver.HintObjectNotFound, "nope"},
		{"SELECT zzz FROM c", driver.HintColumnNotFound, "zzz"},
		{"INSERT INTO c VALUES (1, 1, 'b', 1)", driver.HintDuplicateKey, ""},
		{"INSERT INTO c (id, name) VALUES (2, NULL)", driver.HintNotNull, "name"},
		{"INSERT INTO c VALUES (3, 1, 'c', -1)", driver.HintCheck, ""},
		{"SELEC 1", driver.HintSyntax, ""},
	}
	for _, c := range cases {
		err := s.Execute(context.Background(), driver.Statement{Text: c.sql, StartLine: 1}, &recSink{})
		var ue *driver.Error
		if !errors.As(err, &ue) || ue.Hint == nil || ue.Hint.Code != c.code {
			t.Errorf("%s: err = %v hint = %+v, want %s", c.sql, err, ue, c.code)
			continue
		}
		if c.arg != "" && (len(ue.Hint.Args) == 0 || ue.Hint.Args[0] != c.arg) {
			t.Errorf("%s: args = %v, want %s", c.sql, ue.Hint.Args, c.arg)
		}
	}
}
