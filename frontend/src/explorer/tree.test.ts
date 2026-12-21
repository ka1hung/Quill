import { describe, expect, it } from "vitest";
import { ObjectKind, FolderKind } from "../../bindings/quill/internal/driver/models";
import { translate, type TFunction } from "../i18n";
import { dragText, newServerIds, nodeLabel, type TreeNode } from "./tree";

const t: TFunction = (k, p) => translate("zh-TW", k, p);
const node = (n: Partial<TreeNode>): TreeNode => ({ key: "k", serverId: "s", ref: {}, label: "", hasChildren: false, depth: 0, ...n });

describe("nodeLabel", () => {
  it("資料夾用 SSMS 用語", () => {
    expect(nodeLabel(node({ ref: { kind: ObjectKind.KindFolder, folder: FolderKind.FolderTables } }), t)).toBe("資料表");
    expect(nodeLabel(node({ ref: { kind: ObjectKind.KindFolder, folder: FolderKind.FolderProgrammability } }), t)).toBe("可程式性");
  });
  it("資料行顯示 PK／型別／Null", () => {
    const col = node({
      ref: { kind: ObjectKind.KindColumn },
      label: "Id",
      obj: { ref: {}, label: "Id", hasChildren: false, column: { type: "int", nullable: false, pk: true } },
    });
    expect(nodeLabel(col, t)).toBe("Id (PK, int, 非 Null)");
  });
});

describe("dragText", () => {
  const n = (ref: TreeNode["ref"]) => node({ ref, label: ref.name ?? "" });
  it("資料表帶入 [schema].[名稱]", () => {
    expect(dragText(n({ kind: ObjectKind.KindTable, schema: "dbo", name: "客戶" }))).toBe("[dbo].[客戶]");
    expect(dragText(n({ kind: ObjectKind.KindTable, name: "a]b" }))).toBe("[a]]b]");
  });
  it("資料行資料夾帶入整串欄位", () => {
    const cols = [n({ kind: ObjectKind.KindColumn, name: "Id" }), n({ kind: ObjectKind.KindColumn, name: "Name" })];
    expect(dragText(n({ kind: ObjectKind.KindFolder, folder: FolderKind.FolderColumns }), cols)).toBe("[Id], [Name]");
    expect(dragText(n({ kind: ObjectKind.KindFolder, folder: FolderKind.FolderTables }))).toBeUndefined();
  });
});

describe("newServerIds", () => {
  it("只展開新加入的伺服器，已存在（可能已被收合）的不動", () => {
    // 開「選取前 1000 個資料列」時後端會重送整份清單：a、b 已存在，不可被重新展開
    expect(newServerIds(new Set(["a", "b"]), [{ id: "a" }, { id: "b" }])).toEqual([]);
    expect(newServerIds(new Set(["a"]), [{ id: "a" }, { id: "c" }])).toEqual(["c"]);
    // 中斷連線後再連回來算新加入
    expect(newServerIds(new Set([]), [{ id: "a" }])).toEqual(["a"]);
  });
});
