import { useI18n } from "../i18n";
import { prettyText, useProperties } from "./store";

/** 屬性視窗（F4）：顯示物件總管選取物件的屬性；選到儲存格時顯示完整內容（JSON 自動格式化）。 */
export function PropertiesPanel({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const c = useProperties();
  return (
    <div className="flex h-full min-w-0 flex-col bg-surface" data-keymap-context="properties">
      <div className="flex h-7 shrink-0 items-center border-b border-border bg-chrome px-2 font-semibold">
        <span className="flex-1">{t("term.properties")}</span>
        <button className="px-1 opacity-60 hover:opacity-100" title={t("tab.close")} onClick={onClose}>
          ×
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2 select-text">
        {!c ? (
          <div className="text-fg-muted">{t("properties.empty")}</div>
        ) : (
          <>
            <div className="mb-2 font-semibold">{c.title}</div>
            {c.items ? (
              <table className="w-full border-collapse text-[12px]">
                <tbody>
                  {c.items.map((it) => (
                    <tr key={it.name} className="border-t border-border align-top">
                      <td className="w-2/5 p-1 text-fg-muted">{it.name}</td>
                      <td className="p-1 break-all">{it.value}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
            {c.text !== undefined ? <pre className="whitespace-pre-wrap break-all font-mono text-[12px]">{prettyText(c.text)}</pre> : null}
          </>
        )}
      </div>
    </div>
  );
}
