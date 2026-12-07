import { describe, expect, it } from "vitest";
import {
  EditorSelection,
  EditorState,
  type TransactionSpec,
} from "@codemirror/state";
import {
  bookmarkField,
  bookmarkLines,
  clearBookmarks,
  gotoBookmark,
  toggleBookmark,
} from "./bookmarks";

const doc = "a\nb\nc\nd\ne";
const at = (s: EditorState, line: number) =>
  s.update({ selection: EditorSelection.cursor(s.doc.line(line).from + 1) })
    .state;
const apply = (s: EditorState, spec: TransactionSpec | null) =>
  spec ? s.update(spec).state : s;

describe("書籤", () => {
  const base = EditorState.create({ doc, extensions: [bookmarkField] });

  it("切換：同一行再按一次移除", () => {
    let s = at(base, 2);
    s = apply(s, toggleBookmark(s));
    expect(bookmarkLines(s)).toEqual([2]);
    s = apply(s, toggleBookmark(s));
    expect(bookmarkLines(s)).toEqual([]);
  });

  it("下一個／上一個會繞回", () => {
    let s = base;
    for (const l of [2, 4]) {
      s = at(s, l);
      s = apply(s, toggleBookmark(s));
    }
    s = at(s, 5);
    s = apply(s, gotoBookmark(s, 1));
    expect(s.doc.lineAt(s.selection.main.head).number).toBe(2);
    s = apply(s, gotoBookmark(s, 1));
    expect(s.doc.lineAt(s.selection.main.head).number).toBe(4);
    s = apply(s, gotoBookmark(s, -1));
    expect(s.doc.lineAt(s.selection.main.head).number).toBe(2);
    s = apply(s, gotoBookmark(s, -1));
    expect(s.doc.lineAt(s.selection.main.head).number).toBe(4);
  });

  it("跟著編輯移動、清除全部", () => {
    let s = at(base, 3);
    s = apply(s, toggleBookmark(s));
    s = apply(s, { changes: { from: 0, insert: "x\ny\n" } });
    expect(bookmarkLines(s)).toEqual([5]);
    // 在書籤那行行首按 Enter：書籤留在原本的內容上
    s = apply(s, { changes: { from: s.doc.line(5).from, insert: "\n" } });
    expect(bookmarkLines(s)).toEqual([6]);
    // 行首打字後標記仍在行首（gutter 才畫得出來）
    s = apply(s, { changes: { from: s.doc.line(6).from, insert: "abc" } });
    const it = s.field(bookmarkField).iter();
    expect(it.from).toBe(s.doc.line(6).from);
    s = apply(s, clearBookmarks());
    expect(bookmarkLines(s)).toEqual([]);
    expect(gotoBookmark(s, 1)).toBeNull();
  });
});
