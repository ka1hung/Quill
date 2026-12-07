/** 範本參數 `<名稱, 類型, 預設值>`（同 SSMS「指定範本參數的值」，Ctrl+Shift+M）。 */
export interface TemplateParam {
  name: string;
  type: string;
  value: string;
}

// 名稱不可空白；三段都不含 < > 與換行，名稱與類型不含逗號（值可以有逗號以外的任何字元）
const PARAM_RE = /<([^<>,\r\n]+),([^<>,\r\n]*),([^<>\r\n]*)>/g;

/** 依出現順序列出參數；同名參數只列一次（以第一次出現的類型與預設值為準）。 */
export function parseTemplateParams(text: string): TemplateParam[] {
  const seen = new Map<string, TemplateParam>();
  for (const m of text.matchAll(PARAM_RE)) {
    const name = m[1].trim();
    if (!name || seen.has(name)) continue;
    seen.set(name, { name, type: m[2].trim(), value: m[3].trim() });
  }
  return [...seen.values()];
}

/** 以使用者填入的值取代所有同名參數。 */
export function applyTemplateParams(
  text: string,
  values: Record<string, string>,
): string {
  return text.replace(PARAM_RE, (whole: string, name: string) => {
    const key = name.trim();
    return Object.prototype.hasOwnProperty.call(values, key)
      ? values[key]
      : whole;
  });
}
