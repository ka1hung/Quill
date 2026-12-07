/** 由 Go 端 MarshalError 傳來的白話錯誤。 */
export interface UserError {
  code: string;
  message: string;
  suggestion?: string;
  detail?: string;
  line?: number;
  /** 白話說明代碼（i18n 鍵 hint.<code>），顯示在錯誤訊息下方。 */
  hint?: { code: string; args?: string[] };
}

/** 把 Wails 呼叫失敗的例外轉成 UserError。 */
export function toUserError(e: unknown): UserError {
  const cause = (e as { cause?: unknown } | null)?.cause;
  if (cause && typeof cause === "object" && typeof (cause as UserError).message === "string") {
    const c = cause as UserError;
    return { code: c.code ?? "unknown", message: c.message, suggestion: c.suggestion, detail: c.detail, line: c.line, hint: c.hint };
  }
  const text = e instanceof Error ? e.message : String(e);
  return { code: "unknown", message: text };
}
