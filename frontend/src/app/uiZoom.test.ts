import { describe, expect, it } from "vitest";
import { nextUiZoom, parseUiZoom } from "./uiZoom";

describe("uiZoom", () => {
  it("steps through browser-like zoom levels", () => {
    expect(nextUiZoom(100, 1)).toBe(110);
    expect(nextUiZoom(100, -1)).toBe(90);
    expect(nextUiZoom(300, 1)).toBe(300);
    expect(nextUiZoom(50, -1)).toBe(50);
    expect(nextUiZoom(105, 1)).toBe(110);
    expect(nextUiZoom(105, -1)).toBe(100);
  });

  it("parses the saved value defensively", () => {
    expect(parseUiZoom(null)).toBe(100);
    expect(parseUiZoom("abc")).toBe(100);
    expect(parseUiZoom("-5")).toBe(100);
    expect(parseUiZoom("125")).toBe(125);
    expect(parseUiZoom("1000")).toBe(300);
    expect(parseUiZoom("10")).toBe(50);
  });
});
