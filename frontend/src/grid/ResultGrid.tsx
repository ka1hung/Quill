import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import DataEditor, {
  CompactSelection,
  GridCellKind,
  type GridSelection,
  type DataEditorRef,
  type GridCell,
  type GridColumn,
  type Item,
  type Rectangle,
  type Theme,
} from "@glideapps/glide-data-grid";
import "@glideapps/glide-data-grid/dist/index.css";
import type { ResultSetMeta } from "../query/model";
import { palette, useColorScheme } from "../app/theme";
import { useI18n } from "../i18n";
import { formatCell, isBlob, isNumericType, type CellValue } from "./format";
import { setProperties } from "../properties/store";
import {
  CancelError,
  Clipboard,
  Dialogs,
  type CancellablePromise,
} from "@wailsio/runtime";
import { QueryService } from "../../bindings/quill/internal/service";
import { ContextMenu, SEPARATOR, type MenuItem } from "../app/ContextMenu";
import { useCommands, shortcutLabel } from "../keymap/keymap";
import type { FilterSort } from "../../bindings/quill/internal/service/models";
import type { ForeignKey } from "../../bindings/quill/internal/driver/models";

interface Props {
  meta: ResultSetMeta;
  windowId: string;
  runId?: string;
  onError?: (e: unknown) => void;
  /** 篩選列的排序狀態（欄標題顯示 ▲▼）；onSort 有值時點欄標題切換排序。 */
  sort?: FilterSort[];
  onSort?: (column: string) => void;
  /** 儲存格右鍵「只看這個值／排除這個值」（篩選列可用時）。 */
  onFilterValue?: (column: string, value: CellValue, exclude: boolean) => void;
  /** 欄位顯示名稱（查詢包的 columns：欄名 → 中文名稱）。 */
  labels?: Record<string, string>;
  /** 來源資料表的外鍵：外鍵欄的值以連結色顯示，Ctrl+按一下或右鍵可開啟被參照的資料列。 */
  foreignKeys?: ForeignKey[];
  onOpenReferenced?: (fk: ForeignKey, values: CellValue[]) => void;
  /** 欄位說明（欄標題滑鼠停留時顯示）；回傳空字串表示沒有說明。 */
  describe?: (column: string) => string;
}

const EMPTY_SELECTION: GridSelection = {
  columns: CompactSelection.empty(),
  rows: CompactSelection.empty(),
};

/** 把連續的索引壓成 [from, to) 範圍。 */
function toRanges(sel: CompactSelection): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  for (const i of sel) {
    const last = out[out.length - 1];
    if (last && last.to === i) last.to = i + 1;
    else out.push({ from: i, to: i + 1 });
  }
  return out;
}

function sortMark(sort: FilterSort[] | undefined, name: string): string {
  const s = sort?.find((x) => x.column === name);
  return s ? (s.desc ? " ▼" : " ▲") : "";
}

/** 依 Glide 的選取狀態算出要複製的列與欄（同 SSMS：選資料列＝整列；選欄＝整欄）。 */
export function selectionToRequest(
  sel: GridSelection,
  rowCount: number,
  colCount: number,
): { rows: { from: number; to: number }[]; cols: number[] } | undefined {
  const allCols = Array.from({ length: colCount }, (_, i) => i);
  if (sel.rows.length > 0) return { rows: toRanges(sel.rows), cols: allCols };
  if (sel.columns.length > 0)
    return { rows: [{ from: 0, to: rowCount }], cols: sel.columns.toArray() };
  const r = sel.current?.range;
  if (!r || r.width === 0 || r.height === 0) return undefined;
  return {
    rows: [{ from: r.y, to: r.y + r.height }],
    cols: Array.from({ length: r.width }, (_, i) => r.x + i),
  };
}

const MIN_W = 50;
const MAX_W = 400;
const FONT =
  '13px "Segoe UI", "Microsoft JhengHei UI", -apple-system, "PingFang TC", sans-serif';
/** 自動欄寬取樣的列數（同 SSMS 依第一批資料決定欄寬）。 */
const SAMPLE_ROWS = 100;

