import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
} from "react";
import { EditorView, basicSetup } from "codemirror";
import {
  Compartment,
  EditorSelection,
  EditorState,
  type TransactionSpec,
} from "@codemirror/state";
import { keymap } from "@codemirror/view";
import { indentWithTab } from "@codemirror/commands";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { MSSQL, SQLite, sql, type SQLNamespace } from "@codemirror/lang-sql";
import { tags } from "@lezer/highlight";
import { palette, useColorScheme, type ColorScheme } from "../app/theme";
import { useCommands } from "../keymap/keymap";
import { useI18n } from "../i18n";
import { BASE_FONT_PX, nextZoom, wheelZoom } from "./zoom";
import { extendBox, type BoxState } from "./box";
import {
  bookmarks,
  clearBookmarks,
  gotoBookmark,
  toggleBookmark,
} from "./bookmarks";
import {
  changeCase,
  commentLines,
  selectedObject,
  uncommentLines,
} from "./textops";
import { openSearchPanel } from "@codemirror/search";
import { startCompletion } from "@codemirror/autocomplete";

export interface SqlEditorHandle {
  /** 有選取範圍時回傳選取文字，否則回傳整份內容；baseLine 為起始行（從 1 起算）。 */
  getExecutionText(): { text: string; baseLine: number };
  getText(): string;
  /** 游標位置（UTF-16 位移）。 */
  getCursor(): number;
  /** 選取指定行範圍（從 1 起算），讓使用者看到實際執行的語句。 */
  selectLines(from: number, to: number): void;
  /** Alt+F1 等指令的對象：選取文字，或游標所在的物件名稱。 */
  getSelectedObject(): string;
  setText(text: string): void;
  gotoLine(line: number): void;
  focus(): void;
}

interface Props {
  dialect: "sqlite" | "mssql";
  initialText?: string;
  onChange?: (text: string) => void;
  /** IntelliSense 用的資料庫目錄（表名、欄名；別名由 lang-sql 解析）。 */
  schema?: SQLNamespace;
  defaultSchema?: string;
}

function language(
  dialect: "sqlite" | "mssql",
  schema?: SQLNamespace,
  defaultSchema?: string,
) {
  return sql({
    dialect: dialect === "mssql" ? MSSQL : SQLite,
    upperCaseKeywords: true,
    schema,
    defaultSchema,
  });
}

function themeExtension(scheme: ColorScheme) {
  const p = palette(scheme);
  const highlight = HighlightStyle.define([
    {
      tag: [tags.keyword, tags.typeName, tags.standard(tags.name)],
      color: p.keyword,
    },
    { tag: [tags.string, tags.special(tags.string)], color: p.string },
    {
      tag: [tags.comment, tags.lineComment, tags.blockComment],
      color: p.comment,
    },
    { tag: [tags.number, tags.bool, tags.null], color: p.number },
    {
      tag: [tags.function(tags.variableName), tags.special(tags.name)],
      color: p.func,
    },
    { tag: [tags.operator, tags.punctuation], color: p.operator },
  ]);
  return [
    EditorView.theme(
      {
        "&": { height: "100%", backgroundColor: p.surface, color: p.fg },
        ".cm-content": { caretColor: p.fg },
        ".cm-cursor, .cm-dropCursor": { borderLeftColor: p.fg },
        "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection":
          { backgroundColor: p.selection },
        // 與 CodeMirror 內建規則同樣的權重，否則聚焦時的選取（含方塊選取）顏色會被蓋掉
        "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground":
          { backgroundColor: p.selection },
        ".cm-gutters": {
          backgroundColor: p.surface,
          color: p.fgMuted,
          border: "none",
        },
        ".cm-activeLine": { backgroundColor: "transparent" },
        ".cm-activeLineGutter": { backgroundColor: "transparent", color: p.fg },
      },
      { dark: scheme === "dark" },
    ),
    syntaxHighlighting(highlight),
  ];
}

const baseTheme = EditorView.theme({
  ".cm-scroller": {
    fontFamily:
      'Consolas, "Cascadia Mono", Menlo, "Microsoft JhengHei UI", monospace',
  },
});

function zoomTheme(zoom: number) {
  return EditorView.theme({
    ".cm-scroller": { fontSize: `${(BASE_FONT_PX * zoom) / 100}px` },
  });
}

