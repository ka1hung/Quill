import { useEffect, useMemo, useState } from "react";
import { ExplorerService } from "../../bindings/quill/internal/service";
import {
  ObjectKind,
  type $Object as DbObject,
} from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { toUserError, type UserError } from "../app/errors";
import { ContextMenu } from "../app/ContextMenu";
import { buildMenu, type ExplorerActions } from "./menu";
import { nodeLabel, type TreeNode } from "./tree";
import { NodeIcon } from "./NodeIcon";

type SortKey = "name" | "schema" | "rows" | "created";

const childNode = (parent: TreeNode, o: DbObject): TreeNode => ({
  key: JSON.stringify(o.ref),
  serverId: parent.serverId,
  ref: o.ref,
  label: o.label,
  hasChildren: o.hasChildren,
  depth: parent.depth + 1,
  obj: o,
});

/**
 * 物件總管詳細資料（F7，照 SSMS）：列出物件總管所選節點的內容，含結構描述、資料列計數、建立日期。
 * 雙擊有子項目的列往下一層；右鍵選單與物件總管相同。
 */
export function DetailsView({
  node,
  supportsAlter,
  actions,
  onError,
}: {
  node?: TreeNode;
  supportsAlter: boolean;
  actions: ExplorerActions;
  onError: (e: UserError) => void;
}) {
  const { t, locale } = useI18n();
  // 往下一層時的路徑；物件總管換了選取就回到該節點
  const [path, setPath] = useState<TreeNode[]>([]);
  const [prevNode, setPrevNode] = useState(node);
  if (prevNode !== node) {
    setPrevNode(node);
    setPath([]);
  }
  const current = path[path.length - 1] ?? node;
  const [items, setItems] = useState<{ key?: string; list: TreeNode[] }>({
    list: [],
  });
  const [rev, setRev] = useState(0);
  const [sort, setSort] = useState<{ key: SortKey; desc: boolean }>({
    key: "name",
    desc: false,
  });
  const [selected, setSelected] = useState<string>();
  const [menu, setMenu] = useState<{ n: TreeNode; x: number; y: number }>();

  const currentKey = current
    ? `${current.serverId}|${JSON.stringify(current.ref)}|${rev}`
    : undefined;
  useEffect(() => {
    if (!current || !currentKey) return;
    const p = ExplorerService.Details(
      current.serverId,
      current.ref.kind === ObjectKind.KindServer ? {} : current.ref,
    );
    p.then((objs) =>
      setItems({
        key: currentKey,
        list: (objs ?? []).map((o) => childNode(current, o)),
      }),
    ).catch((e: unknown) => {
      if ((e as { name?: string })?.name === "CancelError") return;
      setItems({ key: currentKey, list: [] });
      onError(toUserError(e));
    });
    return () => void p.cancel();
  }, [currentKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const loading = !!current && items.key !== currentKey;
  const list = loading ? [] : items.list;
  const hasSchema = list.some((n) => n.ref.schema);
  const hasRows = list.some((n) => n.obj?.rows != null);
  const hasCreated = list.some((n) => n.obj?.created);
  const name = (n: TreeNode) =>
    n.ref.schema && n.ref.name ? n.ref.name : nodeLabel(n, t);

  const sorted = useMemo(() => {
    const val = (n: TreeNode): string | number => {
      switch (sort.key) {
        case "schema":
          return n.ref.schema ?? "";
        case "rows":
          return n.obj?.rows ?? -1;
        case "created":
          return n.obj?.created ?? "";
        default:
          return name(n);
      }
    };
    const out = [...list];
    // 資料夾維持原順序（同物件總管）
    if (out.every((n) => n.ref.kind === ObjectKind.KindFolder)) return out;
    out.sort((a, b) => {
      const x = val(a);
      const y = val(b);
      const c =
        typeof x === "number" && typeof y === "number"
          ? x - y
          : String(x).localeCompare(String(y));
      return sort.desc ? -c : c;
    });
    return out;
  }, [list, sort]); // eslint-disable-line react-hooks/exhaustive-deps

  const fmtDate = (s?: string) =>
    s ? new Date(s).toLocaleString(locale === "en" ? "en-US" : "zh-TW") : "";
  const open = (n: TreeNode) => {
    if (n.hasChildren) {
      setPath((p) => [...p, n]);
      setSelected(undefined);
    }
  };

  const header = (key: SortKey, label: string, right = false) => (
    <th
      className={`sticky top-0 cursor-default border-b border-r border-border bg-chrome px-2 py-1 font-normal ${right ? "text-right" : "text-left"}`}
      onClick={() =>
        setSort((s) => ({
          key,
          desc: s.key === key ? !s.desc : false,
        }))
      }
    >
      {label}
      {sort.key === key ? (sort.desc ? " ▾" : " ▴") : ""}
    </th>
  );

  const title = current
    ? [node, ...path]
        .filter((x): x is TreeNode => !!x)
        .map((x) => nodeLabel(x, t))
        .join(" › ")
    : "";

  return (
    <div
      className="flex h-full min-h-0 flex-col bg-surface"
      data-keymap-context="details"
    >
      <div className="flex h-8 shrink-0 items-center gap-2 border-b border-border bg-chrome px-2">
        <button
          className="border border-border px-2 disabled:opacity-40"
          disabled={path.length === 0}
          title={t("details.up")}
          aria-label={t("details.up")}
          onClick={() => setPath((p) => p.slice(0, -1))}
        >
          ↑
        </button>
        <button
          className="border border-border px-2 disabled:opacity-40"
          disabled={!current}
          title={t("explorer.refresh")}
          aria-label={t("explorer.refresh")}
          onClick={() => setRev((r) => r + 1)}
        >
          ⟳
        </button>
        <span className="truncate">{title}</span>
        <span className="ml-auto shrink-0 text-fg-muted">
          {loading
            ? t("details.loading")
            : current
              ? t("details.count", { n: list.length })
              : ""}
        </span>
      </div>
      {!current ? (
        <div className="p-4 text-fg-muted">{t("details.empty")}</div>
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="w-full border-collapse text-[12px]">
            <thead>
              <tr>
                {header("name", t("details.name"))}
                {hasSchema ? header("schema", t("properties.schema")) : null}
                {hasRows ? header("rows", t("details.rows"), true) : null}
                {hasCreated ? header("created", t("details.created")) : null}
              </tr>
            </thead>
            <tbody>
              {sorted.map((n) => (
                <tr
                  key={n.key}
                  className={
                    selected === n.key ? "bg-selection" : "hover:bg-surface-alt"
                  }
                  onMouseDown={() => setSelected(n.key)}
                  onDoubleClick={() => open(n)}
                  onContextMenu={(e) => {
                    e.preventDefault();
                    setSelected(n.key);
                    setMenu({ n, x: e.clientX, y: e.clientY });
                  }}
                >
                  <td className="whitespace-nowrap px-2 py-0.5">
                    <span
                      className="mr-1 inline-flex w-4 justify-center"
                      aria-hidden
                    >
                      <NodeIcon node={n} />
                    </span>
                    {name(n)}
                  </td>
                  {hasSchema ? (
                    <td className="whitespace-nowrap px-2">{n.ref.schema}</td>
                  ) : null}
                  {hasRows ? (
                    <td className="whitespace-nowrap px-2 text-right tabular-nums">
                      {n.obj?.rows != null ? n.obj.rows.toLocaleString() : ""}
                    </td>
                  ) : null}
                  {hasCreated ? (
                    <td className="whitespace-nowrap px-2">
                      {fmtDate(n.obj?.created)}
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
          {!loading && list.length === 0 ? (
            <div className="p-4 text-fg-muted">{t("details.noItems")}</div>
          ) : null}
        </div>
      )}
      {menu ? (
        <ContextMenu
          items={buildMenu(
            menu.n,
            t,
            actions,
            () => setRev((r) => r + 1),
            supportsAlter,
          )}
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(undefined)}
        />
      ) : null}
    </div>
  );
}
