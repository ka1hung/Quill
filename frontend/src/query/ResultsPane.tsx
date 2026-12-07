import type { QuerySnapshot, ResultsTab } from "./model";
import { ResultGrid } from "../grid/ResultGrid";
import { MessagesList } from "./MessagesList";
import { useI18n } from "../i18n";

interface Props {
  snap: QuerySnapshot;
  onTab: (tab: ResultsTab) => void;
  onGotoLine: (line: number) => void;
}

/** 結果窗格：「結果」分頁內多個結果集上下排列；「訊息」分頁顯示訊息。 */
export function ResultsPane({ snap, onTab, onGotoLine }: Props) {
  const { t } = useI18n();
  const sets = snap.resultSets;
  const tabs: ResultsTab[] = sets.length > 0 || snap.status === "running" ? ["results", "messages"] : ["messages"];
  const tab = tabs.includes(snap.tab) ? snap.tab : tabs[0];

  return (
    <div className="flex h-full min-h-0 flex-col bg-surface">
      <div className="flex min-h-0 flex-1 flex-col">
        {tab === "results" ? (
          sets.length === 0 ? (
            <div className="p-2 text-fg-muted">{snap.status === "running" ? t("status.executing") : t("results.noResults")}</div>
          ) : (
            <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
              {sets.map((rs) => (
                <div key={rs.index} className="min-h-[140px] flex-1 basis-0 border-b-4 border-chrome">
                  <ResultGrid meta={rs} />
                </div>
              ))}
            </div>
          )
        ) : (
          <MessagesList messages={snap.messages} onGotoLine={onGotoLine} />
        )}
      </div>
      <div className="flex shrink-0 border-t border-border bg-chrome text-[12px]">
        {tabs.map((k) => (
          <button
            key={k}
            onClick={() => onTab(k)}
            className={`border-r border-border px-3 py-0.5 ${k === tab ? "bg-surface font-semibold" : "text-fg-muted hover:bg-surface-alt"}`}
          >
            {k === "results" ? t("term.results") : t("term.messages")}
          </button>
        ))}
      </div>
    </div>
  );
}
