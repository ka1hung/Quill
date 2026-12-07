import { describe, expect, it, vi } from "vitest";
import {
  ObjectKind,
  ScriptKind,
} from "../../bindings/quill/internal/driver/models";
import { translate, type TFunction } from "../i18n";
import type { MenuItem } from "../app/menuItem";
import { buildMenu, type ExplorerActions } from "./menu";
import type { TreeNode } from "./tree";

const t: TFunction = (k, p) => translate("zh-TW", k, p);
const node = (kind: ObjectKind): TreeNode => ({
  key: "k",
  serverId: "s",
  ref: { kind, database: "db", schema: "dbo", name: "x" },
  label: "x",
  hasChildren: false,
  depth: 0,
});
const actions = (): ExplorerActions => {
  const fns: Record<string | symbol, unknown> = {};
  return new Proxy(fns, {
    get: (_, p) => (fns[p] ??= vi.fn()),
  }) as unknown as ExplorerActions;
};
const sub = (items: MenuItem[], label: string) =>
  items.find((i) => i.label === label)?.items ?? [];
const labels = (items: MenuItem[]) =>
  items.map((i) => (i.disabled ? `(${i.label})` : i.label));

describe("編寫為（同 SSMS）", () => {
  it("資料表：ALTER／EXECUTE 停用，含 DROP 和 CREATE、UPDATE、DELETE", () => {
    const menu = buildMenu(
      node(ObjectKind.KindTable),
      t,
      actions(),
      () => {},
      true,
    );
    expect(labels(sub(menu, "編寫資料表的指令碼為"))).toEqual([
      "CREATE 至",
      "(ALTER 至)",
      "DROP 至",
      "DROP 和 CREATE 至",
      "-",
      "SELECT 至",
      "INSERT 至",
      "UPDATE 至",
      "DELETE 至",
      "-",
      "(EXECUTE 至)",
    ]);
  });
  it("預存程序：CREATE OR ALTER 與 EXECUTE 至；SQLite 沒有 ALTER", () => {
    const menu = buildMenu(
      node(ObjectKind.KindProcedure),
      t,
      actions(),
      () => {},
      true,
    );
    expect(labels(sub(menu, "編寫預存程序的指令碼為"))).toEqual([
      "CREATE 至",
      "ALTER 至",
      "CREATE OR ALTER 至",
      "DROP 至",
      "DROP 和 CREATE 至",
      "-",
      "EXECUTE 至",
    ]);
    const view = buildMenu(
      node(ObjectKind.KindView),
      t,
      actions(),
      () => {},
      false,
    );
    expect(labels(sub(view, "編寫檢視的指令碼為")).slice(0, 3)).toEqual([
      "CREATE 至",
      "DROP 至",
      "DROP 和 CREATE 至",
    ]);
  });
  it("輸出目標：新查詢視窗、檔案、剪貼簿", () => {
    const a = actions();
    const n = node(ObjectKind.KindTable);
    const update = sub(
      sub(
        buildMenu(n, t, a, () => {}, true),
        "編寫資料表的指令碼為",
      ),
      "UPDATE 至",
    );
    expect(labels(update)).toEqual(["新增查詢編輯器視窗", "檔案...", "剪貼簿"]);
    update[1].onClick?.();
    expect(a.script).toHaveBeenCalledWith(n, ScriptKind.ScriptUpdate, "file");
  });
  it("資料庫：只有 MSSQL 有「編寫資料庫的指令碼為」", () => {
    const db = node(ObjectKind.KindDatabase);
    expect(
      labels(
        sub(
          buildMenu(db, t, actions(), () => {}, true),
          "編寫資料庫的指令碼為",
        ),
      ),
    ).toEqual(["CREATE 至", "DROP 至", "DROP 和 CREATE 至"]);
    expect(
      buildMenu(db, t, actions(), () => {}, false).some(
        (i) => i.label === "編寫資料庫的指令碼為",
      ),
    ).toBe(false);
  });
});
