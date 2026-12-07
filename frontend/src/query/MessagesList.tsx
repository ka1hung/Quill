import { useState } from "react";
import type { Message } from "../../bindings/quill/internal/driver/models";
import { formatDuration } from "../grid/format";
import { lookup, useI18n } from "../i18n";
import { hintText } from "../app/hint";

/** 訊息文字：Go 端帶 code 時以 i18n 顯示，否則使用 Text。 */
export function useMessageText() {
  const { t, locale } = useI18n();
  return (m: Message): string => {
    if (m.kind === "rowsAffected") return t("term.rowsAffected", { count: m.rowsAffected ?? 0 });
    if (m.code) {
      const params: Record<string, string> = {};
      (m.args ?? []).forEach((a, i) => (params[String(i)] = a));
      return lookup(locale, `msg.${m.code}`, params) ?? m.text;
    }
    return m.text;
  };
}

function MessageRow({ m, onGotoLine }: { m: Message; onGotoLine: (line: number) => void }) {
  const { t, locale } = useI18n();
  const hint = hintText(locale, m.hint);
  const text = useMessageText()(m);
  const [open, setOpen] = useState(false);
  const isError = m.kind === "error";
  const color = isError ? "text-danger" : m.kind === "warning" ? "text-amber-600 dark:text-amber-400" : "text-fg";
  // SQL Server 的錯誤與 RAISERROR 依 SSMS 格式先列「訊息 N，層級 N，狀態 N，行 N」，下一行才是內容
  const header =
    m.number && (isError || (m.severity ?? 0) > 10)
      ? m.line
        ? t("results.serverError", { number: m.number, severity: m.severity ?? 0, state: m.state ?? 0, line: m.line })
        : t("results.serverErrorNoLine", { number: m.number, severity: m.severity ?? 0, state: m.state ?? 0 })
      : null;
  return (
    <div
      className={`whitespace-pre-wrap py-0.5 ${color} ${m.line && m.kind !== "info" ? "cursor-pointer" : ""}`}
      onDoubleClick={() => m.line && m.kind !== "info" && onGotoLine(m.line)}
    >
      {header ? <div>{header}</div> : null}
      {!header && m.line && m.kind !== "info" ? <span className="mr-2 underline decoration-dotted">{t("results.line", { n: m.line })}</span> : null}
      {text}
      {m.kind === "rowsAffected" && m.elapsed ? (
        <span className="ml-3 text-fg-muted">{t("results.elapsed", { t: formatDuration(m.elapsed) })}</span>
      ) : null}
      {m.detail ? (
        <>
          {" "}
          <button className="text-accent underline" onClick={() => setOpen(!open)}>
            {open ? t("results.hideDetails") : t("results.showDetails")}
          </button>
          {open ? <div className="ml-4 text-fg-muted">{m.detail}</div> : null}
        </>
      ) : null}
      {hint ? <div className="my-0.5 border-l-2 border-accent pl-2 font-sans text-fg">{hint}</div> : null}
    </div>
  );
}

/** 訊息分頁。錯誤可雙擊跳到編輯器對應行。 */
export function MessagesList({ messages, onGotoLine }: { messages: Message[]; onGotoLine: (line: number) => void }) {
  return (
    <div className="h-full overflow-auto bg-surface p-2 font-mono text-[13px] select-text">
      {messages.map((m, i) => (
        <MessageRow key={i} m={m} onGotoLine={onGotoLine} />
      ))}
    </div>
  );
}
