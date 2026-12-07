import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";

/** 是／否確認對話框（取代瀏覽器 confirm，外觀與其他對話框一致）。Esc 等同「否」。 */
export function ConfirmDialog({ message, onYes, onNo }: { message: string; onYes: () => void; onNo: () => void }) {
  const { t } = useI18n();
  useModal();
  useCommands({ "dialog.cancel": onNo });
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30" role="dialog" aria-modal="true">
      <div className="w-[420px] max-w-[90vw] border border-border bg-surface p-4 shadow-xl select-text">
        <div className="mb-2 font-semibold">Quill</div>
        <div className="mb-4">{message}</div>
        <div className="flex justify-end gap-2">
          <button autoFocus className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onYes}>
            {t("dialog.yes")}
          </button>
          <button className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt" onClick={onNo}>
            {t("dialog.no")}
          </button>
        </div>
      </div>
    </div>
  );
}
