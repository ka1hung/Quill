import { describe, expect, it } from "vitest";
import { allShortcuts, formatCombo } from "../keymap/keymap";
import { filterShortcuts, type ShortcutRow } from "./ShortcutsDialog";

describe("keyboard shortcuts page", () => {
  it("lists every bound command with all its keys", () => {
    const win = allShortcuts("win", true);
    expect(win.find((x) => x.cmd === "query.execute")?.combos).toEqual([
      "F5",
      "Ctrl+E",
    ]);
    expect(win.find((x) => x.cmd === "help.shortcuts")?.combos).toEqual(["F1"]);
    expect(win.find((x) => x.cmd === "editor.comment")?.when).toBe("editor");
    // 沒有綁定的指令（例如「關閉所有文件」）不列出
    expect(win.some((x) => x.cmd === "tab.closeAll")).toBe(false);
    const mac = allShortcuts("mac", true);
    expect(mac.find((x) => x.cmd === "help.shortcuts")?.combos).toEqual([
      "Cmd+Shift+/",
      "F1",
    ]);
    // 以逗號為按鍵的組合不可被當成和弦切開
    expect(win.find((x) => x.cmd === "editor.zoomOut")?.combos).toEqual([
      "Ctrl+Shift+,",
    ]);
    expect(win.find((x) => x.cmd === "editor.comment")?.combos).toEqual([
      "Ctrl+K, Ctrl+C",
    ]);
    expect(formatCombo("Cmd+Shift+/", "mac")).toBe("⌘+⇧+/");
  });

  it("filters by name in either language or by key", () => {
    const rows: ShortcutRow[] = [
      {
        cmd: "query.execute",
        label: "執行",
        alt: "Execute",
        combos: ["F5", "Ctrl+E"],
      },
      {
        cmd: "editor.comment",
        label: "註解選取範圍",
        alt: "Comment Selection",
        combos: ["Ctrl+K, Ctrl+C"],
        when: "editor",
      },
    ];
    expect(filterShortcuts(rows, "execute").map((r) => r.cmd)).toEqual([
      "query.execute",
    ]);
    expect(filterShortcuts(rows, "註解").map((r) => r.cmd)).toEqual([
      "editor.comment",
    ]);
    expect(filterShortcuts(rows, "ctrl+k").map((r) => r.cmd)).toEqual([
      "editor.comment",
    ]);
    expect(filterShortcuts(rows, "")).toHaveLength(2);
  });
});
