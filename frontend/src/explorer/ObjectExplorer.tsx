import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { ExplorerService } from "../../bindings/quill/internal/service";
import type { ServerNode } from "../../bindings/quill/internal/service";
import { FolderKind, ObjectKind, type $Object as DbObject, type ObjectRef } from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";
import { dragText, newServerIds, nodeLabel, type TreeNode } from "./tree";
import { NodeIcon } from "./NodeIcon";
import { ContextMenu } from "../app/ContextMenu";
import { buildMenu, type ExplorerActions } from "./menu";
import { describeColumn, usePackLabels } from "../packs/labels";

const ROW_HEIGHT = 22;
/** 篩選框只篩這些物件；資料夾、伺服器、資料庫一律保留，才看得出物件在哪裡。 */
const FILTERABLE = new Set<string>([ObjectKind.KindTable, ObjectKind.KindView, ObjectKind.KindProcedure, ObjectKind.KindFunction]);

interface Loaded {
  children?: TreeNode[];
  loading?: boolean;
  error?: UserError;
}

export interface ExplorerSelection {
  serverId: string;
  database?: string;
  node: TreeNode;
}

export interface ObjectExplorerHandle {
  focus(): void;
  selection(): ExplorerSelection | undefined;
}

const keyOf = (serverId: string, ref: ObjectRef) => `${serverId}|${ref.kind ?? ""}|${ref.folder ?? ""}|${ref.database ?? ""}|${ref.schema ?? ""}|${ref.table ?? ""}|${ref.name ?? ""}`;

function serverNode(s: ServerNode): TreeNode {
  return {
    key: keyOf(s.id, {}),
    serverId: s.id,
    ref: { kind: ObjectKind.KindServer },
    label: s.label,
    hasChildren: true,
    depth: 0,
    server: s,
  };
}

/** 物件總管（F8）：伺服器 › 資料庫 › 資料表／檢視／可程式性 …，展開時才向伺服器查詢。 */
export const ObjectExplorer = forwardRef<
  ObjectExplorerHandle,
  {
    onError: (e: UserError) => void;
    actions: ExplorerActions;
    /** 選取的節點改變（物件總管詳細資料跟著顯示）；supportsAlter 同右鍵選單。 */
    onSelect?: (n: TreeNode | undefined, supportsAlter: boolean) => void;
  }
