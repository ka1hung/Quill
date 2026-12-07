import { useState } from "react";
import type { PackQuery } from "../../bindings/quill/internal/service/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { buildArgs, defaultValue } from "./args";

/**
 * 查詢按鈕的填表對話框：每個參數一個欄位（日期用日期選擇器），按「執行」開新查詢視窗執行。
 * 值以具名參數傳給資料庫，不會拼進 SQL。
 */
export function PackRunDialog({
  query,
  onRun,
  onCancel,
}: {
  query: PackQuery;
  onRun: (args: Record<string, string | null>) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const params = query.params ?? [];
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(params.map((p) => [p.name, defaultValue(p)])),
  );
  const [problem, setProblem] = useState<string>();
  useModal();
  useCommands({ "dialog.cancel": onCancel });

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const r = buildArgs(params, values);
    if (!r.ok) {
      setProblem(
        t(r.reason === "required" ? "packs.required" : "packs.notNumber", {
          name: r.param.label || r.param.name,
        }),
      );
      return;
    }
    onRun(r.args);
  };

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <form
        className="w-[480px] max-w-[95vw] border border-border bg-surface text-[13px] shadow-xl"
        onSubmit={submit}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {query.title}
        </div>
        <div className="max-h-[60vh] overflow-auto p-3">
          {params.length === 0 ? (
            <div className="text-fg-muted">{t("packs.noParams")}</div>
          ) : null}
          {params.map((p, i) => (
            <label
              key={p.name}
              className="flex items-center justify-between gap-4 py-1"
            >
              <span>
                {p.label || p.name}
                {p.required ? <span className="text-red-500"> *</span> : null}
              </span>
              {p.type === "bool" ? (
                <input
                  type="checkbox"
                  autoFocus={i === 0}
                  checked={values[p.name] === "1"}
                  onChange={(e) =>
                    setValues({
                      ...values,
                      [p.name]: e.target.checked ? "1" : "0",
                    })
                  }
                />
              ) : (
                <input
                  type={
                    p.type === "date"
                      ? "date"
                      : p.type === "datetime"
                        ? "datetime-local"
                        : "text"
                  }
                  inputMode={p.type === "number" ? "decimal" : undefined}
                  autoFocus={i === 0}
                  className="h-7 w-56 border border-border bg-surface px-1"
                  value={values[p.name] ?? ""}
                  onChange={(e) => {
                    setProblem(undefined);
                    setValues({ ...values, [p.name]: e.target.value });
                  }}
                />
              )}
            </label>
          ))}
          {problem ? (
            <div className="pt-2 text-red-500" role="alert">
              {problem}
            </div>
          ) : null}
        </div>
        <div className="flex justify-end gap-2 border-t border-border bg-chrome px-3 py-2">
          <button
            type="submit"
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
          >
            {t("packs.run")}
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
