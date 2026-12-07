import { updatePackLabels } from "./labels";
import { useCallback, useEffect, useState } from "react";
import { Dialogs } from "@wailsio/runtime";
import { PackService } from "../../bindings/quill/internal/service";
import type {
  Pack,
  PackQuery,
} from "../../bindings/quill/internal/service/models";
import { useI18n } from "../i18n";
import { toUserError, type UserError } from "../app/errors";
import { ContextMenu, type MenuItem } from "../app/ContextMenu";
import { deferDestructive } from "../app/undo";

/**
 * 查詢按鈕（查詢包，附錄 B）：依系統分組列出常用查詢，按一下填表即執行。
 * 不會寫 SQL 的人也能用；查詢包由懂資料庫的人準備好 JSON 檔再載入。
 */
export function PackPanel({
  onRun,
  onClose,
  onError,
}: {
  onRun: (pack: Pack, q: PackQuery) => void;
  onClose: () => void;
  onError: (e: UserError) => void;
}) {
  const { t } = useI18n();
  const [packs, setPacks] = useState<Pack[]>([]);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [menu, setMenu] = useState<{
    x: number;
    y: number;
    items: MenuItem[];
  }>();

  const reload = useCallback(() => {
    PackService.List()
      .then((l) => {
        setPacks(l ?? []);
        updatePackLabels(l ?? []);
      })
      .catch((e: unknown) => onError(toUserError(e)));
  }, [onError]);
  useEffect(reload, [reload]);

  const importFile = async () => {
    try {
      const path = await Dialogs.OpenFile({
        Title: t("packs.import"),
        CanChooseFiles: true,
        Filters: [
          { DisplayName: t("packs.filter"), Pattern: "*.json" },
          { DisplayName: t("file.filterAll"), Pattern: "*.*" },
        ],
      });
      if (!path) return;
      await PackService.Import(path as string);
      reload();
    } catch (e) {
      onError(toUserError(e));
    }
  };

  /** 移除：畫面先拿掉，5 秒內可復原（同關閉分頁）。 */
  const remove = (p: Pack) => {
    {
      setHidden((h) => new Set(h).add(p.name));
      deferDestructive(
        t("packs.removed", { name: p.name }),
        () =>
          void PackService.Remove(p.name)
            .then(reload)
            .catch((e: unknown) => onError(toUserError(e)))
            .finally(() =>
              setHidden((h) => {
                const n = new Set(h);
                n.delete(p.name);
                return n;
              }),
            ),
        () =>
          setHidden((h) => {
            const n = new Set(h);
            n.delete(p.name);
            return n;
          }),
      );
    }
  };

  const shown = packs.filter((p) => !hidden.has(p.name));
  return (
    <div className="flex h-full min-w-0 flex-col bg-surface">
      <div className="flex h-7 shrink-0 items-center border-b border-border bg-chrome px-2 font-semibold">
        <span className="flex-1">{t("term.queryButtons")}</span>
        <button
          className="px-1 font-normal text-fg-muted hover:text-fg"
          title={t("dialog.close")}
          aria-label={t("dialog.close")}
          onClick={onClose}
        >
          ×
        </button>
      </div>
      <div className="shrink-0 border-b border-border px-2 py-1">
        <button
          className="border border-border px-2 py-0.5 hover:bg-surface-alt"
          onClick={() => void importFile()}
        >
          {t("packs.import")}
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-1">
        {shown.length === 0 ? (
          <div className="p-2 text-fg-muted">{t("packs.empty")}</div>
        ) : null}
        {shown.map((p) => {
          const open = !collapsed.has(p.name);
          return (
            <div key={p.name} className="mb-2">
              <div
                className="flex cursor-default items-center gap-1 px-1 py-0.5 font-semibold hover:bg-surface-alt"
                onClick={() =>
                  setCollapsed((c) => {
                    const n = new Set(c);
                    if (n.has(p.name)) n.delete(p.name);
                    else n.add(p.name);
                    return n;
                  })
                }
                onContextMenu={(e) => {
                  e.preventDefault();
                  setMenu({
                    x: e.clientX,
                    y: e.clientY,
                    items: [
                      {
                        label: t("packs.remove"),
                        onClick: () => remove(p),
                      },
                    ],
                  });
                }}
              >
                <span className="w-4 text-center text-fg-muted">
                  {open ? "▾" : "▸"}
                </span>
                <span className="truncate">{p.name}</span>
                <span className="ml-auto shrink-0 text-[11px] font-normal text-fg-muted">
                  {p.driver === "mssql" ? "SQL Server" : "SQLite"}
                </span>
              </div>
              {open ? (
                <div className="flex flex-col gap-1 py-1 pl-5 pr-1">
                  {(p.queries ?? []).map((q) => (
                    <button
                      key={q.id}
                      className="border border-border bg-chrome px-2 py-1 text-left hover:bg-surface-alt"
                      onClick={() => onRun(p, q)}
                    >
                      {q.title}
                    </button>
                  ))}
                </div>
              ) : null}
            </div>
          );
        })}
      </div>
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
