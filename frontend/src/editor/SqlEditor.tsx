import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from "react";
import { EditorView, basicSetup } from "codemirror";
import { Compartment, EditorSelection, EditorState } from "@codemirror/state";
import { keymap } from "@codemirror/view";
import { indentWithTab } from "@codemirror/commands";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { MSSQL, SQLite, sql } from "@codemirror/lang-sql";
import { tags } from "@lezer/highlight";
import { palette, useColorScheme, type ColorScheme } from "../app/theme";
import { useCommands } from "../keymap/keymap";
import { extendBox, type BoxState } from "./box";

export interface SqlEditorHandle {
  /** 有選取範圍時回傳選取文字，否則回傳整份內容；baseLine 為起始行（從 1 起算）。 */
  getExecutionText(): { text: string; baseLine: number };
  getText(): string;
  setText(text: string): void;
  gotoLine(line: number): void;
  focus(): void;
}

interface Props {
  dialect: "sqlite" | "mssql";
  initialText?: string;
  onChange?: (text: string) => void;
}

function themeExtension(scheme: ColorScheme) {
  const p = palette(scheme);
  const highlight = HighlightStyle.define([
    { tag: [tags.keyword, tags.typeName, tags.standard(tags.name)], color: p.keyword },
    { tag: [tags.string, tags.special(tags.string)], color: p.string },
    { tag: [tags.comment, tags.lineComment, tags.blockComment], color: p.comment },
    { tag: [tags.number, tags.bool, tags.null], color: p.number },
    { tag: [tags.function(tags.variableName), tags.special(tags.name)], color: p.func },
    { tag: [tags.operator, tags.punctuation], color: p.operator },
  ]);
  return [
    EditorView.theme(
      {
        "&": { height: "100%", backgroundColor: p.surface, color: p.fg },
        ".cm-content": { caretColor: p.fg },
        ".cm-cursor, .cm-dropCursor": { borderLeftColor: p.fg },
        "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": { backgroundColor: p.selection },
        // 與 CodeMirror 內建規則同樣的權重，否則聚焦時的選取（含方塊選取）顏色會被蓋掉
        "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": { backgroundColor: p.selection },
        ".cm-gutters": { backgroundColor: p.surface, color: p.fgMuted, border: "none" },
        ".cm-activeLine": { backgroundColor: "transparent" },
        ".cm-activeLineGutter": { backgroundColor: "transparent", color: p.fg },
      },
      { dark: scheme === "dark" },
    ),
    syntaxHighlighting(highlight),
  ];
}

const baseTheme = EditorView.theme({
  ".cm-scroller": { fontFamily: 'Consolas, "Cascadia Mono", Menlo, "Microsoft JhengHei UI", monospace', fontSize: "13px" },
});

/** SQL 編輯器（CodeMirror 6）。語法高亮依連線的方言（MSSQL／SQLite）。 */
export const SqlEditor = forwardRef<SqlEditorHandle, Props>(function SqlEditor({ dialect, initialText = "", onChange }, ref) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const lang = useRef(new Compartment());
  const theme = useRef(new Compartment());
  const onChangeRef = useRef(onChange);
  const scheme = useColorScheme();
  const [focused, setFocused] = useState(false);
  const box = useRef<BoxState>(undefined);

  useEffect(() => {
    onChangeRef.current = onChange;
  });

  useEffect(() => {
    if (!host.current) return;
    const v = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: initialText,
        extensions: [
          basicSetup,
          keymap.of([indentWithTab]),
          baseTheme,
          lang.current.of(sql({ dialect: dialect === "mssql" ? MSSQL : SQLite, upperCaseKeywords: true })),
          theme.current.of(themeExtension(scheme)),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) onChangeRef.current?.(u.state.doc.toString());
            if (u.focusChanged) setFocused(u.view.hasFocus);
          }),
        ],
      }),
    });
    view.current = v;
    return () => {
      v.destroy();
      view.current = null;
    };
    // 編輯器只建立一次；方言與主題以 Compartment 動態切換
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    view.current?.dispatch({
      effects: lang.current.reconfigure(sql({ dialect: dialect === "mssql" ? MSSQL : SQLite, upperCaseKeywords: true })),
    });
  }, [dialect]);

  useEffect(() => {
    view.current?.dispatch({ effects: theme.current.reconfigure(themeExtension(scheme)) });
  }, [scheme]);

  // 方塊選取（Shift+Alt+方向鍵；Alt+拖曳由 basicSetup 的 rectangularSelection 提供）
  const moveBox = (dLine: number, dCol: number) => {
    const v = view.current;
    if (!v) return;
    box.current = extendBox(v.state, box.current, dLine, dCol);
    v.dispatch({ selection: box.current.selection, scrollIntoView: true });
  };
  useCommands(
    {
      "editor.boxUp": () => moveBox(-1, 0),
      "editor.boxDown": () => moveBox(1, 0),
      "editor.boxLeft": () => moveBox(0, -1),
      "editor.boxRight": () => moveBox(0, 1),
    },
    focused,
  );

  useImperativeHandle(ref, () => ({
    getExecutionText() {
      const v = view.current;
      if (!v) return { text: "", baseLine: 1 };
      const sel = v.state.selection.main;
      if (sel.empty) return { text: v.state.doc.toString(), baseLine: 1 };
      return { text: v.state.sliceDoc(sel.from, sel.to), baseLine: v.state.doc.lineAt(sel.from).number };
    },
    getText: () => view.current?.state.doc.toString() ?? "",
    setText(text: string) {
      const v = view.current;
      if (!v) return;
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: text } });
    },
    gotoLine(line: number) {
      const v = view.current;
      if (!v) return;
      const l = v.state.doc.line(Math.min(Math.max(1, line), v.state.doc.lines));
      v.dispatch({ selection: EditorSelection.range(l.from, l.to), scrollIntoView: true });
      v.focus();
    },
    focus: () => view.current?.focus(),
  }));

  return <div ref={host} className="h-full min-h-0 overflow-hidden" data-keymap-context="editor" />;
});
