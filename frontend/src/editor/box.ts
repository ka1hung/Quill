import { EditorSelection, type EditorState } from "@codemirror/state";

/** 鍵盤方塊選取的狀態：錨點與目前角落（行從 1 起算、欄從 0 起算），以及上次產生的選取。 */
export interface BoxState {
  anchorLine: number;
  anchorCol: number;
  headLine: number;
  headCol: number;
  selection: EditorSelection;
}

/**
 * Shift+Alt+方向鍵（同 SSMS）：以游標為錨點擴大／縮小方塊選取，每一行一個選取範圍（多游標）。
 * 若選取已被其他操作改變，就從目前游標重新開始。欄位超過該行長度時停在行尾。
 */
export function extendBox(state: EditorState, prev: BoxState | undefined, dLine: number, dCol: number): BoxState {
  let box = prev;
  if (!box || !box.selection.eq(state.selection)) {
    const head = state.selection.main.head;
    const line = state.doc.lineAt(head);
    box = { anchorLine: line.number, anchorCol: head - line.from, headLine: line.number, headCol: head - line.from, selection: state.selection };
  }
  const headLine = Math.min(Math.max(1, box.headLine + dLine), state.doc.lines);
  const headCol = Math.max(0, box.headCol + dCol);
  const from = Math.min(box.anchorLine, headLine);
  const to = Math.max(box.anchorLine, headLine);
  const ranges = [];
  for (let n = from; n <= to; n++) {
    const line = state.doc.line(n);
    ranges.push(EditorSelection.range(line.from + Math.min(box.anchorCol, line.length), line.from + Math.min(headCol, line.length)));
  }
  const selection = EditorSelection.create(ranges, headLine - from);
  return { anchorLine: box.anchorLine, anchorCol: box.anchorCol, headLine, headCol, selection };
}
