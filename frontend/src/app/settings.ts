/** 本機開關設定（存在 localStorage，與連線設定無關）。 */
export type BoolSetting = "cursorStatement";

const KEYS: Record<BoolSetting, { key: string; default: boolean }> = {
  // Ctrl+Shift+E 只執行游標所在語句（加值功能，可關閉）
  cursorStatement: { key: "quill.cursorStatement", default: true },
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

export function setSetting(name: BoolSetting, on: boolean): void {
  try {
    localStorage.setItem(KEYS[name].key, on ? "1" : "0");
  } catch {
    /* 無法儲存時只影響本次 */
  }
}
