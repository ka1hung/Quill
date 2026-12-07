import { useSyncExternalStore } from "react";

export type ColorScheme = "light" | "dark";

const QUERY = "(prefers-color-scheme: dark)";

function media(): MediaQueryList | undefined {
  return typeof window !== "undefined" && typeof window.matchMedia === "function"
    ? window.matchMedia(QUERY)
    : undefined;
}

/** 目前系統的色彩配置。 */
export function getColorScheme(): ColorScheme {
  return media()?.matches ? "dark" : "light";
}

/** 訂閱系統色彩配置變更；回傳取消訂閱函式。 */
export function subscribeColorScheme(onChange: () => void): () => void {
  const mql = media();
  if (!mql) return () => {};
  mql.addEventListener("change", onChange);
  return () => mql.removeEventListener("change", onChange);
}

/**
 * 跟隨系統的深淺色。CSS 已透過 light-dark() 自動切換；
 * 這個 hook 給需要在 JS 端設定主題的元件（CodeMirror、Glide Data Grid）使用。
 */
export function useColorScheme(): ColorScheme {
  return useSyncExternalStore(subscribeColorScheme, getColorScheme, () => "light");
}
