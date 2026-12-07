import type { Column, ObjectRef, RowEdit, TableInfo } from "../../bindings/quill/internal/driver/models";
import { EditOp } from "../../bindings/quill/internal/driver/models";
import type { CellValue } from "../grid/format";

/** 編輯方格中的一列。original 是從資料庫讀到的值，values 是目前（可能已修改）的值。 */
export interface EditRow {
  original: CellValue[];
  values: CellValue[];
  dirty: Set<number>;
  isNew?: boolean;
  staged?: boolean;
}

/** WHERE 用的鍵：主鍵，沒有就用第一個唯一索引；都沒有則不能編輯（同 SSMS 的安全做法）。 */
export function keyColumns(info: TableInfo): string[] {
  if (info.primaryKey?.length) return info.primaryKey;
  return info.uniqueKeys?.[0] ?? [];
}

const BINARY = /^(var)?binary|^image|^blob|^timestamp|^rowversion|^geography|^geometry|^hierarchyid|^sql_variant/i;
/** 不能用「=」比較或比較不可靠的型別：原始值不放進 WHERE。 */
const NOT_COMPARABLE = /^(n?text|image|xml|float|real|double|blob|(var)?binary|geography|geometry|sql_variant)/i;

/** 每個結果欄位是否可編輯：IDENTITY、計算欄位、二進位與 timestamp 不可編輯。 */
export function editableColumns(info: TableInfo, columns: Column[]): boolean[] {
  return columns.map((c) => {
    const ci = info.columns?.find((x) => x.name === c.name);
    if (!ci) return false;
    return !ci.identity && !ci.computed && !BINARY.test(ci.type);
  });
}

/** 組出一筆變更。Key 取原始值；Original 只放被修改且可比較的欄位。 */
export function buildEdit(table: ObjectRef, columns: Column[], keys: string[], row: EditRow, op: EditOp, info: TableInfo): RowEdit {
  const idx = (name: string) => columns.findIndex((c) => c.name === name);
  const typeOf = (name: string) => info.columns?.find((c) => c.name === name)?.type ?? "";
  const e: RowEdit = { table, op };
  if (op !== EditOp.EditInsert) {
    e.key = {};
    for (const k of keys) e.key[k] = row.original[idx(k)] ?? null;
  }
  if (op === EditOp.EditDelete) return e;
  e.values = {};
  if (op === EditOp.EditUpdate) e.original = {};
  for (const col of row.dirty) {
    const name = columns[col].name;
    e.values[name] = row.values[col] ?? null;
    if (e.original && !keys.includes(name) && !NOT_COMPARABLE.test(typeOf(name))) e.original[name] = row.original[col] ?? null;
  }
  return e;
}

/** 自訂色彩是否為紅色系（正式機）。 */
export function isRedColor(color?: string): boolean {
  const m = /^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(color ?? "");
  if (!m) return false;
  const [r, g, b] = [m[1], m[2], m[3]].map((h) => parseInt(h, 16));
  return r >= 150 && g <= 110 && b <= 110;
}
