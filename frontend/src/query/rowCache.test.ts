import { describe, expect, it, vi } from "vitest";
import { MAX_PAGES, PAGE_SIZE, RowCache } from "./rowCache";

function fakeFetch(total: number) {
  return vi.fn(async (offset: number, limit: number) => {
    const n = Math.max(0, Math.min(limit, total - offset));
    return Array.from({ length: n }, (_, i) => [offset + i]);
  });
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("RowCache", () => {
  it("loads pages on demand and notifies", async () => {
    const fetch = fakeFetch(2000);
    const loaded = vi.fn();
    const c = new RowCache(fetch);
    c.onLoaded(loaded);
    c.setAvailable(2000);
    c.ensure(0, 50);
    c.ensure(10, 60); // 不重複載入
    await flush();
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(c.get(42)).toEqual([42]);
    expect(c.get(PAGE_SIZE)).toBeUndefined();
    expect(loaded).toHaveBeenCalledWith(0, PAGE_SIZE);
  });

  it("does not fetch beyond available rows", async () => {
    const fetch = fakeFetch(10);
    const c = new RowCache(fetch);
    c.setAvailable(10);
    c.ensure(0, 5000);
    await flush();
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("refetches a partial last page when more rows arrive", async () => {
    let total = 100;
    const fetch = vi.fn(async (offset: number, limit: number) =>
      Array.from({ length: Math.max(0, Math.min(limit, total - offset)) }, (_, i) => [offset + i]),
    );
    const c = new RowCache(fetch);
    c.setAvailable(100);
    c.ensure(0, 200);
    await flush();
    expect(c.get(150)).toBeUndefined();
    total = 300;
    c.setAvailable(300);
    c.ensure(0, 300);
    await flush();
    expect(c.get(150)).toEqual([150]);
  });

  it("evicts far pages to bound memory", async () => {
    const total = PAGE_SIZE * (MAX_PAGES + 10);
    const c = new RowCache(fakeFetch(total));
    c.setAvailable(total);
    for (let p = 0; p < MAX_PAGES + 10; p++) {
      c.ensure(p * PAGE_SIZE, p * PAGE_SIZE + 10);
      await flush();
    }
    expect(c.pageCount).toBeLessThanOrEqual(MAX_PAGES);
    expect(c.get(total - 1)).toBeDefined();
    expect(c.get(0)).toBeUndefined();
  });
});
