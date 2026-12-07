import { useState } from "react";
import type { UserError } from "./errors";
import { lookup, useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { hintText } from "./hint";

/** 白話錯誤對話框：一句說明＋建議，原始錯誤放在可展開的「詳細資料」。 */
export function ErrorDialog({ error, onClose }: { error: UserError; onClose: () => void }) {
  const { t, locale } = useI18n();
  const [open, setOpen] = useState(false);
  useModal();
  useCommands({ "dialog.cancel": onClose });
  // 有對應 i18n 的錯誤代碼且訊息是通用說明時使用翻譯
  const message = locale === "zh-TW" ? error.message : (lookup(locale, `error.${error.code}`) ?? error.message);
  const hint = hintText(locale, error.hint);
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30" role="dialog" aria-modal="true">
      <div className="w-[480px] max-w-[90vw] border border-border bg-surface p-4 shadow-xl select-text">
        <div className="mb-2 font-semibold">{t("dialog.error")}</div>
        <div className="mb-1">{message}</div>
        {error.suggestion ? <div className="mb-2 text-fg-muted">{error.suggestion}</div> : null}
        {hint ? <div className="mb-2 border-l-2 border-accent pl-2">{hint}</div> : null}
        {error.detail ? (
          <div className="mb-2">
            <button className="text-accent underline" onClick={() => setOpen(!open)}>
              {open ? t("results.hideDetails") : t("results.showDetails")}
            </button>
            {open ? <pre className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap bg-surface-alt p-2 text-[12px]">{error.detail}</pre> : null}
          </div>
        ) : null}
        <div className="flex justify-end">
          <button autoFocus className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onClose}>
            {t("dialog.ok")}
          </button>
        </div>
      </div>
    </div>
  );
}
