import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import DataEditor, { GridCellKind, type EditableGridCell, type GridCell, type GridColumn, type GridSelection, type Item } from "@glideapps/glide-data-grid";
import { CompactSelection } from "@glideapps/glide-data-grid";
import { ExplorerService, QueryService } from "../../bindings/quill/internal/service";
import { EditOp, type RowEdit, type TableInfo } from "../../bindings/quill/internal/driver/models";
import type { QueryModel } from "../query/model";
import type { TreeNode } from "../explorer/tree";
import { gridTheme } from "../grid/ResultGrid";
import { formatCell, isNumericType, type CellValue } from "../grid/format";
import { palette, useColorScheme } from "../app/theme";
import { useI18n } from "../i18n";
import { useCommands } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";
import { editableColumns, keyColumns, buildEdit, isRedColor, type EditRow } from "./edit";
import { ScriptKind } from "../../bindings/quill/internal/driver/models";
import { ConfirmDialog } from "../app/ConfirmDialog";

interface Props {
  model: QueryModel;
  node: TreeNode;
  active: boolean;
  onError: (e: UserError) => void;
}

/**
 * 編輯前 200 個資料列（照 SSMS）：離開該列即寫回；最下方空白列新增；選取列按 Delete 刪除。
 * 寫回一律參數化，WHERE 帶主鍵＋原始值，影響列數 ≠ 1 就回滾並提示。
 */
