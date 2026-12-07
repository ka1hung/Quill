import { describe, expect, it } from "vitest";
import { formatCell, formatElapsed, isNumericType } from "./format";

const bytes = (n: number) => `(${n} 位元組)`;

describe("formatCell", () => {
  it("shows NULL", () => {
    expect(formatCell(null, bytes)).toEqual({ kind: "null", text: "NULL", copy: "NULL" });
  });

  it("shows blob preview with length", () => {
    expect(formatCell({ $t: "blob", hex: "0102FF", len: 3 }, bytes).text).toBe("0x0102FF (3 位元組)");
    const long = formatCell({ $t: "blob", hex: "AB".repeat(32), len: 40 }, bytes);
    expect(long.text).toBe(`0x${"AB".repeat(32)}… (40 位元組)`);
  });

  it("keeps decimals as strings and flattens newlines", () => {
    expect(formatCell("1234.50", bytes)).toEqual({ kind: "text", text: "1234.50", copy: "1234.50" });
    expect(formatCell("a\r\nb\nc", bytes).text).toBe("a b c");
    expect(formatCell("a\nb", bytes).copy).toBe("a\nb");
  });

  it("shows bits as 1/0", () => {
    expect(formatCell(true, bytes).text).toBe("1");
    expect(formatCell(false, bytes).text).toBe("0");
  });
});

describe("helpers", () => {
  it("detects numeric types", () => {
    expect(isNumericType("DECIMAL(10,2)")).toBe(true);
    expect(isNumericType("bigint")).toBe(true);
    expect(isNumericType("NVARCHAR")).toBe(false);
    expect(isNumericType("")).toBe(false);
  });

  it("formats elapsed time like SSMS", () => {
    expect(formatElapsed(0)).toBe("00:00:00");
    expect(formatElapsed(3_723_400_000_000)).toBe("01:02:03");
  });
});

describe("formatDuration", () => {
  it("毫秒與秒", async () => {
    const { formatDuration } = await import("./format");
    expect(formatDuration(12_400_000)).toBe("12 ms");
    expect(formatDuration(1_234_500_000)).toBe("1.234 s");
  });
});
