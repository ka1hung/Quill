import { describe, expect, it } from "vitest";
import {
  EditorState,
  type Transaction,
  type TransactionSpec,
} from "@codemirror/state";
import type { EditorView } from "@codemirror/view";
import { history, undo } from "@codemirror/commands";
import { forward } from "./split";

/** 不需要 DOM 的窗格：dispatch 時套用到 state，並把變更轉送給另一個窗格。 */
class Pane {
  other: Pane | null = null;
  constructor(public state: EditorState) {}
  dispatch = (spec: TransactionSpec | Transaction) => {
    const tr =
      "startState" in spec ? (spec as Transaction) : this.state.update(spec);
    this.state = tr.state;
    forward([tr], this.other as unknown as EditorView);
  };
}

describe("分割視窗", () => {
  it("兩個窗格同步文字，不會來回轉送；復原記錄在主窗格", () => {
    const main = new Pane(
      EditorState.create({ doc: "SELECT 1", extensions: [history()] }),
    );
    const second = new Pane(EditorState.create({ doc: "SELECT 1" }));
    main.other = second;
    second.other = main;

    second.dispatch({
      changes: { from: 8, insert: "\nSELECT 2" },
      userEvent: "input",
    });
    expect(main.state.doc.toString()).toBe("SELECT 1\nSELECT 2");
    main.dispatch({
      changes: { from: 0, to: 6, insert: "select" },
      userEvent: "input",
    });
    expect(second.state.doc.toString()).toBe("select 1\nSELECT 2");

    // 第二個窗格的 Ctrl+Z 轉給主窗格：兩邊一起還原，含在第二個窗格打的字
    undo({ state: main.state, dispatch: main.dispatch });
    expect(second.state.doc.toString()).toBe("SELECT 1\nSELECT 2");
    undo({ state: main.state, dispatch: main.dispatch });
    expect(second.state.doc.toString()).toBe("SELECT 1");
    expect(main.state.doc.toString()).toBe("SELECT 1");
  });
});