export function EditWindow({ model, node, active, onError }: Props) {
  const { t } = useI18n();
  const p = palette(useColorScheme());
  const snap = useSyncExternalStore(model.subscribe, model.getSnapshot);
  // 連線「使用自訂色彩」為紅色（正式機）：先暫存，預覽 SQL 後才套用
  const staged = isRedColor(snap.conn?.color);
  const [info, setInfo] = useState<TableInfo>();
  const [rows, setRows] = useState<EditRow[]>([]);
  const fetched = useRef(false);
  const [selection, setSelection] = useState<GridSelection>({ columns: CompactSelection.empty(), rows: CompactSelection.empty() });
  const [pending, setPending] = useState<RowEdit[]>([]); // 暫存模式的變更
  const [preview, setPreview] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const currentRow = useRef<number>(-1);
  const started = useRef(false);

  // 載入：讀結構（主鍵）並執行 SELECT TOP (200)
  useEffect(() => {
    if (started.current || !snap.conn) return;
    started.current = true;
    void (async () => {
      try {
        const [ti, script] = await Promise.all([ExplorerService.Describe(node.serverId, node.ref), ExplorerService.Script(node.serverId, node.ref, ScriptKind.ScriptEditTop)]);
        if (ti) setInfo(ti);
        await model.execute(script, 1);
      } catch (e) {
        onError(toUserError(e));
      }
    })();
  }, [snap.conn, model, node, onError]);

  // 查詢完成後一次取回（最多 200 列）
  useEffect(() => {
    if (fetched.current || snap.status === "running" || snap.status === "idle" || !snap.runId) return;
    fetched.current = true;
    if (!snap.resultSets[0]) return;
    void QueryService.FetchRows(model.id, snap.runId, 0, 0, 200).then((data) =>
      setRows((data ?? []).map((values) => ({ original: values as CellValue[], values: [...(values as CellValue[])], dirty: new Set<number>() }))),
    );
  }, [snap, model.id]);

  const rawColumns = snap.resultSets[0]?.columns;
  const columns = useMemo(() => rawColumns ?? [], [rawColumns]);
  const loaded = snap.status !== "running" && snap.status !== "idle";
  const keys = useMemo(() => (info ? keyColumns(info) : []), [info]);
  const editable = useMemo(() => (info ? editableColumns(info, columns) : []), [info, columns]);
  const readOnly = snap.conn?.readOnly || keys.length === 0;

  const gridColumns: GridColumn[] = useMemo(() => columns.map((c, i) => ({ title: c.name, id: String(i), width: 140 })), [columns]);
  const bytesLabel = useCallback((n: number) => t("results.bytes", { n }), [t]);

  /** 把一列的變更寫回（或在暫存模式下加入待套用清單）。 */
  const commitRow = useCallback(
    async (index: number) => {
      const row = rows[index];
      if (!row || !info) return;
      if (row.dirty.size === 0) {
        // 沒有輸入任何值的新列：離開即捨棄（同 SSMS）
        if (row.isNew) setRows((rs) => rs.filter((_, i) => i !== index));
        return;
      }
      const edit = buildEdit(node.ref, columns, keys, row, row.isNew ? EditOp.EditInsert : EditOp.EditUpdate, info);
      if (staged) {
        setPending((list) => [...list, edit]);
        setRows((rs) => rs.map((r, i) => (i === index ? { ...r, original: [...r.values], dirty: new Set(), isNew: false, staged: true } : r)));
        return;
      }
      setBusy(true);
      try {
        const stored = await ExplorerService.ApplyEdit(node.serverId, edit);
        // 新增：改用資料庫實際存入的值（IDENTITY、預設值），之後才能再修改這一列
        const values = stored ? columns.map((c, i) => (c.name in stored ? (stored[c.name] as CellValue) : row.values[i])) : row.values;
        setRows((rs) => rs.map((r, i) => (i === index ? { ...r, original: [...values], values: [...values], dirty: new Set(), isNew: false } : r)));
      } catch (e) {
        // 衝突或錯誤：還原這一列並說明
        setRows((rs) => (row.isNew ? rs.filter((_, i) => i !== index) : rs.map((r, i) => (i === index ? { ...r, values: [...r.original], dirty: new Set() } : r))));
        onError(toUserError(e));
      } finally {
        setBusy(false);
      }
    },
    [rows, info, node, columns, keys, staged, onError],
  );

  const onSelection = (sel: GridSelection) => {
    const row = sel.current?.cell[1] ?? (sel.rows.length === 1 ? sel.rows.first() : undefined) ?? -1;
    const prev = currentRow.current;
    if (row !== prev && prev >= 0 && row > prev && rows[prev]?.isNew && rows[prev].dirty.size === 0 && sel.current) {
      // 捨棄空白新列時，後面的列號往前移一列
      const [c, r] = sel.current.cell;
      sel = { ...sel, current: { ...sel.current, cell: [c, r - 1], range: { ...sel.current.range, y: sel.current.range.y - 1 } } };
    }
    setSelection(sel);
    const next = sel.current?.cell[1] ?? (sel.rows.length === 1 ? sel.rows.first() : undefined) ?? -1;
    if (row !== prev) {
      currentRow.current = next;
      if (prev >= 0) void commitRow(prev); // 離開該列即寫回（同 SSMS）
    }
  };

  const getCellContent = useCallback(
    ([col, row]: Item): GridCell => {
      const r = rows[row];
      const v = r?.values[col];
      const f = formatCell(v, bytesLabel);
      const canEdit = !readOnly && editable[col] && !busy;
      return {
        kind: GridCellKind.Text,
        data: v === null || v === undefined ? "" : f.copy,
        displayData: f.text,
        copyData: f.copy,
        allowOverlay: canEdit,
        readonly: !canEdit,
        contentAlign: isNumericType(columns[col]?.dbType ?? "") ? "right" : undefined,
        themeOverride: r?.dirty.has(col)
          ? { bgCell: p.selection }
          : f.kind === "null"
            ? { bgCell: p.nullBg }
            : r?.staged
              ? { bgCell: p.surfaceAlt }
              : undefined,
      };
    },
    [rows, bytesLabel, readOnly, editable, busy, columns, p],
  );

  const setCell = (col: number, row: number, value: CellValue) =>
    setRows((rs) =>
      rs.map((r, i) => {
        if (i !== row) return r;
        const values = [...r.values];
        values[col] = value;
        const dirty = new Set(r.dirty);
        dirty.add(col);
        return { ...r, values, dirty };
      }),
    );

  const onCellEdited = ([col, row]: Item, cell: EditableGridCell) => {
    if (cell.kind !== GridCellKind.Text) return;
    const cur = rows[row]?.values[col];
    // 沒有實際改變（含 NULL 儲存格進入編輯後直接離開）就不算修改
    if ((cur === null || cur === undefined) && cell.data === "") return;
    if (cur !== null && cur !== undefined && formatCell(cur, bytesLabel).copy === cell.data) return;
    setCell(col, row, cell.data);
  };

  // 最下方空白列：新增一列
  const onRowAppended = () => {
    setRows((rs) => [...rs, { original: columns.map(() => null), values: columns.map(() => null), dirty: new Set(), isNew: true }]);
  };

  const selectedRows = selection.rows.toArray();
  const deleteRows = async () => {
    setConfirmDelete(false);
    if (readOnly || selectedRows.length === 0) return;
    for (const index of [...selectedRows].sort((a, b) => b - a)) {
      const row = rows[index];
      if (!row || !info) continue;
      if (row.isNew) {
        setRows((rs) => rs.filter((_, i) => i !== index));
        continue;
      }
      const edit = buildEdit(node.ref, columns, keys, row, EditOp.EditDelete, info);
      if (staged) {
        setPending((list) => [...list, edit]);
        setRows((rs) => rs.filter((_, i) => i !== index));
        continue;
      }
      try {
        await ExplorerService.ApplyEdit(node.serverId, edit);
        setRows((rs) => rs.filter((_, i) => i !== index));
      } catch (e) {
        onError(toUserError(e));
        break;
      }
    }
    setSelection({ columns: CompactSelection.empty(), rows: CompactSelection.empty() });
  };

  useCommands(
    {
      "edit.setNull": () => {
        const c = selection.current?.cell;
        if (c && !readOnly && editable[c[0]]) setCell(c[0], c[1], null);
      },
      "edit.deleteRow": () => {
        if (!readOnly && selectedRows.length > 0) setConfirmDelete(true);
      },
    },
    active,
  );

  const applyPending = async () => {
    setPreview(undefined);
    setBusy(true);
    try {
      for (let i = 0; i < pending.length; i++) {
        try {
          await ExplorerService.ApplyEdit(node.serverId, pending[i]);
        } catch (e) {
          setPending((list) => list.slice(i));
          onError(toUserError(e));
          return;
        }
      }
      setPending([]);
      // 重新讀取，讓新增列取得 IDENTITY 等實際值
      fetched.current = false;
      await model.execute(await ExplorerService.Script(node.serverId, node.ref, ScriptKind.ScriptEditTop), 1);
    } finally {
      setBusy(false);
    }
  };

  const theme = useMemo(() => gridTheme(p), [p]);

  return (
    <div className={`flex h-full min-h-0 flex-col ${active ? "" : "hidden"}`} data-keymap-context="editgrid">
      {readOnly && loaded ? (
        <div className="shrink-0 border-b border-border bg-surface-alt px-3 py-1 text-fg-muted">
          {snap.conn?.readOnly ? t("edit.readOnlyConnection") : t("edit.noKey")}
        </div>
      ) : null}
      {staged ? (
        <div className="flex shrink-0 items-center gap-2 border-b border-border bg-surface-alt px-3 py-1">
          <span className="flex-1 text-danger">{t("edit.stagedHint", { n: pending.length })}</span>
          <button
            className="border border-border bg-chrome px-3 py-0.5 disabled:opacity-50"
            disabled={pending.length === 0 || busy}
            onClick={() => void ExplorerService.EditScript(node.serverId, pending).then(setPreview)}
          >
            {t("edit.previewApply")}
          </button>
          <button className="border border-border bg-chrome px-3 py-0.5 disabled:opacity-50" disabled={pending.length === 0 || busy} onClick={() => setPending([])}>
            {t("edit.discard")}
          </button>
        </div>
      ) : null}
      <div className="relative min-h-0 flex-1">
        {columns.length ? (
          <DataEditor
            width="100%"
            height="100%"
            columns={gridColumns}
            rows={rows.length}
            getCellContent={getCellContent}
            onCellEdited={onCellEdited}
            gridSelection={selection}
            onGridSelectionChange={onSelection}
            trailingRowOptions={readOnly ? undefined : { hint: t("edit.newRow"), sticky: false, tint: true }}
            onRowAppended={readOnly ? undefined : onRowAppended}
            rowMarkers="both"
            rowHeight={22}
            headerHeight={24}
            theme={theme}
            getCellsForSelection
          />
        ) : (
          <div className="p-3 text-fg-muted">{snap.status === "running" ? t("status.executing") : ""}</div>
        )}
      </div>
      {confirmDelete ? (
        <ConfirmDialog message={t("edit.confirmDelete", { n: selectedRows.length })} onYes={() => void deleteRows()} onNo={() => setConfirmDelete(false)} />
      ) : null}
      {preview !== undefined ? (
        <div className="fixed inset-0 z-40 flex items-center justify-center bg-black/30" role="dialog" aria-modal="true">
          <div className="w-[720px] max-w-[95vw] border border-border bg-surface shadow-xl">
            <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">{t("edit.previewTitle")}</div>
            <pre className="max-h-[50vh] overflow-auto whitespace-pre-wrap p-3 font-mono text-[12px] select-text">{preview}</pre>
            <div className="flex justify-end gap-2 border-t border-border bg-chrome px-3 py-2">
              <button className="min-w-20 border border-border px-3 py-1 text-danger" onClick={() => void applyPending()}>
                {t("edit.apply")}
              </button>
              <button className="min-w-20 border border-border px-3 py-1" onClick={() => setPreview(undefined)}>
                {t("dialog.cancel")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
