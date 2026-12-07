import { Icon } from "../explorer/NodeIcon";
import { useState } from "react";
import { useI18n } from "../i18n";
import { TEMPLATES, type Template, type TemplateDialect } from "./templates";

const ROW = 22;

/**
 * 範本總管（Ctrl+Alt+T）：停靠在右側，依類別列出內建範本；雙擊（或 Enter）以範本內容開新查詢視窗，
 * 之後按 Ctrl+Shift+M「指定範本參數的值」。
 */
export function TemplateBrowser({
  dialect,
  onOpen,
  onClose,
}: {
  dialect: TemplateDialect;
  onOpen: (text: string) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const [kind, setKind] = useState<TemplateDialect>(dialect);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<Template>();
  const folders = TEMPLATES[kind];
  const label = (n: { zh: string; en: string }) =>
    locale === "en" ? n.en : n.zh;
  const toggle = (key: string) =>
    setCollapsed((c) => {
      const n = new Set(c);
      if (n.has(key)) n.delete(key);
      else n.add(key);
      return n;
    });

  return (
    <div className="flex h-full min-w-0 flex-col bg-surface">
      <div className="flex h-7 shrink-0 items-center border-b border-border bg-chrome px-2 font-semibold">
        <span className="flex-1">{t("term.templateExplorer")}</span>
        <button
          className="px-1 font-normal text-fg-muted hover:text-fg"
          title={t("dialog.close")}
          aria-label={t("dialog.close")}
          onClick={onClose}
        >
          ×
        </button>
      </div>
      <div className="flex shrink-0 gap-1 border-b border-border px-2 py-1">
        {(["mssql", "sqlite"] as const).map((k) => (
          <button
            key={k}
            className={`border px-2 py-0.5 ${k === kind ? "border-accent bg-selection" : "border-border hover:bg-surface-alt"}`}
            aria-pressed={k === kind}
            onClick={() => {
              setKind(k);
              setSelected(undefined);
            }}
          >
            {k === "mssql" ? "SQL Server" : "SQLite"}
          </button>
        ))}
      </div>
      <div
        role="tree"
        tabIndex={0}
        aria-label={t("term.templateExplorer")}
        className="min-h-0 flex-1 overflow-auto outline-none"
        onKeyDown={(e) => {
          if (e.key === "Enter" && selected) {
            e.preventDefault();
            onOpen(selected.text);
          }
        }}
      >
        {folders.map((f) => {
          const key = `${kind}:${f.name.en}`;
          const open = !collapsed.has(key);
          return (
            <div key={key}>
              <div
                role="treeitem"
                aria-expanded={open}
                className="flex cursor-default items-center whitespace-nowrap pr-2 hover:bg-surface-alt"
                style={{ height: ROW, paddingLeft: 4 }}
                onClick={() => toggle(key)}
              >
                <span className="inline-block w-4 shrink-0 text-center text-fg-muted">
                  {open ? "▾" : "▸"}
                </span>
                <span
                  className="mr-1 inline-flex w-4 shrink-0 justify-center"
                  aria-hidden
                >
                  <Icon name="folder" />
                </span>
                <span className="truncate">{label(f.name)}</span>
              </div>
              {open
                ? f.items.map((it) => {
                    const isSel = selected === it;
                    return (
                      <div
                        key={it.name.en}
                        role="treeitem"
                        aria-selected={isSel}
                        className={`flex cursor-default items-center whitespace-nowrap pr-2 ${isSel ? "bg-selection" : "hover:bg-surface-alt"}`}
                        style={{ height: ROW, paddingLeft: 24 }}
                        onMouseDown={() => setSelected(it)}
                        onDoubleClick={() => onOpen(it.text)}
                      >
                        <span
                          className="mr-1 inline-block w-4 shrink-0 text-center"
                          aria-hidden
                        >
                          📄
                        </span>
                        <span className="truncate">{label(it.name)}</span>
                      </div>
                    );
                  })
                : null}
            </div>
          );
        })}
      </div>
    </div>
  );
}
