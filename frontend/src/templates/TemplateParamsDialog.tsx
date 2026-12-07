import { useState } from "react";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import type { TemplateParam } from "./params";

/**
 * 指定範本參數的值（Ctrl+Shift+M，照 SSMS）：參數、類型、值三欄；按「確定」把編輯器裡
 * 所有 `<參數, 類型, 值>` 換成填入的值。
 */
export function TemplateParamsDialog({
  params,
  onOk,
  onCancel,
}: {
  params: TemplateParam[];
  onOk: (values: Record<string, string>) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(params.map((p) => [p.name, p.value])),
  );
  useModal();
  useCommands({ "dialog.cancel": onCancel });

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <form
        className="w-[640px] max-w-[95vw] border border-border bg-surface text-[13px] shadow-xl"
        onSubmit={(e) => {
          e.preventDefault();
          onOk(values);
        }}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {t("term.specifyTemplateParameters")}
        </div>
        <div className="max-h-[60vh] overflow-auto p-3">
          {params.length === 0 ? (
            <div className="text-fg-muted">{t("template.noParams")}</div>
          ) : (
            <table className="w-full border-collapse">
              <thead>
                <tr className="text-left text-fg-muted">
                  <th className="p-1 font-normal">{t("template.parameter")}</th>
                  <th className="p-1 font-normal">{t("template.type")}</th>
                  <th className="p-1 font-normal">{t("template.value")}</th>
                </tr>
              </thead>
              <tbody>
                {params.map((p, i) => (
                  <tr key={p.name} className="border-t border-border">
                    <td className="p-1">{p.name}</td>
                    <td className="p-1">{p.type}</td>
                    <td className="p-1">
                      <input
                        className="h-6 w-full border border-border bg-surface px-1"
                        autoFocus={i === 0}
                        aria-label={p.name}
                        value={values[p.name] ?? ""}
                        onChange={(e) =>
                          setValues({ ...values, [p.name]: e.target.value })
                        }
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
        <div className="flex justify-end gap-2 border-t border-border bg-chrome px-3 py-2">
          <button
            type="submit"
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
          >
            {t("dialog.ok")}
          </button>
          <button
            type="button"
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            onClick={onCancel}
          >
            {t("dialog.cancel")}
          </button>
        </div>
      </form>
    </div>
  );
}
