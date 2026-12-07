import { useEffect, useMemo, useRef, useState } from "react";
import { Dialogs } from "@wailsio/runtime";
import { ConnectionService } from "../../bindings/quill/internal/service";
import type {
  ConnInfo,
  SavedConnection,
} from "../../bindings/quill/internal/service";
import type { Connection } from "../../bindings/quill/internal/store/models";
import {
  AuthMethod,
  EncryptMode,
} from "../../bindings/quill/internal/driver/models";
import { useI18n } from "../i18n";
import { detectPlatform, useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "./errors";
import { ErrorDialog } from "./ErrorDialog";
import { deferDestructive } from "./undo";

type ServerType = "mssql" | "sqlite";

/** 「使用自訂色彩」的預設值：紅色代表正式機。 */
const DEFAULT_COLOR = "#c00000";
const DEFAULT_TIMEOUT = 15;

interface Form {
  serverType: ServerType;
  server: string;
  filePath: string;
  auth: AuthMethod;
  user: string;
  password: string;
  passwordFromStore: boolean; // 密碼欄顯示「●●●●」，實際密碼存在系統認證管理員
  remember: boolean;
  encrypt: EncryptMode;
  trust: boolean;
  database: string;
  timeout: number;
  useColor: boolean;
  color: string;
  readOnly: boolean;
}

const emptyForm: Form = {
  serverType: "mssql",
  server: "",
  filePath: "",
  auth: AuthMethod.AuthWindows,
  user: "",
  password: "",
  passwordFromStore: false,
  remember: false,
  encrypt: EncryptMode.EncryptMandatory,
  trust: false,
  database: "",
  timeout: DEFAULT_TIMEOUT,
  useColor: false,
  color: DEFAULT_COLOR,
  readOnly: false,
};

function fromSaved(c: SavedConnection): Form {
  return {
    serverType: c.driver === "sqlite" ? "sqlite" : "mssql",
    server: c.server,
    filePath: c.filePath,
    auth: c.auth || AuthMethod.AuthSQL,
    user: c.user,
    password: "",
    passwordFromStore: c.hasPassword,
    remember: c.rememberPassword,
    encrypt: c.encrypt || EncryptMode.EncryptMandatory,
    trust: c.trustServerCertificate,
    database: c.database,
    timeout: c.connectTimeoutSec || DEFAULT_TIMEOUT,
    useColor: !!c.color,
    color: c.color || DEFAULT_COLOR,
    readOnly: c.readOnly,
  };
}

function toConnection(f: Form, id: string): Connection {
  const sqlite = f.serverType === "sqlite";
  return {
    id,
    name: "",
    driver: f.serverType,
    server: sqlite ? "" : f.server.trim(),
    filePath: sqlite ? f.filePath.trim() : "",
    auth: sqlite ? AuthMethod.$zero : f.auth,
    user: sqlite ? "" : f.user.trim(),
    database: sqlite ? "" : f.database.trim(),
    encrypt: sqlite ? EncryptMode.$zero : f.encrypt,
    trustServerCertificate: !sqlite && f.trust,
    connectTimeoutSec: f.timeout,
    color: f.useColor ? f.color : "",
    readOnly: f.readOnly,
    rememberPassword: !sqlite && f.remember,
    lastUsed: "0001-01-01T00:00:00Z", // Go 端儲存時更新
  };
}

/** 與伺服器名稱（或檔案）、驗證、登入相同的已存連線。 */
function findSaved(
  list: SavedConnection[],
  f: Form,
): SavedConnection | undefined {
  const eq = (a: string, b: string) =>
    a.trim().toLowerCase() === b.trim().toLowerCase();
  if (f.serverType === "sqlite")
    return list.find(
      (c) => c.driver === "sqlite" && c.filePath === f.filePath.trim(),
    );
  return list.find(
    (c) =>
      c.driver === "mssql" &&
      eq(c.server, f.server) &&
      c.auth === f.auth &&
      eq(c.user, f.user),
  );
}

function Row({
  label,
  children,
  disabled,
}: {
  label: string;
  children: React.ReactNode;
  disabled?: boolean;
}) {
  return (
    <label
      className={`grid grid-cols-[150px_1fr] items-center gap-2 ${disabled ? "text-fg-muted" : ""}`}
    >
      <span>{label}</span>
      {children}
    </label>
  );
}

const inputCls =
  "h-6 min-w-0 border border-border bg-surface px-1 disabled:bg-surface-alt disabled:text-fg-muted";
const btnCls =
  "min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";

/**
 * 連接到伺服器（照 SSMS）：伺服器類型、伺服器名稱、驗證、登入、密碼、記住密碼、加密、信任伺服器憑證；
 * 「選項 >>」展開連線屬性：連接到資料庫、連線逾時、使用自訂色彩、唯讀。
 */
export function ConnectDialog({
  windowId,
  initialConnId,
  onConnected,
  onCancel,
}: {
  windowId: string;
  /** 預先選好的已儲存連線；未指定時帶入最近一筆。 */
  initialConnId?: string;
  onConnected: (conn: ConnInfo) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const mac = detectPlatform() === "mac";
  const [saved, setSaved] = useState<SavedConnection[]>([]);
  const [form, setForm] = useState<Form>(emptyForm);
  const [options, setOptions] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<UserError>();
  const pending = useRef<{ cancel(): void } | null>(null);
  const serverInput = useRef<HTMLInputElement>(null);

  useModal();

  // 載入最近使用的連線，預設帶入最近一筆（同 SSMS）
  useEffect(() => {
    let alive = true;
    void ConnectionService.List().then((list) => {
      if (!alive || !list) return;
      setSaved(list);
      const first = list.find((c) => c.id === initialConnId) ?? list[0];
      if (first) setForm(fromSaved(first));
      serverInput.current?.select();
    });
    return () => {
      alive = false;
    };
  }, [initialConnId]);

  const cancel = () => {
    if (busy) {
      pending.current?.cancel();
      return;
    }
    onCancel();
  };
  useCommands({
    "dialog.cancel": () => (error ? setError(undefined) : cancel()),
  });

  // 切換伺服器類型後把焦點放回伺服器名稱（或檔案）欄
  const firstType = useRef(true);
  useEffect(() => {
    if (firstType.current) {
      firstType.current = false;
      return;
    }
    serverInput.current?.focus();
  }, [form.serverType]);

  const set = (patch: Partial<Form>) => setForm((f) => ({ ...f, ...patch }));
  const sqlite = form.serverType === "sqlite";
  // Windows 驗證：Windows 上用目前身分（登入、密碼停用）；Mac 需「網域\帳號」＋密碼
  const credsDisabled = !sqlite && form.auth === AuthMethod.AuthWindows && !mac;
  const servers = useMemo(
    () => [
      ...new Set(
        saved.filter((c) => c.driver === "mssql").map((c) => c.server),
      ),
    ],
    [saved],
  );
  const files = useMemo(
    () => saved.filter((c) => c.driver === "sqlite").map((c) => c.filePath),
    [saved],
  );
  const match = findSaved(saved, form);
  const canConnect =
    !busy && (sqlite ? form.filePath.trim() !== "" : form.server.trim() !== "");

  /** 選了清單中的伺服器：帶入該伺服器最近一次的設定。 */
  const pickServer = (server: string) => {
    const c = saved.find(
      (x) =>
        x.driver === "mssql" &&
        x.server.toLowerCase() === server.trim().toLowerCase(),
    );
    if (c) setForm(fromSaved(c));
    else set({ server, passwordFromStore: false });
  };

  const browse = async () => {
    const picked = await Dialogs.OpenFile({
      Title: t("connect.sqliteFile"),
      CanChooseFiles: true,
      Filters: [
        {
          DisplayName: t("file.filterSQLite"),
          Pattern: "*.db;*.sqlite;*.sqlite3;*.db3",
        },
        { DisplayName: t("file.filterAll"), Pattern: "*.*" },
      ],
    }).catch(() => "");
    const path = Array.isArray(picked) ? picked[0] : picked;
    if (path) set({ filePath: path });
  };

  const connect = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!canConnect) return;
    setBusy(true);
    try {
      // 密碼欄未修改且有已存密碼 → 傳空字串，由 Go 端從系統認證管理員讀取
      const password = credsDisabled
        ? ""
        : form.passwordFromStore && !form.password
          ? ""
          : form.password;
      const p = ConnectionService.Connect(
        windowId,
        toConnection(form, match?.id ?? ""),
        password,
      );
      pending.current = p;
      const conn = await p;
      onConnected(conn);
    } catch (err) {
      const ue = toUserError(err);
      if (ue.code !== "canceled") setError(ue);
    } finally {
      pending.current = null;
      setBusy(false);
    }
  };

  // 刪除已存連線：5 秒內可復原（實際刪除延後執行）
  const removeSaved = () => {
    if (!match) return;
    const removed = match;
    const prevPasswordFromStore = form.passwordFromStore;
    setSaved((list) => list.filter((c) => c.id !== removed.id));
    set({ passwordFromStore: false });
    deferDestructive(
      t("undo.connectionDeleted", { name: removed.name || removed.server }),
      () => ConnectionService.Delete(removed.id).catch(() => undefined),
      () => {
        setSaved((list) =>
          list.some((c) => c.id === removed.id) ? list : [...list, removed],
        );
        set({ passwordFromStore: prevPasswordFromStore });
      },
    );
  };

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
      aria-label={t("term.connectToServer")}
    >
      <form
        className="w-[520px] max-w-[95vw] border border-border bg-surface text-[13px] shadow-xl"
        onSubmit={connect}
        style={
          form.useColor ? { borderTop: `4px solid ${form.color}` } : undefined
        }
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {t("term.connectToServer")}
        </div>
        <fieldset disabled={busy} className="flex flex-col gap-2 p-4">
          <Row label={t("connect.serverType")}>
            <select
              className={inputCls}
              value={form.serverType}
              onChange={(e) =>
                set({
                  serverType: e.target.value as ServerType,
                  passwordFromStore: false,
                })
              }
            >
              <option value="mssql">{t("connect.databaseEngine")}</option>
              <option value="sqlite">{t("connect.sqliteFile")}</option>
            </select>
          </Row>

          {sqlite ? (
            <Row label={t("connect.file")}>
              <div className="flex gap-1">
                <input
                  ref={serverInput}
                  className={`${inputCls} flex-1`}
                  list="quill-files"
                  value={form.filePath}
                  autoFocus
                  onChange={(e) => set({ filePath: e.target.value })}
                />
                <datalist id="quill-files">
                  {files.map((f) => (
                    <option key={f} value={f} />
                  ))}
                </datalist>
                <button
                  type="button"
                  className={btnCls}
                  onClick={() => void browse()}
                >
                  {t("connect.browse")}
                </button>
              </div>
            </Row>
          ) : (
            <>
              <Row label={t("connect.serverName")}>
                <input
                  ref={serverInput}
                  className={inputCls}
                  list="quill-servers"
                  value={form.server}
                  autoFocus
                  spellCheck={false}
                  onChange={(e) =>
                    servers.includes(e.target.value)
                      ? pickServer(e.target.value)
                      : set({
                          server: e.target.value,
                          passwordFromStore: false,
                        })
                  }
                />
                <datalist id="quill-servers">
                  {servers.map((s) => (
                    <option key={s} value={s} />
                  ))}
                </datalist>
              </Row>
              <Row label={t("connect.authentication")}>
                <select
                  className={inputCls}
                  value={form.auth}
                  onChange={(e) =>
                    set({
                      auth: e.target.value as AuthMethod,
                      passwordFromStore: false,
                    })
                  }
                >
                  <option value={AuthMethod.AuthWindows}>
                    {t("connect.windowsAuth")}
                  </option>
                  <option value={AuthMethod.AuthSQL}>
                    {t("connect.sqlAuth")}
                  </option>
                </select>
              </Row>
              <div className="ml-4 flex flex-col gap-2">
                <Row label={t("connect.login")} disabled={credsDisabled}>
                  <input
                    className={inputCls}
                    disabled={credsDisabled}
                    spellCheck={false}
                    placeholder={
                      !credsDisabled && form.auth === AuthMethod.AuthWindows
                        ? t("connect.windowsLoginHint")
                        : ""
                    }
                    value={credsDisabled ? "" : form.user}
                    onChange={(e) =>
                      set({ user: e.target.value, passwordFromStore: false })
                    }
                  />
                </Row>
                <Row label={t("connect.password")} disabled={credsDisabled}>
                  <input
                    className={inputCls}
                    type="password"
                    disabled={credsDisabled}
                    placeholder={form.passwordFromStore ? "●●●●●●●●" : ""}
                    value={credsDisabled ? "" : form.password}
                    onChange={(e) => set({ password: e.target.value })}
                  />
                </Row>
                <label
                  className={`ml-[158px] flex items-center gap-1 ${credsDisabled ? "text-fg-muted" : ""}`}
                >
                  <input
                    type="checkbox"
                    disabled={credsDisabled}
                    checked={form.remember && !credsDisabled}
                    onChange={(e) => set({ remember: e.target.checked })}
                  />
                  {t("connect.rememberPassword")}
                </label>
              </div>
              <Row label={t("connect.encrypt")}>
                <select
                  className={inputCls}
                  value={form.encrypt}
                  onChange={(e) =>
                    set({ encrypt: e.target.value as EncryptMode })
                  }
                >
                  <option value={EncryptMode.EncryptMandatory}>
                    {t("connect.encryptMandatory")}
                  </option>
                  <option value={EncryptMode.EncryptOptional}>
                    {t("connect.encryptOptional")}
                  </option>
                  <option value={EncryptMode.EncryptStrict}>
                    {t("connect.encryptStrict")}
                  </option>
                </select>
              </Row>
              <label className="ml-[158px] flex items-center gap-1">
                <input
                  type="checkbox"
                  checked={form.trust}
                  onChange={(e) => set({ trust: e.target.checked })}
                />
                {t("connect.trustServerCertificate")}
              </label>
            </>
          )}

          {options ? (
            <div className="mt-2 flex flex-col gap-2 border-t border-border pt-3">
              <div className="font-semibold">
                {t("connect.connectionProperties")}
              </div>
              {!sqlite ? (
                <Row label={t("connect.database")}>
                  <input
                    className={inputCls}
                    spellCheck={false}
                    placeholder={t("connect.defaultDatabase")}
                    value={form.database}
                    onChange={(e) => set({ database: e.target.value })}
                  />
                </Row>
              ) : null}
              {!sqlite ? (
                <Row label={t("connect.timeout")}>
                  <span className="flex items-center gap-1">
                    <input
                      className={`${inputCls} w-16`}
                      type="number"
                      min={1}
                      max={600}
                      value={form.timeout}
                      onChange={(e) =>
                        set({
                          timeout: Math.max(
                            1,
                            Number(e.target.value) || DEFAULT_TIMEOUT,
                          ),
                        })
                      }
                    />
                    {t("connect.seconds")}
                  </span>
                </Row>
              ) : null}
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={form.useColor}
                  onChange={(e) => set({ useColor: e.target.checked })}
                />
                <span>{t("term.useCustomColor")}</span>
                <input
                  type="color"
                  className="h-6 w-10 border border-border"
                  disabled={!form.useColor}
                  value={form.color}
                  onChange={(e) => set({ color: e.target.value })}
                />
              </label>
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={form.readOnly}
                  onChange={(e) => set({ readOnly: e.target.checked })}
                />
                {t("connect.readOnly")}
              </label>
              {match ? (
                <button
                  type="button"
                  className="self-start text-accent underline"
                  onClick={() => void removeSaved()}
                >
                  {t("connect.removeSaved")}
                </button>
              ) : null}
            </div>
          ) : null}
        </fieldset>

        <div className="flex items-center gap-2 border-t border-border bg-chrome px-4 py-2">
          <span className="flex-1 text-fg-muted">
            {busy ? t("connect.connecting") : ""}
          </span>
          <button type="submit" className={btnCls} disabled={!canConnect}>
            {t("connect.connect")}
          </button>
          <button type="button" className={btnCls} onClick={cancel}>
            {t("dialog.cancel")}
          </button>
          <button
            type="button"
            className={btnCls}
            disabled={busy}
            onClick={() => setOptions(!options)}
          >
            {options ? t("connect.optionsLess") : t("connect.optionsMore")}
          </button>
        </div>
      </form>
      {error ? (
        <ErrorDialog error={error} onClose={() => setError(undefined)} />
      ) : null}
    </div>
  );
}
