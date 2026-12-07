import { lookup, type Locale } from "../i18n";

/** 錯誤的白話說明（Go 端 driver.Hint）→ 目前語系的文字；沒有對應翻譯時回傳 undefined。 */
export function hintText(locale: Locale, hint: { code: string; args?: string[] | null } | null | undefined): string | undefined {
  if (!hint?.code) return undefined;
  const params: Record<string, string> = {};
  (hint.args ?? []).forEach((a, i) => (params[String(i)] = a));
  return lookup(locale, `hint.${hint.code}`, params);
}
