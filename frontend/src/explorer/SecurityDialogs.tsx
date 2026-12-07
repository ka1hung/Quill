import { useEffect, useState, type ReactNode } from "react";
import { ExplorerService } from "../../bindings/quill/internal/service";
import type {
  DBRole as DBRoleRaw,
  DBUser as DBUserRaw,
  Login as LoginRaw,
  LoginMapping as LoginMappingRaw,
  RoleMembership,
} from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";

// Go 的 slice 在繫結中可能是 null：載入時一律換成空陣列，對話框內不必再判斷。
type LoginMapping = Omit<LoginMappingRaw, "roles"> & {
  roles: RoleMembership[];
};
type Login = Omit<LoginRaw, "serverRoles" | "mappings"> & {
  serverRoles: RoleMembership[];
  mappings: LoginMapping[];
};
type DBUser = Omit<DBUserRaw, "roles" | "logins" | "schemas"> & {
  roles: RoleMembership[];
  logins: string[];
  schemas: string[];
};
type DBRole = Omit<DBRoleRaw, "members"> & { members: RoleMembership[] };

const normLogin = (l: LoginRaw | null): Login | null =>
  l && {
    ...l,
    serverRoles: l.serverRoles ?? [],
    mappings: (l.mappings ?? []).map((m) => ({ ...m, roles: m.roles ?? [] })),
  };
const normUser = (u: DBUserRaw | null): DBUser | null =>
  u && {
    ...u,
    roles: u.roles ?? [],
    logins: u.logins ?? [],
    schemas: u.schemas ?? [],
  };
const normRole = (r: DBRoleRaw | null): DBRole | null =>
  r && { ...r, members: r.members ?? [] };

/** 登入／使用者／資料庫角色對話框的種類。 */
export type AccountDialogKind = "login" | "user" | "role";

export interface AccountDialogProps {
  kind: AccountDialogKind;
  serverId: string;
  /** 使用者與角色所在的資料庫 */
  database?: string;
  /** 空字串＝新增 */
  name: string;
  readOnly: boolean;
  /** 「指令碼」：在新查詢視窗開啟（同 SSMS 對話框上方的指令碼按鈕） */
  onScript: (text: string) => void;
  /** 已套用變更（重新整理物件總管） */
  onDone: () => void;
  onClose: () => void;
}

const btn =
  "min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";
const input =
  "w-full border border-border bg-surface px-1.5 py-0.5 disabled:opacity-60";

/** 角色核取清單；public 一律勾選且不能取消（同 SSMS）。 */
function RoleChecks({
  roles,
  onChange,
  disabled,
}: {
  roles: RoleMembership[];
  onChange: (next: RoleMembership[]) => void;
  disabled?: boolean;
}) {
  return (
    <div className="min-h-0 flex-1 overflow-auto border border-border bg-surface-alt p-1">
      {roles.map((r, i) => (
        <label key={r.name} className="flex items-center gap-2 px-1 py-0.5">
          <input
            type="checkbox"
            checked={r.member}
            disabled={disabled || r.name === "public"}
            onChange={(e) =>
              onChange(
                roles.map((x, j) =>
                  j === i ? { ...x, member: e.target.checked } : x,
                ),
              )
            }
          />
          {r.name}
        </label>
      ))}
    </div>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="grid grid-cols-[150px_1fr] items-center gap-2">
      <span>{label}</span>
      {children}
    </label>
  );
}

