/** 查詢視窗頁籤文字（純函式，方便測試）。 */
export interface TabConn {
  driver: string;
  server: string;
  database: string;
  user?: string;
}

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p;
}

/**
 * full：SSMS 預設格式「SQLQuery1.sql - 伺服器.資料庫 (登入)*」，滑鼠停留提示一律用這個。
 * short：頁籤預設只顯示「檔名 - 資料庫」（SQLite 顯示資料庫檔名），伺服器與登入在狀態列看得到。
 * 對應 SSMS「選項 › 文字編輯器 › 編輯器索引標籤和狀態列 › 索引標籤文字」可關掉伺服器／登入名稱。
 */
export function tabCaption(
  name: string,
  conn: TabConn | undefined,
  dirty: boolean,
  notConnected: string,
): { short: string; full: string } {
  const star = dirty ? "*" : "";
  if (!conn) {
    const s = `${name} - ${notConnected}${star}`;
    return { short: s, full: s };
  }
  const server = conn.driver === "sqlite" ? baseName(conn.server) : conn.server;
  const full = `${name} - ${server}.${conn.database}${conn.user ? ` (${conn.user})` : ""}${star}`;
  const db = conn.driver === "sqlite" ? server : conn.database;
  return { short: `${name} - ${db}${star}`, full };
}
