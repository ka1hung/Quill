/**
 * SSMS 內建快速鍵查詢（Alt+F1＝sp_help、Ctrl+1＝sp_who、Ctrl+2＝sp_lock）。
 * 物件名稱一律以參數傳入，不拼進 SQL。SQLite 沒有對應的系統程序：
 * Alt+F1 改列出資料表結構，Ctrl+1／Ctrl+2 不適用（回傳 undefined）。
 */
export function systemQuery(
  dialect: "sqlite" | "mssql",
  kind: "help" | "who" | "lock",
  object: string,
): { text: string; args?: Record<string, string> } | undefined {
  if (dialect === "mssql") {
    if (kind === "who") return { text: "EXEC sp_who" };
    if (kind === "lock") return { text: "EXEC sp_lock" };
    return object ? { text: "EXEC sp_help @objname", args: { objname: object } } : { text: "EXEC sp_help" };
  }
  if (kind !== "help") return undefined;
  if (!object) return { text: "SELECT type, name, tbl_name FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name" };
  // SQLite 不分 schema：取最後一段並去掉方括號／引號
  const last = object.split(".").pop() ?? object;
  const name = last.replace(/^[[`"]|[\]`"]$/g, "");
  return { text: "SELECT * FROM pragma_table_info(@objname)", args: { objname: name } };
}
