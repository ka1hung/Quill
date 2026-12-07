import { createContext, createElement, useContext, useMemo, type ReactNode } from "react";
import zhTW from "./zh-TW";
import en from "./en";

export type MessageKey = keyof typeof zhTW;
/** 每個語言都必須提供 zh-TW 的所有鍵（型別檢查強制）。 */
export type Messages = Record<MessageKey, string>;
export type Locale = "zh-TW" | "en";

export const DEFAULT_LOCALE: Locale = "zh-TW";
export const LOCALES: readonly Locale[] = ["zh-TW", "en"];

const catalogs: Record<Locale, Messages> = { "zh-TW": zhTW, en };

export type Params = Record<string, string | number>;

/** 依語言取字串並代入 {name} 參數；找不到時退回 zh-TW，再退回鍵名。 */
export function translate(locale: Locale, key: MessageKey, params?: Params): string {
  const template = catalogs[locale]?.[key] ?? catalogs[DEFAULT_LOCALE][key] ?? key;
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (m, name: string) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : m,
  );
}

/** 以字串查詢（例如 Go 回傳的錯誤代碼 `error.<code>`）；不存在時回傳 undefined。 */
export function lookup(locale: Locale, key: string, params?: Params): string | undefined {
  if (!Object.prototype.hasOwnProperty.call(catalogs[DEFAULT_LOCALE], key)) return undefined;
  return translate(locale, key as MessageKey, params);
}

export type TFunction = (key: MessageKey, params?: Params) => string;

interface I18nValue {
  locale: Locale;
  t: TFunction;
}

const I18nContext = createContext<I18nValue>({
  locale: DEFAULT_LOCALE,
  t: (key, params) => translate(DEFAULT_LOCALE, key, params),
});

export function I18nProvider({ locale = DEFAULT_LOCALE, children }: { locale?: Locale; children: ReactNode }) {
  const value = useMemo<I18nValue>(
    () => ({ locale, t: (key, params) => translate(locale, key, params) }),
    [locale],
  );
  return createElement(I18nContext.Provider, { value }, children);
}

export function useI18n(): I18nValue {
  return useContext(I18nContext);
}
