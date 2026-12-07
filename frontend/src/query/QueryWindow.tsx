import { usePackLabels } from "../packs/labels";
import type { ForeignKey } from "../../bindings/quill/internal/driver/models";
import type { CellValue } from "../grid/format";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { CatalogObject } from "../../bindings/quill/internal/driver/models";
import { QueryService } from "../../bindings/quill/internal/service";
import { buildNamespace, cachedCatalog } from "../editor/catalog";
import { SqlEditor, type SqlEditorHandle } from "../editor/SqlEditor";
import { ResultsPane } from "./ResultsPane";
import type { QueryModel } from "./model";
import { useCommands } from "../keymap/keymap";
import { lookup, useI18n } from "../i18n";
import { systemQuery } from "./system";
import { getSetting } from "../app/settings";
import { ConfirmDialog } from "../app/ConfirmDialog";
import type { WriteWarning } from "../../bindings/quill/internal/service";
import { TemplateParamsDialog } from "../templates/TemplateParamsDialog";
import { QueryOptionsDialog } from "./QueryOptionsDialog";
import { QueryDesigner } from "../designer/QueryDesigner";
import {
  applyTemplateParams,
  parseTemplateParams,
  type TemplateParam,
} from "../templates/params";

export interface QueryWindowHandle {
  execute(): void;
  setText(text: string): void;
}

interface Props {
  model: QueryModel;
  active: boolean;
  initialText?: string;
  /** 尚未連線時按執行：開啟「連接到伺服器」，連線後再執行（同 SSMS）。 */
  onNeedConnect?: (then: () => void) => void;
  onError?: (e: unknown) => void;
  /** 結果方格的外鍵值：開啟被參照的資料列。 */
  onOpenReferenced?: (fk: ForeignKey, values: CellValue[]) => void;
}

