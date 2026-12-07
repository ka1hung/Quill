import { useEffect, useState } from "react";
import {
  ConnectionService,
  RegisteredService,
} from "../../bindings/quill/internal/service";
import type {
  RegisteredServer,
  SavedConnection,
} from "../../bindings/quill/internal/service/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

function connLabel(c: SavedConnection): string {
  const where = c.server || c.filePath;
  return c.user ? `${where} (${c.user})` : where;
}

/**
 * 新增伺服器註冊／屬性：從已儲存的連線（「連接到伺服器」用過的）挑一個，
 * 給一個顯示名稱並放進群組。match 用於從物件總管「註冊…」時預先選好對應的連線。
 */
export function RegisterDialog({
  groups,
  group,
  edit,
  match,
  onDone,
  onCancel,
}: {
  /** 既有群組（輸入時提示）；未提供時自行讀取。 */
  groups?: string[];
  group: string;
  edit?: RegisteredServer;
  match?: { driver: string; server: string; user: string };
  onDone: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [conns, setConns] = useState<SavedConnection[]>([]);
  const [connId, setConnId] = useState(edit?.connId ?? "");
  const [name, setName] = useState(edit?.name ?? "");
  const [grp, setGrp] = useState(group);
  const [error, setError] = useState<UserError>();
  const [busy, setBusy] = useState(false);
  const [loadedGroups, setLoadedGroups] = useState<string[]>([]);
  useModal();

  useEffect(() => {
    if (groups) return;
    RegisteredService.Tree()
      .then((tr) => setLoadedGroups(tr.groups ?? []))
      .catch(() => undefined);
  }, [groups]);
  const groupList = groups ?? loadedGroups;
  useCommands({ "dialog.cancel": onCancel });

  useEffect(() => {
    let alive = true;
    ConnectionService.List()
      .then((list) => {
        if (!alive) return;
        const all = list ?? [];
        setConns(all);
        if (edit) return;
        const m = match
          ? all.find(
              (c) =>
                c.driver === match.driver &&
                (c.server || c.filePath).toLowerCase() ===
                  match.server.toLowerCase() &&
                (!match.user ||
                  c.user.toLowerCase() === match.user.toLowerCase()),
            )
          : undefined;
        const pick = m ?? all[0];
        if (pick) setConnId(pick.id);
      })
      .catch((e: unknown) => setError(toUserError(e)));
    return () => {
      alive = false;
    };
  }, [edit, match]);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    RegisteredService.Register({ id: edit?.id ?? "", connId, name, group: grp })
      .then(onDone)
      .catch((err: unknown) => setError(toUserError(err)))
      .finally(() => setBusy(false));
  };

  const input =
    "border border-border bg-surface px-2 py-1 outline-none focus:border-accent";
  const selected = conns.find((c) => c.id === connId);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
      aria-label={t("registered.newRegistration")}
    >
      <form
        className="w-[460px] max-w-[92vw] border border-border bg-surface shadow-xl"
        onSubmit={submit}
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {edit
            ? t("term.properties")
            : t("registered.newRegistration").replace("...", "")}
        </div>
        <div className="flex flex-col gap-3 p-4">
          {conns.length === 0 ? (
            <div className="text-fg-muted">
              {t("registered.noSavedConnections")}
            </div>
          ) : null}
          <label className="flex flex-col gap-1">
            <span>{t("registered.connection")}</span>
            <select
              className={input}
              value={connId}
              onChange={(e) => setConnId(e.target.value)}
            >
              {conns.map((c) => (
                <option key={c.id} value={c.id}>
                  {connLabel(c)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("registered.serverName")}</span>
            <input
              className={input}
              value={name}
              placeholder={selected ? selected.server || selected.filePath : ""}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("registered.group")}</span>
            <input
              className={input}
              list="quill-server-groups"
              value={grp}
              placeholder={t("registered.topLevel")}
              onChange={(e) => setGrp(e.target.value)}
            />
            <datalist id="quill-server-groups">
              {groupList.map((g) => (
                <option key={g} value={g} />
              ))}
            </datalist>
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
            disabled={busy || !connId}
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
