import { useEffect, useRef } from "react";
import keymapJson from "./keymap.json";

/** keymap.json 中定義的指令名稱。 */
export type Command = Exclude<keyof typeof keymapJson, "$comment">;

interface Entry {
  win: string[];
  mac?: string[];
  /** 只在焦點位於 data-keymap-context="<when>" 的區域內生效。 */
  when?: string;
}

export type Platform = "win" | "mac";

export function detectPlatform(): Platform {
  const nav = typeof navigator !== "undefined" ? navigator : undefined;
  const p = (nav as { userAgentData?: { platform?: string } } | undefined)?.userAgentData?.platform ?? nav?.platform ?? "";
  return /mac/i.test(p) ? "mac" : "win";
}

const MOD_ORDER = ["Ctrl", "Cmd", "Alt", "Shift"] as const;

/** 把 "shift+ctrl+e" 之類的寫法正規化為 "Ctrl+Shift+E"。 */
export function normalizeCombo(combo: string): string {
  const parts = combo.split("+").map((p) => p.trim()).filter(Boolean);
  // 支援 "Cmd+." 這種以符號結尾的組合；"Ctrl++" 不支援
  const mods = new Set<string>();
  let key = "";
  for (const raw of parts) {
    const p = raw.toLowerCase();
    if (p === "ctrl" || p === "control") mods.add("Ctrl");
    else if (p === "cmd" || p === "meta" || p === "command") mods.add("Cmd");
    else if (p === "alt" || p === "option") mods.add("Alt");
    else if (p === "shift") mods.add("Shift");
    else key = raw.length === 1 ? raw.toUpperCase() : raw[0].toUpperCase() + raw.slice(1);
  }
  return [...MOD_ORDER.filter((m) => mods.has(m)), key].join("+");
}

/** 和弦鍵（SSMS 的 "Ctrl+K, Ctrl+C"）以逗號分隔各段，每段個別正規化。 */
export function normalizeChord(chord: string): string {
  return chord
    // 段與段之間是「逗號＋空白」；"Ctrl+Shift+," 結尾的逗號是按鍵本身
    .split(/,\s+/)
    .filter(Boolean)
    .map(normalizeCombo)
    .join(", ");
}

/**
 * 平台上實際綁定的組合鍵。Mac 未指定時：每個 Ctrl 組合各產生 Cmd 版，
 * macCtrl 為 true（預設）時 Ctrl 原版也保留；關閉後 Ctrl 交還給 macOS 的 Emacs 式游標鍵。
 */
export function bindingsFor(entry: Entry, platform: Platform, macCtrl = true): string[] {
  if (platform === "win") return entry.win.map(normalizeChord);
  if (entry.mac) return entry.mac.map(normalizeChord);
  const out: string[] = [];
  for (const c of entry.win.map(normalizeChord)) {
    if (c.includes("Ctrl")) {
      out.push(normalizeChord(c.replaceAll("Ctrl", "Cmd")));
      if (macCtrl) out.push(c);
    } else out.push(c);
  }
  return [...new Set(out)];
}

const MAC_CTRL_KEY = "quill.macCtrlBindings";

/** Mac 上是否同時綁定 Ctrl 原版快捷鍵（設定，預設開啟）。 */
export function macCtrlEnabled(): boolean {
  try {
    return localStorage.getItem(MAC_CTRL_KEY) !== "0";
  } catch {
    return true;
  }
}

export function setMacCtrlEnabled(on: boolean): void {
  try {
    localStorage.setItem(MAC_CTRL_KEY, on ? "1" : "0");
  } catch {
    /* 無法儲存時只影響本次 */
  }
  reinstall?.();
}

let reinstall: (() => void) | undefined;

const CODE_KEYS: Record<string, string> = {
  Period: ".",
  Comma: ",",
  Slash: "/",
  Backslash: "\\",
  Minus: "-",
  Equal: "=",
  Semicolon: ";",
  Quote: "'",
  BracketLeft: "[",
  BracketRight: "]",
  Backquote: "`",
  Pause: "Pause",
  Space: "Space",
};

/** 由鍵盤事件組出組合鍵字串。以 code 判斷按鍵，不受鍵盤配置與 Shift／Option 影響。 */
export function comboFromEvent(e: Pick<KeyboardEvent, "code" | "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): string {
  let key: string;
  if (/^Key[A-Z]$/.test(e.code)) key = e.code.slice(3);
  else if (/^Digit\d$/.test(e.code)) key = e.code.slice(5);
  else if (/^Numpad\d$/.test(e.code)) key = e.code.slice(6);
  else if (CODE_KEYS[e.code]) key = CODE_KEYS[e.code];
  else if (e.key === "Cancel") key = "Pause"; // Ctrl+Break 在部分瀏覽器回報為 Cancel
  else key = e.key.length === 1 ? e.key.toUpperCase() : e.key;
  const mods: string[] = [];
  if (e.ctrlKey) mods.push("Ctrl");
  if (e.metaKey) mods.push("Cmd");
  if (e.altKey) mods.push("Alt");
  if (e.shiftKey) mods.push("Shift");
  return [...mods, key].join("+");
}

const entries = Object.entries(keymapJson).filter(([k]) => k !== "$comment") as [Command, Entry][];

/** 建立組合鍵 → 指令的對照表。 */
export function buildLookup(platform: Platform, when?: string, macCtrl = true): Map<string, Command> {
  const map = new Map<string, Command>();
  for (const [cmd, entry] of entries) {
    if (entry.when !== when) continue;
    for (const combo of bindingsFor(entry, platform, macCtrl)) map.set(combo, cmd);
  }
  return map;
}

