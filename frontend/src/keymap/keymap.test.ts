import { describe, expect, it } from "vitest";
import { bindingsFor, buildLookup, comboFromEvent, normalizeCombo } from "./keymap";

const ev = (code: string, mods: Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "shiftKey", boolean>> = {}, key = "") => ({
  code,
  key,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
});

describe("keymap", () => {
  it("normalizes combos", () => {
    expect(normalizeCombo("shift+ctrl+e")).toBe("Ctrl+Shift+E");
    expect(normalizeCombo("Cmd+.")).toBe("Cmd+.");
    expect(normalizeCombo("f5")).toBe("F5");
  });

  it("derives mac bindings with both Cmd and Ctrl", () => {
    expect(bindingsFor({ win: ["F5", "Ctrl+E"] }, "mac")).toEqual(["F5", "Cmd+E", "Ctrl+E"]);
    expect(bindingsFor({ win: ["Alt+Pause"], mac: ["Cmd+."] }, "mac")).toEqual(["Cmd+."]);
  });

  it("supports chords and the mac Ctrl option", () => {
    expect(bindingsFor({ win: ["ctrl+k, ctrl+c"] }, "win")).toEqual(["Ctrl+K, Ctrl+C"]);
    expect(bindingsFor({ win: ["Ctrl+K, Ctrl+C"] }, "mac")).toEqual(["Cmd+K, Cmd+C", "Ctrl+K, Ctrl+C"]);
    expect(bindingsFor({ win: ["Ctrl+E", "F5"] }, "mac", false)).toEqual(["Cmd+E", "F5"]);
    expect(buildLookup("win", "editor").get("Ctrl+K, Ctrl+C")).toBe("editor.comment");
    expect(buildLookup("mac").get("Cmd+W")).toBe("tab.close");
  });

  it("builds combos from keyboard events by physical key", () => {
    expect(comboFromEvent(ev("KeyE", { ctrlKey: true }, "e"))).toBe("Ctrl+E");
    expect(comboFromEvent(ev("F5", {}, "F5"))).toBe("F5");
    expect(comboFromEvent(ev("Period", { metaKey: true }, "."))).toBe("Cmd+.");
    expect(comboFromEvent(ev("Pause", { altKey: true }, "Pause"))).toBe("Alt+Pause");
    expect(comboFromEvent(ev("KeyE", { ctrlKey: true, shiftKey: true }, "E"))).toBe("Ctrl+Shift+E");
  });

  it("maps SSMS shortcuts to commands", () => {
    const win = buildLookup("win");
    expect(win.get("F5")).toBe("query.execute");
    expect(win.get("Ctrl+E")).toBe("query.execute");
    expect(win.get("Alt+Pause")).toBe("query.cancel");
    const mac = buildLookup("mac");
    expect(mac.get("Cmd+E")).toBe("query.execute");
    expect(mac.get("Ctrl+E")).toBe("query.execute");
    expect(mac.get("Cmd+.")).toBe("query.cancel");
    // 限定區域的綁定不進全域表
    expect(buildLookup("win", "explorer").get("F5")).toBe("explorer.refresh");
  });
});
