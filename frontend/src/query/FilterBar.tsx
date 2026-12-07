import { useState } from "react";
import type {
  FilterCond,
  FilterSort,
} from "../../bindings/quill/internal/service/models";
import { useI18n } from "../i18n";

const OPS = [
  "eq",
  "ne",
  "contains",
  "gt",
  "between",
  "null",
  "notnull",
] as const;

interface Props {
  columns: string[];
  conds: FilterCond[];
  sort: FilterSort[];
  sql?: string;
  running: boolean;
  onApply: (conds: FilterCond[], sort: FilterSort[]) => void;
}

/**
 * 方格篩選列（「選取前 1000 個資料列」結果上方）：每欄一個條件，套用時改寫 WHERE 重新執行。
 * 排序由點欄標題切換；產生的 SQL 可展開檢視。
 */
export function FilterBar({
  columns,
  conds: applied,
  sort,
  sql,
  running,
  onApply,
}: Props) {
  const { t } = useI18n();
  const [conds, setConds] = useState<FilterCond[]>(applied);
  const [showSql, setShowSql] = useState(false);

  // 套用（或 F5 重設）後同步顯示的條件
  const [prevApplied, setPrevApplied] = useState(applied);
  if (applied !== prevApplied) {
    setPrevApplied(applied);
    setConds(applied);
  }

  const update = (i: number, patch: Partial<FilterCond>) =>
    setConds((cs) => cs.map((c, j) => (j === i ? { ...c, ...patch } : c)));
  const used = new Set(conds.map((c) => c.column));
  const addCond = () => {
    const col = columns.find((c) => !used.has(c));
    if (col !== undefined)
      setConds((cs) => [
        ...cs,
        { column: col, op: "eq", value: "", value2: "" },
      ]);
  };
  const apply = (cs = conds) => onApply(cs, sort);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") apply();
  };

  const input =
    "w-36 border border-border bg-surface px-1.5 py-0.5 outline-none focus:border-accent";
  const button =
    "border border-border bg-chrome px-2 py-0.5 hover:bg-surface-alt disabled:opacity-50";

  return (
    <div className="shrink-0 border-b border-border bg-surface-alt px-2 py-1 text-[12px]">
      {conds.map((c, i) => (
        <div key={i} className="mb-1 flex items-center gap-1.5">
          <select
            aria-label={t("filter.column")}
            className={input}
            value={c.column}
            onChange={(e) => update(i, { column: e.target.value })}
          >
            {columns.map((name) => (
              <option
                key={name}
                value={name}
                disabled={name !== c.column && used.has(name)}
              >
                {name}
              </option>
            ))}
          </select>
          <select
            aria-label={t("filter.operator")}
            className="border border-border bg-surface px-1.5 py-0.5 outline-none"
            value={c.op}
            onChange={(e) => update(i, { op: e.target.value })}
          >
            {OPS.map((op) => (
              <option key={op} value={op}>
                {t(`filter.op.${op}`)}
              </option>
            ))}
          </select>
          {c.op !== "null" && c.op !== "notnull" && (
            <input
              aria-label={t("filter.value")}
              className={input}
              value={c.value}
              onChange={(e) => update(i, { value: e.target.value })}
              onKeyDown={onKey}
            />
          )}
          {c.op === "between" && (
            <>
              <span className="text-fg-muted">{t("filter.and")}</span>
              <input
                aria-label={t("filter.value2")}
                className={input}
                value={c.value2}
                onChange={(e) => update(i, { value2: e.target.value })}
                onKeyDown={onKey}
              />
            </>
          )}
          <button
            className="px-1 text-fg-muted hover:text-fg"
            title={t("filter.remove")}
            aria-label={t("filter.remove")}
            onClick={() => setConds((cs) => cs.filter((_, j) => j !== i))}
          >
            ×
          </button>
        </div>
      ))}
      <div className="flex items-center gap-1.5">
        <span className="font-semibold">{t("filter.title")}</span>
        <button
          className={button}
          disabled={used.size >= columns.length}
          onClick={addCond}
        >
          {t("filter.add")}
        </button>
        <button className={button} disabled={running} onClick={() => apply()}>
          {t("filter.apply")}
        </button>
        <button
          className={button}
          disabled={
            running ||
            (applied.length === 0 && sort.length === 0 && conds.length === 0)
          }
          onClick={() => {
            setConds([]);
            onApply([], []);
          }}
        >
          {t("filter.clear")}
        </button>
        <span className="ml-2 text-fg-muted">{t("filter.sortHint")}</span>
        {sql && (
          <button
            className="ml-auto text-accent hover:underline"
            onClick={() => setShowSql((v) => !v)}
          >
            {showSql ? `▾ ${t("filter.hideSql")}` : `▸ ${t("filter.showSql")}`}
          </button>
        )}
      </div>
      {sql && showSql && (
        <pre className="mt-1 max-h-40 overflow-auto border border-border bg-surface p-1.5 font-mono text-[12px] select-text">
          {sql}
        </pre>
      )}
    </div>
  );
}
