import { useEffect, useMemo, useRef, useState } from "react";
import { QueryService } from "../../bindings/quill/internal/service";
import type {
  DesignColumn,
  DesignJoin,
} from "../../bindings/quill/internal/service/models";
import {
  ObjectKind,
  type CatalogObject,
  type ForeignKey,
} from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { ContextMenu, SEPARATOR, type MenuItem } from "../app/ContextMenu";
import { autoJoins, uniqueAlias } from "./design";

const BOX_W = 200;
const HEADER = 24;
const ROW = 20;

export interface DTable {
  alias: string;
  schema?: string;
  name: string;
  x: number;
  y: number;
  columns: string[];
  fks: ForeignKey[];
}

/**
 * 查詢設計工具（Ctrl+Shift+Q，SSMS「在編輯器中設計查詢」）：上方圖表窗格加入資料表、勾選資料行、
 * 從一個資料行拖到另一個資料表的資料行建立關聯（有外鍵時自動建立）；中間準則窗格設定別名、排序、篩選；
 * 下方即時顯示產生的 SELECT。按「確定」插入到編輯器。
 */
export function QueryDesigner({
  windowId,
  catalog,
  onOk,
  onCancel,
}: {
  windowId: string;
  catalog: CatalogObject[];
  onOk: (sql: string) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [tables, setTables] = useState<DTable[]>([]);
  const [joins, setJoins] = useState<DesignJoin[]>([]);
  const [cols, setCols] = useState<DesignColumn[]>([]);
  const [distinct, setDistinct] = useState(false);
  const [sql, setSql] = useState("");
  const [picking, setPicking] = useState(true); // 開啟時先加入資料表（同 SSMS）
  const [pickFilter, setPickFilter] = useState("");
  const [menu, setMenu] = useState<{
    x: number;
    y: number;
    items: MenuItem[];
  }>();
  const [link, setLink] = useState<{
    alias: string;
    column: string;
    x: number;
    y: number;
  }>();
  const [mouse, setMouse] = useState({ x: 0, y: 0 });
  const pane = useRef<HTMLDivElement>(null);
  useModal();
  useCommands({
    "dialog.cancel": () => (picking ? setPicking(false) : onCancel()),
  });

  // 產生的 SQL（識別碼引用與常值寫法由 Go 端依連線決定）
  useEffect(() => {
    const p = QueryService.DesignSQL(windowId, {
      tables: tables.map((x) => ({
        alias: x.alias,
        schema: x.schema,
        name: x.name,
      })),
      joins,
      columns: cols,
      distinct,
    });
    p.then((s) => setSql(s)).catch((e: unknown) => {
      if ((e as { name?: string })?.name !== "CancelError")
        setSql(String((e as { message?: string })?.message ?? e));
    });
    return () => void p.cancel();
  }, [windowId, tables, joins, cols, distinct]);

  const candidates = useMemo(() => {
    const q = pickFilter.trim().toLowerCase();
    return catalog.filter(
      (o) =>
        (o.kind === ObjectKind.KindTable || o.kind === ObjectKind.KindView) &&
        (!q || `${o.schema ?? ""}.${o.name}`.toLowerCase().includes(q)),
    );
  }, [catalog, pickFilter]);

  const addTable = async (o: CatalogObject) => {
    const alias = uniqueAlias(
      o.name,
      tables.map((x) => x.alias),
    );
    const n = tables.length;
    let fks: ForeignKey[] = [];
    if (o.kind === ObjectKind.KindTable) {
      const info = await QueryService.Describe(windowId, {
        kind: ObjectKind.KindTable,
        schema: o.schema,
        name: o.name,
      }).catch(() => null);
      fks = info?.foreignKeys ?? [];
    }
    const nt: DTable = {
      alias,
      schema: o.schema || undefined,
      name: o.name,
      x: 16 + (n % 4) * (BOX_W + 48),
      y: 16 + Math.floor(n / 4) * 260,
      columns: (o.columns ?? []).map((c) => c.name),
      fks,
    };
    setTables((ts) => [...ts, nt]);
    setJoins((js) => [...js, ...autoJoins(nt, tables)]);
  };

  const removeTable = (alias: string) => {
    setTables((ts) => ts.filter((x) => x.alias !== alias));
    setJoins((js) => js.filter((j) => j.left !== alias && j.right !== alias));
    setCols((cs) => cs.filter((c) => c.table !== alias));
  };

  const checked = (alias: string, column: string) =>
    cols.some((c) => c.table === alias && c.column === column && c.output);
  const toggleColumn = (alias: string, column: string) =>
    setCols((cs) => {
      const i = cs.findIndex((c) => c.table === alias && c.column === column);
      if (i < 0) return [...cs, { table: alias, column, output: true }];
      const c = cs[i];
      // 有排序或篩選的列只切換「輸出」，否則整列移除（同 SSMS）
      if (c.output && !c.sortType && !c.filterOp)
        return cs.filter((_, k) => k !== i);
      return cs.map((x, k) => (k === i ? { ...x, output: !x.output } : x));
    });
  const patchCol = (i: number, patch: Partial<DesignColumn>) =>
    setCols((cs) => cs.map((c, k) => (k === i ? { ...c, ...patch } : c)));

  const tableOf = (alias: string) => tables.find((x) => x.alias === alias);
  const anchor = (alias: string, column: string, toward: number) => {
    const tb = tableOf(alias);
    if (!tb) return { x: 0, y: 0 };
    const idx = Math.max(0, tb.columns.indexOf(column));
    const right = toward > tb.x + BOX_W / 2;
    return {
      x: right ? tb.x + BOX_W : tb.x,
      y: tb.y + HEADER + idx * ROW + ROW / 2,
    };
  };

  const pos = (e: { clientX: number; clientY: number }) => {
    const r = pane.current?.getBoundingClientRect();
    const el = pane.current;
    return {
      x: e.clientX - (r?.left ?? 0) + (el?.scrollLeft ?? 0),
      y: e.clientY - (r?.top ?? 0) + (el?.scrollTop ?? 0),
    };
  };

  const startMove = (e: React.PointerEvent, alias: string) => {
    e.preventDefault();
    const start = pos(e);
    const tb = tableOf(alias);
    if (!tb) return;
    const ox = tb.x;
    const oy = tb.y;
    const move = (ev: PointerEvent) => {
      const p = pos(ev);
      setTables((ts) =>
        ts.map((x) =>
          x.alias === alias
            ? {
                ...x,
                x: Math.max(0, ox + p.x - start.x),
                y: Math.max(0, oy + p.y - start.y),
              }
            : x,
        ),
      );
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  const joinLabel = (j: DesignJoin) =>
    j.type === "left"
      ? "LEFT"
      : j.type === "right"
        ? "RIGHT"
        : j.type === "full"
          ? "FULL"
          : "INNER";
  const joinMenu = (i: number, e: React.MouseEvent) => {
    e.preventDefault();
    const j = joins[i];
    const set = (type: string) =>
      setJoins((js) => js.map((x, k) => (k === i ? { ...x, type } : x)));
    setMenu({
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: t("designer.joinInner"), onClick: () => set("inner") },
        {
          label: t("designer.joinAll", { t: j.left }),
          onClick: () => set("left"),
        },
        {
          label: t("designer.joinAll", { t: j.right }),
          onClick: () => set("right"),
        },
        { label: t("designer.joinFull"), onClick: () => set("full") },
        SEPARATOR,
        {
          label: t("designer.removeJoin"),
          onClick: () => setJoins((js) => js.filter((_, k) => k !== i)),
        },
      ],
    });
  };

  const width = Math.max(1200, ...tables.map((x) => x.x + BOX_W + 40));
  const height = Math.max(
    400,
    ...tables.map((x) => x.y + HEADER + x.columns.length * ROW + 40),
  );
  const cell = "border-b border-r border-border px-1";
  const input = "h-6 w-full border border-border bg-surface px-1";

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <div className="flex h-[88vh] w-[92vw] flex-col border border-border bg-surface text-[12px] shadow-xl">
        <div className="flex items-center gap-3 border-b border-border bg-chrome px-3 py-2">
          <span className="font-semibold">{t("designer.title")}</span>
          <button
            className="border border-border px-2 py-0.5 hover:bg-surface-alt"
            onClick={() => setPicking(true)}
          >
            {t("designer.addTable")}
          </button>
          <label className="flex items-center gap-1">
            <input
              type="checkbox"
              checked={distinct}
              onChange={(e) => setDistinct(e.target.checked)}
            />
            {t("designer.distinct")}
          </label>
          <span className="ml-auto text-fg-muted">{t("designer.hint")}</span>
        </div>

        {/* 圖表窗格 */}
        <div
          ref={pane}
          className="relative min-h-0 flex-[3] overflow-auto border-b border-border bg-surface-alt"
          onPointerMove={(e) => link && setMouse(pos(e))}
          onPointerUp={() => setLink(undefined)}
        >
          <div className="relative" style={{ width, height }}>
            <svg
              className="absolute left-0 top-0"
              width={width}
              height={height}
            >
              {joins.map((j, i) => {
                const l = tableOf(j.left);
                const r = tableOf(j.right);
                if (!l || !r) return null;
                const a = anchor(j.left, j.leftColumn, r.x + BOX_W / 2);
                const b = anchor(j.right, j.rightColumn, l.x + BOX_W / 2);
                return (
                  <g
                    key={i}
                    onContextMenu={(e) => joinMenu(i, e)}
                    onClick={(e) => joinMenu(i, e)}
                    className="cursor-pointer"
                  >
                    <line
                      x1={a.x}
                      y1={a.y}
                      x2={b.x}
                      y2={b.y}
                      stroke="transparent"
                      strokeWidth={10}
                    />
                    <line
                      x1={a.x}
                      y1={a.y}
                      x2={b.x}
                      y2={b.y}
                      stroke="currentColor"
                      className="text-accent"
                      strokeWidth={1.5}
                    />
                    <text
                      x={(a.x + b.x) / 2}
                      y={(a.y + b.y) / 2 - 4}
                      textAnchor="middle"
                      className="fill-current text-fg-muted"
                      fontSize={10}
                    >
                      {joinLabel(j)}
                    </text>
                  </g>
                );
              })}
              {link ? (
                <line
                  x1={link.x}
                  y1={link.y}
                  x2={mouse.x}
                  y2={mouse.y}
                  stroke="currentColor"
                  className="text-accent"
                  strokeDasharray="4 3"
                />
              ) : null}
            </svg>
            {tables.map((tb) => (
              <div
                key={tb.alias}
                className="absolute border border-border bg-surface shadow"
                style={{ left: tb.x, top: tb.y, width: BOX_W }}
              >
                <div
                  className="flex cursor-move items-center gap-1 border-b border-border bg-chrome px-1 font-semibold"
                  style={{ height: HEADER }}
                  onPointerDown={(e) => startMove(e, tb.alias)}
                >
                  <span className="truncate">
                    {tb.alias === tb.name
                      ? tb.name
                      : `${tb.name} (${tb.alias})`}
                  </span>
                  <button
                    className="ml-auto px-1 font-normal text-fg-muted hover:text-fg"
                    title={t("designer.removeTable")}
                    aria-label={t("designer.removeTable")}
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={() => removeTable(tb.alias)}
                  >
                    ×
                  </button>
                </div>
                {tb.columns.map((c) => (
                  <div
                    key={c}
                    className={`flex items-center gap-1 px-1 ${link && link.alias !== tb.alias ? "hover:bg-selection" : "hover:bg-surface-alt"}`}
                    style={{ height: ROW }}
                    onPointerUp={(e) => {
                      if (link && link.alias !== tb.alias) {
                        e.stopPropagation();
                        setJoins((js) => [
                          ...js,
                          {
                            left: link.alias,
                            leftColumn: link.column,
                            right: tb.alias,
                            rightColumn: c,
                            type: "inner",
                          },
                        ]);
                        setLink(undefined);
                      }
                    }}
                  >
                    <input
                      type="checkbox"
                      checked={checked(tb.alias, c)}
                      onChange={() => toggleColumn(tb.alias, c)}
                      aria-label={c}
                    />
                    <span
                      className="flex-1 cursor-crosshair truncate"
                      title={t("designer.dragToJoin")}
                      onPointerDown={(e) => {
                        e.preventDefault();
                        const p = anchor(tb.alias, c, tb.x + BOX_W + 1);
                        setLink({ alias: tb.alias, column: c, ...p });
                        setMouse(pos(e));
                      }}
                    >
                      {c}
                    </span>
                  </div>
                ))}
              </div>
            ))}
            {tables.length === 0 ? (
              <div className="p-4 text-fg-muted">{t("designer.empty")}</div>
            ) : null}
          </div>
        </div>

        {/* 準則窗格 */}
        <div className="min-h-0 flex-[2] overflow-auto border-b border-border">
          <table className="w-full border-collapse">
            <thead className="sticky top-0 bg-chrome">
              <tr className="text-left">
                <th className={`${cell} font-normal`}>
                  {t("designer.column")}
                </th>
                <th className={`${cell} font-normal`}>{t("designer.alias")}</th>
                <th className={`${cell} font-normal`}>{t("designer.table")}</th>
                <th className={`${cell} font-normal`}>
                  {t("designer.output")}
                </th>
                <th className={`${cell} font-normal`}>
                  {t("designer.sortType")}
                </th>
                <th className={`${cell} font-normal`}>
                  {t("designer.sortOrder")}
                </th>
                <th className={`${cell} font-normal`} colSpan={2}>
                  {t("designer.filter")}
                </th>
                <th className={cell} />
              </tr>
            </thead>
            <tbody>
              {cols.map((c, i) => (
                <tr key={`${c.table}.${c.column}`}>
                  <td className={cell}>{c.column}</td>
                  <td className={cell}>
                    <input
                      className={input}
                      value={c.alias ?? ""}
                      onChange={(e) => patchCol(i, { alias: e.target.value })}
                    />
                  </td>
                  <td className={cell}>{c.table}</td>
                  <td className={`${cell} text-center`}>
                    <input
                      type="checkbox"
                      checked={c.output}
                      onChange={(e) =>
                        patchCol(i, { output: e.target.checked })
                      }
                    />
                  </td>
                  <td className={cell}>
                    <select
                      className={input}
                      value={c.sortType ?? ""}
                      onChange={(e) =>
                        patchCol(i, {
                          sortType: e.target.value,
                          sortOrder: e.target.value
                            ? c.sortOrder ||
                              Math.max(
                                0,
                                ...cols.map((x) => x.sortOrder ?? 0),
                              ) + 1
                            : 0,
                        })
                      }
                    >
                      <option value="">{t("designer.unsorted")}</option>
                      <option value="asc">{t("designer.asc")}</option>
                      <option value="desc">{t("designer.desc")}</option>
                    </select>
                  </td>
                  <td className={cell}>
                    <input
                      type="number"
                      min={0}
                      className={input}
                      disabled={!c.sortType}
                      value={c.sortType ? (c.sortOrder ?? 0) : ""}
                      onChange={(e) =>
                        patchCol(i, { sortOrder: Number(e.target.value) || 0 })
                      }
                    />
                  </td>
                  <td className={cell}>
                    <select
                      className={input}
                      value={c.filterOp ?? ""}
                      onChange={(e) =>
                        patchCol(i, { filterOp: e.target.value })
                      }
                    >
                      <option value="" />
                      {[
                        "=",
                        "<>",
                        ">",
                        ">=",
                        "<",
                        "<=",
                        "LIKE",
                        "NOT LIKE",
                        "IS NULL",
                        "IS NOT NULL",
                      ].map((op) => (
                        <option key={op} value={op}>
                          {op}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className={cell}>
                    <input
                      className={input}
                      placeholder={t("designer.value")}
                      disabled={
                        !c.filterOp ||
                        c.filterOp === "IS NULL" ||
                        c.filterOp === "IS NOT NULL"
                      }
                      value={c.filter ?? ""}
                      onChange={(e) => patchCol(i, { filter: e.target.value })}
                    />
                  </td>
                  <td className={`${cell} text-center`}>
                    <button
                      className="px-1 text-fg-muted hover:text-fg"
                      aria-label={t("designer.removeRow")}
                      title={t("designer.removeRow")}
                      onClick={() =>
                        setCols((cs) => cs.filter((_, k) => k !== i))
                      }
                    >
                      ×
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {/* SQL 窗格 */}
        <pre className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap p-2 font-mono text-[12px]">
          {sql}
        </pre>

        <div className="flex justify-end gap-2 border-t border-border bg-chrome px-3 py-2">
          <button
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-40"
            disabled={!sql || tables.length === 0}
            onClick={() => onOk(sql)}
          >
            {t("dialog.ok")}
          </button>
          <button
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            onClick={onCancel}
          >
            {t("dialog.cancel")}
          </button>
        </div>
      </div>

      {picking ? (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/20">
          <div className="flex h-[60vh] w-[420px] flex-col border border-border bg-surface shadow-xl">
            <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
              {t("designer.addTable")}
            </div>
            <div className="p-2">
              <input
                autoFocus
                className="h-7 w-full border border-border bg-surface px-1"
                placeholder={t("designer.filterTables")}
                value={pickFilter}
                onChange={(e) => setPickFilter(e.target.value)}
              />
            </div>
            <div className="min-h-0 flex-1 overflow-auto px-2">
              {candidates.length === 0 ? (
                <div className="p-2 text-fg-muted">
                  {t("designer.noTables")}
                </div>
              ) : null}
              {candidates.map((o) => (
                <div
                  key={`${o.schema ?? ""}.${o.name}`}
                  className="flex cursor-default items-center gap-2 px-1 py-0.5 hover:bg-surface-alt"
                  onDoubleClick={() => void addTable(o)}
                >
                  <span className="flex-1 truncate">
                    {o.schema ? `${o.schema}.${o.name}` : o.name}
                  </span>
                  <span className="text-fg-muted">
                    {o.kind === ObjectKind.KindView
                      ? t("explorer.kind.view")
                      : t("explorer.kind.table")}
                  </span>
                  <button
                    className="border border-border px-2 hover:bg-surface-alt"
                    onClick={() => void addTable(o)}
                  >
                    {t("designer.add")}
                  </button>
                </div>
              ))}
            </div>
            <div className="flex justify-end border-t border-border bg-chrome px-3 py-2">
              <button
                className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
                onClick={() => setPicking(false)}
              >
                {t("dialog.close")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
      {menu ? (
        <ContextMenu
          items={menu.items}
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(undefined)}
        />
      ) : null}
    </div>
  );
}
