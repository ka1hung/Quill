import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import DataEditor, {
  GridCellKind,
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
import { formatCell, isNumericType } from "./format";
import { setProperties } from "../properties/store";

interface Props {
  meta: ResultSetMeta;
}

const MIN_W = 50;
const MAX_W = 400;
const FONT = '13px "Segoe UI", "Microsoft JhengHei UI", -apple-system, "PingFang TC", sans-serif';
/** 自動欄寬取樣的列數（同 SSMS 依第一批資料決定欄寬）。 */
const SAMPLE_ROWS = 100;

let measureCtx: CanvasRenderingContext2D | null | undefined;
function textWidth(text: string, bold = false): number {
  if (measureCtx === undefined) measureCtx = document.createElement("canvas").getContext("2d");
  if (!measureCtx) return text.length * 8;
  measureCtx.font = bold ? `600 ${FONT}` : FONT;
  return measureCtx.measureText(text).width;
}

function fit(w: number): number {
  return Math.round(Math.min(MAX_W, Math.max(MIN_W, w + 20)));
}

/** 結果方格：資料留在 Go 端，依可見範圍分頁取用（虛擬捲動）。 */
export function ResultGrid({ meta }: Props) {
  const { t } = useI18n();
  const scheme = useColorScheme();
  const p = palette(scheme);
  const ref = useRef<DataEditorRef>(null);
  const visible = useRef<Rectangle>({ x: 0, y: 0, width: 0, height: 50 });
  const [widths, setWidths] = useState<Record<number, number>>({}); // 使用者拖曳調整的欄寬
  const [autoWidths, setAutoWidths] = useState<number[]>();

  const columns: GridColumn[] = useMemo(
    () =>
      meta.columns.map((c, i) => ({
        title: c.name || `(${t("results.noColumnName")})`,
        id: String(i),
        width: widths[i] ?? autoWidths?.[i] ?? fit(textWidth(c.name, true)),
      })),
    [meta.columns, widths, autoWidths, t],
  );
  const numeric = useMemo(() => meta.columns.map((c) => isNumericType(c.dbType)), [meta.columns]);
  const bytesLabel = useCallback((n: number) => t("results.bytes", { n }), [t]);

  // 分頁載入完成時，只重繪落在可見範圍內的儲存格；第一頁載入時依內容決定欄寬
  useEffect(
    () =>
      meta.cache.onLoaded((from, to) => {
        if (from === 0) {
          setAutoWidths((prev) => {
            if (prev) return prev;
            return meta.columns.map((c, col) => {
              let w = textWidth(c.name, true);
              for (let r = 0; r < Math.min(SAMPLE_ROWS, to); r++) {
                const row = meta.cache.get(r);
                if (row) w = Math.max(w, textWidth(formatCell(row[col], bytesLabel).text));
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
        for (let c = v.x; c < Math.min(v.x + v.width + 1, meta.columns.length); c++) cells.push({ cell: [c, r] });
      }
      if (cells.length) ref.current?.updateCells(cells);
      }),
    [meta.cache, meta.columns, bytesLabel],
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
        contentAlign: f.kind === "number" || (numeric[col] && f.kind === "text") ? "right" : undefined,
        themeOverride: f.kind === "null" ? { bgCell: p.nullBg } : undefined,
      };
    },
    [meta.cache, bytesLabel, numeric, p.nullBg],
  );

  const onVisibleRegionChanged = useCallback(
    (range: Rectangle) => {
      visible.current = range;
      meta.cache.ensure(range.y, range.y + range.height + 50);
    },
    [meta.cache],
  );

  const theme = useMemo(() => gridTheme(p), [p]);

  return (
    <DataEditor
      ref={ref}
      width="100%"
      height="100%"
      columns={columns}
      rows={meta.available}
      getCellContent={getCellContent}
      getCellsForSelection
      onVisibleRegionChanged={onVisibleRegionChanged}
      onColumnResize={(_col, w, idx) => setWidths((prev) => ({ ...prev, [idx]: w }))}
      onCellClicked={([col, row]) => {
        // 屬性視窗：選到儲存格時顯示完整內容
        const v = meta.cache.get(row)?.[col];
        if (v === undefined) return;
        setProperties({ title: meta.columns[col]?.name ?? "", text: formatCell(v, bytesLabel).copy });
      }}
      rowMarkers="number"
      rowHeight={22}
      headerHeight={24}
      smoothScrollX
      smoothScrollY
      theme={theme}
    />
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
      fontFamily: '"Segoe UI", "Microsoft JhengHei UI", -apple-system, "PingFang TC", sans-serif',
      baseFontStyle: "13px",
      headerFontStyle: "600 13px",
      editorFontSize: "13px",
      cellHorizontalPadding: 6,
    };
}