/** 對話框外框：左側「選取頁面」、右側內容、下方「指令碼／確定／取消」。 */
function Shell({
  title,
  pages,
  page,
  onPage,
  children,
  error,
  note,
  busy,
  canSave,
  onScript,
  onOk,
  onClose,
}: {
  title: string;
  pages: { id: string; label: string }[];
  page: string;
  onPage: (id: string) => void;
  children: ReactNode;
  error?: UserError;
  note?: string;
  busy: boolean;
  canSave: boolean;
  onScript: () => void;
  onOk: () => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  useModal();
  useCommands({ "dialog.cancel": onClose });
  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <div className="flex h-[78vh] max-h-[640px] w-[760px] max-w-[95vw] flex-col border border-border bg-surface text-[13px] shadow-xl">
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {title}
        </div>
        <div className="flex min-h-0 flex-1">
          <div className="w-40 shrink-0 border-r border-border bg-surface-alt py-1">
            <div className="px-2 pb-1 text-fg-muted">{t("sec.selectPage")}</div>
            {pages.map((p) => (
              <button
                key={p.id}
                className={`block w-full px-3 py-1 text-left ${p.id === page ? "bg-selection" : "hover:bg-surface"}`}
                onClick={() => onPage(p.id)}
              >
                {p.label}
              </button>
            ))}
          </div>
          <fieldset
            disabled={busy}
            className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 overflow-auto p-3"
          >
            {children}
          </fieldset>
        </div>
        <div className="flex items-center gap-2 border-t border-border bg-chrome px-3 py-2">
          <div className="min-w-0 flex-1 text-fg-muted select-text">
            {error ? (
              <span className="text-danger" title={error.detail}>
                {error.message}
                {error.suggestion ? ` ${error.suggestion}` : ""}
              </span>
            ) : (
              note
            )}
          </div>
          <button className={btn} disabled={busy} onClick={onScript}>
            {t("sec.script")}
          </button>
          <button className={btn} disabled={busy || !canSave} onClick={onOk}>
            {t("dialog.ok")}
          </button>
          <button className={btn} onClick={onClose}>
            {t("dialog.cancel")}
          </button>
        </div>
      </div>
    </div>
  );
}

/** 共用：載入、套用、產生指令碼的狀態。 */
function useAccount<T>(load: () => Promise<T | null>) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<UserError>();
  const [busy, setBusy] = useState(true);
  useEffect(() => {
    let alive = true;
    load()
      .then((d) => {
        if (alive && d) setData(d);
      })
      .catch((e: unknown) => alive && setError(toUserError(e)))
      .finally(() => alive && setBusy(false));
    return () => {
      alive = false;
    };
    // 只在開啟時載入一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setError(undefined);
    try {
      await f();
    } catch (e) {
      setError(toUserError(e));
    } finally {
      setBusy(false);
    }
  };
  return { data, setData, error, setError, busy, run };
}

// ---------- 登入 ----------

