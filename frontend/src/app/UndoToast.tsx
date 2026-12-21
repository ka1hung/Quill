import { useI18n } from "../i18n";
import { undoAction, usePendingActions } from "./undo";

/** 同時最多顯示幾個提示（最新的在最下面），避免疊成一大片。 */
const MAX_VISIBLE = 3;

/**
 * 破壞性操作後的提示列：5 秒內可按「復原」。
 * 放在右下角狀態列上方、層級低於對話框，不會蓋住對話框的按鈕。
 */
export function UndoToast() {
  const { t } = useI18n();
  const list = usePendingActions();
  if (list.length === 0) return null;
  return (
    <div className="pointer-events-none fixed right-3 bottom-8 z-40 flex flex-col items-end gap-1">
      {list.slice(-MAX_VISIBLE).map((a) => (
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
