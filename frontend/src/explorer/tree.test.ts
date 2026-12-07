import { describe, expect, it } from "vitest";
import { ObjectKind, FolderKind } from "../../bindings/quill/internal/driver/models";
import { translate, type TFunction } from "../i18n";
import { nodeLabel, type TreeNode } from "./tree";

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
