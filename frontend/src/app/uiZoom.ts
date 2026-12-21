import { AppService } from "../../bindings/quill/internal/service";

/**
 * 介面縮放：整個視窗（物件總管、結果方格、選單、對話框）一起放大縮小，
 * 由 WebView 原生整頁縮放實作（會重新排版，不是放大鏡）。查詢編輯器另有自己的縮放（同 SSMS），兩者相乘。
 */
export const UI_ZOOM_STEPS = [50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300];
const KEY = "quill.uiZoom";

export function nextUiZoom(cur: number, dir: 1 | -1): number {
  if (dir > 0) return UI_ZOOM_STEPS.find((z) => z > cur) ?? UI_ZOOM_STEPS[UI_ZOOM_STEPS.length - 1];
  return [...UI_ZOOM_STEPS].reverse().find((z) => z < cur) ?? UI_ZOOM_STEPS[0];
}

/** 存檔值不合法時回到 100%；合法但不在級距上的值（例如手動改過）限制在範圍內。 */
export function parseUiZoom(v: string | null): number {
  const n = Number(v);
  if (!v || !Number.isFinite(n) || n <= 0) return 100;
  return Math.min(UI_ZOOM_STEPS[UI_ZOOM_STEPS.length - 1], Math.max(UI_ZOOM_STEPS[0], Math.round(n)));
}

let current = 100;
const listeners = new Set<() => void>();

export function getUiZoom(): number {
  return current;
}

export function subscribeUiZoom(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function setUiZoom(pct: number): void {
  current = parseUiZoom(String(pct));
  try {
    localStorage.setItem(KEY, String(current));
  } catch {
    /* 無法儲存時只影響本次 */
  }
  void AppService.SetZoom(current / 100).catch(() => undefined);
  listeners.forEach((fn) => fn());
}

/** 啟動時套用上次的縮放。 */
export function restoreUiZoom(): void {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem(KEY);
  } catch {
    /* 沒有 localStorage 就用 100% */
  }
  current = parseUiZoom(saved);
  if (current !== 100) void AppService.SetZoom(current / 100).catch(() => undefined);
}
