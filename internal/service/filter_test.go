package service

import (
	"context"
	"strings"
	"testing"

	"quill/internal/driver"
)

func TestFilterQuery(t *testing.T) {
	s, rec := setup(t)
	runSQL(t, s, rec, "CREATE TABLE p(id INTEGER, name TEXT, memo TEXT);\n"+
		"INSERT INTO p VALUES (1,'apple',NULL),(2,'50%_off','x'),(3,'banana','y'),(10,'cherry','z');", 1)
	ctx := context.Background()
	obj := driver.ObjectRef{Kind: driver.KindTable, Name: "p"}

	run := func(req FilterRequest) [][]any {
		t.Helper()
		req.Object = obj
		q, err := s.FilterQuery(ctx, "w1", req)
		if err != nil {
			t.Fatal(err)
		}
		id, err := s.ExecuteWithArgs("w1", q.SQL, 1, q.Args)
		if err != nil {
			t.Fatal(err)
		}
		if done := rec.wait(t); done.HasErrors {
			t.Fatalf("query failed:\n%s", q.SQL)
		}
		rows, _ := s.FetchRows("w1", id, 0, 0, 100)
		return rows
	}

	// 值帶有引號也只是參數，不會變成 SQL
	q, _ := s.FilterQuery(ctx, "w1", FilterRequest{Object: obj, Conds: []FilterCond{{Column: "name", Op: FilterEquals, Value: "x' OR 1=1 --"}}})
	if strings.Contains(q.SQL, "OR 1=1") || !strings.Contains(q.SQL, `"name" = @f1`) || !strings.HasSuffix(q.SQL, "LIMIT 1000") {
		t.Fatalf("sql:\n%s", q.SQL)
	}

	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "name", Op: FilterContains, Value: "%_"}}}); len(rows) != 1 || rows[0][0] != int64(2) {
		t.Fatalf("contains: %v", rows)
	}
	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "id", Op: FilterGreater, Value: "2"}}}); len(rows) != 2 {
		t.Fatalf("gt numeric: %v", rows)
	}
	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "id", Op: FilterBetween, Value: "2", Value2: "3"}}, Sort: []FilterSort{{Column: "id", Desc: true}}}); len(rows) != 2 || rows[0][0] != int64(3) {
		t.Fatalf("between: %v", rows)
	}
	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "memo", Op: FilterIsNull}}}); len(rows) != 1 || rows[0][1] != "apple" {
		t.Fatalf("null: %v", rows)
	}
	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "memo", Op: FilterNotEquals, Value: "x"}}}); len(rows) != 3 {
		t.Fatalf("ne keeps NULL: %v", rows)
	}
	if rows := run(FilterRequest{Conds: []FilterCond{{Column: "memo", Op: FilterNotNull}}}); len(rows) != 3 {
		t.Fatalf("not null: %v", rows)
	}
	if rows := run(FilterRequest{Sort: []FilterSort{{Column: "name"}}}); len(rows) != 4 || rows[0][1] != "50%_off" {
		t.Fatalf("sort: %v", rows)
	}
	if _, err := s.FilterQuery(ctx, "w1", FilterRequest{Object: obj, Conds: []FilterCond{{Column: "id", Op: "drop"}}}); err == nil {
		t.Fatal("unknown op should fail")
	}
}
