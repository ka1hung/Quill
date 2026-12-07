import { useEffect, useState } from "react";
import {
  ConnectionService,
  QueryService,
} from "../../bindings/quill/internal/service";
import type { QueryOptions } from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

/** SSMS 的預設查詢選項。 */
export const DEFAULT_OPTIONS: QueryOptions = {
  execTimeoutSec: 0,
  rowCount: 0,
  noCount: false,
  isolationLevel: "",
  lockTimeoutMs: -1,
  statisticsTime: false,
  statisticsIO: false,
};

const LEVELS = [
  "READ UNCOMMITTED",
  "READ COMMITTED",
  "REPEATABLE READ",
  "SNAPSHOT",
  "SERIALIZABLE",
];

/**
 * 查詢選項（照 SSMS：查詢 › 查詢選項 › 執行）：逾時、SET ROWCOUNT、SET NOCOUNT、交易隔離等級、鎖定逾時、
 * STATISTICS TIME／IO。按確定套用到這個查詢視窗的連線；勾選「存為此連線的預設值」之後連到同一連線的視窗自動套用。
 * SQLite 只顯示有對應的項目（逾時、NOCOUNT、鎖定等候逾時）。
 */
export function QueryOptionsDialog({
  windowId,
  mssql,
  onClose,
  onError,
}: {
  windowId: string;
  mssql: boolean;
  onClose: () => void;
  onError: (e: UserError) => void;
}) {
  const { t } = useI18n();
  const [o, setO] = useState<QueryOptions>();
  const [saveDefault, setSaveDefault] = useState(false);
  const [busy, setBusy] = useState(false);
  useModal();
  useCommands({ "dialog.cancel": onClose });

  useEffect(() => {
    QueryService.QueryOptions(windowId)
      .then((x) => setO(x))
      .catch((e: unknown) => {
        onError(toUserError(e));
        onClose();
      });
  }, [windowId]); // eslint-disable-line react-hooks/exhaustive-deps

  const set = (patch: Partial<QueryOptions>) =>
    setO((cur) => (cur ? { ...cur, ...patch } : cur));
  const int = (s: string, min: number) => {
    const n = Math.trunc(Number(s));
    return Number.isFinite(n) ? Math.max(min, n) : min;
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!o) return;
    setBusy(true);
    try {
      await QueryService.SetQueryOptions(windowId, o);
      if (saveDefault)
        await ConnectionService.SaveDefaultQueryOptions(windowId, o, false);
      onClose();
    } catch (err) {
      onError(toUserError(err));
    } finally {
      setBusy(false);
    }
  };

  const field = "h-6 w-28 border border-border bg-surface px-1 text-right";
  const row = "flex items-center justify-between gap-4 py-1";

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <form
        className="w-[520px] max-w-[95vw] border border-border bg-surface text-[13px] shadow-xl"
        onSubmit={(e) => void submit(e)}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {t("options.title")}
        </div>
        {o ? (
          <div className="p-3">
            <label className={row}>
              <span>{t("options.execTimeout")}</span>
              <input
                type="number"
                min={0}
                autoFocus
                className={field}
                value={o.execTimeoutSec}
                onChange={(e) =>
                  set({ execTimeoutSec: int(e.target.value, 0) })
                }
              />
            </label>
            {mssql ? (
              <label className={row}>
                <span>SET ROWCOUNT</span>
                <input
                  type="number"
                  min={0}
                  className={field}
                  value={o.rowCount}
                  onChange={(e) => set({ rowCount: int(e.target.value, 0) })}
                />
              </label>
            ) : null}
            <label className={row}>
              <span>
                {mssql ? "SET LOCK_TIMEOUT" : t("options.busyTimeout")}
              </span>
              <input
                type="number"
                min={-1}
                className={field}
                value={o.lockTimeoutMs}
                onChange={(e) =>
                  set({ lockTimeoutMs: int(e.target.value, -1) })
                }
              />
            </label>
            {mssql ? (
              <label className={row}>
                <span>SET TRANSACTION ISOLATION LEVEL</span>
                <select
                  className="h-6 border border-border bg-surface px-1"
                  value={o.isolationLevel || "READ COMMITTED"}
                  onChange={(e) =>
                    set({
                      isolationLevel:
                        e.target.value === "READ COMMITTED"
                          ? ""
                          : e.target.value,
                    })
                  }
                >
                  {LEVELS.map((l) => (
                    <option key={l} value={l}>
                      {l}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
            <label className="flex items-center gap-2 py-1">
              <input
                type="checkbox"
                checked={o.noCount}
                onChange={(e) => set({ noCount: e.target.checked })}
              />
              SET NOCOUNT
            </label>
            {mssql ? (
              <>
                <label className="flex items-center gap-2 py-1">
                  <input
                    type="checkbox"
                    checked={o.statisticsTime}
                    onChange={(e) => set({ statisticsTime: e.target.checked })}
                  />
                  SET STATISTICS TIME
                </label>
                <label className="flex items-center gap-2 py-1">
                  <input
                    type="checkbox"
                    checked={o.statisticsIO}
                    onChange={(e) => set({ statisticsIO: e.target.checked })}
                  />
                  SET STATISTICS IO
                </label>
              </>
            ) : null}
            <p className="pt-1 text-[12px] text-fg-muted">
              {t("options.hint")}
            </p>
            <label className="mt-2 flex items-center gap-2 border-t border-border pt-2">
              <input
                type="checkbox"
                checked={saveDefault}
                onChange={(e) => setSaveDefault(e.target.checked)}
              />
              {t("options.saveDefault")}
            </label>
          </div>
        ) : (
          <div className="p-3 text-fg-muted">{t("details.loading")}</div>
        )}
        <div className="flex justify-between gap-2 border-t border-border bg-chrome px-3 py-2">
          <button
            type="button"
            className="border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            disabled={!o}
            onClick={() => setO({ ...DEFAULT_OPTIONS })}
          >
            {t("options.reset")}
          </button>
          <div className="flex gap-2">
            <button
              type="submit"
              disabled={!o || busy}
              className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
            >
              {t("dialog.ok")}
            </button>
            <button
              type="button"
              className="min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt"
              onClick={onClose}
            >
              {t("dialog.cancel")}
            </button>
          </div>
        </div>
      </form>
    </div>
  );
}