/** 查詢視窗：上方編輯器、下方結果窗格，中間可拖曳調整高度。 */
export const QueryWindow = forwardRef<QueryWindowHandle, Props>(
  function QueryWindow(
    { model, active, initialText, onNeedConnect, onError, onOpenReferenced },
    ref,
  ) {
    const { t, locale } = useI18n();
    const snap = useSyncExternalStore(model.subscribe, model.getSnapshot);
    const editor = useRef<SqlEditorHandle>(null);
    const container = useRef<HTMLDivElement>(null);
    const [split, setSplit] = useState(0.5); // 編輯器所佔高度比例

    // IntelliSense：依連線與目前資料庫讀取目錄（同資料庫的視窗共用快取）
    const [catalog, setCatalog] = useState<CatalogObject[]>([]);
    const conn = snap.conn;
    const catalogKey = conn
      ? `${conn.driver}|${conn.server}|${conn.user ?? ""}|${conn.database}`
      : "";
    const loadCatalog = useCallback(
      (refresh: boolean) => {
        if (!catalogKey) {
          setCatalog([]);
          return () => {};
        }
        let live = true;
        const db = catalogKey.split("|").pop() ?? "";
        cachedCatalog(
          catalogKey,
          async () => (await QueryService.Catalog(model.id, db)) ?? [],
          refresh,
        )
          .then((c) => live && setCatalog(c))
          .catch(() => live && setCatalog([])); // 讀不到目錄只是沒有補全，不打斷使用者
        return () => {
          live = false;
        };
      },
      [catalogKey, model.id],
    );
    useEffect(() => loadCatalog(false), [loadCatalog]);
    const packLabels = usePackLabels();
    const driverLabels = conn ? packLabels[conn.driver] : undefined;
    const namespace = useMemo(
      () =>
        buildNamespace(
          catalog,
          (k) => lookup(locale, `explorer.kind.${k}`) ?? k,
          driverLabels,
        ),
      [catalog, locale, driverLabels],
    );
    const defaultSchema = conn?.driver === "mssql" ? "dbo" : undefined;

    /** 沒有 WHERE 的 UPDATE／DELETE：執行前列出並顯示預估影響列數，確認後才執行。 */
    const [confirmWrites, setConfirmWrites] = useState<{
      list: WriteWarning[];
      run: () => void;
    }>();
    /** 指定範本參數的值（Ctrl+Shift+M）。 */
    const [templateParams, setTemplateParams] = useState<TemplateParam[]>();
    /** 查詢選項對話框。 */
    const [showOptions, setShowOptions] = useState(false);
    /** 查詢設計工具（Ctrl+Shift+Q）。 */
    const [designing, setDesigning] = useState(false);
    /** 分割視窗（視窗 › 分割）。 */
    const [splitView, setSplitView] = useState(false);
    const guarded = async (text: string, baseLine: number) => {
      const run = () =>
        void model.execute(text, baseLine, undefined, t("toolbar.saveResults"));
      try {
        const list =
          (await QueryService.CheckWrites(model.id, text, baseLine)) ?? [];
        if (list.length) {
          setConfirmWrites({ list, run });
          return;
        }
      } catch {
        /* 檢查失敗不阻擋執行（執行本身會回報錯誤） */
      }
      run();
    };

    const execute = () => {
      const e = editor.current;
      if (!e) return;
      const { text, baseLine } = e.getExecutionText();
      if (!text.trim()) return;
      if (!model.getSnapshot().conn) {
        onNeedConnect?.(() => void guarded(text, baseLine));
        return;
      }
      void guarded(text, baseLine);
    };

    useEffect(() => {
      model.initBaseline(initialText ?? "");
      model.textSource = () => editor.current?.getText() ?? "";
      return () => {
        model.textSource = undefined;
      };
    }, [model]); // eslint-disable-line react-hooks/exhaustive-deps

    /** Ctrl+Shift+E：只執行游標所在的語句（由 Go 端依該連線的切句規則判斷）。 */
    const executeCurrent = async () => {
      const e = editor.current;
      if (!e || !getSetting("cursorStatement")) return;
      const text = e.getText();
      try {
        const [st, ok] = await QueryService.StatementAt(
          model.id,
          text,
          e.getCursor(),
        );
        if (!ok || !st.text.trim()) return;
        // 選取該語句（同選取後按 F5 的效果），結果的錯誤行號也對得回編輯器
        e.selectLines(
          st.startLine,
          st.startLine + st.text.split("\n").length - 1,
        );
        await guarded(st.text, st.startLine);
      } catch (err) {
        onError?.(err);
      }
    };

    /** 內建系統查詢（Alt+F1、Ctrl+1、Ctrl+2）：結果顯示在這個視窗，不改動編輯器內容。 */
    const runSystem = (text: string, args?: Record<string, string | null>) => {
      if (!model.getSnapshot().conn) {
        onNeedConnect?.(
          () =>
            void model.execute(text, 1, args, t("toolbar.saveResults"), true),
        );
        return;
      }
      void model.execute(text, 1, args, t("toolbar.saveResults"), true);
    };

    const save = (saveAs: boolean) =>
      void model
        .save(
          t("file.saveTitle"),
          t("tab.untitled", { n: model.number }),
          t("file.filterSQL"),
          saveAs,
        )
        .catch((e: unknown) => onError?.(e));

    useImperativeHandle(ref, () => ({
      execute,
      setText: (s: string) => editor.current?.setText(s),
    }));

    useCommands(
      {
        "query.execute": execute,
        "query.executeCurrent": () => {
          if (!model.getSnapshot().conn)
            onNeedConnect?.(() => void executeCurrent());
          else void executeCurrent();
        },
        "query.cancel": () => model.cancel(),
        "results.toggle": () => model.toggleResults(),
        "file.save": () => save(false),
        "editor.refreshIntellisense": () => void loadCatalog(true),
        "query.spHelp": () => {
          const obj = editor.current?.getSelectedObject() ?? "";
          const sys = systemQuery(model.dialect, "help", obj);
          if (sys) runSystem(sys.text, sys.args);
        },
        "query.spWho": () => {
          const sys = systemQuery(model.dialect, "who", "");
          if (sys) runSystem(sys.text, sys.args);
        },
        "query.spLock": () => {
          const sys = systemQuery(model.dialect, "lock", "");
          if (sys) runSystem(sys.text, sys.args);
        },
        "file.saveAs": () => save(true),
        "window.split": () => setSplitView((v) => !v),
        "query.designer": () => {
          if (!model.getSnapshot().conn)
            onNeedConnect?.(() => setDesigning(true));
          else setDesigning(true);
        },
        "query.options": () => {
          if (!model.getSnapshot().conn)
            onNeedConnect?.(() => setShowOptions(true));
          else setShowOptions(true);
        },
        "editor.templateParams": () =>
          setTemplateParams(
            parseTemplateParams(editor.current?.getText() ?? ""),
          ),
      },
      active,
    );

    const startDrag = (e: React.PointerEvent) => {
      const box = container.current?.getBoundingClientRect();
      if (!box) return;
      (e.target as HTMLElement).setPointerCapture(e.pointerId);
      const move = (ev: PointerEvent) =>
        setSplit(
          Math.min(0.9, Math.max(0.1, (ev.clientY - box.top) / box.height)),
        );
      const up = () => {
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
      };
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
    };

    const showResults = snap.showResults;
    return (
      <div
        ref={container}
        className={`flex h-full min-h-0 flex-col ${active ? "" : "hidden"}`}
      >
        <div
          className="min-h-0"
          style={{ flex: showResults ? `0 0 ${split * 100}%` : "1 1 auto" }}
        >
          <SqlEditor
            ref={editor}
            dialect={model.dialect}
            initialText={initialText}
            onChange={(s) => model.textChanged(s)}
            schema={namespace}
            defaultSchema={defaultSchema}
            split={splitView}
          />
        </div>
        {showResults ? (
          <>
            <div
              className="h-1 shrink-0 cursor-row-resize bg-border"
              onPointerDown={startDrag}
            />
            <div className="min-h-0 flex-1">
              <ResultsPane
                snap={snap}
                onTab={(t) => model.setTab(t)}
                onGotoLine={(l) => editor.current?.gotoLine(l)}
                windowId={model.id}
                onError={onError}
                onFilter={(c, s) =>
                  void model
                    .applyFilter(c, s)
                    .catch((e: unknown) => onError?.(e))
                }
                onOpenReferenced={onOpenReferenced}
              />
            </div>
          </>
        ) : null}
        {confirmWrites ? (
          <ConfirmDialog
            message={t("query.confirmNoWhere")}
            detail={confirmWrites.list
              .map((w) =>
                t(
                  w.rows >= 0
                    ? "query.noWhereLine"
                    : "query.noWhereLineUnknown",
                  {
                    line: w.line,
                    verb: w.verb,
                    table: w.table,
                    n: w.rows.toLocaleString(),
                  },
                ),
              )
              .join("\n")}
            onYes={() => {
              const run = confirmWrites.run;
              setConfirmWrites(undefined);
              run();
            }}
            onNo={() => setConfirmWrites(undefined)}
            defaultNo
          />
        ) : null}
        {designing && conn ? (
          <QueryDesigner
            windowId={model.id}
            catalog={catalog}
            onCancel={() => {
              setDesigning(false);
              editor.current?.focus();
            }}
            onOk={(sql) => {
              setDesigning(false);
              editor.current?.replaceSelection(sql);
            }}
          />
        ) : null}
        {showOptions && conn ? (
          <QueryOptionsDialog
            windowId={model.id}
            mssql={conn.driver === "mssql"}
            onClose={() => {
              setShowOptions(false);
              editor.current?.focus();
            }}
            onError={(e) => onError?.(e)}
          />
        ) : null}
        {templateParams ? (
          <TemplateParamsDialog
            params={templateParams}
            onCancel={() => {
              setTemplateParams(undefined);
              editor.current?.focus();
            }}
            onOk={(values) => {
              setTemplateParams(undefined);
              const e = editor.current;
              if (!e) return;
              // setText 以單一交易取代全文，Ctrl+Z 可復原
              e.setText(applyTemplateParams(e.getText(), values));
              e.focus();
            }}
          />
        ) : null}
      </div>
    );
  },
);
