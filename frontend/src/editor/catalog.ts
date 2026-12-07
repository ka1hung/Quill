import type { SQLNamespace } from "@codemirror/lang-sql";
import type { CatalogObject } from "../../bindings/quill/internal/driver/models";

interface Completion {
  label: string;
  type: string;
  detail: string;
  info?: string;
}

/** 物件種類 → 補全清單顯示的說明（由呼叫端翻譯）。 */
export type KindLabel = (kind: string) => string;

/**
 * 把資料庫目錄轉成 CodeMirror lang-sql 的補全命名空間。
 * MSSQL 以「schema › 物件 › 資料行」分層，並以 dbo 為預設 schema（未寫 schema 的表名也能補欄位）；
 * SQLite 沒有 schema，物件直接放在最上層。別名（`FROM Orders o` 後的 `o.`）由 lang-sql 解析。
 */
export function buildNamespace(
  objs: readonly CatalogObject[],
  kindLabel: KindLabel,
  /** 查詢包的欄位中文名稱（欄名小寫 → 名稱），資料庫沒有說明時顯示。 */
  labels?: Record<string, string>,
): SQLNamespace {
  const top: Record<string, SQLNamespace> = {};
  for (const o of objs) {
    const columns: Completion[] = (o.columns ?? []).map((c) => {
      const info = c.description || labels?.[c.name.toLowerCase()];
      return { label: c.name, type: "property", detail: c.type, ...(info ? { info } : {}) };
    });
    const self: Completion = {
      label: o.name,
      type: o.kind === "procedure" || o.kind === "function" ? "function" : "type",
      detail: kindLabel(o.kind),
    };
    const node: SQLNamespace = { self, children: columns };
    if (o.schema) {
      const level = (top[o.schema] ??= {}) as Record<string, SQLNamespace>;
      level[o.name] = node;
    } else {
      top[o.name] = node;
    }
  }
  return top;
}

/** 依連線與資料庫快取目錄，同一資料庫的多個查詢視窗共用；Ctrl+Shift+R 清除後重新讀取。 */
const cache = new Map<string, Promise<CatalogObject[]>>();

export function cachedCatalog(key: string, load: () => Promise<CatalogObject[]>, refresh = false): Promise<CatalogObject[]> {
  let p = refresh ? undefined : cache.get(key);
  if (!p) {
    p = load();
    cache.set(key, p);
    // 讀取失敗不留在快取，下次再試
    p.catch(() => cache.delete(key));
  }
  return p;
}
