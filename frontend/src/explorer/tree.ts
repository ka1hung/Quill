import type { ServerNode } from "../../bindings/quill/internal/service";
import { ObjectKind, type $Object as DbObject, type ObjectRef } from "../../bindings/quill/internal/driver/models";
import type { MessageKey, TFunction } from "../i18n";

export interface TreeNode {
  key: string;
  serverId: string;
  ref: ObjectRef;
  label: string;
  hasChildren: boolean;
  depth: number;
  obj?: DbObject;
  server?: ServerNode;
}

type T = TFunction;

/**
 * 節點文字，與 SSMS 相同：
 * 資料夾 → 「資料表」等；資料行 → 「Id (PK, int, 非 Null)」；索引 → 「IX_x (唯一)」。
 */
export function nodeLabel(n: TreeNode, t: T): string {
  const kind = n.ref.kind;
  if (kind === ObjectKind.KindFolder) return t(`explorer.folder.${n.ref.folder ?? ""}` as MessageKey);
  const c = n.obj?.column;
  if (kind === ObjectKind.KindColumn && c) {
    const parts: string[] = [];
    if (c.pk) parts.push("PK");
    if (c.fk) parts.push("FK");
    if (c.type) parts.push(c.type);
    parts.push(c.nullable ? t("explorer.null") : t("explorer.notNull"));
    return `${n.label} (${parts.join(", ")})`;
  }
  if (kind === ObjectKind.KindIndex) return `${n.label} (${n.obj?.unique ? t("explorer.unique") : t("explorer.nonUnique")})`;
  return n.label;
}

const ICONS: Record<string, string> = {
  [ObjectKind.KindServer]: "🖥",
  [ObjectKind.KindDatabase]: "🛢",
  [ObjectKind.KindFolder]: "📁",
  [ObjectKind.KindTable]: "▦",
  [ObjectKind.KindView]: "◫",
  [ObjectKind.KindColumn]: "▫",
  [ObjectKind.KindKey]: "🔑",
  [ObjectKind.KindConstraint]: "✓",
  [ObjectKind.KindTrigger]: "⚡",
  [ObjectKind.KindIndex]: "≣",
  [ObjectKind.KindProcedure]: "⚙",
  [ObjectKind.KindFunction]: "ƒ",
};

export function nodeIcon(n: TreeNode): string {
  if (n.ref.kind === ObjectKind.KindColumn && n.obj?.column?.pk) return "🔑";
  return ICONS[n.ref.kind ?? ""] ?? "";
}

/** 以方括號引用識別項（SSMS 寫法；SQLite 也接受）。 */
export function bracket(name: string): string {
  return `[${name.replace(/]/g, "]]")}]`;
}

/**
 * 拖進查詢視窗時帶入的文字（同 SSMS）：
 * 資料表／檢視／程序／函數 → `[dbo].[名稱]`；資料行 → `[欄位]`；
 * 「資料行」資料夾 → 整串欄位 `[a], [b], [c]`（children 為已載入的資料行）；資料庫 → `[名稱]`。
 */
export function dragText(n: TreeNode, children?: TreeNode[]): string | undefined {
  const r = n.ref;
  switch (r.kind) {
    case ObjectKind.KindTable:
    case ObjectKind.KindView:
    case ObjectKind.KindProcedure:
    case ObjectKind.KindFunction:
      return r.schema ? `${bracket(r.schema)}.${bracket(r.name ?? n.label)}` : bracket(r.name ?? n.label);
    case ObjectKind.KindColumn:
    case ObjectKind.KindDatabase:
    case ObjectKind.KindIndex:
    case ObjectKind.KindTrigger:
    case ObjectKind.KindKey:
    case ObjectKind.KindConstraint:
      return bracket(r.name ?? n.label);
    case ObjectKind.KindFolder:
      if (r.folder === "columns" && children?.length) return children.map((c) => bracket(c.ref.name ?? c.label)).join(", ");
      return undefined;
  }
  return n.label;
}
