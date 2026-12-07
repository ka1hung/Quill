package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLikePattern(t *testing.T) {
	cases := []struct {
		in       string
		contains bool
		want     string
	}{
		{"王小明", true, "%王小明%"},
		{"50%", true, `%50\%%`},
		{`a_b[c]\d`, false, `a\_b\[c]\\d`},
	}
	for _, c := range cases {
		if got := likePattern(c.in, c.contains); got != c.want {
			t.Errorf("likePattern(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSearchValue(t *testing.T) {
	ctx := context.Background()
	rec := newRecorder()
	q := NewQueryService(rec)
	e := NewExplorerService(rec, q)
	defer q.ServiceShutdown()
	defer e.ServiceShutdown()

	path := filepath.Join(t.TempDir(), "s.db")
	os.WriteFile(path, nil, 0o644)
	if _, err := q.OpenFile(ctx, "w1", path, false); err != nil {
		t.Fatal(err)
	}
	id := e.Servers()[0].ID
	runSQL(t, q, rec, `CREATE TABLE "客戶" (id INTEGER PRIMARY KEY, name TEXT, memo VARCHAR(20), n INTEGER);
INSERT INTO "客戶" (name, memo, n) VALUES ('王小明', '老客戶', 1), ('李大華', '介紹人：王小明', 2), ('50%折扣', NULL, 3);
CREATE TABLE nums (id INTEGER PRIMARY KEY, v REAL)`, 1)

	plan, err := e.SearchPlan(ctx, id, "main")
	if err != nil || len(plan.Targets) != 1 || plan.Large {
		t.Fatalf("plan = %+v %v", plan, err)
	}
	tg := plan.Targets[0]
	if tg.Label != "客戶" || strings.Join(tg.Columns, ",") != "name,memo" || tg.Rows == nil || *tg.Rows != 3 {
		t.Fatalf("target = %+v", tg)
	}

	hits, err := e.SearchTable(ctx, id, tg, "王小明", true)
	if err != nil || len(hits) != 2 || hits[0].Column != "name" || hits[0].Count != 1 || hits[1].Column != "memo" || hits[1].Count != 1 {
		t.Errorf("contains hits = %+v %v", hits, err)
	}
	hits, err = e.SearchTable(ctx, id, tg, "王小明", false)
	if err != nil || len(hits) != 1 || hits[0].Column != "name" {
		t.Errorf("exact hits = %+v %v", hits, err)
	}
	// % 要當成一般字元
	hits, err = e.SearchTable(ctx, id, tg, "0%", true)
	if err != nil || len(hits) != 1 || hits[0].Count != 1 {
		t.Errorf("escaped hits = %+v %v", hits, err)
	}
	hits, err = e.SearchTable(ctx, id, tg, "找不到", true)
	if err != nil || len(hits) != 0 {
		t.Errorf("no hits = %+v %v", hits, err)
	}

	sql, err := e.SearchScript(ctx, id, tg.Table, "memo", "王小明", true)
	if err != nil || !strings.Contains(sql, `"main"."客戶"`) || !strings.Contains(sql, `"memo" LIKE '%王小明%' ESCAPE '\'`) {
		t.Errorf("script = %q %v", sql, err)
	}
	runSQL(t, q, rec, sql, 1)
}
