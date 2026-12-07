import { describe, expect, it } from "vitest";
import { toUserError } from "./errors";

describe("toUserError", () => {
  it("reads structured cause from Go", () => {
    const e = Object.assign(new Error("x"), { cause: { code: "readOnly", message: "唯讀", detail: "raw" } });
    expect(toUserError(e)).toEqual({ code: "readOnly", message: "唯讀", suggestion: undefined, detail: "raw", line: undefined });
  });
  it("falls back to the error message", () => {
    expect(toUserError(new Error("boom"))).toEqual({ code: "unknown", message: "boom" });
    expect(toUserError("str")).toEqual({ code: "unknown", message: "str" });
  });
});
