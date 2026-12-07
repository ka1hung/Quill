import type { QuerySnapshot, ResultsTab } from "./model";
import { ResultGrid } from "../grid/ResultGrid";
import { MessagesList } from "./MessagesList";
import { TextResults } from "./TextResults";
import { useI18n } from "../i18n";
import { FilterBar } from "./FilterBar";
import { ClientStatsView } from "./ClientStatsView";
import type { CellValue } from "../grid/format";
import { useCallback, useState } from "react";
import { describeColumn, usePackLabels } from "../packs/labels";
import type {
  FilterCond,
  FilterSort,
} from "../../bindings/quill/internal/service/models";
import type { ForeignKey } from "../../bindings/quill/internal/driver/models";

interface Props {
  snap: QuerySnapshot;
  onTab: (tab: ResultsTab) => void;
  onGotoLine: (line: number) => void;
  windowId: string;
  onError?: (e: unknown) => void;
  onFilter?: (conds: FilterCond[], sort: FilterSort[]) => void;
  /** 外鍵值：開啟被參照的資料列（新查詢視窗）。 */
  onOpenReferenced?: (fk: ForeignKey, values: CellValue[]) => void;
}

/** 結果窗格：「結果」分頁內多個結果集上下排列；「訊息」分頁顯示訊息。 */
export function ResultsPane({
  snap,
  onTab,
  onGotoLine,
  windowId,
  onError,
  onFilter,
  onOpenReferenced,
}: Props) {
  const { t } = useI18n();
  const sets = snap.resultSets;
  const asText = snap.runOutput === "text";
  const toFile = snap.runOutput === "file";
  const hasResults = asText ? snap.textLines > 0 : sets.length > 0;
  // 結果到檔案：只有「訊息」分頁（同 SSMS）
  const tabs: ResultsTab[] =
    !toFile && (hasResults || snap.status === "running")
      ? ["results", "messages"]
      : ["messages"];
  if (snap.clientStats && snap.trials.length > 0) tabs.push("clientStats");
  const tab = tabs.includes(snap.tab) ? snap.tab : tabs[0];

  // 篩選列：記住最後一次結果的欄名（重新執行期間結果集暫時清空）
  const showFilter =
    snap.filterable &&
    !asText &&
    !toFile &&
    tab === "results" &&
    onFilter !== undefined;
  const firstCols = sets[0]?.columns;
  const [filterCols, setFilterCols] = useState<string[]>(
    () => firstCols?.map((c) => c.name) ?? [],
  );
  const [prevCols, setPrevCols] = useState(firstCols);
  if (firstCols !== prevCols) {
    setPrevCols(firstCols);
    if (firstCols?.length) setFilterCols(firstCols.map((c) => c.name));
  }
  // 儲存格右鍵：只看／排除這個值（同一欄只保留一個條件）
  const filterValue = (column: string, value: CellValue, exclude: boolean) => {
    const cond: FilterCond =
      value === null
        ? { column, op: exclude ? "notnull" : "null", value: "", value2: "" }
        : {
            column,
            op: exclude ? "ne" : "eq",
            value:
              typeof value === "boolean" ? (value ? "1" : "0") : String(value),
            value2: "",
          };
    onFilter?.(
      [...snap.filter.conds.filter((c) => c.column !== column), cond],
      snap.filter.sort,
    );
  };
  // 欄位說明：來源資料表的 MS_Description（選取前 1000 列），其次查詢包的中文名稱
  const packLabels = usePackLabels();
  const driver = snap.conn?.driver;
  const descs = snap.columnDescriptions;
  const describeFirst = useCallback(
    (col: string) =>
      describeColumn(packLabels, driver, col, descs?.[col.toLowerCase()]),
    [packLabels, driver, descs],
  );
  const describeOther = useCallback(
    (col: string) => describeColumn(packLabels, driver, col),
    [packLabels, driver],
  );
  const sortBy = (col: string) => {
    const cur = snap.filter.sort[0];
    let next: FilterSort[] = [{ column: col, desc: false }];
    if (cur?.column === col)
      next = cur.desc ? [] : [{ column: col, desc: true }];
    onFilter?.(snap.filter.conds, next);
  };

  return (
    <div className="flex h-full min-h-0 flex-col bg-surface">
      {showFilter && filterCols.length > 0 && (
        <FilterBar
          columns={filterCols}
          conds={snap.filter.conds}
          sort={snap.filter.sort}
          sql={snap.filter.sql}
          running={snap.status === "running"}
          onApply={(c, s) => onFilter?.(c, s)}
        />
      )}
      <div className="flex min-h-0 flex-1 flex-col">
        {tab === "results" && asText && snap.textCache ? (
          <TextResults cache={snap.textCache} lines={snap.textLines} />
        ) : tab === "results" ? (
          sets.length === 0 ? (
            <div className="p-2 text-fg-muted">
              {snap.status === "running"
                ? t("status.executing")
                : t("results.noResults")}
            </div>
          ) : (
            <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
              {sets.map((rs) => (
                <div
                  key={rs.index}
                  className="min-h-[140px] flex-1 basis-0 border-b-4 border-chrome"
                >
                  <ResultGrid
                    meta={rs}
                    windowId={windowId}
                    runId={snap.runId}
                    labels={snap.columnLabels}
                    onError={onError}
                    sort={
                      showFilter && rs.index === 0
                        ? snap.filter.sort
                        : undefined
                    }
                    onSort={
                      showFilter && rs.index === 0 && snap.status !== "running"
                        ? sortBy
                        : undefined
                    }
                    onFilterValue={
                      showFilter && rs.index === 0 && snap.status !== "running"
                        ? filterValue
                        : undefined
                    }
                    foreignKeys={
                      showFilter && rs.index === 0
                        ? snap.foreignKeys
                        : undefined
                    }
                    onOpenReferenced={onOpenReferenced}
                    describe={
                      showFilter && rs.index === 0
                        ? describeFirst
                        : describeOther
                    }
                  />
                </div>
              ))}
            </div>
          )
        ) : tab === "clientStats" ? (
          <ClientStatsView trials={snap.trials} />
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
            {k === "results"
              ? t("term.results")
              : k === "messages"
                ? t("term.messages")
                : t("term.clientStatistics")}
          </button>
        ))}
      </div>
    </div>
  );
}