function LoginDialog(p: AccountDialogProps) {
  const { t } = useI18n();
  const isNew = p.name === "";
  const acc = useAccount<Login>(() =>
    ExplorerService.Login(p.serverId, p.name).then(normLogin),
  );
  const [page, setPage] = useState("general");
  const [name, setName] = useState(p.name);
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mustChange, setMustChange] = useState(false);
  const [selDb, setSelDb] = useState<string>();
  const l = acc.data;
  const update = (patch: Partial<Login>) =>
    l && acc.setData({ ...l, ...patch });
  const isSQL = l?.type === "sql";
  const other = l?.type === "other";

  const setMapping = (db: string, patch: Partial<LoginMapping>) =>
    update({
      mappings: (l?.mappings ?? []).map((m) =>
        m.database === db ? { ...m, ...patch } : m,
      ),
    });

  const change = () => {
    if (!l) throw new Error("not loaded");
    if (isSQL && (isNew || password !== "") && password !== confirm) {
      acc.setError({
        code: "query",
        message: t("sec.passwordMismatch"),
      } as UserError);
      return undefined;
    }
    return {
      new: isNew,
      name: name.trim(),
      type: l.type,
      password,
      setPassword: !isNew && password !== "",
      mustChange: isSQL && mustChange,
      checkPolicy: isSQL && l.checkPolicy,
      checkExpiration: isSQL && l.checkExpiration,
      defaultDatabase: l.defaultDatabase,
      disabled: l.disabled,
      serverRoles: l.serverRoles.filter((r) => r.member).map((r) => r.name),
      // 新增或已對應的資料庫才送出（未變動的資料庫不會產生任何語句）
      mappings: l.mappings.map((m) => ({ ...m, user: m.user || name.trim() })),
    };
  };

  const pages = [
    { id: "general", label: t("sec.page.general") },
    { id: "serverRoles", label: t("sec.page.serverRoles") },
    { id: "mapping", label: t("sec.page.mapping") },
    { id: "status", label: t("sec.page.status") },
  ];
  const mapped = l?.mappings.find((m) => m.database === selDb);

  return (
    <Shell
      title={
        isNew ? t("sec.loginTitleNew") : t("sec.loginTitle", { name: p.name })
      }
      pages={pages}
      page={page}
      onPage={setPage}
      error={acc.error}
      note={
        !l
          ? t("sec.loading")
          : p.readOnly
            ? t("sec.readOnly")
            : other
              ? t("sec.otherLogin")
              : undefined
      }
      busy={acc.busy}
      canSave={!!l && !p.readOnly && !other && name.trim() !== ""}
      onClose={p.onClose}
      onScript={() =>
        void acc.run(async () => {
          const c = change();
          if (c)
            p.onScript(
              await ExplorerService.LoginScript(p.serverId, {
                ...c,
                password: c.password || "x",
              }),
            );
        })
      }
      onOk={() =>
        void acc.run(async () => {
          const c = change();
          if (!c) return;
          await ExplorerService.SaveLogin(p.serverId, c);
          p.onDone();
          p.onClose();
        })
      }
    >
      {!l ? null : page === "general" ? (
        <>
          <Field label={t("sec.loginName")}>
            <input
              className={input}
              autoFocus={isNew}
              value={name}
              disabled={!isNew}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          {isNew ? (
            <div className="flex flex-col gap-1 pl-1">
              <label className="flex items-center gap-2">
                <input
                  type="radio"
                  checked={l.type === "windows"}
                  onChange={() => update({ type: "windows" })}
                />
                {t("sec.windowsAuth")}
              </label>
              <label className="flex items-center gap-2">
                <input
                  type="radio"
                  checked={l.type === "sql"}
                  onChange={() => update({ type: "sql" })}
                />
                {t("sec.sqlAuth")}
              </label>
            </div>
          ) : (
            <Field label="">
              <span className="text-fg-muted">
                {isSQL ? t("sec.sqlAuth") : t("sec.windowsAuth")}
              </span>
            </Field>
          )}
          <div
            className={`flex flex-col gap-2 pl-6 ${isSQL ? "" : "opacity-50"}`}
          >
            <Field label={t("sec.password")}>
              <input
                className={input}
                type="password"
                autoComplete="new-password"
                disabled={!isSQL}
                placeholder={isNew ? "" : t("sec.passwordKeep")}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </Field>
            <Field label={t("sec.confirmPassword")}>
              <input
                className={input}
                type="password"
                autoComplete="new-password"
                disabled={!isSQL}
                value={confirm}
                onChange={(e) => setConfirm(e.target.value)}
              />
            </Field>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                disabled={!isSQL}
                checked={l.checkPolicy}
                onChange={(e) =>
                  update(
                    e.target.checked
                      ? { checkPolicy: true }
                      : { checkPolicy: false, checkExpiration: false },
                  )
                }
              />
              {t("sec.enforcePolicy")}
            </label>
            <label className="flex items-center gap-2 pl-5">
              <input
                type="checkbox"
                disabled={!isSQL || !l.checkPolicy}
                checked={l.checkExpiration}
                onChange={(e) => update({ checkExpiration: e.target.checked })}
              />
              {t("sec.enforceExpiration")}
            </label>
            <label className="flex items-center gap-2 pl-5">
              <input
                type="checkbox"
                disabled={
                  !isSQL || !l.checkExpiration || (!isNew && password === "")
                }
                checked={mustChange && l.checkExpiration}
                onChange={(e) => setMustChange(e.target.checked)}
              />
              {t("sec.mustChange")}
            </label>
          </div>
          <Field label={t("sec.defaultDatabase")}>
            <select
              className={input}
              value={l.defaultDatabase}
              onChange={(e) => update({ defaultDatabase: e.target.value })}
            >
              {l.mappings.some(
                (m) => m.database === l.defaultDatabase,
              ) ? null : (
                <option>{l.defaultDatabase}</option>
              )}
              {l.mappings.map((m) => (
                <option key={m.database}>{m.database}</option>
              ))}
            </select>
          </Field>
        </>
      ) : page === "serverRoles" ? (
        <>
          <div className="text-fg-muted">{t("sec.serverRolesHint")}</div>
          <RoleChecks
            roles={l.serverRoles}
            onChange={(serverRoles) => update({ serverRoles })}
          />
        </>
      ) : page === "mapping" ? (
        <>
          <div>{t("sec.mappedUsers")}</div>
          <div className="max-h-[45%] min-h-24 overflow-auto border border-border">
            <table className="w-full border-collapse">
              <thead className="sticky top-0 bg-chrome">
                <tr className="text-left">
                  <th className="w-12 px-2 py-0.5 font-normal">
                    {t("sec.col.map")}
                  </th>
                  <th className="px-2 py-0.5 font-normal">
                    {t("sec.col.database")}
                  </th>
                  <th className="px-2 py-0.5 font-normal">
                    {t("sec.col.user")}
                  </th>
                  <th className="px-2 py-0.5 font-normal">
                    {t("sec.col.schema")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {l.mappings.map((m) => {
                  const owner = m.user === "dbo";
                  return (
                    <tr
                      key={m.database}
                      className={
                        m.database === selDb
                          ? "bg-selection"
                          : "hover:bg-surface-alt"
                      }
                      onClick={() => setSelDb(m.database)}
                    >
                      <td className="px-2 py-0.5 text-center">
                        <input
                          type="checkbox"
                          checked={m.mapped}
                          disabled={owner}
                          onChange={(e) => {
                            setSelDb(m.database);
                            setMapping(m.database, {
                              mapped: e.target.checked,
                              user: m.user || name.trim(),
                              defaultSchema: m.defaultSchema || "dbo",
                              roles: m.roles.map((r) =>
                                r.name === "public"
                                  ? { ...r, member: e.target.checked }
                                  : r,
                              ),
                            });
                          }}
                        />
                      </td>
                      <td className="px-2 py-0.5">{m.database}</td>
                      <td className="px-1 py-0.5">
                        <input
                          className={input}
                          disabled={!m.mapped || owner}
                          value={m.mapped ? m.user || name : ""}
                          onChange={(e) =>
                            setMapping(m.database, { user: e.target.value })
                          }
                        />
                      </td>
                      <td className="px-1 py-0.5">
                        <input
                          className={input}
                          disabled={!m.mapped || owner}
                          value={m.mapped ? m.defaultSchema : ""}
                          onChange={(e) =>
                            setMapping(m.database, {
                              defaultSchema: e.target.value,
                            })
                          }
                        />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          {mapped?.mapped ? (
            <>
              <div>{t("sec.dbRoles", { db: mapped.database })}</div>
              <RoleChecks
                roles={mapped.roles}
                disabled={mapped.user === "dbo"}
                onChange={(roles) => setMapping(mapped.database, { roles })}
              />
            </>
          ) : (
            <div className="text-fg-muted">{t("sec.dbRolesPick")}</div>
          )}
        </>
      ) : (
        <>
          <div>{t("sec.loginStatus")}</div>
          <label className="flex items-center gap-2 pl-4">
            <input
              type="radio"
              checked={!l.disabled}
              onChange={() => update({ disabled: false })}
            />
            {t("sec.enabled")}
          </label>
          <label className="flex items-center gap-2 pl-4">
            <input
              type="radio"
              checked={l.disabled}
              onChange={() => update({ disabled: true })}
            />
            {t("sec.disabled")}
          </label>
        </>
      )}
    </Shell>
  );
}

// ---------- 資料庫使用者 ----------

function UserDialog(p: AccountDialogProps) {
  const { t } = useI18n();
  const isNew = p.name === "";
  const db = p.database ?? "";
  const acc = useAccount<DBUser>(() =>
    ExplorerService.User(p.serverId, db, p.name).then(normUser),
  );
  const [page, setPage] = useState("general");
  const u = acc.data;
  const update = (patch: Partial<DBUser>) =>
    u && acc.setData({ ...u, ...patch });
  const special = u?.type === "other";
  const change = () => ({
    database: db,
    new: isNew,
    name: u?.name.trim() ?? "",
    type: u?.type ?? "withLogin",
    login: u?.login ?? "",
    defaultSchema: u?.defaultSchema ?? "",
    roles: (u?.roles ?? []).filter((r) => r.member).map((r) => r.name),
  });
  return (
    <Shell
      title={
        isNew ? t("sec.userTitleNew") : t("sec.userTitle", { name: p.name })
      }
      pages={[
        { id: "general", label: t("sec.page.general") },
        { id: "membership", label: t("sec.page.membership") },
      ]}
      page={page}
      onPage={setPage}
      error={acc.error}
      note={
        !u
          ? t("sec.loading")
          : p.readOnly
            ? t("sec.readOnly")
            : special
              ? t("sec.special")
              : undefined
      }
      busy={acc.busy}
      canSave={
        !!u &&
        !p.readOnly &&
        !special &&
        u.name.trim() !== "" &&
        (u.type !== "withLogin" || u.login !== "")
      }
      onClose={p.onClose}
      onScript={() =>
        void acc.run(async () =>
          p.onScript(await ExplorerService.UserScript(p.serverId, change())),
        )
      }
      onOk={() =>
        void acc.run(async () => {
          await ExplorerService.SaveUser(p.serverId, change());
          p.onDone();
          p.onClose();
        })
      }
    >
      {!u ? null : page === "general" ? (
        <>
          <Field label={t("sec.userType")}>
            <select
              className={input}
              disabled={!isNew}
              value={u.type}
              onChange={(e) => update({ type: e.target.value })}
            >
              <option value="withLogin">{t("sec.userWithLogin")}</option>
              <option value="withoutLogin">{t("sec.userWithoutLogin")}</option>
              {u.type === "windows" ? (
                <option value="windows">{t("sec.userWindows")}</option>
              ) : null}
              {u.type === "other" ? (
                <option value="other">{u.name}</option>
              ) : null}
            </select>
          </Field>
          <Field label={t("sec.userName")}>
            <input
              className={input}
              autoFocus={isNew}
              disabled={!isNew}
              value={u.name}
              onChange={(e) => update({ name: e.target.value })}
            />
          </Field>
          {u.type !== "withoutLogin" ? (
            <Field label={t("sec.loginName")}>
              <select
                className={input}
                disabled={!isNew}
                value={u.login}
                onChange={(e) =>
                  update({
                    login: e.target.value,
                    name: u.name || e.target.value,
                  })
                }
              >
                <option value="" />
                {u.logins.includes(u.login) || !u.login ? null : (
                  <option>{u.login}</option>
                )}
                {u.logins.map((x) => (
                  <option key={x}>{x}</option>
                ))}
              </select>
            </Field>
          ) : null}
          <Field label={t("sec.defaultSchema")}>
            <select
              className={input}
              disabled={special}
              value={u.defaultSchema}
              onChange={(e) => update({ defaultSchema: e.target.value })}
            >
              {u.schemas.includes(u.defaultSchema) ? null : (
                <option>{u.defaultSchema}</option>
              )}
              {u.schemas.map((x) => (
                <option key={x}>{x}</option>
              ))}
            </select>
          </Field>
        </>
      ) : (
        <>
          <div>{t("sec.roleMembership")}</div>
          <RoleChecks
            roles={u.roles}
            disabled={special}
            onChange={(roles) => update({ roles })}
          />
        </>
      )}
    </Shell>
  );
}

// ---------- 資料庫角色 ----------

function RoleDialog(p: AccountDialogProps) {
  const { t } = useI18n();
  const isNew = p.name === "";
  const db = p.database ?? "";
  const acc = useAccount<DBRole>(() =>
    ExplorerService.Role(p.serverId, db, p.name).then(normRole),
  );
  const r = acc.data;
  const update = (patch: Partial<DBRole>) =>
    r && acc.setData({ ...r, ...patch });
  const change = () => ({
    database: db,
    new: isNew,
    name: r?.name.trim() ?? "",
    owner: r?.owner ?? "",
    members: (r?.members ?? []).filter((m) => m.member).map((m) => m.name),
  });
  return (
    <Shell
      title={
        isNew ? t("sec.roleTitleNew") : t("sec.roleTitle", { name: p.name })
      }
      pages={[{ id: "general", label: t("sec.page.general") }]}
      page="general"
      onPage={() => undefined}
      error={acc.error}
      note={
        !r
          ? t("sec.loading")
          : p.readOnly
            ? t("sec.readOnly")
            : r.fixed
              ? t("sec.fixedRole")
              : undefined
      }
      busy={acc.busy}
      canSave={!!r && !p.readOnly && r.name.trim() !== ""}
      onClose={p.onClose}
      onScript={() =>
        void acc.run(async () =>
          p.onScript(await ExplorerService.RoleScript(p.serverId, change())),
        )
      }
      onOk={() =>
        void acc.run(async () => {
          await ExplorerService.SaveRole(p.serverId, change());
          p.onDone();
          p.onClose();
        })
      }
    >
      {!r ? null : (
        <>
          <Field label={t("sec.roleName")}>
            <input
              className={input}
              autoFocus={isNew}
              disabled={!isNew}
              value={r.name}
              onChange={(e) => update({ name: e.target.value })}
            />
          </Field>
          <Field label={t("sec.owner")}>
            <input
              className={input}
              disabled={r.fixed}
              value={r.owner}
              onChange={(e) => update({ owner: e.target.value })}
            />
          </Field>
          <div>{t("sec.roleMembers")}</div>
          <RoleChecks
            roles={r.members}
            onChange={(members) => update({ members })}
          />
        </>
      )}
    </Shell>
  );
}

export function AccountDialog(p: AccountDialogProps) {
  if (p.kind === "login") return <LoginDialog {...p} />;
  if (p.kind === "user") return <UserDialog {...p} />;
  return <RoleDialog {...p} />;
}
