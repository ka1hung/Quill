/**
 * 書籤（照 SSMS）：Ctrl+K, Ctrl+K 切換目前行的書籤；Ctrl+K, Ctrl+N／Ctrl+K, Ctrl+P 跳到下一個／上一個
 * （到底會繞回）；Ctrl+K, Ctrl+L 清除全部。書籤跟著文字編輯移動，標示在行號左側。
 */
import {
  EditorSelection,
  RangeSet,
  StateEffect,
  StateField,
  type EditorState,
  type Extension,
  type TransactionSpec,
} from "@codemirror/state";
import { EditorView, GutterMarker, gutter } from "@codemirror/view";

class BookmarkMarker extends GutterMarker {
  // 在行首插入文字（含換行）時，書籤留在原本那行的內容上
  startSide = 1;
  endSide = 1;
  toDOM() {
    const el = document.createElement("span");
    el.className = "cm-bookmark";
    return el;
  }
}
const marker = new BookmarkMarker();

const toggleEffect = StateEffect.define<number>({
  map: (pos, change) => change.mapPos(pos),
});
const clearEffect = StateEffect.define<null>();

export const bookmarkField = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(set, tr) {
    if (tr.docChanged) {
      // 對應到新位置後拉回行首（gutter 只顯示正好在行首的標記），同一行只留一個
      const mapped = set.map(tr.changes);
      const starts = new Set<number>();
      for (let it = mapped.iter(); it.value; it.next())
        starts.add(tr.state.doc.lineAt(it.from).from);
      set = RangeSet.of(
        [...starts].sort((a, b) => a - b).map((p) => marker.range(p)),
      );
    }
    for (const e of tr.effects) {
      if (e.is(clearEffect)) set = RangeSet.empty;
      else if (e.is(toggleEffect)) {
        const line = tr.state.doc.lineAt(e.value);
        let had = false;
        set = set.update({
          filterFrom: line.from,
          filterTo: line.to,
          filter: () => ((had = true), false),
        });
        if (!had) set = set.update({ add: [marker.range(line.from)] });
      }
    }
    return set;
  },
});

/** 書籤所在的行號（由小到大、不重複）。 */
export function bookmarkLines(state: EditorState): number[] {
  const lines = new Set<number>();
  const set = state.field(bookmarkField, false);
  if (!set) return [];
  for (let it = set.iter(); it.value; it.next())
    lines.add(state.doc.lineAt(it.from).number);
  return [...lines].sort((a, b) => a - b);
}

export function toggleBookmark(state: EditorState): TransactionSpec {
  return { effects: toggleEffect.of(state.selection.main.head) };
}

export function clearBookmarks(): TransactionSpec {
  return { effects: clearEffect.of(null) };
}

/** 下一個（dir = 1）或上一個（dir = -1）書籤；沒有書籤時回傳 null。 */
export function gotoBookmark(
  state: EditorState,
  dir: 1 | -1,
): TransactionSpec | null {
  const lines = bookmarkLines(state);
  if (!lines.length) return null;
  const cur = state.doc.lineAt(state.selection.main.head).number;
  const target =
    dir > 0
      ? (lines.find((l) => l > cur) ?? lines[0])
      : ([...lines].reverse().find((l) => l < cur) ?? lines[lines.length - 1]);
  const pos = state.doc.line(target).from;
  return {
    selection: EditorSelection.cursor(pos),
    effects: EditorView.scrollIntoView(pos, { y: "center" }),
  };
}

export function bookmarks(): Extension {
  return [
    bookmarkField,
    gutter({
      class: "cm-bookmark-gutter",
      markers: (v) => v.state.field(bookmarkField),
    }),
    EditorView.baseTheme({
      ".cm-bookmark-gutter": { width: "14px" },
      ".cm-bookmark": {
        display: "inline-block",
        width: "9px",
        height: "11px",
        marginTop: "3px",
        borderRadius: "2px",
        background: "#3b82f6",
      },
    }),
  ];
}
