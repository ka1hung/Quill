package service

import (
	"fmt"
	"strings"
	"testing"
)

func bq(s string) string { return "[" + strings.ReplaceAll(s, "]", "]]") + "]" }
func lit(v any) string {
	if s, ok := v.(string); ok {
		return "N'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return fmt.Sprint(v)
}

func TestBuildDesignSQL(t *testing.T) {
	// 單一資料表：不加資料表前置詞
	got, err := BuildDesignSQL(QueryDesign{
		Tables:  []DesignTable{{Alias: "Orders", Schema: "dbo", Name: "Orders"}},
		Columns: []DesignColumn{{Table: "Orders", Column: "Id", Output: true}, {Table: "Orders", Column: "Name", Alias: "名稱", Output: true, SortType: "desc", SortOrder: 1}, {Table: "Orders", Column: "Qty", FilterOp: ">", Filter: "5"}},
	}, bq, lit)
	want := "SELECT [Id], [Name] AS [名稱]\nFROM [dbo].[Orders]\nWHERE [Qty] > 5\nORDER BY [Name] DESC"
	if err != nil || got != want {
		t.Fatalf("got %q %v", got, err)
	}

	// 關聯：新加入的資料表在左邊時 LEFT／RIGHT 對調；沒有關聯的資料表 CROSS JOIN；篩選字串跳脫
	got, err = BuildDesignSQL(QueryDesign{
		Tables: []DesignTable{{Alias: "o", Name: "Orders"}, {Alias: "c", Name: "Customers"}, {Alias: "x", Name: "X"}},
		Joins:  []DesignJoin{{Left: "c", LeftColumn: "Id", Right: "o", RightColumn: "CustomerId", Type: "left"}},
		Columns: []DesignColumn{
			{Table: "c", Column: "Name", Output: true, FilterOp: "LIKE", Filter: "王%' OR 1=1 --"},
			{Table: "o", Column: "Note", FilterOp: "IS NULL"},
		},
		Distinct: true,
	}, bq, lit)
	want = "SELECT DISTINCT [c].[Name]\nFROM [Orders] AS [o]\nRIGHT OUTER JOIN [Customers] AS [c] ON [c].[Id] = [o].[CustomerId]\nCROSS JOIN [X] AS [x]\nWHERE [c].[Name] LIKE N'王%'' OR 1=1 --'\n  AND [o].[Note] IS NULL"
	if err != nil || got != want {
		t.Fatalf("got %q\nwant %q %v", got, want, err)
	}

	// 沒有勾選資料行：SELECT *；不合法的運算子與別名被擋
	if got, _ := BuildDesignSQL(QueryDesign{Tables: []DesignTable{{Alias: "T", Name: "T"}}}, bq, lit); got != "SELECT *\nFROM [T]" {
		t.Fatalf("star %q", got)
	}
	if _, err := BuildDesignSQL(QueryDesign{Tables: []DesignTable{{Alias: "T", Name: "T"}}, Columns: []DesignColumn{{Table: "T", Column: "a", FilterOp: "; DROP"}}}, bq, lit); err == nil {
		t.Fatal("bad op accepted")
	}
	if _, err := BuildDesignSQL(QueryDesign{Tables: []DesignTable{{Alias: "T", Name: "T"}, {Alias: "T", Name: "U"}}}, bq, lit); err == nil {
		t.Fatal("dup alias accepted")
	}
}
