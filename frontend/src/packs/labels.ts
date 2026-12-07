import { useEffect, useSyncExternalStore } from "react";
import { PackService } from "../../bindings/quill/internal/service";
import type { Pack } from "../../bindings/quill/internal/service/models";

/** 連線種類 → 欄名（小寫）→ 中文名稱。 */
export type PackLabels = Record<string, Record<string, string>>;

/**
 * 從查詢包的 columns 彙整欄位中文名稱（SQLite 沒有 MS_Description，以此作為欄位說明）。
 * 同一欄名在多個查詢包出現時，以先載入的為準。
 */
export function collectLabels(packs: readonly Pack[]): PackLabels {
  const out: PackLabels = {};
  for (const p of packs) {
    const m = (out[p.driver] ??= {});
    for (const q of p.queries ?? []) {
      for (const [col, label] of Object.entries(q.columns ?? {})) {
        const k = col.toLowerCase();
        if (label && !(k in m)) m[k] = label;
      }
    }
  }
  return out;
}

let labels: PackLabels = {};
let loading = false;
let loaded = false;
const listeners = new Set<() => void>();

/** 以目前的查詢包更新欄位中文名稱（查詢按鈕面板重新讀取清單後呼叫）。 */
export function updatePackLabels(packs: readonly Pack[]): void {
  labels = collectLabels(packs);
  loaded = true;
  listeners.forEach((fn) => fn());
}

/** 重新讀取查詢包。 */
export function refreshPackLabels(): void {
  if (loading) return;
  loading = true;
  void PackService.List()
    .then((packs) => {
      labels = collectLabels(packs ?? []);
      listeners.forEach((fn) => fn());
    })
    .catch(() => undefined)
    .finally(() => {
      loading = false;
      loaded = true;
    });
}

const subscribe = (fn: () => void) => {
  listeners.add(fn);
  return () => listeners.delete(fn);
};

/** 查詢包的欄位中文名稱；第一次使用時載入。 */
export function usePackLabels(): PackLabels {
  useEffect(() => {
    if (!loaded) refreshPackLabels();
  }, []);
  return useSyncExternalStore(subscribe, () => labels);
}

/** 欄位說明：資料庫的說明（MS_Description）優先，沒有時用查詢包的中文名稱。 */
export function describeColumn(
  pack: PackLabels,
  driver: string | undefined,
  column: string,
  dbDescription?: string,
): string {
  return (
    dbDescription || (driver ? pack[driver]?.[column.toLowerCase()] : "") || ""
  );
}