let measureCtx: CanvasRenderingContext2D | null | undefined;
function textWidth(text: string, bold = false): number {
  if (measureCtx === undefined)
    measureCtx = document.createElement("canvas").getContext("2d");
  if (!measureCtx) return text.length * 8;
  measureCtx.font = bold ? `600 ${FONT}` : FONT;
  return measureCtx.measureText(text).width;
}

function fit(w: number): number {
  return Math.round(Math.min(MAX_W, Math.max(MIN_W, w + 20)));
}

/** 結果方格：資料留在 Go 端，依可見範圍分頁取用（虛擬捲動）。 */
export function ResultGrid({
  meta,
  windowId,
  runId,
  onError,
  sort,
  onSort,
  onFilterValue,
  labels,
  foreignKeys,
  onOpenReferenced,
  describe,
}: Props) {
  const { t } = useI18n();
  const scheme = useColorScheme();
  const p = palette(scheme);
  const ref = useRef<DataEditorRef>(null);
  const visible = useRef<Rectangle>({ x: 0, y: 0, width: 0, height: 50 });
  const [widths, setWidths] = useState<Record<number, number>>({}); // 使用者拖曳調整的欄寬
  const [autoWidths, setAutoWidths] = useState<number[]>();
  const [selection, setSelection] = useState<GridSelection>(EMPTY_SELECTION);
  const [menu, setMenu] = useState<{ x: number; y: number; cell: Item }>();
  const [focused, setFocused] = useState(false);
  const [exporting, setExporting] = useState<CancellablePromise<number>>();
  const [notice, setNotice] = useState<string>();
  const mouse = useRef({ x: 0, y: 0 });
  const [tip, setTip] = useState<{ text: string; x: number; y: number }>();

  const columns: GridColumn[] = useMemo(
    () =>
      meta.columns.map((c, i) => {
        const shown = labels?.[c.name] ?? c.name;
        return {
          title:
            (shown || `(${t("results.noColumnName")})`) +
            sortMark(sort, c.name),
          id: String(i),
          width: widths[i] ?? autoWidths?.[i] ?? fit(textWidth(shown, true)),
        };
      }),
    [meta.columns, widths, autoWidths, t, sort, labels],
  );
  const numeric = useMemo(
    () => meta.columns.map((c) => isNumericType(c.dbType)),
    [meta.columns],
  );
  const bytesLabel = useCallback((n: number) => t("results.bytes", { n }), [t]);

  // 外鍵：只處理所有外鍵欄都在結果中的（欄名 → 結果欄位索引）
  const links = useMemo(() => {
    if (!foreignKeys?.length || !onOpenReferenced) return [];
    const index = new Map(
      meta.columns.map((c, i) => [c.name.toLowerCase(), i]),
    );
    return foreignKeys.flatMap((fk) => {
      const cols = (fk.columns ?? []).map((c) => index.get(c.toLowerCase()));
      return cols.length && cols.every((c) => c !== undefined)
        ? [{ fk, cols: cols as number[] }]
        : [];
    });
  }, [foreignKeys, onOpenReferenced, meta.columns]);
  const linkCols = useMemo(
    () => new Set(links.flatMap((l) => l.cols)),
    [links],
  );
  /** 該列的外鍵值；任一欄為 NULL 或尚未載入時沒有被參照的列。 */
  const refValues = useCallback(
    (cols: number[], row: number): CellValue[] | undefined => {
      const r = meta.cache.get(row);
      if (!r) return undefined;
      const vs = cols.map((c) => r[c] as CellValue);
      return vs.some((v) => v === null || v === undefined || isBlob(v))
        ? undefined
        : vs;
    },
    [meta.cache],
  );

  // 分頁載入完成時，只重繪落在可見範圍內的儲存格；第一頁載入時依內容決定欄寬
  useEffect(
    () =>
      meta.cache.onLoaded((from, to) => {
        if (from === 0) {
          setAutoWidths((prev) => {
            if (prev) return prev;
            return meta.columns.map((c, col) => {
              let w = textWidth(labels?.[c.name] ?? c.name, true);
              for (let r = 0; r < Math.min(SAMPLE_ROWS, to); r++) {
                const row = meta.cache.get(r);
                if (row)
                  w = Math.max(
                    w,
                    textWidth(formatCell(row[col], bytesLabel).text),
                  );
              }
              return fit(w);
            });
          });
        }
        const v = visible.current;
        const start = Math.max(from, v.y);
        const end = Math.min(to, v.y + v.height + 1);
        const cells: { cell: Item }[] = [];
        for (let r = start; r < end; r++) {
          for (
            let c = v.x;
            c < Math.min(v.x + v.width + 1, meta.columns.length);
            c++
          )
            cells.push({ cell: [c, r] });
        }
        if (cells.length) ref.current?.updateCells(cells);
      }),
    [meta.cache, meta.columns, bytesLabel, labels],
  );

  // 可用列數增加時（查詢仍在讀取）補取可見範圍
  useEffect(() => {
    const v = visible.current;
    meta.cache.ensure(v.y, v.y + v.height + 50);
  }, [meta.available, meta.cache]);

  const getCellContent = useCallback(
    ([col, row]: Item): GridCell => {
      const r = meta.cache.get(row);
      if (!r) return { kind: GridCellKind.Loading, allowOverlay: false };
      const f = formatCell(r[col], bytesLabel);
      return {
        kind: GridCellKind.Text,
        data: f.copy,
        displayData: f.text,
        copyData: f.copy,
        allowOverlay: false,
        contentAlign:
          f.kind === "number" || (numeric[col] && f.kind === "text")
            ? "right"
            : undefined,
        themeOverride:
          f.kind === "null"
            ? { bgCell: p.nullBg }
            : linkCols.has(col)
              ? { textDark: p.accent }
              : undefined,
      };
    },
    [meta.cache, bytesLabel, numeric, p.nullBg, p.accent, linkCols],
  );

  const onVisibleRegionChanged = useCallback(
    (range: Rectangle) => {
      visible.current = range;
      meta.cache.ensure(range.y, range.y + range.height + 50);
    },
    [meta.cache],
  );

  const theme = useMemo(() => gridTheme(p), [p]);

  const copy = useCallback(
    async (format: string, headers = false) => {
      if (!runId) return;
      const req = selectionToRequest(
        selection,
        meta.available,
        meta.columns.length,
      );
      if (!req) return;
      try {
        const text = await QueryService.CopyCells(windowId, runId, {
          index: meta.index,
          rows: req.rows,
          cols: req.cols,
          format,
          headers,
          table: "",
        });
        await Clipboard.SetText(text);
      } catch (e) {
        onError?.(e);
      }
    },
    [
      runId,
      windowId,
      selection,
      meta.index,
      meta.available,
      meta.columns.length,
      onError,
    ],
  );

  const selectAll = useCallback(() => {
    const rows = meta.available;
    const cols = meta.columns.length;
    if (rows === 0 || cols === 0) return;
    setSelection({
      current: {
        cell: [0, 0],
        range: { x: 0, y: 0, width: cols, height: rows },
        rangeStack: [],
      },
      columns: CompactSelection.empty(),
      rows: CompactSelection.empty(),
    });
  }, [meta.available, meta.columns.length]);

  const saveAs = useCallback(async () => {
    if (!runId) return;
    try {
      const path = await Dialogs.SaveFile({
        Title: t("grid.saveTitle"),
        Filename: "Results.csv",
        Filters: [
          { DisplayName: t("grid.csvFilter"), Pattern: "*.csv" },
          { DisplayName: t("grid.txtFilter"), Pattern: "*.txt" },
          { DisplayName: t("grid.xlsxFilter"), Pattern: "*.xlsx" },
          { DisplayName: t("grid.jsonFilter"), Pattern: "*.json" },
          { DisplayName: "*.*", Pattern: "*.*" },
        ],
      });
      if (!path) return;
      await QueryService.SaveResults(windowId, runId, meta.index, path);
    } catch (e) {
      onError?.(e);
    }
  }, [runId, windowId, meta.index, onError, t]);

  // 匯出 CSV：超過方格上限時由 Go 端重新執行並串流寫檔
  const exportCsv = useCallback(async () => {
    if (!runId || exporting) return;
    try {
      const path = await Dialogs.SaveFile({
        Title: t("grid.exportTitle"),
        Filename: "Results.csv",
        Filters: [
          { DisplayName: t("grid.csvFilter"), Pattern: "*.csv" },
          { DisplayName: t("grid.txtFilter"), Pattern: "*.txt" },
          { DisplayName: t("grid.xlsxFilter"), Pattern: "*.xlsx" },
          { DisplayName: t("grid.jsonFilter"), Pattern: "*.json" },
        ],
      });
      if (!path) return;
      const p = QueryService.ExportResults(windowId, runId, meta.index, path);
      setExporting(p);
      const n = await p;
      setNotice(t("grid.exported", { n, path }));
      setTimeout(() => setNotice(undefined), 6000);
    } catch (e) {
      if (!(e instanceof CancelError)) onError?.(e);
    } finally {
      setExporting(undefined);
    }
  }, [runId, exporting, windowId, meta.index, onError, t]);

  useCommands(
    {
      "grid.copy": () => void copy("text"),
      "grid.copyWithHeaders": () => void copy("text", true),
      "grid.selectAll": selectAll,
    },
    focused,
  );

  const menuCell = menu?.cell;
  const menuValue = menuCell
    ? meta.cache.get(menuCell[1])?.[menuCell[0]]
    : undefined;
  const menuColumn = menuCell ? meta.columns[menuCell[0]]?.name : undefined;
  const valueItems: MenuItem[] =
    onFilterValue && menuColumn && menuValue !== undefined && !isBlob(menuValue)
      ? [
          {
            label: t("grid.onlyThisValue"),
            onClick: () =>
              onFilterValue(menuColumn, menuValue as CellValue, false),
          },
          {
            label: t("grid.excludeThisValue"),
            onClick: () =>
              onFilterValue(menuColumn, menuValue as CellValue, true),
          },
          SEPARATOR,
        ]
      : [];
  const refItems: MenuItem[] = menuCell
    ? links
        .filter((l) => l.cols.includes(menuCell[0]))
        .map((l) => {
          const vs = refValues(l.cols, menuCell[1]);
          const ref = l.fk.refTable;
          return {
            label: t("grid.openReferenced", {
              table: ref.schema
                ? `${ref.schema}.${ref.name}`
                : (ref.name ?? ""),
            }),
            disabled: !vs,
            onClick: () => {
              if (vs) onOpenReferenced?.(l.fk, vs);
            },
          };
        })
    : [];
  const menuItems: MenuItem[] = [
    ...refItems,
    ...(refItems.length ? [SEPARATOR] : []),
    ...valueItems,
    {
      label: t("grid.copy"),
      shortcut: shortcutLabel("grid.copy"),
      onClick: () => void copy("text"),
    },
    {
      label: t("grid.copyWithHeaders"),
      shortcut: shortcutLabel("grid.copyWithHeaders"),
      onClick: () => void copy("text", true),
    },
    {
      label: t("grid.selectAll"),
      shortcut: shortcutLabel("grid.selectAll"),
      onClick: selectAll,
    },
    SEPARATOR,
    { label: t("grid.saveAs"), onClick: () => void saveAs() },
    {
      label: t("grid.exportCsv"),
      onClick: () => void exportCsv(),
      disabled: exporting !== undefined,
    },
    SEPARATOR,
    {
      label: t("grid.copyAs"),
      items: [
        { label: t("grid.copyInsert"), onClick: () => void copy("insert") },
        { label: t("grid.copyJson"), onClick: () => void copy("json") },
        { label: t("grid.copyMarkdown"), onClick: () => void copy("markdown") },
      ],
    },
  ];

  return (
    <div
      className="relative h-full w-full"
      data-keymap-context="grid"
      onFocus={() => setFocused(true)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null))
          setFocused(false);
      }}
      onContextMenuCapture={(e) => {
        e.preventDefault();
        mouse.current = { x: e.clientX, y: e.clientY };
      }}
      onMouseMove={(e) => {
        mouse.current = { x: e.clientX, y: e.clientY };
      }}
      onMouseLeave={() => setTip(undefined)}
    >
      <DataEditor
        ref={ref}
        gridSelection={selection}
        onGridSelectionChange={setSelection}
        onHeaderClicked={(col) => {
          const name = meta.columns[col]?.name;
          if (onSort && name) onSort(name);
        }}
        onItemHovered={(args) => {
          const name =
            args.kind === "header"
              ? meta.columns[args.location[0]]?.name
              : undefined;
          const text = name && describe ? describe(name) : "";
          setTip(text ? { text, ...mouse.current } : undefined);
        }}
        onCellContextMenu={([col, row], ev) => {
          ev.preventDefault();
          // 右鍵點在選取範圍外：先選取該儲存格（同 SSMS）
          const sel = selection;
          const r = sel.current?.range;
          const inside =
            sel.rows.hasIndex(row) ||
            sel.columns.hasIndex(col) ||
            (r !== undefined &&
              col >= r.x &&
              col < r.x + r.width &&
              row >= r.y &&
              row < r.y + r.height);
          if (!inside && col >= 0) {
            setSelection({
              current: {
                cell: [col, row],
                range: { x: col, y: row, width: 1, height: 1 },
                rangeStack: [],
              },
              columns: CompactSelection.empty(),
              rows: CompactSelection.empty(),
            });
          }
          setMenu({ ...mouse.current, cell: [col, row] });
        }}
        width="100%"
        height="100%"
        columns={columns}
        rows={meta.available}
        getCellContent={getCellContent}
        getCellsForSelection
        onVisibleRegionChanged={onVisibleRegionChanged}
        onColumnResize={(_col, w, idx) =>
          setWidths((prev) => ({ ...prev, [idx]: w }))
        }
        onCellClicked={([col, row], ev) => {
          // 外鍵值 Ctrl+按一下（Mac 為 Cmd）：開啟被參照的資料列
          if (ev.ctrlKey || ev.metaKey) {
            const l = links.find((x) => x.cols.includes(col));
            const vs = l && refValues(l.cols, row);
            if (l && vs) {
              onOpenReferenced?.(l.fk, vs);
              return;
            }
          }
          // 屬性視窗：選到儲存格時顯示完整內容
          const v = meta.cache.get(row)?.[col];
          if (v === undefined) return;
          setProperties({
            title: meta.columns[col]?.name ?? "",
            text: formatCell(v, bytesLabel).copy,
          });
        }}
        rowMarkers="number"
        rowHeight={22}
        headerHeight={24}
        smoothScrollX
        smoothScrollY
        theme={theme}
      />
      {(exporting || notice) && (
        <div className="absolute right-2 bottom-2 z-10 flex items-center gap-2 border border-border bg-chrome px-2 py-1 text-[12px] shadow">
          {exporting ? (
            <>
              <span>{t("grid.exporting")}</span>
              <button
                className="border border-border bg-surface px-2 hover:bg-surface-alt"
                onClick={() => exporting.cancel()}
              >
                {t("dialog.cancel")}
              </button>
            </>
          ) : (
            <span>{notice}</span>
          )}
        </div>
      )}
      {tip && !menu && (
        <div
          className="pointer-events-none fixed z-50 max-w-80 border border-border bg-chrome px-2 py-1 text-[12px] whitespace-pre-wrap shadow"
          style={{ left: tip.x + 12, top: tip.y + 18 }}
        >
          {tip.text}
        </div>
      )}
      {menu && (
        <ContextMenu
          items={menuItems}
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(undefined)}
        />
      )}
    </div>
  );
}

/** Glide Data Grid 的配色（結果方格與編輯方格共用）。 */
export function gridTheme(p: ReturnType<typeof palette>): Partial<Theme> {
  return {
    accentColor: p.accent,
    accentLight: p.selection,
    bgCell: p.surface,
    bgCellMedium: p.surfaceAlt,
    bgHeader: p.chrome,
    bgHeaderHasFocus: p.surfaceAlt,
    bgHeaderHovered: p.surfaceAlt,
    bgBubble: p.surfaceAlt,
    textDark: p.fg,
    textMedium: p.fgMuted,
    textLight: p.fgMuted,
    textHeader: p.fg,
    textHeaderSelected: "#ffffff",
    borderColor: p.border,
    horizontalBorderColor: p.border,
    headerBottomBorderColor: p.border,
    fontFamily:
      '"Segoe UI", "Microsoft JhengHei UI", -apple-system, "PingFang TC", sans-serif',
    baseFontStyle: "13px",
    headerFontStyle: "600 13px",
    editorFontSize: "13px",
    cellHorizontalPadding: 6,
  };
}
