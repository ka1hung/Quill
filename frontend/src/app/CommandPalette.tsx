import { useMemo, useRef, useState } from "react";
import keymapJson from "../keymap/keymap.json";
import {
  detectPlatform,
  macCtrlEnabled,
  runCommand,
  setMacCtrlEnabled,
  shortcutLabel,
  useCommands,
  useModal,
  type Command,
} from "../keymap/keymap";
import { lookup, translate, useI18n } from "../i18n";
import { getSetting, setSetting, setHistorySkipPassword } from "./settings";

/** 不出現在指令面板的指令：對話框內部、游標移動類。 */
const HIDDEN = /^(dialog\.|editor\.box|palette\.open$)/;

export interface PaletteItem {
  cmd: Command;
  label: string;
  /** 另一語言的名稱，讓兩種語言都搜得到。 */
  alt: string;
  shortcut: string;
}

/** 依輸入文字篩選（名稱、英文名稱、指令代號皆可，不分大小寫；空白分隔的每個詞都要符合）。 */
export function filterItems(
  items: readonly PaletteItem[],
  query: string,
): PaletteItem[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [...items];
  return items.filter((it) => {
    const hay = `${it.label} ${it.alt} ${it.cmd}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

/** 指令面板（Windows Ctrl+Q、Mac Cmd+Shift+P）：搜尋並執行 keymap.json 中的指令。 */
export function CommandPalette({ onClose }: { onClose: () => void }) {
  const { t, locale } = useI18n();
  useModal();
  const platform = detectPlatform();
  // 開啟前的焦點：執行指令前還原，讓「只在編輯器生效」的指令照常作用
  const prevFocus = useRef(document.activeElement as HTMLElement | null);
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);

  const items = useMemo(() => {
    const other = locale === "en" ? "zh-TW" : "en";
    return (Object.keys(keymapJson) as (Command | "$comment")[])
      .filter((k): k is Command => k !== "$comment" && !HIDDEN.test(k))
      .filter((k) => k !== "settings.macCtrl" || platform === "mac")
      .map((cmd) => {
        let label = lookup(locale, `cmd.${cmd}`) ?? cmd;
        if (cmd === "settings.macCtrl")
          label += `：${macCtrlEnabled() ? t("palette.on") : t("palette.off")}`;
        if (cmd === "settings.cursorStatement")
          label += `：${getSetting("cursorStatement") ? t("palette.on") : t("palette.off")}`;
        if (cmd === "settings.historySkipPassword")
          label += `：${getSetting("historySkipPassword") ? t("palette.on") : t("palette.off")}`;
        if (cmd === "settings.autoUpdateCheck")
          label += `：${getSetting("autoUpdateCheck") ? t("palette.on") : t("palette.off")}`;
        return {
          cmd,
          label,
          alt: lookup(other, `cmd.${cmd}`) ?? "",
          shortcut: shortcutLabel(cmd, platform),
        };
      })
      .sort((a, b) => a.label.localeCompare(b.label, locale));
  }, [locale, platform, t]);
  const shown = filterItems(items, query);
  const current = Math.min(index, Math.max(shown.length - 1, 0));

  useCommands({ "dialog.cancel": onClose });

  const run = (cmd: Command) => {
    onClose();
    if (cmd === "settings.macCtrl") {
      setMacCtrlEnabled(!macCtrlEnabled());
      return;
    }
    if (cmd === "settings.cursorStatement") {
      setSetting("cursorStatement", !getSetting("cursorStatement"));
      return;
    }
    if (cmd === "settings.historySkipPassword") {
      setHistorySkipPassword(!getSetting("historySkipPassword"));
      return;
    }
    if (cmd === "settings.autoUpdateCheck") {
      setSetting("autoUpdateCheck", !getSetting("autoUpdateCheck"));
      return;
    }
    prevFocus.current?.focus();
    // 等焦點還原後（編輯器等元件依焦點註冊指令）再執行
    setTimeout(() => runCommand(cmd), 30);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/20 pt-[12vh]"
      role="dialog"
      aria-modal="true"
      onMouseDown={onClose}
    >
      <div
        className="w-[560px] max-w-[92vw] border border-border bg-surface shadow-xl"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <input
          autoFocus
          className="w-full border-b border-border bg-surface px-3 py-2 outline-none"
          placeholder={t("palette.placeholder")}
          aria-label={translate(locale, "cmd.palette.open")}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setIndex(0);
          }}
          onKeyDown={(e) => {
            // 清單內移動與確認（標準清單操作，不是全域快捷鍵）
            if (e.key === "ArrowDown")
              setIndex(Math.min(current + 1, shown.length - 1));
            else if (e.key === "ArrowUp") setIndex(Math.max(current - 1, 0));
            else if (e.key === "Enter" && shown[current])
              run(shown[current].cmd);
            else return;
            e.preventDefault();
          }}
        />
        <ul role="listbox" className="max-h-[50vh] overflow-y-auto py-1">
          {shown.map((it, i) => (
            <li
              key={it.cmd}
              role="option"
              aria-selected={i === current}
              className={`flex cursor-default items-center justify-between px-3 py-1 ${i === current ? "bg-selection" : "hover:bg-surface-alt"}`}
              onMouseEnter={() => setIndex(i)}
              onClick={() => run(it.cmd)}
            >
              <span className="truncate">{it.label}</span>
              {it.shortcut ? (
                <span className="ml-4 shrink-0 text-[11px] opacity-70">
                  {it.shortcut}
                </span>
              ) : null}
            </li>
          ))}
          {shown.length === 0 ? (
            <li className="px-3 py-1 text-fg-muted">{t("palette.empty")}</li>
          ) : null}
        </ul>
      </div>
    </div>
  );
}
