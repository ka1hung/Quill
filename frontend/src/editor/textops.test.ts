import { describe, expect, it } from "vitest";
import { EditorSelection, EditorState } from "@codemirror/state";
import { changeCase, commentLines, selectedObject, uncommentLines } from "./textops";

const st = (doc: string, from: number, to = from) => EditorState.create({ doc, selection: EditorSelection.single(from, to) });
const apply = (s: EditorState, spec: ReturnType<typeof commentLines>) => s.update(spec).state.doc.toString();

describe("textops", () => {
  it("comments and uncomments selected lines", () => {
    const s = st("select 1\nfrom t\nwhere x", 0, 15);
    expect(apply(s, commentLines(s))).toBe("--select 1\n--from t\nwhere x");
    const c = st("--select 1\n  --from t\nwhere x", 0, 20);
    expect(apply(c, uncommentLines(c))).toBe("select 1\n  from t\nwhere x");
    // 選取結尾在下一行行首時不含該行
    const e = st("a\nb\nc", 0, 2);
    expect(apply(e, commentLines(e))).toBe("--a\nb\nc");
    // 沒有選取：游標所在行
    const one = st("a\nb", 2);
    expect(apply(one, commentLines(one))).toBe("a\n--b");
  });

  it("changes case of selection only", () => {
    const s = st("select Name from t", 7, 11);
    expect(apply(s, changeCase(s, true))).toBe("select NAME from t");
    expect(apply(s, changeCase(s, false))).toBe("select name from t");
  });

  it("finds the object under the cursor", () => {
    expect(selectedObject(st("exec x\nselect * from [dbo].[My Tbl] t", 25))).toBe("[dbo].[My Tbl]");
    expect(selectedObject(st("select * from Orders", 16))).toBe("Orders");
    expect(selectedObject(st("select * from Orders", 0, 6))).toBe("select");
    expect(selectedObject(st("a   b", 2))).toBe("");
  });
});
