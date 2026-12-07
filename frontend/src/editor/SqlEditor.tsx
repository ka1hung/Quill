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
import { forward, secondarySetup } from "./split";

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
  /** 以文字取代目前的選取範圍（沒有選取時插入在游標處），例如查詢設計工具的結果。 */
  replaceSelection(text: string): void;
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
  /** 分割視窗：上下兩個窗格顯示同一份文件（視窗 › 分割）。 */
  split?: boolean;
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
  { dialect, initialText = "", onChange, schema, defaultSchema, split },
  ref,
) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  // 分割視窗的上方窗格；active 是最後取得焦點的窗格（執行、指令都作用在它上面）
  const secondHost = useRef<HTMLDivElement>(null);
  const outer = useRef<HTMLDivElement>(null);
  const second = useRef<EditorView | null>(null);
  const active = useRef<"main" | "second">("main");
  const [splitRatio, setSplitRatio] = useState(0.5);
  const cur = () =>
    (active.current === "second" && second.current) || view.current;
  const all = (f: (v: EditorView) => void) => {
    if (view.current) f(view.current);
    if (second.current) f(second.current);
  };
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
      dispatchTransactions: (trs, self) => {
        self.update(trs);
        forward(trs, second.current);
      },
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
            if (u.focusChanged) {
              setFocused(u.view.hasFocus);
              if (u.view.hasFocus) active.current = "main";
            }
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

  // 分割：建立／移除上方窗格（內容與主窗格相同，之後以交易同步）
  useEffect(() => {
    const main = view.current;
    if (!split || !main || !secondHost.current) return;
    const v = new EditorView({
      parent: secondHost.current,
      dispatchTransactions: (trs, self) => {
        self.update(trs);
        forward(trs, view.current);
      },
      state: EditorState.create({
        doc: main.state.doc,
        selection: main.state.selection,
        extensions: [
          bookmarks(),
          secondarySetup(() => view.current),
          baseTheme,
          zoomC.current.of(zoomTheme(zoom)),
          lang.current.of(language(dialect, schema, defaultSchema)),
          theme.current.of(themeExtension(scheme)),
          EditorView.updateListener.of((u) => {
            if (u.focusChanged) {
              setFocused(u.view.hasFocus);
              if (u.view.hasFocus) active.current = "second";
            }
          }),
        ],
      }),
    });
    second.current = v;
    return () => {
      v.destroy();
      second.current = null;
      active.current = "main";
    };
    // 其他設定由下方的 Compartment 效果同步
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [split]);

  useEffect(() => {
    all((v) =>
      v.dispatch({
        effects: lang.current.reconfigure(
          language(dialect, schema, defaultSchema),
        ),
      }),
    );
  }, [dialect, schema, defaultSchema]);

  useEffect(() => {
    all((v) =>
      v.dispatch({
        effects: theme.current.reconfigure(themeExtension(scheme)),
      }),
    );
  }, [scheme]);

  useEffect(() => {
    all((v) =>
      v.dispatch({ effects: zoomC.current.reconfigure(zoomTheme(zoom)) }),
    );
  }, [zoom]);

  // Ctrl／Cmd + 滾輪縮放字型（需 passive: false 才能阻止頁面捲動）
  useEffect(() => {
    const el = outer.current;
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
    const v = cur();
    if (!v) return;
    v.dispatch(op(v.state));
    box.current = undefined;
  };
  const moveBox = (dLine: number, dCol: number) => {
    const v = cur();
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
      // 書籤兩個窗格都要標（文件相同，位置一致）
      "editor.bookmarkToggle": () => {
        const v = cur();
        if (v) {
          const spec = toggleBookmark(v.state);
          all((x) => x.dispatch(spec));
        }
      },
      "editor.bookmarkNext": () => run((s) => gotoBookmark(s, 1) ?? {}),
      "editor.bookmarkPrev": () => run((s) => gotoBookmark(s, -1) ?? {}),
      "editor.bookmarkClear": () => all((x) => x.dispatch(clearBookmarks())),
      "editor.upper": () => run((s) => changeCase(s, true)),
      "editor.lower": () => run((s) => changeCase(s, false)),
      "editor.listMembers": () => {
        const v = cur();
        if (v) startCompletion(v);
      },
      "editor.find": () => {
        const v = cur();
        if (v) openSearchPanel(v);
      },
      "editor.replace": () => {
        const v = cur();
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
      const v = cur();
      if (!v) return { text: "", baseLine: 1 };
      const sel = v.state.selection.main;
      if (sel.empty) return { text: v.state.doc.toString(), baseLine: 1 };
      return {
        text: v.state.sliceDoc(sel.from, sel.to),
        baseLine: v.state.doc.lineAt(sel.from).number,
      };
    },
    getText: () => view.current?.state.doc.toString() ?? "",
    getCursor: () => cur()?.state.selection.main.head ?? 0,
    selectLines(from: number, to: number) {
      const v = cur();
      if (!v) return;
      const doc = v.state.doc;
      const a = doc.line(Math.min(Math.max(from, 1), doc.lines)).from;
      const b = doc.line(Math.min(Math.max(to, 1), doc.lines)).to;
      v.dispatch({
        selection: EditorSelection.single(a, b),
        scrollIntoView: true,
      });
    },
    getSelectedObject: () => {
      const v = cur();
      return v ? selectedObject(v.state) : "";
    },
    setText(text: string) {
      const v = view.current;
      if (!v) return;
      v.dispatch({
        changes: { from: 0, to: v.state.doc.length, insert: text },
      });
    },
    replaceSelection(text: string) {
      const v = cur();
      if (!v) return;
      // 沒有選取、游標所在行已有文字時另起一行，免得接在註解或敘述後面。
      const sel = v.state.selection.main;
      let t = text;
      if (sel.empty) {
        const line = v.state.doc.lineAt(sel.head);
        if (v.state.doc.sliceString(line.from, sel.head).trim() !== "")
          t = "\n" + t;
        if (v.state.doc.sliceString(sel.head, line.to).trim() !== "")
          t = t + "\n";
      }
      v.dispatch(v.state.replaceSelection(t), { scrollIntoView: true });
      v.focus();
    },
    gotoLine(line: number) {
      const v = cur();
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
    focus: () => cur()?.focus(),
  }));

  const startSplitDrag = (e: React.PointerEvent) => {
    const box = outer.current?.getBoundingClientRect();
    if (!box) return;
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
    const move = (ev: PointerEvent) =>
      setSplitRatio(
        Math.min(0.9, Math.max(0.1, (ev.clientY - box.top) / box.height)),
      );
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  return (
    <div ref={outer} className="relative flex h-full min-h-0 flex-col">
      {split ? (
        <>
          <div
            ref={secondHost}
            className="min-h-0 overflow-hidden"
            style={{ flex: `0 0 ${splitRatio * 100}%` }}
            data-keymap-context="editor"
          />
          <div
            className="h-1 shrink-0 cursor-row-resize bg-border hover:bg-accent"
            onPointerDown={startSplitDrag}
          />
        </>
      ) : null}
      <div
        ref={host}
        className="min-h-0 flex-1 overflow-hidden"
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