/** SQL 編輯器（CodeMirror 6）。語法高亮依連線的方言（MSSQL／SQLite）。 */
export const SqlEditor = forwardRef<SqlEditorHandle, Props>(function SqlEditor(
  { dialect, initialText = "", onChange, schema, defaultSchema },
  ref,
) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const lang = useRef(new Compartment());
  const theme = useRef(new Compartment());
  const zoomC = useRef(new Compartment());
  const { t } = useI18n();
  const [zoom, setZoom] = useState(100);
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
          bookmarks(), // 放在最前面：書籤標記在行號左側（同 SSMS）
          basicSetup,
          keymap.of([indentWithTab]),
          baseTheme,
          zoomC.current.of(zoomTheme(100)),
          lang.current.of(language(dialect, schema, defaultSchema)),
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
      effects: lang.current.reconfigure(
        language(dialect, schema, defaultSchema),
      ),
    });
  }, [dialect, schema, defaultSchema]);

  useEffect(() => {
    view.current?.dispatch({
      effects: theme.current.reconfigure(themeExtension(scheme)),
    });
  }, [scheme]);

  useEffect(() => {
    view.current?.dispatch({
      effects: zoomC.current.reconfigure(zoomTheme(zoom)),
    });
  }, [zoom]);

  // Ctrl／Cmd + 滾輪縮放字型（需 passive: false 才能阻止頁面捲動）
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.deltaY === 0) return;
      e.preventDefault();
      setZoom((z) => wheelZoom(z, e.deltaY));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  // 方塊選取（Shift+Alt+方向鍵；Alt+拖曳由 basicSetup 的 rectangularSelection 提供）
  const run = (op: (s: EditorState) => TransactionSpec) => {
    const v = view.current;
    if (!v) return;
    v.dispatch(op(v.state));
    box.current = undefined;
  };
  const moveBox = (dLine: number, dCol: number) => {
    const v = view.current;
    if (!v) return;
    box.current = extendBox(v.state, box.current, dLine, dCol);
    v.dispatch({ selection: box.current.selection, scrollIntoView: true });
  };
  useCommands(
    {
      "editor.zoomIn": () => setZoom((z) => nextZoom(z, 1)),
      "editor.zoomOut": () => setZoom((z) => nextZoom(z, -1)),
      "editor.boxUp": () => moveBox(-1, 0),
      "editor.boxDown": () => moveBox(1, 0),
      "editor.boxLeft": () => moveBox(0, -1),
      "editor.boxRight": () => moveBox(0, 1),
      "editor.comment": () => run((s) => commentLines(s)),
      "editor.uncomment": () => run((s) => uncommentLines(s)),
      "editor.bookmarkToggle": () => run((s) => toggleBookmark(s)),
      "editor.bookmarkNext": () => run((s) => gotoBookmark(s, 1) ?? {}),
      "editor.bookmarkPrev": () => run((s) => gotoBookmark(s, -1) ?? {}),
      "editor.bookmarkClear": () => run(() => clearBookmarks()),
      "editor.upper": () => run((s) => changeCase(s, true)),
      "editor.lower": () => run((s) => changeCase(s, false)),
      "editor.listMembers": () => view.current && startCompletion(view.current),
      "editor.find": () => view.current && openSearchPanel(view.current),
      "editor.replace": () => {
        const v = view.current;
        if (!v || !openSearchPanel(v)) {
          // 面板已開啟時 openSearchPanel 回傳 false；照樣把焦點移到取代欄
        }
        v?.dom
          .querySelector<HTMLInputElement>(".cm-search input[name=replace]")
          ?.focus();
      },
    },
    focused,
  );

  useImperativeHandle(ref, () => ({
    getExecutionText() {
      const v = view.current;
      if (!v) return { text: "", baseLine: 1 };
      const sel = v.state.selection.main;
      if (sel.empty) return { text: v.state.doc.toString(), baseLine: 1 };
      return {
        text: v.state.sliceDoc(sel.from, sel.to),
        baseLine: v.state.doc.lineAt(sel.from).number,
      };
    },
    getText: () => view.current?.state.doc.toString() ?? "",
    getCursor: () => view.current?.state.selection.main.head ?? 0,
    selectLines(from: number, to: number) {
      const v = view.current;
      if (!v) return;
      const doc = v.state.doc;
      const a = doc.line(Math.min(Math.max(from, 1), doc.lines)).from;
      const b = doc.line(Math.min(Math.max(to, 1), doc.lines)).to;
      v.dispatch({
        selection: EditorSelection.single(a, b),
        scrollIntoView: true,
      });
    },
    getSelectedObject: () =>
      view.current ? selectedObject(view.current.state) : "",
    setText(text: string) {
      const v = view.current;
      if (!v) return;
      v.dispatch({
        changes: { from: 0, to: v.state.doc.length, insert: text },
      });
    },
    gotoLine(line: number) {
      const v = view.current;
      if (!v) return;
      const l = v.state.doc.line(
        Math.min(Math.max(1, line), v.state.doc.lines),
      );
      v.dispatch({
        selection: EditorSelection.range(l.from, l.to),
        scrollIntoView: true,
      });
      v.focus();
    },
    focus: () => view.current?.focus(),
  }));

  return (
    <div className="relative h-full min-h-0">
      <div
        ref={host}
        className="h-full min-h-0 overflow-hidden"
        data-keymap-context="editor"
      />
      {zoom !== 100 && (
        <button
          className="absolute bottom-1 left-1 border border-border bg-chrome px-1.5 text-[11px] text-fg-muted hover:text-fg"
          title={t("editor.zoomReset")}
          onClick={() => setZoom(100)}
        >
          {zoom}%
        </button>
      )}
    </div>
  );
});
