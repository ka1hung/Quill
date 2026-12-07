import { describe, expect, it } from "vitest";
import { buildArgs, defaultValue } from "./args";
import type { PackParam } from "../../bindings/quill/internal/service/models";

const p = (x: Partial<PackParam>): PackParam => ({
  name: "x",
  label: "x",
  type: "string",
  ...x,
});

describe("查詢包參數", () => {
  const now = new Date(2026, 11, 7, 9, 5);
  it("預設值：today／now", () => {
    expect(defaultValue(p({ type: "date", default: "today" }), now)).toBe(
      "2026-12-07",
    );
    expect(defaultValue(p({ type: "datetime", default: "now" }), now)).toBe(
      "2026-12-07T09:05",
    );
    expect(defaultValue(p({ default: "A01" }), now)).toBe("A01");
    expect(defaultValue(p({ type: "bool", default: "true" }), now)).toBe("1");
  });

  it("必填、數字檢查與 NULL", () => {
    const params = [
      p({ name: "CardNo", required: true }),
      p({ name: "N", type: "number" }),
      p({ name: "At", type: "datetime" }),
      p({ name: "Note" }),
    ];
    expect(buildArgs(params, { N: "1" })).toMatchObject({
      ok: false,
      reason: "required",
    });
    expect(buildArgs(params, { CardNo: "A", N: "1a" })).toMatchObject({
      ok: false,
      reason: "number",
    });
    expect(
      buildArgs(params, { CardNo: " A01 ", N: "-2.5", At: "2026-12-07T09:05" }),
    ).toEqual({
      ok: true,
      args: { CardNo: "A01", N: "-2.5", At: "2026-12-07 09:05", Note: null },
    });
  });
});
