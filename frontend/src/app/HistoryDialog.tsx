import { useEffect, useRef, useState } from "react";
import { HistoryService } from "../../bindings/quill/internal/service";
import type { HistoryEntry } from "../../bindings/quill/internal/store/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { formatElapsed } from "../grid/format";
import { ConfirmDialog } from "./ConfirmDialog";
import { deferDestructive } from "./undo";
import { getSetting, setHistorySkipPassword } from "./settings";
import { toUserError, type UserError } from "./errors";

const ROW_H = 44;
/** 一次最多列出的筆數（依時間新到舊）；更早的請用搜尋找。 */
const LIMIT = 1000;

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p;
}

/** 查詢歷史：時間、連線、耗時、列數，可搜尋；開啟到新查詢視窗或直接重新執行。 */
export function HistoryDialog({
  onClose,
  onOpen,
  onError,
}: {
  onClose: () => void;
  onOpen: (entry: HistoryEntry, run: boolean) => void;
  onError: (e: UserError) => void;
}) {
  const { t, locale } = useI18n();
  useModal();
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<HistoryEntry[]>([]);
  const [selected, setSelected] = useState(0);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(400);
  const [confirmClear, setConfirmClear] = useState(false);
  const [skipPassword, setSkipPassword] = useState(() =>
    getSetting("historySkipPassword"),
  );
  const list = useRef<HTMLDivElement>(null);

  useCommands({ "dialog.cancel": onClose }, !confirmClear);

  useEffect(() => {
    let live = true;
    const id = setTimeout(() => {
      HistoryService.History(query, 0, LIMIT)
        .then((r) => {
          if (!live) return;
          setItems(r ?? []);
          setSelected(0);
          list.current?.scrollTo({ top: 0 });
        })
        .catch((e: unknown) => onError(toUserError(e)));
    }, 200);
    return () => {
      live = false;
      clearTimeout(id);
    };
  }, [query, onError]);

  useEffect(() => {
    const el = list.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setHeight(el.clientHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // 虛擬捲動：只畫看得到的列
  const first = Math.max(0, Math.floor(scrollTop / ROW_H) - 5);
  const last = Math.min(
    items.length,
    Math.ceil((scrollTop + height) / ROW_H) + 5,
  );
  const current = items[selected];
  const fmt = new Intl.DateTimeFormat(locale, {
    dateStyle: "short",
    timeStyle: "medium",
  });

  const open = (run: boolean) => {
    if (!current) return;
    onClose();
    onOpen(current, run);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
      aria-label={t("history.title")}
    >
      <div className="flex h-[80vh] w-[860px] max-w-[94vw] flex-col border border-border bg-surface shadow-xl">
        <div className="flex items-center gap-2 border-b border-border px-3 py-2">
          <div className="font-semibold">{t("history.title")}</div>
          <input
            autoFocus
            className="ml-2 flex-1 border border-border bg-surface px-2 py-1 outline-none"
            placeholder={t("history.search")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              // 清單內移動與確認（標準清單操作，不是全域快捷鍵）
              if (e.key === "ArrowDown")
                setSelected((i) => Math.min(i + 1, items.length - 1));
              else if (e.key === "ArrowUp")
                setSelected((i) => Math.max(i - 1, 0));
              else if (e.key === "Enter") open(false);
              else return;
              e.preventDefault();
            }}
          />
        </div>
        <div
          ref={list}
          className="relative min-h-0 flex-1 overflow-y-auto"
          onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
          role="listbox"
        >
          <div style={{ height: items.length * ROW_H }} />
          {items.slice(first, last).map((h, k) => {
            const i = first + k;
            const server =
              h.driver === "sqlite" ? baseName(h.server) : h.server;
            return (
              <div
                key={h.id}
                role="option"
                aria-selected={i === selected}
                className={`absolute inset-x-0 cursor-default border-b border-border px-3 py-1 ${i === selected ? "bg-selection" : "hover:bg-surface-alt"}`}
                style={{ top: i * ROW_H, height: ROW_H }}
                onClick={() => setSelected(i)}
                onDoubleClick={() => {
                  setSelected(i);
                  onClose();
                  onOpen(h, false);
                }}
              >
                <div className="flex gap-3 text-[11px] text-fg-muted">
                  <span className={h.ok ? "" : "text-danger"}>
                    {h.ok ? "✓" : "✕"}
                  </span>
                  <span className="tabular-nums">
                    {fmt.format(new Date(h.at))}
                  </span>
                  <span className="truncate">
                    {server}.{h.database}
                    {h.user ? ` (${h.user})` : ""}
                  </span>
                  <span className="ml-auto shrink-0 tabular-nums">
                    {formatElapsed(h.elapsedMs * 1e6)}
                  </span>
                  <span className="shrink-0 tabular-nums">
                    {t("status.rows", { n: h.rows })}
                  </span>
                </div>
                <div className="truncate font-mono text-[12px]">
                  {h.sql.replace(/\s+/g, " ")}
                </div>
              </div>
            );
          })}
          {items.length === 0 ? (
            <div className="absolute inset-x-0 top-0 p-4 text-fg-muted">
              {t("history.empty")}
            </div>
          ) : null}
        </div>
        <div className="flex items-center gap-2 border-t border-border px-3 py-2">
          <button
            className="border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            onClick={() => setConfirmClear(true)}
          >
            {t("history.clear")}
          </button>
          <label className="ml-2 flex items-center gap-1.5">
            <input
              type="checkbox"
              checked={skipPassword}
              onChange={(e) => {
                setSkipPassword(e.target.checked);
                setHistorySkipPassword(e.target.checked);
              }}
            />
            {t("history.skipPassword")}
          </label>
          <div className="flex-1" />
          <button
            disabled={!current}
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50"
            onClick={() => open(false)}
          >
            {t("history.open")}
          </button>
          <button
            disabled={!current}
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50"
            onClick={() => open(true)}
          >
            {t("history.rerun")}
          </button>
          <button
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            onClick={onClose}
          >
            {t("dialog.close")}
          </button>
        </div>
      </div>
      {confirmClear ? (
        <ConfirmDialog
          message={t("history.confirmClear")}
          onYes={() => {
            setConfirmClear(false);
            // 清除歷史：5 秒內可復原（實際清除延後執行）
            const before = items;
            setItems([]);
            deferDestructive(
              t("undo.historyCleared"),
              () =>
                HistoryService.ClearHistory().catch((e: unknown) =>
                  onError(toUserError(e)),
                ),
              () => setItems(before),
            );
          }}
          onNo={() => setConfirmClear(false)}
        />
      ) : null}
    </div>
  );
}
