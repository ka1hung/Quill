import { useEffect, useRef, useState } from "react";
import { QueryService } from "../../bindings/quill/internal/service";
import { useI18n } from "../i18n";
import {
  runCommand,
  shortcutLabel,
  useCommands,
  type Command,
} from "../keymap/keymap";
import type { QueryModel, QuerySnapshot, ResultOutput } from "../query/model";
import { toUserError, type UserError } from "./errors";

function Btn({
  cmd,
  label,
  icon,
  disabled,
  pressed,
  iconOnly,
}: {
  cmd: Command;
  label: string;
  icon?: string;
  disabled?: boolean;
  pressed?: boolean;
  iconOnly?: boolean;
}) {
  const key = shortcutLabel(cmd);
  return (
    <button
      className={`flex items-center gap-1 px-2 py-0.5 hover:bg-surface-alt disabled:opacity-40 disabled:hover:bg-transparent ${pressed ? "bg-surface-alt outline outline-1 outline-border" : ""}`}
      title={key ? `${label} (${key})` : label}
      aria-label={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={() => runCommand(cmd)}
    >
      {icon ? <span aria-hidden>{icon}</span> : null}
      {iconOnly ? null : label}
    </button>
  );
}

interface Props {
  model?: QueryModel;
  snap?: QuerySnapshot;
  onError: (e: UserError) => void;
}

/** 工具列（同 SSMS 標準列＋SQL 編輯器列）：連接、新增查詢、開啟檔案、可用的資料庫、執行、取消、結果到方格／文字／檔案。 */
export function Toolbar({ model, snap, onError }: Props) {
  const { t } = useI18n();
  const running = snap?.status === "running";
  const conn = snap?.conn;
  const [databases, setDatabases] = useState<string[]>([]);
  const select = useRef<HTMLSelectElement>(null);

  // 連線或目前資料庫改變時重新取得清單（下拉展開前也會再取一次）
  const load = () => {
    if (!model || !conn) return;
    void QueryService.Databases(model.id)
      .then((list) => setDatabases(list ?? []))
      .catch(() => setDatabases([]));
  };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(load, [model, conn?.server, conn?.database]);

  const setOutput = (o: ResultOutput) => model?.setOutput(o);
  useCommands({
    "results.toGrid": () => setOutput("grid"),
    "results.toText": () => setOutput("text"),
    "results.toFile": () => setOutput("file"),
    "toolbar.database": () => select.current?.focus(),
    "query.clientStats": () => model?.toggleClientStats(),
    "query.resetClientStats": () => model?.resetClientStats(),
  });

  const current = conn?.database ?? "";
  const options =
    current && !databases.includes(current)
      ? [current, ...databases]
      : databases;
  const output = snap?.output ?? "grid";

  return (
    <div className="flex h-8 shrink-0 items-center gap-1 border-b border-border bg-chrome px-1 text-[13px]">
      <Btn cmd="server.connect" label={t("toolbar.connect")} icon="🔌" />
      <Btn cmd="query.new" label={t("term.newQuery")} icon="📄" />
      <Btn cmd="file.open" label={t("toolbar.openFile")} icon="📂" />
      <Btn cmd="view.queryButtons" label={t("term.queryButtons")} icon="🔘" />
      <div className="mx-1 h-5 w-px bg-border" />
      <select
        ref={select}
        className="h-6 w-48 border border-border bg-surface px-1 disabled:opacity-40"
        title={`${t("toolbar.availableDatabases")} (${shortcutLabel("toolbar.database")})`}
        aria-label={t("toolbar.availableDatabases")}
        disabled={!conn || running}
        value={current}
        onMouseDown={load}
        onChange={(e) => {
          if (!model) return;
          const name = e.target.value;
          QueryService.UseDatabase(model.id, name)
            .then((info) => model.setConn(info))
            .catch((err) => onError(toUserError(err)));
        }}
      >
        {options.map((d) => (
          <option key={d} value={d}>
            {d}
          </option>
        ))}
      </select>
      <Btn
        cmd="query.execute"
        label={t("toolbar.execute")}
        icon="▶"
        disabled={running}
      />
      <Btn
        cmd="query.cancel"
        label={t("term.cancelExecutingQuery")}
        icon="■"
        disabled={!running}
      />
      <div className="mx-1 h-5 w-px bg-border" />
      <Btn
        cmd="results.toText"
        label={t("toolbar.resultsToText")}
        icon="🗒"
        pressed={output === "text"}
        iconOnly
      />
      <Btn
        cmd="results.toGrid"
        label={t("toolbar.resultsToGrid")}
        icon="▦"
        pressed={output === "grid"}
        iconOnly
      />
      <Btn
        cmd="results.toFile"
        label={t("toolbar.resultsToFile")}
        icon="💾"
        pressed={output === "file"}
        iconOnly
      />
      <Btn
        cmd="query.clientStats"
        label={t("cmd.query.clientStats")}
        icon="⏱"
        pressed={!!snap?.clientStats}
        iconOnly
      />
      <div className="flex-1" />
      <Btn
        cmd="help.shortcuts"
        label={t("cmd.help.shortcuts")}
        icon="⌨"
        iconOnly
      />
    </div>
  );
}
