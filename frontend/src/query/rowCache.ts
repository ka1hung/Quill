import type { CellValue } from "../grid/format";

export type Row = CellValue[];
export type FetchFn<T = Row> = (offset: number, limit: number) => Promise<T[]>;

export const PAGE_SIZE = 500;
/** 最多保留的頁數；超過時丟棄離目前可見範圍最遠的頁（不把整份結果放進記憶體／React state）。 */
export const MAX_PAGES = 60;

/**
 * 結果集的分頁快取。資料留在 Go 端，方格捲動到哪裡才取哪裡。
 * 取回的資料不放 React state，而是透過 onLoaded 訂閱通知方格重繪對應的列。
 */
export class RowCache<T = Row> {
  private pages = new Map<number, T[]>();
  private loading = new Set<number>();
  private lastVisible = 0;
  private available = 0;

  private listeners = new Set<(fromRow: number, toRow: number) => void>();

  constructor(private readonly fetch: FetchFn<T>) {}

  /** 訂閱分頁載入完成（方格據此重繪對應的列）；回傳取消訂閱函式。 */
  onLoaded(fn: (fromRow: number, toRow: number) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** Go 端可取得的列數增加時呼叫；最後一頁若不完整，丟棄以便重新取得。 */
  setAvailable(n: number): void {
    if (n === this.available) return;
    const lastPage = Math.floor(this.available / PAGE_SIZE);
    const page = this.pages.get(lastPage);
    if (page && page.length < PAGE_SIZE) this.pages.delete(lastPage);
    this.available = n;
  }

  get(row: number): T | undefined {
    const page = this.pages.get(Math.floor(row / PAGE_SIZE));
    return page?.[row % PAGE_SIZE];
  }

  /** 確保 [from, to) 範圍的列已載入或正在載入。 */
  ensure(from: number, to: number): void {
    this.lastVisible = from;
    const first = Math.floor(Math.max(0, from) / PAGE_SIZE);
    const last = Math.floor(Math.max(0, Math.min(to, this.available) - 1) / PAGE_SIZE);
    for (let p = first; p <= last; p++) {
      if (p * PAGE_SIZE >= this.available) break;
      if (this.pages.has(p) || this.loading.has(p)) continue;
      void this.load(p);
    }
  }

  private async load(p: number): Promise<void> {
    this.loading.add(p);
    try {
      const rows = await this.fetch(p * PAGE_SIZE, PAGE_SIZE);
      this.pages.set(p, rows);
      this.evict();
      this.listeners.forEach((fn) => fn(p * PAGE_SIZE, p * PAGE_SIZE + rows.length));
    } catch {
      // 結果已過期（重新執行）時忽略
    } finally {
      this.loading.delete(p);
    }
  }

  private evict(): void {
    if (this.pages.size <= MAX_PAGES) return;
    const center = Math.floor(this.lastVisible / PAGE_SIZE);
    const sorted = [...this.pages.keys()].sort((a, b) => Math.abs(b - center) - Math.abs(a - center));
    for (const p of sorted.slice(0, this.pages.size - MAX_PAGES)) this.pages.delete(p);
  }

  get pageCount(): number {
    return this.pages.size;
  }
}
