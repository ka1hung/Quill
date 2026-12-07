import { useEffect, useRef, useState, type ReactNode } from "react";
import { Clipboard, Dialogs, Events } from "@wailsio/runtime";
import {
  AppService,
  ExplorerService,
  MaintenanceService,
} from "../../bindings/quill/internal/service";
import type { ImportPreview } from "../../bindings/quill/internal/service/models";
import {
  ObjectKind,
  type BackupHeader,
  type BackupPlan,
  type ObjectRef,
} from "../../bindings/quill/internal/driver/models";
import { useI18n, type MessageKey } from "../i18n";
import { useCommands, useModal } from "../keymap/keymap";
import { toUserError, type UserError } from "../app/errors";
import { ConfirmDialog } from "../app/ConfirmDialog";

/** 資料庫右鍵 › 工作 的對話框種類。 */
export type TaskKind = "backup" | "restore" | "import" | "export" | "scripts";

interface TaskProps {
  serverId: string;
  database: string;
  /** SQLite（本機檔案）：沒有資料庫名稱與實體檔案位置可選。 */
  local: boolean;
  /** 「產生指令碼」：在新查詢視窗開啟指令碼。 */
  onScript: (text: string) => void;
  onError: (e: UserError) => void;
  onClose: () => void;
}

const EVENT = "maintenance:progress";

/** Go 端 service.MaintenanceProgress。 */
interface MaintenanceProgress {
  job: string;
  percent: number;
  text?: string;
}
let jobSeq = 0;

const isCancel = (e: unknown) =>
  (e as { name?: string } | null)?.name === "CancelError";

/** 執行一個維護工作：接收進度事件、可取消；關閉對話框時自動取消。 */
function useJob() {
  const [progress, setProgress] = useState<{
    percent: number;
    text: string;
  } | null>(null);
  const job = useRef("");
  const pending = useRef<{ cancel(): void } | null>(null);
  useEffect(() => {
    const off = Events.On(EVENT, (e) => {
      const d = e.data as MaintenanceProgress;
      if (d.job === job.current)
        setProgress({ percent: d.percent, text: d.text ?? "" });
    });
    return () => {
      off();
      pending.current?.cancel();
    };
  }, []);
  /** 執行；被取消時回傳 undefined，失敗時拋出。 */
  const run = async <T,>(
    start: (job: string) => Promise<T> & { cancel(): void },
  ): Promise<{ value: T } | undefined> => {
    job.current = "job" + ++jobSeq;
    setProgress({ percent: 0, text: "" });
    const p = start(job.current);
    pending.current = p;
    try {
      return { value: await p };
    } catch (e) {
      if (isCancel(e)) return undefined;
      throw e;
    } finally {
      pending.current = null;
      job.current = "";
      setProgress(null);
    }
  };
  const cancel = () => pending.current?.cancel();
  return { busy: progress !== null, progress, run, cancel };
}

const btn =
  "min-w-20 border border-border bg-chrome px-3 py-1 hover:bg-surface-alt disabled:opacity-50";
const input = "h-6 border border-border bg-surface px-1 disabled:opacity-60";

function formatBytes(n: number): string {
  if (n < 0) return "?";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return (i ? v.toFixed(1) : String(v)) + " " + units[i];
}

