import type { ClientStats } from "../../bindings/quill/internal/service/models";
import { useI18n, type MessageKey } from "../i18n";
import type { StatsTrial } from "./model";

type Row =
  | { group: MessageKey }
  | { label: MessageKey; value: (s: ClientStats) => number; ms?: boolean };

const NS_PER_MS = 1_000_000;

const ROWS: Row[] = [
  { group: "stats.profile" },
  {
    label: "stats.dmlCount",
    value: (s) => s.verbs.insert + s.verbs.update + s.verbs.delete,
  },
  { label: "stats.rowsAffected", value: (s) => s.rowsAffected },
  { label: "stats.selectCount", value: (s) => s.verbs.select },
  { label: "stats.rowsReturned", value: (s) => s.rowsReturned },
  { group: "stats.network" },
  { label: "stats.roundTrips", value: (s) => s.roundTrips },
  { group: "stats.time" },
  {
    label: "stats.clientProcessing",
    value: (s) => s.clientProcessing / NS_PER_MS,
    ms: true,
  },
  { label: "stats.total", value: (s) => s.total / NS_PER_MS, ms: true },
  {
    label: "stats.serverWait",
    value: (s) => s.serverWait / NS_PER_MS,
    ms: true,
  },
];

/**
 * 用戶端統計資料分頁（照 SSMS）：每次執行一欄，新的在左；箭頭表示與前一次相比增加或減少，最右為平均。
 * 只列出用戶端量得到的項目（不含 TDS 封包數與位元組數）。
 */
export function ClientStatsView({ trials }: { trials: StatsTrial[] }) {
  const { t, locale } = useI18n();
  const fmt = (n: number, ms?: boolean) =>
    ms
      ? Math.round(n).toLocaleString()
      : (Math.round(n * 10) / 10).toLocaleString();
  const time = (at: number) =>
    new Date(at).toLocaleTimeString(locale === "en" ? "en-US" : "zh-TW", {
      hour12: false,
    });
  const arrow = (cur: number, prev?: number) =>
    prev === undefined ? "" : cur > prev ? "↑" : cur < prev ? "↓" : "→";
  const th =
    "sticky top-0 border-b border-r border-border bg-chrome px-2 py-1 text-right font-normal whitespace-nowrap";

  return (
    <div className="min-h-0 flex-1 overflow-auto">
      <table className="border-collapse text-[12px]">
        <thead>
          <tr>
            <th className={`${th} text-left`} />
            {trials.map((tr, i) => (
              <th key={tr.at} className={th}>
                {t("stats.trial", { n: trials.length - i })} ({time(tr.at)})
              </th>
            ))}
            <th className={th}>{t("stats.average")}</th>
          </tr>
        </thead>
        <tbody>
          {ROWS.map((r) =>
            "group" in r ? (
              <tr key={r.group}>
                <td
                  className="bg-surface-alt px-2 py-0.5 font-semibold"
                  colSpan={trials.length + 2}
                >
                  {t(r.group)}
                </td>
              </tr>
            ) : (
              <tr key={r.label} className="border-b border-border">
                <td className="whitespace-nowrap px-2 py-0.5 pl-5">
                  {t(r.label)}
                </td>
                {trials.map((tr, i) => {
                  const v = r.value(tr.stats);
                  const prev = trials[i + 1];
                  return (
                    <td
                      key={tr.at}
                      className="whitespace-nowrap px-2 text-right tabular-nums"
                    >
                      {fmt(v, r.ms)}
                      <span className="ml-1 inline-block w-3 text-fg-muted">
                        {arrow(v, prev && r.value(prev.stats))}
                      </span>
                    </td>
                  );
                })}
                <td className="whitespace-nowrap px-2 text-right tabular-nums">
                  {fmt(
                    trials.reduce((a, tr) => a + r.value(tr.stats), 0) /
                      trials.length,
                    false,
                  )}
                </td>
              </tr>
            ),
          )}
        </tbody>
      </table>
    </div>
  );
}
