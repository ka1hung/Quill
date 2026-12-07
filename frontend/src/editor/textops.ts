import type { EditorState, TransactionSpec } from "@codemirror/state";

/** 選取範圍涵蓋的行號（從 1 起算，不重複）。選取結尾剛好在行首時不含該行（同 SSMS）。 */
function selectedLines(state: EditorState): number[] {
  const lines = new Set<number>();
  for (const r of state.selection.ranges) {
    const first = state.doc.lineAt(r.from).number;
    let last = state.doc.lineAt(r.to).number;
    if (r.to > r.from && last > first && state.doc.line(last).from === r.to) last--;
    for (let n = first; n <= last; n++) lines.add(n);
  }
  return [...lines].sort((a, b) => a - b);
}

/** 註解選取範圍（Ctrl+K, Ctrl+C）：每行行首加 `--`。 */
export function commentLines(state: EditorState): TransactionSpec {
  const changes = selectedLines(state).map((n) => ({ from: state.doc.line(n).from, insert: "--" }));
  return { changes, userEvent: "input.comment" };
}

/** 取消註解（Ctrl+K, Ctrl+U）：移除每行開頭空白後的第一個 `--`。 */
export function uncommentLines(state: EditorState): TransactionSpec {
  const changes = [];
  for (const n of selectedLines(state)) {
    const line = state.doc.line(n);
    const m = /^\s*--/.exec(line.text);
    if (m) changes.push({ from: line.from + m[0].length - 2, to: line.from + m[0].length });
  }
  return { changes, userEvent: "delete.uncomment" };
}

/** 轉大寫／轉小寫（Ctrl+Shift+U／Ctrl+Shift+L）：只改選取範圍，保留選取。 */
export function changeCase(state: EditorState, upper: boolean): TransactionSpec {
  const changes = state.selection.ranges
    .filter((r) => !r.empty)
    .map((r) => {
      const text = state.sliceDoc(r.from, r.to);
      return { from: r.from, to: r.to, insert: upper ? text.toUpperCase() : text.toLowerCase() };
    });
  return { changes, selection: state.selection, userEvent: "input.case" };
}

/**
 * Alt+F1 等以「選取物件」為參數的指令：有選取時用選取文字，
 * 否則取游標所在的識別字（可含 schema 與方括號，如 `[dbo].[Orders]`）。
 */
export function selectedObject(state: EditorState): string {
  const r = state.selection.main;
  if (!r.empty) return state.sliceDoc(r.from, r.to).trim();
  const line = state.doc.lineAt(r.head);
  const col = r.head - line.from;
  const re = /(?:\[[^\]]*\]|[\w#@$]+)(?:\.(?:\[[^\]]*\]|[\w#@$]+))*/gu;
  for (const m of line.text.matchAll(re)) {
    const start = m.index ?? 0;
    if (col >= start && col <= start + m[0].length) return m[0];
  }
  return "";
}
