import { useI18n } from "../i18n";
import { runCommand, shortcutLabel, type Command } from "../keymap/keymap";

function Btn({ cmd, label, icon, disabled }: { cmd: Command; label: string; icon?: string; disabled?: boolean }) {
  return (
    <button
      className="flex items-center gap-1 px-2 py-0.5 hover:bg-surface-alt disabled:opacity-40 disabled:hover:bg-transparent"
      title={shortcutLabel(cmd) ? `${label} (${shortcutLabel(cmd)})` : label}
      disabled={disabled}
      onClick={() => runCommand(cmd)}
    >
      {icon ? <span aria-hidden>{icon}</span> : null}
      {label}
    </button>
  );
}

export function Toolbar({ running }: { running: boolean }) {
  const { t } = useI18n();
  return (
    <div className="flex h-8 shrink-0 items-center gap-1 border-b border-border bg-chrome px-1 text-[13px]">
      <Btn cmd="server.connect" label={t("toolbar.connect")} icon="🔌" />
      <Btn cmd="query.new" label={t("term.newQuery")} icon="📄" />
      <Btn cmd="file.open" label={t("toolbar.openFile")} icon="📂" />
      <div className="mx-1 h-5 w-px bg-border" />
      <Btn cmd="query.execute" label={t("toolbar.execute")} icon="▶" disabled={running} />
      <Btn cmd="query.cancel" label={t("term.cancelExecutingQuery")} icon="■" disabled={!running} />
    </div>
  );
}