>(function ObjectExplorer(
  { onError, actions, onSelect },
  ref,
) {
  const { t } = useI18n();
  const packLabels = usePackLabels();
  const [servers, setServers] = useState<ServerNode[]>([]);
  const [loaded, setLoaded] = useState<Map<string, Loaded>>(new Map());
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<string>();
  const [filter, setFilter] = useState("");
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(400);
  const list = useRef<HTMLDivElement>(null);
  const [menu, setMenu] = useState<{ node: TreeNode; x: number; y: number }>();

  // 已出現在物件總管的伺服器；只有「新加入」的才自動展開
  const knownServers = useRef(new Set<string>());
  useEffect(() => {
    void ExplorerService.Servers().then((s) => {
      for (const x of s ?? []) knownServers.current.add(x.id);
      setServers(s ?? []);
    });
    return Events.On("explorer:servers", (e) => {
      const next: ServerNode[] = e.data.servers ?? [];
      setServers(next);
      // 新加入的伺服器自動展開（同 SSMS 連線後的樣子）。開查詢視窗（例如「選取前 1000 個資料列」）
      // 也會送出這個事件，已在清單中的伺服器不可再展開，否則使用者收合的伺服器會全部被打開。
      const add = newServerIds(knownServers.current, next).map((id) => keyOf(id, {}));
      knownServers.current = new Set(next.map((s) => s.id));
      if (add.length) setExpanded((prev) => new Set([...prev, ...add]));
    });
  }, []);

  useEffect(() => {
    const el = list.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setHeight(el.clientHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const load = useCallback(
    async (node: TreeNode) => {
      setLoaded((m) => new Map(m).set(node.key, { ...m.get(node.key), loading: true, error: undefined }));
      try {
        const objs: DbObject[] = (await ExplorerService.Children(node.serverId, node.ref.kind === ObjectKind.KindServer ? {} : node.ref)) ?? [];
        const children: TreeNode[] = objs.map((o) => ({
          key: keyOf(node.serverId, o.ref),
          serverId: node.serverId,
          ref: o.ref,
          label: o.label,
          hasChildren: o.hasChildren,
          depth: node.depth + 1,
          obj: o,
        }));
        setLoaded((m) => new Map(m).set(node.key, { children }));
      } catch (e) {
        const error = toUserError(e);
        setLoaded((m) => new Map(m).set(node.key, { error }));
        setExpanded((s) => {
          const n = new Set(s);
          n.delete(node.key);
          return n;
        });
        onError(error);
      }
    },
    [onError],
  );

  /** 滑鼠停留提示：資料行另附欄位說明（MS_Description；SQLite 用查詢包的中文名稱）。 */
  const tooltip = (n: TreeNode): string => {
    if (n.ref.kind !== ObjectKind.KindColumn) return n.label;
    const driver = servers.find((s) => s.id === n.serverId)?.driver;
    const desc = describeColumn(packLabels, driver, n.label, n.obj?.column?.description);
    return desc ? `${n.label}\n${desc}` : n.label;
  };

  // 展開的節點若尚未載入就載入
  const roots = useMemo(() => servers.map(serverNode), [servers]);
  const rows = useMemo(() => {
    const out: TreeNode[] = [];
    const q = filter.trim().toLowerCase();
    const walk = (n: TreeNode) => {
      if (q && FILTERABLE.has(n.ref.kind ?? "") && !n.label.toLowerCase().includes(q)) return;
      out.push(n);
      if (!expanded.has(n.key)) return;
      for (const c of loaded.get(n.key)?.children ?? []) walk(c);
    };
    roots.forEach(walk);
    return out;
  }, [roots, expanded, loaded, filter]);

  useEffect(() => {
    for (const n of rows) {
      if (expanded.has(n.key) && n.hasChildren) {
        const l = loaded.get(n.key);
        if (!l) void load(n);
      }
    }
  }, [rows, expanded, loaded, load]);

  const toggle = (n: TreeNode, open?: boolean) => {
    if (!n.hasChildren) return;
    setExpanded((s) => {
      const next = new Set(s);
      const want = open ?? !s.has(n.key);
      if (want) next.add(n.key);
      else next.delete(n.key);
      return next;
    });
  };

  /** F5（焦點在物件總管時）：重新整理選取的節點。 */
  const refresh = (target?: TreeNode) => {
    const n = target ?? rows.find((r) => r.key === selected);
    if (!n) return;
    // 清掉這個節點以下的快取，展開中的節點會自動重新載入
    setLoaded((m) => {
      const next = new Map(m);
      for (const k of m.keys()) if (k === n.key || isDescendant(m, n.key, k)) next.delete(k);
      return next;
    });
  };
  useCommands({ "explorer.refresh": () => refresh() });

  /** 節點的上層（已載入的樹中找）；安全性對話框變更後重新整理所在的資料夾。 */
  const parentOf = (n: TreeNode) => {
    for (const [k, v] of loaded) if (v.children?.some((c) => c.key === n.key)) return rows.find((r) => r.key === k);
    return undefined;
  };
  const menuActions: ExplorerActions = {
    ...actions,
    account: (n, mode) =>
      actions.account(n, mode, () => {
        // 新增：重新整理資料夾本身（從物件節點新增時是它的上層）；修改／刪除：重新整理上層
        const target = mode.startsWith("new") && n.ref.kind === ObjectKind.KindFolder ? n : parentOf(n);
        refresh(target ?? n);
      }),
  };

  const serverOf = (n: TreeNode) => servers.find((s) => s.id === n.serverId);
  const selectedNode = rows.find((r) => r.key === selected);
  useEffect(() => {
    if (selectedNode) onSelect?.(selectedNode, serverOf(selectedNode)?.driver !== "sqlite");
  }, [selectedNode?.key]); // eslint-disable-line react-hooks/exhaustive-deps
  const selectedIndex = selectedNode ? rows.indexOf(selectedNode) : -1;

  const scrollIntoView = (i: number) => {
    const el = list.current;
    if (!el) return;
    const top = i * ROW_HEIGHT;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW_HEIGHT > el.scrollTop + el.clientHeight) el.scrollTop = top + ROW_HEIGHT - el.clientHeight;
  };

  const select = (i: number) => {
    const n = rows[Math.max(0, Math.min(rows.length - 1, i))];
    if (!n) return;
    setSelected(n.key);
    scrollIntoView(rows.indexOf(n));
  };

  // 樹狀清單的方向鍵操作（與 Windows 樹狀檢視相同，屬於元件本身的操作，不是應用程式快捷鍵）
  const onKeyDown = (e: React.KeyboardEvent) => {
    const n = selectedNode;
    switch (e.key) {
      case "ArrowDown":
        select(selectedIndex + 1);
        break;
      case "ArrowUp":
        select(selectedIndex - 1);
        break;
      case "Home":
        select(0);
        break;
      case "End":
        select(rows.length - 1);
        break;
      case "ArrowRight":
        if (n?.hasChildren && !expanded.has(n.key)) toggle(n, true);
        else select(selectedIndex + 1);
        break;
      case "ArrowLeft":
        if (n && expanded.has(n.key)) toggle(n, false);
        else if (n) {
          for (let i = selectedIndex - 1; i >= 0; i--) if (rows[i].depth < n.depth) return select(i);
        }
        break;
      case "Enter":
        if (n) toggle(n);
        break;
      case "ContextMenu":
      case "F10":
        if (e.key === "F10" && !e.shiftKey) return;
        if (n) {
          const el = list.current?.querySelector(`[data-key="${CSS.escape(n.key)}"]`)?.getBoundingClientRect();
          setMenu({ node: n, x: el ? el.left + 40 : 40, y: el ? el.bottom : 40 });
        }
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  useImperativeHandle(ref, () => ({
    focus: () => list.current?.focus(),
    selection: () => {
      const n = selectedNode;
      if (!n) return undefined;
      return { serverId: n.serverId, database: n.ref.database || undefined, node: n };
    },
  }));

  const first = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - 5);
  const last = Math.min(rows.length, Math.ceil((scrollTop + height) / ROW_HEIGHT) + 5);

  return (
    <div className="flex h-full min-w-0 flex-col bg-surface" data-keymap-context="explorer">
      <div className="flex h-7 shrink-0 items-center border-b border-border bg-chrome px-2 font-semibold">{t("term.objectExplorer")}</div>
      <div className="shrink-0 border-b border-border p-1">
        <input
          className="h-6 w-full border border-border bg-surface px-1"
          placeholder={t("explorer.filter")}
          value={filter}
          spellCheck={false}
          onChange={(e) => setFilter(e.target.value)}
        />
      </div>
      <div
        ref={list}
        tabIndex={0}
        role="tree"
        aria-label={t("term.objectExplorer")}
        className="relative min-h-0 flex-1 overflow-auto outline-none"
        onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
        onKeyDown={onKeyDown}
      >
        {rows.length === 0 ? <div className="p-2 text-fg-muted">{t("explorer.empty")}</div> : null}
        <div style={{ height: rows.length * ROW_HEIGHT, position: "relative" }}>
          {rows.slice(first, last).map((n, i) => {
            const isSel = n.key === selected;
            const state = loaded.get(n.key);
            const open = expanded.has(n.key);
            return (
              <div
                key={n.key}
                role="treeitem"
                aria-expanded={n.hasChildren ? open : undefined}
                aria-selected={isSel}
                className={`absolute left-0 flex w-full cursor-default items-center whitespace-nowrap pr-2 ${isSel ? "bg-selection" : "hover:bg-surface-alt"}`}
                style={{ top: (first + i) * ROW_HEIGHT, height: ROW_HEIGHT, paddingLeft: 4 + n.depth * 16 }}
                onMouseDown={() => {
                  setSelected(n.key);
                  // 「資料行」資料夾拖曳時要帶入整串欄位：先載入，拖曳開始時才拿得到
                  if (n.ref.folder === FolderKind.FolderColumns && !loaded.get(n.key)) void load(n);
                }}
                onDoubleClick={() => toggle(n)}
                draggable={dragText(n, loaded.get(n.key)?.children) !== undefined || n.ref.folder === FolderKind.FolderColumns}
                onDragStart={(e) => {
                  const text = dragText(n, loaded.get(n.key)?.children);
                  if (text === undefined) return e.preventDefault();
                  e.dataTransfer.setData("text/plain", text);
                  e.dataTransfer.effectAllowed = "copy";
                }}
                data-key={n.key}
                onContextMenu={(e) => {
                  e.preventDefault();
                  setSelected(n.key);
                  setMenu({ node: n, x: e.clientX, y: e.clientY });
                }}
                title={tooltip(n)}
              >
                <span
                  className="inline-block w-4 shrink-0 text-center text-fg-muted"
                  onMouseDown={(e) => {
                    e.stopPropagation();
                    setSelected(n.key);
                    toggle(n);
                  }}
                >
                  {n.hasChildren ? (state?.loading ? "…" : open ? "▾" : "▸") : ""}
                </span>
                <span className="mr-1 inline-flex w-4 shrink-0 justify-center" aria-hidden>
                  <NodeIcon node={n} />
                </span>
                <span className="truncate" style={n.server?.color ? { borderBottom: `2px solid ${n.server.color}` } : undefined}>
                  {nodeLabel(n, t)}
                </span>
              </div>
            );
          })}
        </div>
      </div>
      {menu ? (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          items={buildMenu(menu.node, t, menuActions, () => refresh(menu.node), serverOf(menu.node)?.driver !== "sqlite", serverOf(menu.node)?.readOnly)}
          onClose={() => {
            setMenu(undefined);
            list.current?.focus();
          }}
        />
      ) : null}
    </div>
  );
});

/** k 是否在 parentKey 之下（依載入過的子節點判斷）。 */
function isDescendant(m: Map<string, Loaded>, parentKey: string, k: string): boolean {
  const stack = [parentKey];
  const seen = new Set<string>();
  while (stack.length) {
    const p = stack.pop()!;
    if (seen.has(p)) continue;
    seen.add(p);
    for (const c of m.get(p)?.children ?? []) {
      if (c.key === k) return true;
      stack.push(c.key);
    }
  }
  return false;
}
