import { useI18n } from "../i18n";
import { undoAction, usePendingActions } from "./undo";

/** 破壞性操作後的提示列：5 秒內可按「復原」。 */
export function UndoToast() {
  const { t } = useI18n();
  const list = usePendingActions();
  if (list.length === 0) return null;
  return (
    <div className="pointer-events-none fixed bottom-8 left-1/2 z-[70] flex -translate-x-1/2 flex-col items-center gap-1">
      {list.map((a) => (
        <div
          key={a.id}
          role="status"
          className="pointer-events-auto flex items-center gap-3 border border-border bg-chrome px-3 py-1.5 text-[13px] shadow-lg"
        >
          <span>{a.message}</span>
          <button
            className="font-semibold text-accent hover:underline"
            onClick={() => undoAction(a.id)}
          >
            {t("undo.undo")}
          </button>
        </div>
      ))}
    </div>
  );
}
