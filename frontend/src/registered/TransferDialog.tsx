import { useState } from "react";
import { Dialogs } from "@wailsio/runtime";
import { RegisteredService } from "../../bindings/quill/internal/service";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

const EXT = "*.quillservers";

/**
 * 已註冊的伺服器 › 工作 › 匯出／匯入（同 SSMS）：把群組與連線設定存成檔案，帶到另一台電腦或分享給同事。
 * 檔案一律不含密碼；預設也不含登入名稱。
 */
export function TransferDialog({
  mode,
  group,
  groups,
  onDone,
  onCancel,
}: {
  mode: "export" | "import";
  /** 右鍵的群組；空白＝全部（最上層）。 */
  group: string;
  groups: string[];
  onDone: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [path, setPath] = useState("");
  const [noUser, setNoUser] = useState(true);
  const [into, setInto] = useState(group);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<UserError>();
  const [done, setDone] = useState("");
  useModal();
  const close = () => (done ? onDone() : onCancel());
  useCommands({ "dialog.cancel": close });

  const browse = async () => {
    try {
      const p =
        mode === "export"
          ? await Dialogs.SaveFile({
              Title: t("registered.exportTitle"),
              Filename: (group || "RegisteredServers") + ".quillservers",
              Filters: [
                { DisplayName: t("registered.fileFilter"), Pattern: EXT },
              ],
            })
          : await Dialogs.OpenFile({
              Title: t("registered.importTitle"),
              CanChooseFiles: true,
              Filters: [
                { DisplayName: t("registered.fileFilter"), Pattern: EXT },
                { DisplayName: "*.*", Pattern: "*.*" },
              ],
            });
      const f = (Array.isArray(p) ? p[0] : p) as string | undefined;
      if (f) setPath(f);
    } catch (e) {
      setError(toUserError(e));
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!path || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      if (mode === "export") {
        const n = await RegisteredService.ExportRegistered(
          group,
          path,
          !noUser,
        );
        setDone(t("registered.exported", { n: String(n), path }));
      } else {
        const r = await RegisteredService.ImportRegistered(path, into);
        setDone(
          t("registered.imported", {
            groups: String(r.groups),
            servers: String(r.servers),
            skipped: String(r.skipped),
          }),
        );
      }
    } catch (err) {
      setError(toUserError(err));
    } finally {
      setBusy(false);
    }
  };

  const btn =
    "min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";
  const title = t(
    mode === "export" ? "registered.exportTitle" : "registered.importTitle",
  );

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <form
        className="w-[520px] max-w-[90vw] border border-border bg-surface text-[13px] shadow-xl"
        onSubmit={submit}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {title}
        </div>
        <fieldset disabled={busy || !!done} className="flex flex-col gap-3 p-4">
          {mode === "export" ? (
            <div>
              {t("registered.exportScope")}{" "}
              <b>{group || t("registered.allServers")}</b>
            </div>
          ) : null}
          <label className="flex flex-col gap-1">
            <span>
              {t(
                mode === "export"
                  ? "registered.exportFile"
                  : "registered.importFile",
              )}
            </span>
            <div className="flex gap-2">
              <input
                autoFocus
                className="min-w-0 flex-1 border border-border bg-surface px-2 py-1 outline-none focus:border-accent"
                value={path}
                onChange={(e) => setPath(e.target.value)}
              />
              <button
                type="button"
                className={btn}
                onClick={() => void browse()}
              >
                {t("task.browse")}
              </button>
            </div>
          </label>
          {mode === "export" ? (
            <label className="flex items-center gap-1">
              <input
                type="checkbox"
                checked={noUser}
                onChange={(e) => setNoUser(e.target.checked)}
              />
              {t("registered.noUser")}
            </label>
          ) : (
            <label className="flex flex-col gap-1">
              <span>{t("registered.importInto")}</span>
              <select
                className="h-7 border border-border bg-surface px-1"
                value={into}
                onChange={(e) => setInto(e.target.value)}
              >
                <option value="">{t("registered.keepGroups")}</option>
                {groups.map((g) => (
                  <option key={g} value={g}>
                    {g}
                  </option>
                ))}
              </select>
            </label>
          )}
          <div className="text-fg-muted">
            {t(
              mode === "export"
                ? "registered.exportHint"
                : "registered.importHint",
            )}
          </div>
          {error ? (
            <div className="border-l-4 border-red-500 bg-surface-alt px-2 py-1 select-text">
              {error.message}
              {error.suggestion ? (
                <div className="text-fg-muted">{error.suggestion}</div>
              ) : null}
            </div>
          ) : null}
        </fieldset>
        <div className="flex items-center gap-2 border-t border-border bg-chrome px-3 py-2">
          <span className="min-w-0 flex-1 break-all text-fg-muted select-text">
            {done}
          </span>
          {!done ? (
            <button type="submit" className={btn} disabled={!path || busy}>
              {t("dialog.ok")}
            </button>
          ) : null}
          <button type="button" className={btn} onClick={close}>
            {t(done ? "dialog.close" : "dialog.cancel")}
          </button>
        </div>
      </form>
    </div>
  );
}
