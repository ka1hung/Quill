/** 前端收到的儲存格值（對應 Go 端 driver.Normalize）。 */
export interface BlobValue {
  $t: "blob";
  hex: string;
  len: number;
}
export type CellValue = null | string | number | boolean | BlobValue;

export type CellKind = "null" | "number" | "text" | "blob";

export interface FormattedCell {
  kind: CellKind;
  text: string;
  /** 複製用的完整值（文字不含換行替換）。 */
  copy: string;
}

export function isBlob(v: unknown): v is BlobValue {
  return typeof v === "object" && v !== null && (v as BlobValue).$t === "blob";
}

const NUMERIC_TYPES = /^(INT|INTEGER|BIGINT|SMALLINT|TINYINT|DECIMAL|NUMERIC|MONEY|SMALLMONEY|FLOAT|REAL|DOUBLE)/i;

/** 依資料庫型別判斷是否為數值欄（靠右對齊）。 */
export function isNumericType(dbType: string): boolean {
  return NUMERIC_TYPES.test(dbType.trim());
}

/**
 * 方格顯示文字：
 * - NULL 顯示 "NULL"（另以淡黃底標示）
 * - BLOB 顯示 0x 加前 32 bytes 十六進位，超過時加 …，並附長度
 * - bit／布林顯示 1／0（同 SSMS）
 * - 文字中的換行在方格中以空白顯示
 */
export function formatCell(v: CellValue | undefined, bytesLabel: (len: number) => string): FormattedCell {
  if (v === null || v === undefined) return { kind: "null", text: "NULL", copy: "NULL" };
  if (isBlob(v)) {
    const more = v.len * 2 > v.hex.length ? "…" : "";
    const text = `0x${v.hex}${more} ${bytesLabel(v.len)}`;
    return { kind: "blob", text, copy: `0x${v.hex}${more}` };
  }
  if (typeof v === "boolean") {
    const s = v ? "1" : "0";
    return { kind: "number", text: s, copy: s };
  }
  if (typeof v === "number") {
    const s = String(v);
    return { kind: "number", text: s, copy: s };
  }
  return { kind: "text", text: v.replace(/\r\n|\r|\n|\t/g, " "), copy: v };
}

/** Go time.Duration（奈秒）格式化為 SSMS 狀態列的 00:00:00。 */
/** 單句耗時：未滿 1 秒顯示毫秒，否則顯示秒（小數 3 位）。 */
export function formatDuration(ns: number): string {
  const ms = ns / 1e6;
  if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`;
  return `${(ms / 1000).toFixed(3)} s`;
}

export function formatElapsed(ns: number): string {
  const total = Math.floor(ns / 1e9);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return [h, m, s].map((n) => String(n).padStart(2, "0")).join(":");
}
