/**
 * 分割查詢視窗（照 SSMS：視窗 › 分割）：上下兩個窗格顯示同一份文件，各自捲動與選取。
 * 兩個 EditorView 各有自己的 state，以交易同步文字變更；復原記錄只在主窗格，
 * 第二個窗格的 Ctrl+Z／Ctrl+Y 轉給主窗格，兩邊共用同一份復原記錄（同 SSMS）。
 */
import {
  Annotation,
  EditorState,
  type Transaction,
  type Extension,
} from "@codemirror/state";
import {
  EditorView,
  crosshairCursor,
  drawSelection,
  dropCursor,
  highlightActiveLineGutter,
  highlightSpecialChars,
  keymap,
  lineNumbers,
  rectangularSelection,
} from "@codemirror/view";
import { defaultKeymap, indentWithTab, redo, undo } from "@codemirror/commands";
import { bracketMatching, indentOnInput } from "@codemirror/language";
import { highlightSelectionMatches, searchKeymap } from "@codemirror/search";
import {
  autocompletion,
  closeBrackets,
  closeBracketsKeymap,
  completionKeymap,
} from "@codemirror/autocomplete";

/** 標記「由另一個窗格同步過來」的交易，避免來回轉送。 */
const synced = Annotation.define<boolean>();

/** 把文字變更轉送到另一個窗格。 */
export function forward(
  trs: readonly Transaction[],
  target: EditorView | null,
): void {
  if (!target) return;
  for (const tr of trs) {
    if (tr.changes.empty || tr.annotation(synced)) continue;
    // 不帶 userEvent：另一個窗格不應因此跳出自動完成等「使用者正在打字」的反應
    target.dispatch({ changes: tr.changes, annotations: synced.of(true) });
  }
}

/** 第二個窗格的基本設定（沒有復原記錄；復原／取消復原轉給主窗格）。 */
export function secondarySetup(main: () => EditorView | null): Extension {
  const onMain = (cmd: typeof undo) => () => {
    const m = main();
    return m ? cmd({ state: m.state, dispatch: m.dispatch }) : false;
  };
  return [
    lineNumbers(),
    highlightActiveLineGutter(),
    highlightSpecialChars(),
    drawSelection(),
    dropCursor(),
    EditorState.allowMultipleSelections.of(true),
    indentOnInput(),
    bracketMatching(),
    rectangularSelection(),
    crosshairCursor(),
    highlightSelectionMatches(),
    autocompletion(),
    closeBrackets(),
    keymap.of([
      ...closeBracketsKeymap,
      ...completionKeymap,
      { key: "Mod-z", run: onMain(undo), preventDefault: true },
      { key: "Mod-y", run: onMain(redo), preventDefault: true },
      { key: "Mod-Shift-z", run: onMain(redo), preventDefault: true },
      ...defaultKeymap,
      ...searchKeymap,
      indentWithTab,
    ]),
  ];
}
