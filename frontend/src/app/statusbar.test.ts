import { describe, expect, it } from "vitest";
import { contrastText } from "./StatusBar";

describe("contrastText", () => {
  it("picks readable text for the connection color", () => {
    expect(contrastText("#c00000")).toBe("#ffffff");
    expect(contrastText("#ffff00")).toBe("#000000");
    expect(contrastText("#000000")).toBe("#ffffff");
    expect(contrastText("bad")).toBe("");
  });
});
