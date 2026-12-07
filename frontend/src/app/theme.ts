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

/** 需要在 JS 端設定顏色的元件（方格、編輯器）使用的調色盤；與 index.css 的 token 一致。 */
export interface Palette {
  surface: string;
  surfaceAlt: string;
  chrome: string;
  border: string;
  fg: string;
  fgMuted: string;
  accent: string;
  selection: string;
  nullBg: string;
  keyword: string;
  string: string;
  comment: string;
  number: string;
  func: string;
  operator: string;
}

const LIGHT: Palette = {
  surface: "#ffffff",
  surfaceAlt: "#f3f3f3",
  chrome: "#eeeef2",
  border: "#cccedb",
  fg: "#1e1e1e",
  fgMuted: "#6d6d6d",
  accent: "#007acc",
  selection: "#cce8ff",
  nullBg: "#ffffe1",
  // SSMS 預設語法色彩
  keyword: "#0000ff",
  string: "#ff0000",
  comment: "#008000",
  number: "#000000",
  func: "#ff00ff",
  operator: "#808080",
};

const DARK: Palette = {
  surface: "#2b2d30",
  surfaceAlt: "#313338",
  chrome: "#3a3d42",
  border: "#50535a",
  fg: "#e0e2e6",
  fgMuted: "#a9adb3",
  accent: "#3794ff",
  selection: "#2f5b88",
  nullBg: "#5a5a34",
  keyword: "#569cd6",
  string: "#ce9178",
  comment: "#6a9955",
  number: "#b5cea8",
  func: "#dcdcaa",
  operator: "#b4b4b4",
};

export function palette(scheme: ColorScheme): Palette {
  return scheme === "dark" ? DARK : LIGHT;
}
