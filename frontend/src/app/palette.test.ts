import { describe, expect, it } from "vitest";
import { filterItems, type PaletteItem } from "./CommandPalette";

const items: PaletteItem[] = [
  { cmd: "query.execute", label: "執行", alt: "Execute", shortcut: "F5" },
  { cmd: "editor.upper", label: "轉換成大寫", alt: "Make Uppercase", shortcut: "Ctrl+Shift+U" },
  { cmd: "results.toText", label: "以文字顯示結果", alt: "Results to Text", shortcut: "Ctrl+T" },
];

describe("command palette filter", () => {
  it("matches localized names, the other language and command ids", () => {
    expect(filterItems(items, "").length).toBe(3);
    expect(filterItems(items, "大寫").map((i) => i.cmd)).toEqual(["editor.upper"]);
    expect(filterItems(items, "results text").map((i) => i.cmd)).toEqual(["results.toText"]);
    expect(filterItems(items, "EXEC").map((i) => i.cmd)).toEqual(["query.execute"]);
    expect(filterItems(items, "zzz")).toEqual([]);
  });
});
