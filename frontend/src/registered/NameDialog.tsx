import { useState } from "react";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

/** 輸入名稱的小對話框（新增／重新命名伺服器群組）。onOk 失敗時在對話框內顯示錯誤。 */
export function NameDialog({
  title,
  label,
  initial = "",
  onOk,
  onCancel,
}: {
  title: string;
  label: string;
  initial?: string;
  onOk: (name: string) => Promise<unknown>;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(initial);
  const [error, setError] = useState<UserError>();
  const [busy, setBusy] = useState(false);
  useModal();
  useCommands({ "dialog.cancel": onCancel });

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    onOk(name)
      .catch((err: unknown) => setError(toUserError(err)))
      .finally(() => setBusy(false));
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <form
        className="w-[380px] max-w-[90vw] border border-border bg-surface shadow-xl"
        onSubmit={submit}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {title}
        </div>
        <div className="flex flex-col gap-2 p-4">
          <label className="flex flex-col gap-1">
            <span>{label}</span>
            <input
              autoFocus
              className="border border-border bg-surface px-2 py-1 outline-none focus:border-accent"
              value={name}
              onChange={(e) => setName(e.target.value)}
              onFocus={(e) => e.currentTarget.select()}
            />
          </label>
          {error ? (
            <div className="text-danger">
              {error.message}
              {error.suggestion ? ` ${error.suggestion}` : ""}
            </div>
          ) : null}
        </div>
        <div className="flex justify-end gap-2 border-t border-border px-4 py-2">
          <button
            type="submit"
            disabled={busy || !name.trim()}
            className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50"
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