/** 顯示在工具提示與選單上的快捷鍵文字（取第一組）。 */
export function shortcutLabel(cmd: Command, platform: Platform = detectPlatform()): string {
  const entry = (keymapJson as unknown as Record<string, Entry>)[cmd];
  return formatCombo(bindingsFor(entry, platform)[0] ?? "", platform);
}

/** 組合鍵的顯示文字：Mac 用 ⌘⌥⇧⌃ 符號。 */
export function formatCombo(combo: string, platform: Platform = detectPlatform()): string {
  return platform === "mac" ? combo.replaceAll("Cmd", "⌘").replaceAll("Alt", "⌥").replaceAll("Shift", "⇧").replaceAll("Ctrl", "⌃") : combo;
}

/** 快速鍵說明頁用：每個有綁定的指令與其所有組合鍵、生效範圍。 */
export function allShortcuts(platform: Platform = detectPlatform(), macCtrl = macCtrlEnabled()): { cmd: Command; combos: string[]; when?: string }[] {
  return entries
    .map(([cmd, entry]) => ({ cmd, combos: bindingsFor(entry, platform, macCtrl), when: entry.when }))
    .filter((x) => x.combos.length > 0);
}

type Handler = () => void;
const handlers = new Map<Command, Handler[]>();

/** 開著的對話框數量。有對話框時只處理 dialog.* 指令，其他快捷鍵不會作用到背後的視窗。 */
let modalDepth = 0;

/** 元件掛載期間標示為對話框（模式化）。 */
export function useModal(active = true): void {
  useEffect(() => {
    if (!active) return;
    modalDepth++;
    return () => {
      modalDepth--;
    };
  }, [active]);
}

/** 和弦鍵按下第一段後等待第二段（SSMS 會在狀態列提示）；供介面顯示。 */
export const chordState = {
  pending: "",
  listeners: new Set<() => void>(),
  set(v: string) {
    this.pending = v;
    this.listeners.forEach((fn) => fn());
  },
};

const MODIFIER_KEYS = new Set(["Control", "Shift", "Alt", "Meta", "AltGraph", "CapsLock"]);

/** 由頂層呼叫一次：在擷取階段攔截快捷鍵（先於 CodeMirror 等元件）。 */
export function installKeymap(platform: Platform = detectPlatform()): () => void {
  let lookup = new Map<string, Command>();
  let contexts = new Map<string, Map<string, Command>>();
  let prefixes = new Set<string>();
  const build = () => {
    const macCtrl = macCtrlEnabled();
    lookup = buildLookup(platform, undefined, macCtrl);
    contexts = new Map();
    for (const [, entry] of entries) {
      if (entry.when && !contexts.has(entry.when)) contexts.set(entry.when, buildLookup(platform, entry.when, macCtrl));
    }
    prefixes = new Set();
    for (const m of [lookup, ...contexts.values()]) for (const k of m.keys()) if (k.includes(", ")) prefixes.add(k.split(", ")[0]);
  };
  build();
  reinstall = build;
  const onKey = (e: KeyboardEvent) => {
    if (MODIFIER_KEYS.has(e.key)) return;
    let combo = comboFromEvent(e);
    const target = e.target instanceof Element ? e.target : document.activeElement;
    const ctx = target?.closest("[data-keymap-context]")?.getAttribute("data-keymap-context") ?? "";
    if (chordState.pending) {
      combo = `${chordState.pending}, ${combo}`;
      chordState.set("");
      // 和弦第二段不是任何指令時吞掉這個按鍵（同 SSMS）
      e.preventDefault();
      e.stopPropagation();
    } else if (prefixes.has(combo) && modalDepth === 0) {
      e.preventDefault();
      e.stopPropagation();
      chordState.set(combo);
      return;
    }
    const cmd = contexts.get(ctx)?.get(combo) ?? lookup.get(combo);
    if (!cmd) return;
    if (modalDepth > 0 && !cmd.startsWith("dialog.")) return;
    const stack = handlers.get(cmd);
    const handler = stack?.[stack.length - 1];
    if (!handler) return;
    e.preventDefault();
    e.stopPropagation();
    handler();
  };
  window.addEventListener("keydown", onKey, true);
  return () => {
    window.removeEventListener("keydown", onKey, true);
    reinstall = undefined;
  };
}

/** 直接執行指令（工具列按鈕、選單使用）。 */
export function runCommand(cmd: Command): boolean {
  const stack = handlers.get(cmd);
  const handler = stack?.[stack.length - 1];
  if (!handler) return false;
  handler();
  return true;
}

/** 元件掛載期間註冊指令處理函式；後註冊者優先。 */
export function useCommands(map: Partial<Record<Command, Handler>>, active = true): void {
  const ref = useRef(map);
  useEffect(() => {
    ref.current = map;
  });
  useEffect(() => {
    if (!active) return;
    const cmds = Object.keys(ref.current) as Command[];
    const wrappers = cmds.map((cmd) => {
      const w: Handler = () => ref.current[cmd]?.();
      const stack = handlers.get(cmd) ?? [];
      stack.push(w);
      handlers.set(cmd, stack);
      return [cmd, w] as const;
    });
    return () => {
      for (const [cmd, w] of wrappers) {
        const stack = handlers.get(cmd);
        if (stack) handlers.set(cmd, stack.filter((x) => x !== w));
      }
    };
  }, [active]);
}
