import { describe, expect, it } from "vitest";
import { applyTemplateParams, parseTemplateParams } from "./params";

describe("template parameters", () => {
  const text =
    "CREATE TABLE <schema, sysname, dbo>.<table, sysname, 訂單>\n(<col, sysname, id> int)\nSELECT * FROM <schema, sysname, x>.<table,,>";

  it("lists unique parameters in order with first defaults", () => {
    expect(parseTemplateParams(text)).toEqual([
      { name: "schema", type: "sysname", value: "dbo" },
      { name: "table", type: "sysname", value: "訂單" },
      { name: "col", type: "sysname", value: "id" },
    ]);
  });

  it("replaces every occurrence of a parameter", () => {
    expect(
      applyTemplateParams(text, {
        schema: "sales",
        table: "orders",
        col: "order_id",
      }),
    ).toBe(
      "CREATE TABLE sales.orders\n(order_id int)\nSELECT * FROM sales.orders",
    );
  });

  it("leaves comparisons and unknown parameters alone", () => {
    const sql =
      "SELECT * FROM t WHERE a <> 1 AND b < 2 AND c > 3 -- <keep, int, 0>";
    expect(parseTemplateParams("WHERE a <> 1 AND b < 2, 3 > 1")).toEqual([]);
    expect(applyTemplateParams(sql, { other: "x" })).toBe(sql);
  });

  it("handles the INSERT script placeholders", () => {
    expect(
      parseTemplateParams("VALUES (<name, nvarchar(50),>, <qty, int,>)"),
    ).toEqual([
      { name: "name", type: "nvarchar(50)", value: "" },
      { name: "qty", type: "int", value: "" },
    ]);
  });
});
