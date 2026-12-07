import type { PackParam } from "../../bindings/quill/internal/service/models";

const pad = (n: number) => String(n).padStart(2, "0");

/** 表單欄位的預設值：date 的 today、datetime 的 now 換成目前的本機日期時間。 */
export function defaultValue(p: PackParam, now = new Date()): string {
  const d = p.default ?? "";
  const day = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
  if (p.type === "date" && d.toLowerCase() === "today") return day;
  if (p.type === "datetime" && d.toLowerCase() === "now")
    return `${day}T${pad(now.getHours())}:${pad(now.getMinutes())}`;
  if (p.type === "bool") return d === "true" || d === "1" ? "1" : "0";
  return d;
}

export type ArgsResult =
  | { ok: true; args: Record<string, string | null> }
  | { ok: false; param: PackParam; reason: "required" | "number" };

/**
 * 把表單值轉成具名參數（@名稱 → 值）。值以參數傳給資料庫，不會拼進 SQL。
 * 空白的選填欄位傳 NULL；datetime 的 T 換成空白（SQL Server 與 SQLite 都接受）。
 */
export function buildArgs(
  params: PackParam[],
  values: Record<string, string>,
): ArgsResult {
  const args: Record<string, string | null> = {};
  for (const p of params) {
    const v = (values[p.name] ?? "").trim();
    if (!v && p.type !== "bool") {
      if (p.required) return { ok: false, param: p, reason: "required" };
      args[p.name] = null;
      continue;
    }
    if (p.type === "number" && !/^-?\d+(\.\d+)?$/.test(v))
      return { ok: false, param: p, reason: "number" };
    args[p.name] =
      p.type === "datetime"
        ? v.replace("T", " ")
        : p.type === "bool"
          ? v === "1"
            ? "1"
            : "0"
          : v;
  }
  return { ok: true, args };
}
