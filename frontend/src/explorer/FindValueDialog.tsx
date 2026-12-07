import { useEffect, useRef, useState } from "react";
import { ExplorerService } from "../../bindings/quill/internal/service";
import type {
  SearchPlanResult,
  SearchTarget,
} from "../../bindings/quill/internal/service/models";
import type { ObjectRef } from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

export interface FoundValue {
  table: ObjectRef;
  label: string;
  column: string;
  count: number;
}

type Phase =
  | { kind: "idle" }
  | { kind: "planning" }
  | { kind: "confirm"; plan: SearchPlanResult }
  | { kind: "searching"; index: number; total: number; label: string }
  | { kind: "done"; canceled: boolean };

/**
 * 找這個值在哪裡：在資料庫所有資料表的文字欄位搜尋一個值，列出哪個資料表、哪個資料行有符合的資料。
 * 資料量大時先警告；逐一搜尋資料表，可隨時停止。按兩下結果開新查詢視窗列出那些資料列。
 */
export function FindValueDialog({
  serverId,
  database,
  onOpen,
  onError,
  onClose,
}: {
  serverId: string;
  database: string;
  onOpen: (hit: FoundValue, value: string, contains: boolean) => void;
  onError: (e: UserError) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [value, setValue] = useState("");
  const [contains, setContains] = useState(true);
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
  const [hits, setHits] = useState<FoundValue[]>([]);
  const [selected, setSelected] = useState(-1);
  const run = useRef(0); // 每次搜尋的序號；停止或重新搜尋時舊的迴圈自行結束
  const pending = useRef<{ cancel(): void } | null>(null);
  // 搜尋時用的值（避免搜尋途中修改輸入框造成結果與條件不一致）
  const used = useRef({ value: "", contains: true });

  useModal();
  const stop = () => {
    run.current++;
    pending.current?.cancel();
    pending.current = null;
  };
  useEffect(() => stop, []);

  const close = () => {
    stop();
    onClose();
  };
  useCommands({ "dialog.cancel": close });

  const busy = phase.kind === "planning" || phase.kind === "searching";

  const search = async (targets: SearchTarget[], id: number) => {
    const { value: v, contains: c } = used.current;
    for (let i = 0; i < targets.length; i++) {
      if (run.current !== id) return;
      const tg = targets[i];
      setPhase({
        kind: "searching",
        index: i + 1,
        total: targets.length,
        label: tg.label,
      });
      const p = ExplorerService.SearchTable(serverId, tg, v, c);
      pending.current = p;
      try {
        const found = (await p) ?? [];
        if (run.current !== id) return;
        if (found.length)
          setHits((h) => [
            ...h,
            ...found.map((f) => ({
              table: tg.table,
              label: tg.label,
              column: f.column,
              count: f.count,
            })),
          ]);
      } catch (e) {
        if (run.current !== id) return;
        // 單一資料表失敗（例如沒有權限）不中斷整個搜尋
        onError(toUserError(e));
      }
    }
    if (run.current === id) {
      pending.current = null;
      setPhase({ kind: "done", canceled: false });
    }
  };

  const start = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!value || busy) return;
    stop();
    const id = run.current;
    used.current = { value, contains };
    setHits([]);
    setSelected(-1);
    setPhase({ kind: "planning" });
    const p = ExplorerService.SearchPlan(serverId, database);
    pending.current = p;
    try {
      const plan = await p;
      if (run.current !== id) return;
      if (plan.large) setPhase({ kind: "confirm", plan });
      else void search(plan.targets ?? [], id);
    } catch (err) {
      if (run.current !== id) return;
      setPhase({ kind: "idle" });
      onError(toUserError(err));
    }
  };

  const cancelSearch = () => {
    stop();
    setPhase({ kind: "done", canceled: true });
  };

  const open = (i: number) => {
    const h = hits[i];
    if (h) onOpen(h, used.current.value, used.current.contains);
  };

  const tables = new Set(hits.map((h) => h.label)).size;
  const btn =
    "min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <div className="flex h-[70vh] w-[720px] max-w-[95vw] flex-col border border-border bg-surface text-[13px] shadow-xl">
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {t("findValue.title")} - {database}
        </div>
        <form
          className="flex flex-col gap-2 border-b border-border p-3"
          onSubmit={start}
        >
          <label className="flex items-center gap-2">
            <span className="w-20 shrink-0">{t("findValue.value")}</span>
            <input
              className="h-6 flex-1 border border-border bg-surface px-1"
              autoFocus
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
            <button type="submit" className={btn} disabled={!value || busy}>
              {t("findValue.search")}
            </button>
          </label>
          <div className="flex items-center gap-4 pl-[88px]">
            <label className="flex items-center gap-1">
              <input
                type="radio"
                checked={contains}
                onChange={() => setContains(true)}
              />
              {t("findValue.contains")}
            </label>
            <label className="flex items-center gap-1">
              <input
                type="radio"
                checked={!contains}
                onChange={() => setContains(false)}
              />
              {t("findValue.exact")}
            </label>
          </div>
          <div className="pl-[88px] text-fg-muted">{t("findValue.hint")}</div>
        </form>

        {phase.kind === "confirm" ? (
          <div className="flex items-center gap-2 border-b border-border bg-surface-alt p-3">
            <span className="flex-1">
              {t("findValue.large", {
                rows: phase.plan.totalRows.toLocaleString(),
                tables: String(phase.plan.targets?.length ?? 0),
              })}
            </span>
            <button
              className={btn}
              onClick={() => void search(phase.plan.targets ?? [], run.current)}
            >
              {t("findValue.continue")}
            </button>
            <button className={btn} onClick={() => setPhase({ kind: "idle" })}>
              {t("dialog.cancel")}
            </button>
          </div>
        ) : null}

        <div className="min-h-0 flex-1 overflow-auto">
          <table className="w-full border-collapse">
            <thead className="sticky top-0 bg-chrome">
              <tr className="text-left text-fg-muted">
                <th className="p-1 font-normal">{t("findValue.table")}</th>
                <th className="p-1 font-normal">{t("findValue.column")}</th>
                <th className="p-1 text-right font-normal">
                  {t("findValue.rows")}
                </th>
              </tr>
            </thead>
            <tbody>
              {hits.map((h, i) => (
                <tr
                  key={h.label + "\x00" + h.column}
                  tabIndex={0}
                  className={
                    "cursor-default border-t border-border " +
                    (i === selected ? "bg-selection" : "hover:bg-surface-alt")
                  }
                  onClick={() => setSelected(i)}
                  onFocus={() => setSelected(i)}
                  onDoubleClick={() => open(i)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") open(i);
                  }}
                >
                  <td className="p-1">{h.label}</td>
                  <td className="p-1">{h.column}</td>
                  <td className="p-1 text-right">{h.count.toLocaleString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="flex items-center gap-2 border-t border-border bg-chrome px-3 py-2">
          <span className="min-w-0 flex-1 truncate text-fg-muted">
            {phase.kind === "planning"
              ? t("findValue.planning")
              : phase.kind === "searching"
                ? t("findValue.progress", {
                    table: phase.label,
                    i: String(phase.index),
                    n: String(phase.total),
                  })
                : phase.kind === "done"
                  ? hits.length
                    ? t(
                        phase.canceled
                          ? "findValue.stoppedFound"
                          : "findValue.found",
                        {
                          tables: String(tables),
                          columns: String(hits.length),
                        },
                      )
                    : t(phase.canceled ? "findValue.stopped" : "findValue.none")
                  : ""}
          </span>
          {busy ? (
            <button className={btn} onClick={cancelSearch}>
              {t("findValue.stop")}
            </button>
          ) : null}
          <button
            className={btn}
            disabled={selected < 0}
            onClick={() => open(selected)}
          >
            {t("findValue.open")}
          </button>
          <button className={btn} onClick={close}>
            {t("dialog.close")}
          </button>
        </div>
      </div>
    </div>
  );
}
