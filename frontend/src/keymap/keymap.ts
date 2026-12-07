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

/** 平台上實際綁定的組合鍵。Mac 未指定時：每個 Ctrl 組合各產生 Cmd 版，Ctrl 原版也保留。 */
export function bindingsFor(entry: Entry, platform: Platform): string[] {
  if (platform === "win") return entry.win.map(normalizeCombo);
  if (entry.mac) return entry.mac.map(normalizeCombo);
  const out: string[] = [];
  for (const c of entry.win.map(normalizeCombo)) {
    if (c.includes("Ctrl")) out.push(normalizeCombo(c.replace("Ctrl", "Cmd")));
    out.push(c);
  }
  return [...new Set(out)];
}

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
export function buildLookup(platform: Platform, when?: string): Map<string, Command> {
  const map = new Map<string, Command>();
  for (const [cmd, entry] of entries) {
    if (entry.when !== when) continue;
    for (const combo of bindingsFor(entry, platform)) map.set(combo, cmd);
  }
  return map;
}

/** 顯示在工具提示與選單上的快捷鍵文字（取第一組）。 */
export function shortcutLabel(cmd: Command, platform: Platform = detectPlatform()): string {
  const entry = (keymapJson as unknown as Record<string, Entry>)[cmd];
  const first = bindingsFor(entry, platform)[0] ?? "";
  return platform === "mac" ? first.replace("Cmd", "⌘").replace("Alt", "⌥").replace("Shift", "⇧").replace("Ctrl", "⌃") : first;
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

/** 由頂層呼叫一次：在擷取階段攔截快捷鍵（先於 CodeMirror 等元件）。 */
export function installKeymap(platform: Platform = detectPlatform()): () => void {
  const lookup = buildLookup(platform);
  const contexts = new Map<string, Map<string, Command>>();
  for (const [, entry] of entries) {
    if (entry.when && !contexts.has(entry.when)) contexts.set(entry.when, buildLookup(platform, entry.when));
  }
  const onKey = (e: KeyboardEvent) => {
    const combo = comboFromEvent(e);
    const target = e.target instanceof Element ? e.target : document.activeElement;
    const ctx = target?.closest("[data-keymap-context]")?.getAttribute("data-keymap-context") ?? "";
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
  return () => window.removeEventListener("keydown", onKey, true);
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
