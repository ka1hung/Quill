import { describe, expect, it } from "vitest";
import zhTW from "./zh-TW";
import en from "./en";
import { lookup, translate } from "./index";

describe("i18n", () => {
  it("defaults to zh-TW SSMS terms", () => {
    expect(translate("zh-TW", "term.objectExplorer")).toBe("物件總管");
    expect(translate("zh-TW", "term.selectTop1000Rows")).toBe("選取前 1000 個資料列");
  });

  it("interpolates parameters", () => {
    expect(translate("zh-TW", "term.rowsAffected", { count: 3 })).toBe("(3 個資料列受到影響)");
    expect(translate("en", "term.rowsAffected", { count: 3 })).toBe("(3 rows affected)");
  });

  it("leaves unknown placeholders untouched", () => {
    expect(translate("en", "term.rowsAffected", {})).toBe("({count} rows affected)");
  });

  it("en covers exactly the zh-TW keys", () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(zhTW).sort());
    for (const v of Object.values(en)) expect(v.length).toBeGreaterThan(0);
  });

  it("looks up dynamic keys such as Go error codes", () => {
    expect(lookup("zh-TW", "error.readOnly")).toContain("唯讀");
    expect(lookup("zh-TW", "error.noSuchCode")).toBeUndefined();
  });
});
