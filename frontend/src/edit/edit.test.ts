import { describe, expect, it } from "vitest";
import { EditOp, type Column, type TableInfo } from "../../bindings/quill/internal/driver/models";
import { buildEdit, editableColumns, isRedColor, keyColumns, type EditRow } from "./edit";

const info = {
  ref: {},
  columns: [
    { name: "id", type: "int", nullable: false, identity: true },
    { name: "name", type: "nvarchar(20)", nullable: true },
    { name: "price", type: "float", nullable: true },
    { name: "img", type: "varbinary(max)", nullable: true },
  ],
  primaryKey: ["id"],
} as unknown as TableInfo;
const cols = info.columns!.map((c) => ({ name: c.name, dbType: c.type.toUpperCase() })) as unknown as Column[];

describe("edit", () => {
  it("主鍵與可編輯欄位", () => {
    expect(keyColumns(info)).toEqual(["id"]);
    expect(keyColumns({ ...info, primaryKey: [], uniqueKeys: [["name"]] } as TableInfo)).toEqual(["name"]);
    expect(editableColumns(info, cols)).toEqual([false, true, true, false]);
  });

  it("UPDATE：WHERE 帶主鍵＋可比較欄位的原始值", () => {
    const row: EditRow = { original: [1, "a", 1.5, null], values: [1, "b", 2, null], dirty: new Set([1, 2]) };
    const e = buildEdit({ name: "t" }, cols, ["id"], row, EditOp.EditUpdate, info);
    expect(e.key).toEqual({ id: 1 });
    expect(e.values).toEqual({ name: "b", price: 2 });
    expect(e.original).toEqual({ name: "a" }); // float 不放進 WHERE
  });

  it("INSERT 與 DELETE", () => {
    const row: EditRow = { original: [null, null, null, null], values: [null, "x", null, null], dirty: new Set([1]), isNew: true };
    expect(buildEdit({ name: "t" }, cols, ["id"], row, EditOp.EditInsert, info)).toEqual({ table: { name: "t" }, op: "insert", values: { name: "x" } });
    const del = buildEdit({ name: "t" }, cols, ["id"], { ...row, original: [7, "x", null, null] }, EditOp.EditDelete, info);
    expect(del.key).toEqual({ id: 7 });
    expect(del.values).toBeUndefined();
  });

  it("紅色判斷", () => {
    expect(isRedColor("#c00000")).toBe(true);
    expect(isRedColor("#ff3030")).toBe(true);
    expect(isRedColor("#00a000")).toBe(false);
    expect(isRedColor("")).toBe(false);
  });
});