/** 對話框外框：標題、內容、進度列、按鈕（產生指令碼／確定／取消；執行中「取消」改為停止工作）。 */
function TaskShell({
  title,
  children,
  job,
  status,
  okLabel,
  okDisabled,
  onOk,
  onScript,
  done,
  onClose,
  wide,
}: {
  title: string;
  children: ReactNode;
  job: ReturnType<typeof useJob>;
  status?: ReactNode;
  okLabel?: string;
  okDisabled?: boolean;
  onOk?: () => void;
  onScript?: () => void;
  /** 工作已完成：只留「關閉」。 */
  done?: boolean;
  onClose: () => void;
  wide?: boolean;
}) {
  const { t } = useI18n();
  useModal();
  useCommands({ "dialog.cancel": job.busy ? job.cancel : onClose });
  const p = job.progress;
  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/30"
      role="dialog"
      aria-modal="true"
    >
      <div
        className={
          "flex max-h-[85vh] max-w-[95vw] flex-col border border-border bg-surface text-[13px] shadow-xl " +
          (wide ? "h-[80vh] w-[820px]" : "w-[620px]")
        }
      >
        <div className="border-b border-border bg-chrome px-3 py-2 font-semibold">
          {title}
        </div>
        <fieldset
          disabled={job.busy || done}
          className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto p-3"
        >
          {children}
        </fieldset>
        {p ? (
          <div className="flex items-center gap-2 border-t border-border px-3 py-2">
            <div className="h-3 flex-1 border border-border bg-surface-alt">
              <div
                className={
                  "h-full bg-accent " + (p.percent < 0 ? "animate-pulse" : "")
                }
                style={{
                  width: (p.percent < 0 ? 100 : Math.min(100, p.percent)) + "%",
                }}
              />
            </div>
            <span className="w-48 truncate text-fg-muted">
              {p.percent >= 0 ? p.percent + "%" : ""} {p.text}
            </span>
          </div>
        ) : null}
        <div className="flex items-center gap-2 border-t border-border bg-chrome px-3 py-2">
          <div className="min-w-0 flex-1 break-all text-fg-muted select-text">
            {status}
          </div>
          {onScript && !done ? (
            <button className={btn} disabled={job.busy} onClick={onScript}>
              {t("term.generateScripts")}
            </button>
          ) : null}
          {onOk && !done ? (
            <button
              className={btn}
              disabled={job.busy || okDisabled}
              onClick={onOk}
            >
              {okLabel ?? t("dialog.ok")}
            </button>
          ) : null}
          {job.busy ? (
            <button className={btn} onClick={job.cancel}>
              {t("task.stop")}
            </button>
          ) : (
            <button className={btn} onClick={onClose}>
              {t(done ? "dialog.close" : "dialog.cancel")}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

/** 路徑欄位：伺服器上的路徑只能手動輸入；本機路徑可按「瀏覽」。 */
function PathField({
  label,
  value,
  onChange,
  onBlur,
  serverSide,
  browse,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  onBlur?: () => void;
  serverSide: boolean;
  browse?: () => Promise<string | undefined>;
}) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-1">
      <label className="flex items-center gap-2">
        <span className="w-28 shrink-0">{label}</span>
        <input
          className={input + " min-w-0 flex-1"}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onBlur={onBlur}
        />
        {!serverSide && browse ? (
          <button
            type="button"
            className={btn}
            onClick={() =>
              void browse().then((p) => {
                if (p) {
                  onChange(p);
                  onBlur?.();
                }
              })
            }
          >
            {t("task.browse")}
          </button>
        ) : null}
      </label>
      <div className="pl-[120px] text-fg-muted">
        {t(serverSide ? "task.serverPath" : "task.localPath")}
      </div>
    </div>
  );
}

function Warn({ children }: { children: ReactNode }) {
  return (
    <div className="border-l-4 border-yellow-500 bg-surface-alt px-2 py-1">
      {children}
    </div>
  );
}

async function saveFile(title: string, name: string, pattern: string) {
  const p = await Dialogs.SaveFile({
    Title: title,
    Filename: name,
    Filters: [
      { DisplayName: pattern, Pattern: pattern },
      { DisplayName: "*.*", Pattern: "*.*" },
    ],
  });
  return p || undefined;
}

// ---- 備份資料庫 ----

export function BackupDialog(p: TaskProps) {
  const { t } = useI18n();
  const job = useJob();
  const [plan, setPlan] = useState<BackupPlan>();
  const [path, setPath] = useState("");
  const [differential, setDifferential] = useState(false);
  const [copyOnly, setCopyOnly] = useState(false);
  const [compression, setCompression] = useState(false);
  const [overwrite, setOverwrite] = useState(false);
  const [done, setDone] = useState("");

  useEffect(() => {
    MaintenanceService.BackupPlan(p.serverId, p.database, "")
      .then((pl) => {
        setPlan(pl);
        setPath(pl.defaultPath);
      })
      .catch((e) => p.onError(toUserError(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 改路徑後重新檢查可用空間
  const recheck = () => {
    if (!path) return;
    MaintenanceService.BackupPlan(p.serverId, p.database, path)
      .then(setPlan)
      .catch(() => {});
  };

  const opts = () => ({
    database: p.database,
    path,
    differential,
    copyOnly,
    compression,
    overwrite,
  });

  const ok = async () => {
    try {
      const r = await job.run((j) =>
        MaintenanceService.Backup(p.serverId, j, opts()),
      );
      if (r) setDone(t("task.backupDone", { db: p.database, path }));
    } catch (e) {
      p.onError(toUserError(e));
    }
  };

  const short =
    plan && plan.sizeBytes >= 0 && plan.freeBytes >= 0
      ? plan.freeBytes < plan.sizeBytes
      : false;

  return (
    <TaskShell
      title={t("task.backupTitle", { db: p.database })}
      job={job}
      done={!!done}
      status={done || (plan ? null : t("task.checking"))}
      okDisabled={!plan || !plan.canBackup || !path}
      onOk={() => void ok()}
      onScript={() =>
        void MaintenanceService.BackupScript(p.serverId, opts())
          .then(p.onScript)
          .catch((e) => p.onError(toUserError(e)))
      }
      onClose={p.onClose}
    >
      {plan && !plan.canBackup ? (
        <Warn>{t("task.noBackupPermission")}</Warn>
      ) : null}
      {short ? (
        <Warn>
          {t("task.lowSpace", {
            size: formatBytes(plan!.sizeBytes),
            free: formatBytes(plan!.freeBytes),
          })}
        </Warn>
      ) : null}
      <label className="flex items-center gap-2">
        <span className="w-28 shrink-0">{t("task.database")}</span>
        <span>{p.database}</span>
      </label>
      {plan?.canDifferential ? (
        <label className="flex items-center gap-2">
          <span className="w-28 shrink-0">{t("task.backupType")}</span>
          <select
            className={input}
            value={differential ? "diff" : "full"}
            onChange={(e) => setDifferential(e.target.value === "diff")}
          >
            <option value="full">{t("task.full")}</option>
            <option value="diff">{t("task.differential")}</option>
          </select>
        </label>
      ) : null}
      {plan?.canDifferential ? (
        <label className="flex items-center gap-1 pl-[120px]">
          <input
            type="checkbox"
            checked={copyOnly}
            onChange={(e) => setCopyOnly(e.target.checked)}
          />
          {t("task.copyOnly")}
        </label>
      ) : null}
      <PathField
        label={t("task.backupTo")}
        value={path}
        onChange={setPath}
        onBlur={recheck}
        serverSide={plan?.serverSide ?? true}
        browse={() =>
          saveFile(t("task.backupTo"), path.split(/[\\/]/).pop() ?? "", "*.bak")
        }
      />
      {plan ? (
        <div className="pl-[120px] text-fg-muted">
          {t("task.sizeFree", {
            size: formatBytes(plan.sizeBytes),
            free: formatBytes(plan.freeBytes),
          })}
        </div>
      ) : null}
      {plan?.serverSide ? (
        <div className="flex flex-col gap-1 pl-[120px]">
          <label className="flex items-center gap-1">
            <input
              type="radio"
              checked={!overwrite}
              onChange={() => setOverwrite(false)}
            />
            {t("task.append")}
          </label>
          <label className="flex items-center gap-1">
            <input
              type="radio"
              checked={overwrite}
              onChange={() => setOverwrite(true)}
            />
            {t("task.overwriteSets")}
          </label>
        </div>
      ) : (
        <label className="flex items-center gap-1 pl-[120px]">
          <input
            type="checkbox"
            checked={overwrite}
            onChange={(e) => setOverwrite(e.target.checked)}
          />
          {t("task.overwriteFile")}
        </label>
      )}
      {plan?.canCompress ? (
        <label className="flex items-center gap-1 pl-[120px]">
          <input
            type="checkbox"
            checked={compression}
            onChange={(e) => setCompression(e.target.checked)}
          />
          {t("task.compression")}
        </label>
      ) : null}
    </TaskShell>
  );
}

// ---- 還原資料庫 ----

export function RestoreDialog(p: TaskProps) {
  const { t } = useI18n();
  const job = useJob();
  const [plan, setPlan] = useState<BackupPlan>();
  const [path, setPath] = useState("");
  const [target, setTarget] = useState(p.database);
  const [header, setHeader] = useState<BackupHeader>();
  const [position, setPosition] = useState(0);
  const [move, setMove] = useState<Record<string, string>>({});
  const [replace, setReplace] = useState(false);
  const [closeConns, setCloseConns] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [reading, setReading] = useState(false);
  const [done, setDone] = useState("");

  useEffect(() => {
    MaintenanceService.BackupPlan(p.serverId, p.database, "")
      .then((pl) => {
        setPlan(pl);
        setPath(pl.defaultPath);
      })
      .catch((e) => p.onError(toUserError(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const read = async (pos = 0, db = target) => {
    if (!path) return;
    setReading(true);
    try {
      const h = await MaintenanceService.ReadBackup(p.serverId, path, db, pos);
      setHeader(h);
      setPosition(h.position);
      const m: Record<string, string> = {};
      for (const f of h.files ?? []) m[f.logical] = f.physical;
      setMove(m);
      if (!p.local && pos === 0 && db === p.database) {
        // 預設還原成備份時的資料庫名稱（同 SSMS）；從資料庫節點開啟時沿用該資料庫
        const set = (h.sets ?? []).find((s) => s.position === h.position);
        if (set && !p.database) setTarget(set.database);
      }
    } catch (e) {
      setHeader(undefined);
      p.onError(toUserError(e));
    } finally {
      setReading(false);
    }
  };

  const opts = () => ({
    database: p.local ? p.database : target,
    path,
    position,
    move: p.local ? {} : move,
    replace,
    closeConnections: closeConns,
  });

  const ok = async () => {
    setConfirm(false);
    try {
      const r = await job.run((j) =>
        MaintenanceService.Restore(p.serverId, j, opts()),
      );
      if (r)
        setDone(
          t("task.restoreDone", { db: opts().database }) +
            (r.value ? " " + t("task.safetyBackup", { path: r.value }) : ""),
        );
    } catch (e) {
      p.onError(toUserError(e));
    }
  };

  const needReplace = !!header?.exists && !replace;
  const canRestore = plan?.canRestore ?? false;

  return (
    <>
      <TaskShell
        title={t("task.restoreTitle", { db: p.database })}
        job={job}
        done={!!done}
        status={
          done ||
          (reading
            ? t("task.reading")
            : needReplace
              ? t("task.existsHint", { db: opts().database })
              : null)
        }
        okDisabled={!header || !canRestore || needReplace || !target}
        onOk={() => (header?.exists ? setConfirm(true) : void ok())}
        onScript={() =>
          void MaintenanceService.RestoreScript(p.serverId, opts())
            .then(p.onScript)
            .catch((e) => p.onError(toUserError(e)))
        }
        onClose={p.onClose}
        wide
      >
        {plan && !canRestore ? (
          <Warn>{t("task.noRestorePermission")}</Warn>
        ) : null}
        <PathField
          label={t("task.restoreFrom")}
          value={path}
          onChange={(v) => {
            setPath(v);
            setHeader(undefined);
          }}
          serverSide={plan?.serverSide ?? true}
          browse={async () => {
            const r = await Dialogs.OpenFile({
              Title: t("task.restoreFrom"),
              CanChooseFiles: true,
              Filters: [
                { DisplayName: "*.bak;*.db", Pattern: "*.bak;*.db;*.sqlite" },
                { DisplayName: "*.*", Pattern: "*.*" },
              ],
            });
            return (Array.isArray(r) ? r[0] : r) || undefined;
          }}
        />
        <div className="pl-[120px]">
          <button
            type="button"
            className={btn}
            disabled={!path || reading}
            onClick={() => void read()}
          >
            {t("task.readBackup")}
          </button>
        </div>
        {!p.local ? (
          <label className="flex items-center gap-2">
            <span className="w-28 shrink-0">{t("task.restoreAs")}</span>
            <input
              className={input + " flex-1"}
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              onBlur={() => header && void read(position, target)}
            />
          </label>
        ) : (
          <div className="text-fg-muted">
            {t("task.restoreLocal", { db: p.database })}
          </div>
        )}
        {header && (header.sets?.length ?? 0) > 0 ? (
          <div>
            <div className="mb-1 font-semibold">{t("task.backupSets")}</div>
            <table className="w-full border-collapse border border-border">
              <thead className="bg-chrome text-left text-fg-muted">
                <tr>
                  <th className="w-8 p-1" />
                  <th className="p-1 font-normal">{t("task.position")}</th>
                  <th className="p-1 font-normal">{t("task.database")}</th>
                  <th className="p-1 font-normal">{t("task.backupType")}</th>
                  <th className="p-1 font-normal">{t("task.finished")}</th>
                  <th className="p-1 font-normal">{t("task.name")}</th>
                </tr>
              </thead>
              <tbody>
                {header.sets!.map((s) => (
                  <tr key={s.position} className="border-t border-border">
                    <td className="p-1 text-center">
                      <input
                        type="radio"
                        checked={s.position === position}
                        onChange={() => void read(s.position, target)}
                      />
                    </td>
                    <td className="p-1">{s.position}</td>
                    <td className="p-1">{s.database}</td>
                    <td className="p-1">
                      {t(`task.kind.${s.kind}` as MessageKey)}
                    </td>
                    <td className="p-1">
                      {s.finished ? new Date(s.finished).toLocaleString() : ""}
                    </td>
                    <td className="p-1">{s.name}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        {header && !p.local && (header.files?.length ?? 0) > 0 ? (
          <div>
            <div className="mb-1 font-semibold">{t("task.restoreFiles")}</div>
            <table className="w-full border-collapse border border-border">
              <thead className="bg-chrome text-left text-fg-muted">
                <tr>
                  <th className="p-1 font-normal">{t("task.logicalName")}</th>
                  <th className="p-1 font-normal">{t("task.fileType")}</th>
                  <th className="p-1 font-normal">{t("task.restoreToPath")}</th>
                </tr>
              </thead>
              <tbody>
                {header.files!.map((f) => (
                  <tr key={f.logical} className="border-t border-border">
                    <td className="p-1">{f.logical}</td>
                    <td className="p-1">
                      {t(`task.file.${f.type}` as MessageKey)}
                    </td>
                    <td className="p-1">
                      <input
                        className={input + " w-full"}
                        value={move[f.logical] ?? ""}
                        onChange={(e) =>
                          setMove({ ...move, [f.logical]: e.target.value })
                        }
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        {header ? (
          <div className="flex flex-col gap-1">
            {header.exists ? (
              <label className="flex items-center gap-1">
                <input
                  type="checkbox"
                  checked={replace}
                  onChange={(e) => setReplace(e.target.checked)}
                />
                {t(p.local ? "task.replaceLocal" : "task.replace")}
              </label>
            ) : null}
            {!p.local ? (
              <label className="flex items-center gap-1">
                <input
                  type="checkbox"
                  checked={closeConns}
                  onChange={(e) => setCloseConns(e.target.checked)}
                />
                {t("task.closeConnections")}
              </label>
            ) : (
              <div className="text-fg-muted">{t("task.localSafety")}</div>
            )}
          </div>
        ) : null}
      </TaskShell>
      {confirm ? (
        <ConfirmDialog
          message={t("task.confirmReplace", { db: opts().database })}
          defaultNo
          onYes={() => void ok()}
          onNo={() => setConfirm(false)}
        />
      ) : null}
    </>
  );
}

// ---- 匯入資料 ----

const label = (o: ObjectRef) => (o.schema ? o.schema + "." : "") + o.name;

/** 「dbo.客戶」→ schema、name；SQLite 沒有結構描述。 */
function parseTable(text: string, database: string, local: boolean): ObjectRef {
  const s = text.trim();
  const dot = local ? -1 : s.indexOf(".");
  return {
    kind: ObjectKind.KindTable,
    database,
    schema: dot > 0 ? s.slice(0, dot) : local ? "" : "dbo",
    name: dot > 0 ? s.slice(dot + 1) : s,
  } as ObjectRef;
}

export function ImportDialog(p: TaskProps) {
  const { t } = useI18n();
  const job = useJob();
  const [path, setPath] = useState("");
  const [sheet, setSheet] = useState("");
  const [hasHeader, setHasHeader] = useState(true);
  const [preview, setPreview] = useState<ImportPreview>();
  const [tables, setTables] = useState<ObjectRef[]>([]);
  const [create, setCreate] = useState(false);
  const [existing, setExisting] = useState("");
  const [newName, setNewName] = useState("");
  const [target, setTarget] = useState<{ table: string; cols: string[] }>();
  // 使用者改過的對應（來源欄位索引 → 目標資料行；空白＝略過），換檔案或目的地時作廢
  const [edits, setEdits] = useState<{
    key: string;
    m: Record<number, string>;
  }>();
  const [done, setDone] = useState("");

  useEffect(() => {
    MaintenanceService.Objects(p.serverId, p.database)
      .then((o) =>
        setTables((o ?? []).filter((x) => x.kind === ObjectKind.KindTable)),
      )
      .catch((e) => p.onError(toUserError(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const load = async (file: string, sh: string, head: boolean) => {
    if (!file) return;
    try {
      const pv = await MaintenanceService.PreviewImport({
        path: file,
        sheet: sh,
        hasHeader: head,
      });
      setPreview(pv);
      if (!newName) {
        const base = file.split(/[\\/]/).pop() ?? "";
        setNewName(base.replace(/\.[^.]+$/, ""));
      }
    } catch (e) {
      setPreview(undefined);
      p.onError(toUserError(e));
    }
  };

  // 現有資料表：讀出資料行
  useEffect(() => {
    const ref = tables.find((x) => label(x) === existing);
    if (create || !ref) return;
    ExplorerService.Describe(p.serverId, ref)
      .then((info) =>
        setTarget({
          table: existing,
          cols: (info?.columns ?? [])
            .filter((c) => !c.computed && !c.identity)
            .map((c) => c.name),
        }),
      )
      .catch((e) => p.onError(toUserError(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [existing, create, tables]);

  // 預設對應：新資料表用來源欄名；現有資料表依名稱（不分大小寫）自動對應
  const sourceCols = preview?.columns ?? [];
  const targetCols =
    !create && target?.table === existing ? target.cols : [];
  const mapKey = JSON.stringify([sourceCols, create, targetCols]);
  const mapping = sourceCols.map((c, i) => {
    const e = edits?.key === mapKey ? edits.m[i] : undefined;
    if (e !== undefined) return e;
    if (create) return c;
    return targetCols.find((x) => x.toLowerCase() === c.toLowerCase()) ?? "";
  });
  const setMap = (i: number, v: string) =>
    setEdits({
      key: mapKey,
      m: { ...(edits?.key === mapKey ? edits.m : {}), [i]: v },
    });

  const table = create
    ? parseTable(newName, p.database, p.local)
    : tables.find((x) => label(x) === existing);
  const req = () => ({
    source: { path, sheet, hasHeader },
    table: table!,
    create,
    mapping: mapping
      .map((target, source) => ({ source, target: target.trim() }))
      .filter((m) => m.target),
  });
  const ready =
    !!preview && !!table?.name && mapping.some((m) => m.trim() !== "");

  const ok = async () => {
    try {
      const r = await job.run((j) =>
        MaintenanceService.ImportData(p.serverId, j, req()),
      );
      if (r)
        setDone(
          t("task.importDone", {
            n: r.value.toLocaleString(),
            table: label(table!),
          }),
        );
    } catch (e) {
      p.onError(toUserError(e));
    }
  };

  return (
    <TaskShell
      title={t("task.importTitle", { db: p.database })}
      job={job}
      done={!!done}
      wide
      status={
        done ||
        (preview
          ? t("task.importRows", {
              n: preview.total.toLocaleString(),
              enc: preview.encoding ? ` (${preview.encoding})` : "",
            })
          : null)
      }
      okLabel={t("term.importData")}
      okDisabled={!ready}
      onOk={() => void ok()}
      onScript={() =>
        void MaintenanceService.ImportScript(p.serverId, req())
          .then(p.onScript)
          .catch((e) => p.onError(toUserError(e)))
      }
      onClose={p.onClose}
    >
      <PathField
        label={t("task.sourceFile")}
        value={path}
        onChange={setPath}
        onBlur={() => void load(path, sheet, hasHeader)}
        serverSide={false}
        browse={async () => {
          const r = await Dialogs.OpenFile({
            Title: t("task.sourceFile"),
            CanChooseFiles: true,
            Filters: [
              {
                DisplayName: t("task.importFilter"),
                Pattern: "*.csv;*.txt;*.tsv;*.xlsx",
              },
              { DisplayName: "*.*", Pattern: "*.*" },
            ],
          });
          const f = (Array.isArray(r) ? r[0] : r) || undefined;
          if (f) {
            setSheet("");
            setNewName("");
          }
          return f;
        }}
      />
      <div className="flex items-center gap-4 pl-[120px]">
        <label className="flex items-center gap-1">
          <input
            type="checkbox"
            checked={hasHeader}
            onChange={(e) => {
              setHasHeader(e.target.checked);
              void load(path, sheet, e.target.checked);
            }}
          />
          {t("task.hasHeader")}
        </label>
        {(preview?.sheets?.length ?? 0) > 0 ? (
          <label className="flex items-center gap-1">
            {t("task.sheet")}
            <select
              className={input}
              value={sheet || preview!.sheets![0]}
              onChange={(e) => {
                setSheet(e.target.value);
                void load(path, e.target.value, hasHeader);
              }}
            >
              {preview!.sheets!.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </select>
          </label>
        ) : null}
      </div>
      <div className="flex items-center gap-2">
        <span className="w-28 shrink-0">{t("task.destination")}</span>
        <label className="flex items-center gap-1">
          <input
            type="radio"
            checked={!create}
            onChange={() => setCreate(false)}
          />
          {t("task.existingTable")}
        </label>
        <select
          className={input + " min-w-40"}
          disabled={create}
          value={existing}
          onChange={(e) => setExisting(e.target.value)}
        >
          <option value="" />
          {tables.map((x) => (
            <option key={label(x)}>{label(x)}</option>
          ))}
        </select>
        <label className="ml-4 flex items-center gap-1">
          <input
            type="radio"
            checked={create}
            onChange={() => setCreate(true)}
          />
          {t("task.newTable")}
        </label>
        <input
          className={input + " min-w-0 flex-1"}
          disabled={!create}
          value={newName}
          onChange={(e) => setNewName(e.target.value)}
        />
      </div>
      {create ? (
        <div className="pl-[120px] text-fg-muted">{t("task.newTableHint")}</div>
      ) : null}
      {preview ? (
        <div className="min-h-0 flex-1 overflow-auto border border-border">
          <table className="border-collapse whitespace-nowrap">
            <thead className="sticky top-0 bg-chrome text-left">
              <tr>
                {sourceCols.map((c, i) => (
                  <th key={i} className="border-r border-border p-1 font-normal">
                    <div className="text-fg-muted">{c}</div>
                    <div className="mt-1 flex items-center gap-1">
                      <span>→</span>
                      {create ? (
                        <input
                          className={input + " w-32"}
                          value={mapping[i] ?? ""}
                          placeholder={t("task.skip")}
                          onChange={(e) => setMap(i, e.target.value)}
                        />
                      ) : (
                        <select
                          className={input + " w-32"}
                          value={mapping[i] ?? ""}
                          onChange={(e) => setMap(i, e.target.value)}
                        >
                          <option value="">{t("task.skip")}</option>
                          {targetCols.map((x) => (
                            <option key={x}>{x}</option>
                          ))}
                        </select>
                      )}
                    </div>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {(preview.rows ?? []).map((r, i) => (
                <tr key={i} className="border-t border-border">
                  {sourceCols.map((_, j) => (
                    <td
                      key={j}
                      className={
                        "max-w-60 truncate border-r border-border p-1 " +
                        ((r?.[j] ?? "") === "" ? "text-fg-muted italic" : "")
                      }
                    >
                      {(r?.[j] ?? "") === "" ? "NULL" : r![j]}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </TaskShell>
  );
}

// ---- 選物件（匯出資料、產生指令碼共用） ----

const kindOrder: Record<string, number> = {
  [ObjectKind.KindTable]: 0,
  [ObjectKind.KindView]: 1,
  [ObjectKind.KindFunction]: 2,
  [ObjectKind.KindProcedure]: 3,
};

function ObjectPicker({
  objects,
  checked,
  onChange,
}: {
  objects: ObjectRef[];
  checked: Set<string>;
  onChange: (s: Set<string>) => void;
}) {
  const { t } = useI18n();
  const key = (o: ObjectRef) => o.kind + ":" + label(o);
  const all = objects.length > 0 && objects.every((o) => checked.has(key(o)));
  return (
    <div className="flex min-h-0 flex-1 flex-col border border-border">
      <label className="flex items-center gap-1 border-b border-border bg-chrome px-2 py-1">
        <input
          type="checkbox"
          checked={all}
          onChange={(e) =>
            onChange(new Set(e.target.checked ? objects.map(key) : []))
          }
        />
        {t("task.selectAll")}
        <span className="ml-auto text-fg-muted">
          {t("task.selected", {
            n: String(checked.size),
            total: String(objects.length),
          })}
        </span>
      </label>
      <div className="min-h-0 flex-1 overflow-auto">
        {objects.map((o) => (
          <label
            key={key(o)}
            className="flex items-center gap-1 px-2 py-0.5 hover:bg-surface-alt"
          >
            <input
              type="checkbox"
              checked={checked.has(key(o))}
              onChange={(e) => {
                const s = new Set(checked);
                if (e.target.checked) s.add(key(o));
                else s.delete(key(o));
                onChange(s);
              }}
            />
            <span className="w-24 shrink-0 text-fg-muted">
              {t(`task.objKind.${o.kind}` as MessageKey)}
            </span>
            {label(o)}
          </label>
        ))}
      </div>
    </div>
  );
}

function useObjects(p: TaskProps, kinds: string[]) {
  const [objects, setObjects] = useState<ObjectRef[]>();
  useEffect(() => {
    MaintenanceService.Objects(p.serverId, p.database)
      .then((o) =>
        setObjects(
          (o ?? [])
            .filter((x) => kinds.includes(x.kind ?? ""))
            .sort(
              (a, b) =>
                (kindOrder[a.kind ?? ""] ?? 9) -
                  (kindOrder[b.kind ?? ""] ?? 9) ||
                label(a).localeCompare(label(b)),
            ),
        ),
      )
      .catch((e) => p.onError(toUserError(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return objects;
}

// ---- 匯出資料 ----

export function ExportDialog(p: TaskProps) {
  const { t } = useI18n();
  const job = useJob();
  const objects = useObjects(p, [ObjectKind.KindTable, ObjectKind.KindView]);
  const [checked, setChecked] = useState<Set<string>>(new Set());
  const [format, setFormat] = useState<"csv" | "xlsx" | "json">("xlsx");
  const [dest, setDest] = useState("");
  const [done, setDone] = useState("");

  const picked = (objects ?? []).filter((o) =>
    checked.has(o.kind + ":" + label(o)),
  );
  const req = () => ({
    tables: picked,
    format,
    folder: format !== "xlsx" ? dest : "",
    path: format === "xlsx" ? dest : "",
  });

  const ok = async () => {
    try {
      const r = await job.run((j) =>
        MaintenanceService.ExportData(p.serverId, j, req()),
      );
      if (r)
        setDone(
          t("task.exportDone", { n: String(r.value?.length ?? 0), dest }),
        );
    } catch (e) {
      p.onError(toUserError(e));
    }
  };

  return (
    <TaskShell
      title={t("task.exportTitle", { db: p.database })}
      job={job}
      done={!!done}
      wide
      status={done || (objects ? null : t("task.checking"))}
      okLabel={t("term.exportData")}
      okDisabled={!picked.length || !dest}
      onOk={() => void ok()}
      onScript={() =>
        void MaintenanceService.ExportScript(p.serverId, req())
          .then(p.onScript)
          .catch((e) => p.onError(toUserError(e)))
      }
      onClose={p.onClose}
    >
      <ObjectPicker
        objects={objects ?? []}
        checked={checked}
        onChange={setChecked}
      />
      <div className="flex items-center gap-4">
        <span className="w-28 shrink-0">{t("task.format")}</span>
        <label className="flex items-center gap-1">
          <input
            type="radio"
            checked={format === "xlsx"}
            onChange={() => {
              setFormat("xlsx");
              setDest("");
            }}
          />
          {t("task.formatXlsx")}
        </label>
        <label className="flex items-center gap-1">
          <input
            type="radio"
            checked={format === "csv"}
            onChange={() => {
              setFormat("csv");
              setDest("");
            }}
          />
          {t("task.formatCsv")}
        </label>
        <label className="flex items-center gap-1">
          <input
            type="radio"
            checked={format === "json"}
            onChange={() => {
              setFormat("json");
              setDest("");
            }}
          />
          {t("task.formatJson")}
        </label>
      </div>
      <PathField
        label={t(format !== "xlsx" ? "task.folder" : "task.file")}
        value={dest}
        onChange={setDest}
        serverSide={false}
        browse={async () => {
          if (format === "xlsx")
            return saveFile(t("task.file"), p.database + ".xlsx", "*.xlsx");
          const r = await Dialogs.OpenFile({
            Title: t("task.folder"),
            CanChooseDirectories: true,
            CanChooseFiles: false,
            CanCreateDirectories: true,
          });
          return (Array.isArray(r) ? r[0] : r) || undefined;
        }}
      />
      <div className="pl-[120px] text-fg-muted">
        {t(
          format === "csv"
            ? "task.csvHint"
            : format === "json"
              ? "task.jsonHint"
              : "task.xlsxHint",
        )}
      </div>
    </TaskShell>
  );
}

// ---- 產生指令碼 ----

export function ScriptsDialog(p: TaskProps) {
  const { t } = useI18n();
  const job = useJob();
  const objects = useObjects(p, Object.keys(kindOrder));
  const [checked, setChecked] = useState<Set<string>>(new Set());
  const [dropFirst, setDropFirst] = useState(false);
  const [output, setOutput] = useState<"window" | "clipboard" | "file">(
    "window",
  );
  const [done, setDone] = useState("");

  const picked = (objects ?? []).filter((o) =>
    checked.has(o.kind + ":" + label(o)),
  );

  const ok = async () => {
    try {
      let file = "";
      if (output === "file") {
        file =
          (await saveFile(
            t("term.generateScripts"),
            p.database + ".sql",
            "*.sql",
          )) ?? "";
        if (!file) return;
      }
      const r = await job.run((j) =>
        MaintenanceService.GenerateScripts(p.serverId, j, {
          objects: picked,
          dropFirst,
        }),
      );
      if (!r) return;
      if (output === "window") {
        p.onScript(r.value);
        p.onClose();
      } else if (output === "clipboard") {
        await Clipboard.SetText(r.value);
        setDone(t("task.scriptsCopied", { n: String(picked.length) }));
      } else {
        await AppService.WriteTextFile(file, r.value);
        setDone(t("task.scriptsSaved", { path: file }));
      }
    } catch (e) {
      p.onError(toUserError(e));
    }
  };

  return (
    <TaskShell
      title={t("task.scriptsTitle", { db: p.database })}
      job={job}
      done={!!done}
      wide
      status={done || (objects ? null : t("task.checking"))}
      okLabel={t("term.generateScripts")}
      okDisabled={!picked.length}
      onOk={() => void ok()}
      onClose={p.onClose}
    >
      <ObjectPicker
        objects={objects ?? []}
        checked={checked}
        onChange={setChecked}
      />
      <label className="flex items-center gap-1">
        <input
          type="checkbox"
          checked={dropFirst}
          onChange={(e) => setDropFirst(e.target.checked)}
        />
        {t("task.dropFirst")}
      </label>
      <div className="flex items-center gap-4">
        <span className="shrink-0">{t("task.output")}</span>
        {(["window", "clipboard", "file"] as const).map((o) => (
          <label key={o} className="flex items-center gap-1">
            <input
              type="radio"
              checked={output === o}
              onChange={() => setOutput(o)}
            />
            {t(`task.output.${o}` as MessageKey)}
          </label>
        ))}
      </div>
      <div className="text-fg-muted">{t("task.scriptsHint")}</div>
    </TaskShell>
  );
}

/** 依種類開啟對應的對話框。 */
export function TaskDialog({ kind, ...p }: TaskProps & { kind: TaskKind }) {
  switch (kind) {
    case "backup":
      return <BackupDialog {...p} />;
    case "restore":
      return <RestoreDialog {...p} />;
    case "import":
      return <ImportDialog {...p} />;
    case "export":
      return <ExportDialog {...p} />;
    case "scripts":
      return <ScriptsDialog {...p} />;
  }
}
