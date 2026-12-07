import { HistoryService } from "../../bindings/quill/internal/service";

/** 本機開關設定（存在 localStorage，與連線設定無關）。 */
export type BoolSetting = "cursorStatement" | "historySkipPassword" | "autoUpdateCheck";

const KEYS: Record<BoolSetting, { key: string; default: boolean }> = {
  // Ctrl+Shift+E 只執行游標所在語句（加值功能，可關閉）
  cursorStatement: { key: "quill.cursorStatement", default: true },
  // 查詢歷史不記錄含 PASSWORD 的語句（避免密碼落地）
  historySkipPassword: { key: "quill.historySkipPassword", default: true },
  // 啟動時檢查 GitHub Releases 是否有新版（只通知，不自動安裝）
  autoUpdateCheck: { key: "quill.autoUpdateCheck", default: true },
};

export function getSetting(name: BoolSetting): boolean {
  const { key, default: def } = KEYS[name];
  try {
    const v = localStorage.getItem(key);
    return v === null ? def : v === "1";
  } catch {
    return def;
  }
}

/** 「不記錄含 PASSWORD 的語句」：存在本機並同步到 Go 端（程式啟動時也同步一次）。 */
export function setHistorySkipPassword(on: boolean): void {
  setSetting("historySkipPassword", on);
  void HistoryService.SetSkipPassword(on).catch(() => undefined);
}

export function syncHistorySettings(): void {
  void HistoryService.SetSkipPassword(getSetting("historySkipPassword")).catch(
    () => undefined,
  );
}

export function setSetting(name: BoolSetting, on: boolean): void {
  try {
    localStorage.setItem(KEYS[name].key, on ? "1" : "0");
  } catch {
    /* 無法儲存時只影響本次 */
  }
}
