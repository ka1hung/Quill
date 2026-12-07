import { useState } from "react";
import type { Parameter } from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";

export interface ExecArgs {
  [name: string]: string | null;
}

/**
 * 執行預存程序（照 SSMS）：參數、資料類型、輸出參數、傳遞 Null 值、值。
 * 按「確定」後以新查詢視窗執行；值以具名參數傳遞，不會拼進 SQL。
 */
export function ExecProcDialog({ name, params, onOk, onCancel }: { name: string; params: Parameter[]; onOk: (args: ExecArgs) => void; onCancel: () => void }) {
  const { t } = useI18n();
  const inputs = params.filter((p) => !p.output);
  const [values, setValues] = useState<Record<string, string>>({});
  const [nulls, setNulls] = useState<Record<string, boolean>>({});
  useModal();
  useCommands({ "dialog.cancel": onCancel });

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const args: ExecArgs = {};
    for (const p of inputs) args[p.name] = nulls[p.name] ? null : (values[p.name] ?? "");
    onOk(args);
  };

  return (
    <div className="fixed inset-0 z-40 flex items-center justify-center bg-black/30" role="dialog" aria-modal="true">
      <form className="w-[640px] max-w-[95vw] border border-border bg-surface text-[13px] shadow-xl" onSubmit={submit}>
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {t("term.executeStoredProcedure")} - {name}
        </div>
        <div className="max-h-[60vh] overflow-auto p-3">
          {params.length === 0 ? (
            <div className="text-fg-muted">{t("proc.noParams")}</div>
          ) : (
            <table className="w-full border-collapse">
              <thead>
                <tr className="text-left text-fg-muted">
                  <th className="p-1 font-normal">{t("proc.parameter")}</th>
                  <th className="p-1 font-normal">{t("proc.dataType")}</th>
                  <th className="p-1 font-normal">{t("proc.output")}</th>
                  <th className="p-1 font-normal">{t("proc.passNull")}</th>
                  <th className="p-1 font-normal">{t("proc.value")}</th>
                </tr>
              </thead>
              <tbody>
                {params.map((p, i) => (
                  <tr key={p.name} className="border-t border-border">
                    <td className="p-1">{p.name}</td>
                    <td className="p-1">{p.type}</td>
                    <td className="p-1">{p.output ? t("proc.yes") : t("proc.no")}</td>
                    <td className="p-1">
                      <input type="checkbox" disabled={p.output} checked={!!nulls[p.name]} onChange={(e) => setNulls({ ...nulls, [p.name]: e.target.checked })} />
                    </td>
                    <td className="p-1">
                      <input
                        className="h-6 w-full border border-border bg-surface px-1 disabled:bg-surface-alt"
                        autoFocus={i === 0}
                        disabled={p.output || !!nulls[p.name]}
                        value={values[p.name] ?? ""}
                        onChange={(e) => setValues({ ...values, [p.name]: e.target.value })}
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
        <div className="flex justify-end gap-2 border-t border-border bg-chrome px-3 py-2">
          <button type="submit" className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt">
            {t("dialog.ok")}
          </button>
          <button type="button" className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onCancel}>
            {t("dialog.cancel")}
          </button>
        </div>
      </form>
    </div>
  );
}
