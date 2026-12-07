import { useMemo, useState } from "react";
import {
  allShortcuts,
  detectPlatform,
  formatCombo,
  useCommands,
  useModal,
  type Command,
} from "../keymap/keymap";
import { lookup, useI18n } from "../i18n";

/** 生效範圍的顯示順序：全域在前，其餘依 keymap.json 的 when。 */
const CONTEXTS = [undefined, "editor", "grid", "editgrid", "explorer"] as const;

export interface ShortcutRow {
  cmd: Command;
  label: string;
  /** 另一語言的名稱，兩種語言都搜得到 */
  alt: string;
  combos: string[];
  when?: string;
}

/** 依文字篩選：比對指令名稱（兩種語言）、代號與按鍵文字；空白分隔的每個詞都要符合。 */
export function filterShortcuts(
  rows: readonly ShortcutRow[],
  query: string,
): ShortcutRow[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [...rows];
  return rows.filter((r) => {
    const hay =
      `${r.label} ${r.alt} ${r.cmd} ${r.combos.join(" ")}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

function Keys({ combo }: { combo: string }) {
  // 和弦鍵「Ctrl+K, Ctrl+C」分段顯示
  return (
    <span className="inline-flex items-center gap-1">
      {combo.split(", ").map((part, i) => (
        <span key={i} className="inline-flex items-center gap-1">
          {i > 0 ? <span className="text-fg-muted">,</span> : null}
          <kbd className="rounded border border-border bg-surface-alt px-1.5 py-px font-sans text-[11px]">
            {part}
          </kbd>
        </span>
      ))}
    </span>
  );
}

/** 鍵盤快速鍵說明（F1；Mac ⌘?）：列出 keymap.json 所有已綁定的快速鍵，可搜尋。 */
export function ShortcutsDialog({ onClose }: { onClose: () => void }) {
  const { t, locale } = useI18n();
  useModal();
  useCommands({ "dialog.cancel": onClose });
  const platform = detectPlatform();
  const [query, setQuery] = useState("");

  const rows = useMemo(() => {
    const other = locale === "en" ? "zh-TW" : "en";
    return allShortcuts(platform).map(({ cmd, combos, when }): ShortcutRow => ({
      cmd,
      label: lookup(locale, `cmd.${cmd}`) ?? cmd,
      alt: lookup(other, `cmd.${cmd}`) ?? "",
      combos: combos.map((c) =>
        c
          .split(", ")
          .map((p) => formatCombo(p, platform))
          .join(", "),
      ),
      when,
    }));
  }, [locale, platform]);
  const shown = filterShortcuts(rows, query);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/20"
      role="dialog"
      aria-modal="true"
      aria-label={t("keys.title")}
      onMouseDown={onClose}
    >
      <div
        className="flex max-h-[85vh] w-[640px] max-w-[94vw] flex-col border border-border bg-surface text-[13px] shadow-xl"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-border bg-chrome px-3 py-2">
          <span className="font-semibold">{t("keys.title")}</span>
          <button
            className="px-1 opacity-60 hover:opacity-100"
            title={t("keys.close")}
            onClick={onClose}
          >
            ×
          </button>
        </div>
        <input
          autoFocus
          className="border-b border-border bg-surface px-3 py-2 outline-none"
          placeholder={t("keys.search")}
          aria-label={t("keys.search")}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <div className="min-h-0 flex-1 overflow-y-auto px-3 py-2">
          {CONTEXTS.map((ctx) => {
            const list = shown
              .filter((r) => r.when === ctx)
              .sort((a, b) => a.label.localeCompare(b.label, locale));
            if (!list.length) return null;
            return (
              <section key={ctx ?? "global"} className="mb-3">
                <h3 className="mb-1 border-b border-border pb-0.5 text-[12px] font-semibold text-fg-muted">
                  {ctx ? t(`keys.ctx.${ctx}`) : t("keys.global")}
                </h3>
                <table className="w-full">
                  <tbody>
                    {list.map((r) => (
                      <tr key={r.cmd} className="hover:bg-surface-alt">
                        <td className="py-0.5 pr-4">{r.label}</td>
                        <td className="py-0.5 text-right">
                          <span className="inline-flex flex-wrap justify-end gap-2">
                            {r.combos.map((c) => (
                              <Keys key={c} combo={c} />
                            ))}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </section>
            );
          })}
          {shown.length === 0 ? (
            <div className="py-2 text-fg-muted">{t("keys.empty")}</div>
          ) : null}
        </div>
        <div className="border-t border-border px-3 py-2 text-[12px] text-fg-muted">
          <div>{t("keys.chordNote")}</div>
          {platform === "mac" ? <div>{t("keys.macNote")}</div> : null}
        </div>
      </div>
    </div>
  );
}
