import { describe, expect, it } from "vitest";
import { EditorSelection, EditorState } from "@codemirror/state";
import { extendBox } from "./box";

const doc = "SELECT a\nFROM t\nWHERE x = 1";
const at = (pos: number) => EditorState.create({ doc, selection: EditorSelection.cursor(pos), extensions: EditorState.allowMultipleSelections.of(true) });
const texts = (s: EditorState, sel: EditorSelection) => sel.ranges.map((r) => s.sliceDoc(r.from, r.to));

describe("extendBox", () => {
  it("向下、向右擴大成每行一個範圍", () => {
    let s = at(0);
    let box = extendBox(s, undefined, 1, 0);
    s = s.update({ selection: box.selection }).state;
    box = extendBox(s, box, 0, 4);
    expect(texts(s, box.selection)).toEqual(["SELE", "FROM"]);
    expect(box.selection.mainIndex).toBe(1);
  });
  it("短行停在行尾；選取被改變時重新開始", () => {
    let s = at(6);
    let box = extendBox(s, undefined, 1, 0);
    s = s.update({ selection: box.selection }).state;
    box = extendBox(s, box, 1, 3);
    expect(texts(s, box.selection)).toEqual([" a", "", "x ="]);
    const moved = s.update({ selection: EditorSelection.cursor(0) }).state;
    const fresh = extendBox(moved, box, 0, 2);
    expect(texts(moved, fresh.selection)).toEqual(["SE"]);
  });
});
