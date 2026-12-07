import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";

/**
 * 是／否（／取消）確認對話框（取代瀏覽器 confirm，外觀與其他對話框一致）。
 * 有 onCancel 時多一個「取消」鈕，Esc 等同取消；否則 Esc 等同「否」。
 */
export function ConfirmDialog({
  message,
  detail,
  onYes,
  onNo,
  onCancel,
  defaultNo = false,
}: {
  message: string;
  detail?: string;
  onYes: () => void;
  onNo: () => void;
  onCancel?: () => void;
  /** 破壞性操作：預設焦點在「否」，誤按 Enter 不會執行。 */
  defaultNo?: boolean;
}) {
  const { t } = useI18n();
  useModal();
  useCommands({ "dialog.cancel": onCancel ?? onNo });
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30" role="dialog" aria-modal="true">
      <div className="w-[420px] max-w-[90vw] border border-border bg-surface p-4 shadow-xl select-text">
        <div className="mb-2 font-semibold">Quill</div>
        <div className="mb-4">
          {message}
          {detail ? <div className="mt-3 max-h-60 overflow-y-auto border border-border bg-surface-alt px-2 py-1 break-all whitespace-pre-wrap">{detail}</div> : null}
        </div>
        <div className="flex justify-end gap-2">
          <button autoFocus={!defaultNo} className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onYes}>
            {t("dialog.yes")}
          </button>
          <button autoFocus={defaultNo} className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onNo}>
            {t("dialog.no")}
          </button>
          {onCancel ? (
            <button className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onCancel}>
              {t("dialog.cancel")}
            </button>
          ) : null}
        </div>
      </div>
    </div>
  );
}
