import { useSyncExternalStore } from "react";

export interface PropertyItem {
  name: string;
  value: string;
}

/** 屬性視窗（F4）的內容：選取的物件屬性，或選取儲存格的完整內容。 */
export interface PropertiesContent {
  title: string;
  items?: PropertyItem[];
  /** 儲存格完整內容；JSON 會格式化 */
  text?: string;
}

let current: PropertiesContent | undefined;
const listeners = new Set<() => void>();

export function setProperties(c: PropertiesContent | undefined): void {
  current = c;
  listeners.forEach((fn) => fn());
}

export function useProperties(): PropertiesContent | undefined {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => current,
  );
}

/** JSON 文字格式化（縮排 2）；不是 JSON 時原樣回傳。 */
export function prettyText(s: string): string {
  const trimmed = s.trim();
  if (!(trimmed.startsWith("{") || trimmed.startsWith("["))) return s;
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return s;
  }
}
