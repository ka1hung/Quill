import type { ForeignKey } from "../../bindings/quill/internal/driver/models";
import type { CellValue } from "../grid/format";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Clipboard, Dialogs, Events } from "@wailsio/runtime";
import type {
  Parameter,
  ScriptKind,
} from "../../bindings/quill/internal/driver/models";
import { ScriptKind as SK } from "../../bindings/quill/internal/driver/models";
import type { ExplorerActions } from "../explorer/menu";
import type { TreeNode } from "../explorer/tree";
import { ExecProcDialog, type ExecArgs } from "../explorer/ExecProcDialog";
import { FindValueDialog } from "../explorer/FindValueDialog";
import { TaskDialog, type TaskKind } from "../explorer/TaskDialogs";
import { StructureView } from "../explorer/StructureView";
import {
  AccountDialog,
  type AccountDialogKind,
} from "../explorer/SecurityDialogs";
import { EditWindow } from "../edit/EditWindow";
import { PropertiesPanel } from "../properties/PropertiesPanel";
import { setProperties } from "../properties/store";
import { ObjectKind } from "../../bindings/quill/internal/driver/models";
import {
  AppService,
  ConnectionService,
  ExplorerService,
  HistoryService,
  QueryService,
  RegisteredService,
} from "../../bindings/quill/internal/service";
import {
  ObjectExplorer,
  type ObjectExplorerHandle,
} from "../explorer/ObjectExplorer";
import { I18nProvider, lookup, useI18n } from "../i18n";
import {
  installKeymap,
  runCommand,
  shortcutLabel,
  useCommands,
} from "../keymap/keymap";
import {
  QueryModel,
  installQueryEvents,
  registerModel,
  unregisterModel,
} from "../query/model";
import { QueryWindow } from "../query/QueryWindow";
import { Toolbar } from "./Toolbar";
import { StatusBar } from "./StatusBar";
import { ErrorDialog } from "./ErrorDialog";
import { syncHistorySettings } from "./settings";
import { tabCaption } from "./tabText";
import { getUiZoom, nextUiZoom, restoreUiZoom, setUiZoom } from "./uiZoom";
import { UiZoomIndicator } from "./UiZoomIndicator";
import { ConfirmDialog } from "./ConfirmDialog";
import { UndoToast } from "./UndoToast";
import { UpdateNotice } from "./UpdateNotice";
import { TemplateBrowser } from "../templates/TemplateBrowser";
import { DetailsView } from "../explorer/DetailsView";
import { PackPanel } from "../packs/PackPanel";
import { PackRunDialog } from "../packs/PackRunDialog";
import type {
  Pack,
  PackQuery,
} from "../../bindings/quill/internal/service/models";
import { RegisteredServers } from "../registered/RegisteredServers";
import { RegisterDialog } from "../registered/RegisterDialog";
import type { RegisteredServer } from "../../bindings/quill/internal/service/models";
import { deferDestructive, flushPending } from "./undo";
import { CommandPalette } from "./CommandPalette";
import { ShortcutsDialog } from "./ShortcutsDialog";
import { ContextMenu, SEPARATOR, type MenuItem } from "./ContextMenu";
import { HistoryDialog } from "./HistoryDialog";
import type { HistoryEntry } from "../../bindings/quill/internal/store/models";
import { ConnectDialog } from "./ConnectDialog";
import { toUserError, type UserError } from "./errors";

interface Tab {
  model: QueryModel;
  /** 編輯前 200 個資料列的分頁 */
  edit?: TreeNode;
  /** 表結構檢視（資料表右鍵 › 設計）的分頁 */
  structure?: TreeNode;
  initialText?: string;
}

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p;
}

type Answer = "yes" | "no" | "cancel";

function tabName(tab: Tab, untitled: string): string {
  if (tab.edit) return tab.edit.label;
  if (tab.structure) return tab.structure.label;
  const path = tab.model.getSnapshot().filePath;
  return path ? baseName(path) : untitled;
}

function TabTitle({ tab }: { tab: Tab }) {
  const { t } = useI18n();
  const snap = useSyncExternalStore(tab.model.subscribe, tab.model.getSnapshot);
  const name = tabName(tab, t("tab.untitled", { n: tab.model.number }));
  if (tab.structure)
    return (
      <span className="truncate">
        {name} - {t("structure.menu")}
      </span>
    );
  const c = tabCaption(name, snap.conn ?? undefined, snap.dirty, t("tab.notConnected"));
  return (
    <span className="truncate" title={c.full}>
      {c.short}
    </span>
  );
}

function Shell() {
  const { t, locale } = useI18n();
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [activeId, setActiveId] = useState<string>();
  const [error, setError] = useState<UserError>();
  // 「連接到伺服器」對話框：連線給哪個查詢視窗、連上後要做什麼
  const [showExplorer, setShowExplorer] = useState(true);
  const [showProps, setShowProps] = useState(false);
  const [showPalette, setShowPalette] = useState(false);
  const [showHistory, setShowHistory] = useState(false);
  const [showShortcuts, setShowShortcuts] = useState(false);
  // 頁籤右鍵選單（同 SSMS／Visual Studio 的文件索引標籤選單）
  const [tabMenu, setTabMenu] = useState<{
    items: MenuItem[];
    x: number;
    y: number;
  }>();
  const [explorerWidth, setExplorerWidth] = useState(280);
  const explorer = useRef<ObjectExplorerHandle>(null);
  const [findValue, setFindValue] = useState<TreeNode>();
  const [task, setTask] = useState<{
    node: TreeNode;
    kind: TaskKind;
    local: boolean;
  }>();
  // 安全性：登入／使用者／資料庫角色對話框與刪除確認
  const [account, setAccount] = useState<{
    node: TreeNode;
    kind: AccountDialogKind;
    name: string;
    readOnly: boolean;
    done?: () => void;
  }>();
  const [dropAccount, setDropAccount] = useState<{
    node: TreeNode;
    done?: () => void;
  }>();
  const [execProc, setExecProc] = useState<{
    node: TreeNode;
    params: Parameter[];
  }>();
  const [connectFor, setConnectFor] = useState<{
    model: QueryModel;
    then?: () => void;
    /** 預先選好的已儲存連線（已註冊的伺服器連不上時）。 */
    connId?: string;
  }>();
  // 已註冊的伺服器（Ctrl+Alt+G）：顯示在物件總管上方
  const [showRegistered, setShowRegistered] = useState(false);
  const [registeredHeight, setRegisteredHeight] = useState(220);
  const [registeredRev, setRegisteredRev] = useState(0);
  // 範本總管（Ctrl+Alt+T）：停靠在右側
  const [showTemplates, setShowTemplates] = useState(false);
  // 查詢按鈕（查詢包）：停靠在右側；按下查詢先填表
  const [showPacks, setShowPacks] = useState(false);
  const [packRun, setPackRun] = useState<{ pack: Pack; query: PackQuery }>();
  // 物件總管詳細資料（F7）：文件區的一個分頁，內容跟著物件總管的選取
  const [showDetails, setShowDetails] = useState(false);
  const [detailsSel, setDetailsSel] = useState<{
    node?: TreeNode;
    supportsAlter: boolean;
  }>({ supportsAlter: true });
  const [registerFrom, setRegisterFrom] = useState<{
    driver: string;
    server: string;
    user: string;
  }>();
  const active = tabs.find((x) => x.model.id === activeId);
  const activeSnap = useSyncExternalStore(
    useCallback(
      (fn: () => void) => active?.model.subscribe(fn) ?? (() => {}),
      [active],
    ),
    () => active?.model.getSnapshot(),
  );
  const tabsRef = useRef(tabs);
  const activeRef = useRef(active);
  const activeIdRef = useRef(activeId);
  useEffect(() => {
    activeIdRef.current = activeId;
    tabsRef.current = tabs;
    activeRef.current = active;
    tabs.forEach((tab, i) => (tab.model.order = i)); // 自動保存還原時的分頁順序
  });

  // 切換到的頁籤一定捲進可見範圍（頁籤很多時才找得到）
  const tabStrip = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!activeId) return;
    tabStrip.current
      ?.querySelector(`[data-tab-id="${CSS.escape(activeId)}"]`)
      ?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [activeId, tabs.length]);

  /**
   * 新分頁放在最左邊（同 SSMS 預設：選項 › 索引標籤和視窗「將新索引標籤插入現有索引標籤的右側」未勾選），
   * 一打開就看得到；啟動時還原上次的視窗則依原順序接在後面。
   */
  const addTab = useCallback((tab: Tab, at: "start" | "end" = "start") => {
    registerModel(tab.model);
    setTabs((prev) => (at === "start" ? [tab, ...prev] : [...prev, tab]));
    setActiveId(tab.model.id);
  }, []);

  /** 是／否／取消 詢問（Promise 版，供關閉分頁與結束程式依序詢問）。 */
  const [prompt, setPrompt] = useState<{
    message: string;
    detail?: string;
    resolve: (r: Answer) => void;
  }>();
  const ask = useCallback(
    (message: string, detail?: string) =>
      new Promise<Answer>((resolve) => setPrompt({ message, detail, resolve })),
    [],
  );

  /** 有未認可的交易時詢問是否認可（是＝認可、否＝回復，同 SSMS）。回傳 false 表示使用者取消。 */
  const settleTransactions = useCallback(
    async (tab: Tab): Promise<boolean> => {
      const snap = tab.model.getSnapshot();
      if (tab.edit || tab.structure || !snap.conn || !snap.tranCount)
        return true;
      setActiveId(tab.model.id);
      const r = await ask(
        t("tran.confirmClose", { n: snap.tranCount }),
        tabName(tab, t("tab.untitled", { n: tab.model.number })),
      );
      if (r === "cancel") return false;
      try {
        await QueryService.EndTransactions(tab.model.id, r === "yes");
        return true;
      } catch (e) {
        setError(toUserError(e));
        return false;
      }
    },
    [ask, t],
  );

  /**
   * 關閉分頁：畫面立即移除，連線與自動保存的內容 5 秒後才釋放；期間按「復原」放回原位
   * （連線、結果與編輯器內容都保留）。一次關閉多個（關閉所有文件）只出現一個提示，一次復原全部。
   */
  const closeNow = useCallback(
    (closing: Tab[]) => {
      if (closing.length === 0) return;
      const ids = new Set(closing.map((tab) => tab.model.id));
      const saved = closing.map((tab) => {
        tab.model.cancel();
        return {
          tab,
          text: tab.model.textSource?.(),
          index: tabsRef.current.findIndex((x) => x.model.id === tab.model.id),
        };
      });
      setTabs((prev) => {
        const next = prev.filter((x) => !ids.has(x.model.id));
        setActiveId((cur) =>
          cur && ids.has(cur) ? next[next.length - 1]?.model.id : cur,
        );
        return next;
      });
      const first = closing[0];
      deferDestructive(
        closing.length === 1
          ? t("undo.tabClosed", {
              name: tabName(first, t("tab.untitled", { n: first.model.number })),
            })
          : t("undo.tabsClosed", { n: closing.length }),
        () => {
          for (const { tab } of saved) {
            tab.model.discardDraft();
            tab.model.dispose();
            unregisterModel(tab.model);
          }
        },
        () => {
          setTabs((prev) => {
            const next = [...prev];
            // 依原本位置由前往後插回
            for (const { tab, text, index } of [...saved].sort((a, b) => a.index - b.index)) {
              const restored: Tab = { ...tab, initialText: text ?? tab.initialText };
              next.splice(Math.min(Math.max(index, 0), next.length), 0, restored);
            }
            return next;
          });
          setActiveId(first.model.id);
        },
      );
    },
    [t],
  );

  /** 儲存查詢視窗（未命名時開「另存新檔」）。回傳 false 表示使用者取消或失敗。 */
  const saveForClose = useCallback(
    async (tab: Tab): Promise<boolean> => {
      try {
        return await tab.model.save(
          t("file.saveTitle"),
          t("tab.untitled", { n: tab.model.number }),
          t("file.filterSQL"),
        );
      } catch (e) {
        setError(toUserError(e));
        return false;
      }
    },
    [t],
  );

  /**
   * 關閉分頁：先處理未認可的交易，再問「要儲存對下列項目的變更嗎？」（是／否／取消，同 SSMS）。
   * 回傳是否已關閉。
   */
  const closeTab = useCallback(
    async (id: string, force = false): Promise<boolean> => {
      const tab = tabsRef.current.find((x) => x.model.id === id);
      if (!tab) return true;
      if (!force) {
        if (!(await settleTransactions(tab))) return false;
        if (!tab.edit && tab.model.getSnapshot().dirty) {
          setActiveId(id);
          const r = await ask(
            t("file.saveChanges"),
            tabName(tab, t("tab.untitled", { n: tab.model.number })),
          );
          if (r === "cancel") return false;
          if (r === "yes" && !(await saveForClose(tab))) return false;
        }
      }
      closeNow([tab]);
      return true;
    },
    [ask, closeNow, saveForClose, settleTransactions, t],
  );

  // 關閉主視窗：逐一處理有未認可交易的查詢視窗，全部確認後才結束（內容已自動保存，下次開啟還原）
  useEffect(
    () =>
      Events.On("app:close-requested", () => {
        void (async () => {
          for (const tab of [...tabsRef.current]) {
            if (!(await settleTransactions(tab))) return;
          }
          // 等待復原中的操作（關閉的分頁、刪除的連線、清除歷史）立即完成，再結束
          await flushPending();
          void AppService.ConfirmQuit();
        })();
      }),
    [settleTransactions],
  );

  /** 已註冊的伺服器：雙擊以已記住的密碼開新查詢視窗；連不上時開「連接到伺服器」並選好該連線。 */
  const connectRegistered = useCallback(
    (s: RegisteredServer) => {
      const model = new QueryModel();
      addTab({ model });
      RegisteredService.Connect(model.id, s.id)
        .then((conn) => model.setConn(conn))
        .catch(() => setConnectFor({ model, connId: s.connId }));
    },
    [addTab],
  );

  /** 從查詢歷史開啟：新查詢視窗、連到當時的伺服器與資料庫；run 時連上後直接執行。 */
  const openHistory = useCallback(
    (h: HistoryEntry, run: boolean) => {
      const model = new QueryModel();
      addTab({ model, initialText: h.sql });
      const exec = () => void model.execute(h.sql, 1);
      ConnectionService.Reconnect(
        model.id,
        h.driver,
        h.server,
        h.user,
        h.database,
        false,
      )
        .then((conn) => {
          model.setConn(conn);
          if (run) exec();
        })
        // 連不上（沒記住密碼等）：開「連接到伺服器」，連上後照樣執行
        .catch(() => setConnectFor({ model, then: run ? exec : undefined }));
    },
    [addTab],
  );

  /** 新增查詢：與目前視窗連到同一個資料庫（同 SSMS）；目前沒有連線時開啟「連接到伺服器」。 */
  const newQuery = useCallback(
    async (text?: string) => {
      const src = activeRef.current?.model;
      // 焦點在物件總管時，新增查詢連到選取的伺服器與資料庫（同 SSMS）
      const inExplorer = document.activeElement?.closest(
        '[data-keymap-context="explorer"]',
      );
      const sel = inExplorer ? explorer.current?.selection() : undefined;
      const model = new QueryModel();
      addTab({ model, initialText: text });
      if (sel) {
        try {
          model.setConn(
            await ExplorerService.OpenQuery(
              sel.serverId,
              model.id,
              sel.database ?? "",
            ),
          );
        } catch (e) {
          setError(toUserError(e));
        }
      } else if (src?.getSnapshot().conn) await model.duplicateFrom(src);
      else setConnectFor({ model });
    },
    [addTab],
  );

  /** 連接到伺服器：目前查詢視窗已連線時開新查詢視窗，否則連到目前視窗。 */
  const connectDialog = useCallback(() => {
    const cur = activeRef.current?.model;
    if (cur && !cur.getSnapshot().conn) {
      setConnectFor({ model: cur });
      return;
    }
    const model = new QueryModel();
    addTab({ model });
    setConnectFor({ model });
  }, [addTab]);

  /** 開新查詢視窗連到物件總管的伺服器與資料庫，可帶入文字並立即執行。 */
  const openFromExplorer = useCallback(
    async (
      n: TreeNode,
      text = "",
      run?: { args?: ExecArgs; filter?: boolean },
    ) => {
      const model = new QueryModel();
      if (run?.filter) model.setFilterSource(n.ref, text);
      addTab({ model, initialText: text });
      try {
        model.setConn(
          await ExplorerService.OpenQuery(
            n.serverId,
            model.id,
            n.ref.database ?? "",
          ),
        );
        if (run) await model.execute(text, 1, run.args);
      } catch (e) {
        setError(toUserError(e));
      }
    },
    [addTab],
  );

  /**
   * 外鍵跳轉：以來源視窗的連線開新查詢視窗，列出被參照資料表中對應的資料列
   * （同「選取前 1000 個資料列」加上篩選列條件，值一律以參數傳入）。
   */
  const openReferenced = async (
    src: QueryModel,
    fk: ForeignKey,
    values: CellValue[],
  ) => {
    const model = new QueryModel();
    await model.duplicateFrom(src);
    if (!model.getSnapshot().conn) {
      addTab({ model });
      return;
    }
    try {
      let refCols = fk.refColumns ?? [];
      // SQLite 的外鍵可省略參照欄位，表示參照對方的主索引鍵
      if (refCols.some((c) => !c)) {
        const info = await QueryService.Describe(model.id, fk.refTable);
        refCols = refCols.map((c, i) => c || info?.primaryKey?.[i] || "");
      }
      const base = await QueryService.FilterQuery(model.id, {
        object: fk.refTable,
        conds: [],
        sort: [],
      });
      addTab({ model, initialText: base.sql });
      model.setFilterSource(fk.refTable, base.sql);
      await model.applyFilter(
        refCols.map((column, i) => {
          const v = values[i];
          return {
            column,
            op: "eq",
            value: typeof v === "boolean" ? (v ? "1" : "0") : String(v),
            value2: "",
          };
        }),
        [],
      );
    } catch (e) {
      setError(toUserError(e));
    }
  };

  const openEditTop = (n: TreeNode) => {
    const model = new QueryModel();
    addTab({ model, edit: n });
    void ExplorerService.OpenQuery(n.serverId, model.id, n.ref.database ?? "")
      .then((conn) => model.setConn(conn))
      .catch((e) => setError(toUserError(e)));
  };

  /** 屬性視窗（F4）：顯示物件屬性；資料表與檢視另讀結構。 */
  const showProperties = (n: TreeNode) => {
    setShowProps(true);
    const base = [
      { name: t("properties.name"), value: n.ref.name ?? n.label },
      {
        name: t("properties.type"),
        value: n.ref.kind
          ? (lookup(locale, `explorer.kind.${n.ref.kind}`) ?? n.ref.kind)
          : "",
      },
      ...(n.ref.schema
        ? [{ name: t("properties.schema"), value: n.ref.schema }]
        : []),
      ...(n.ref.database
        ? [{ name: t("properties.database"), value: n.ref.database }]
        : []),
      ...(n.server
        ? [
            { name: t("properties.server"), value: n.server.server },
            { name: t("properties.user"), value: n.server.user ?? "" },
          ]
        : []),
    ];
    setProperties({ title: n.label, items: base });
    if (
      n.ref.kind === ObjectKind.KindTable ||
      n.ref.kind === ObjectKind.KindView
    ) {
      void ExplorerService.Describe(n.serverId, n.ref).then((info) => {
        if (!info) return;
        setProperties({
          title: n.label,
          items: [
            ...base,
            {
              name: t("properties.columns"),
              value: String(info.columns?.length ?? 0),
            },
            {
              name: t("properties.primaryKey"),
              value: (info.primaryKey ?? []).join(", "),
            },
            {
              name: t("properties.indexes"),
              value: (info.indexes ?? []).map((i) => i.name).join(", "),
            },
            {
              name: t("properties.foreignKeys"),
              value: (info.foreignKeys ?? []).map((f) => f.name).join(", "),
            },
            {
              name: t("properties.triggers"),
              value: (info.triggers ?? []).join(", "),
            },
          ],
        });
      });
    }
  };

  /**
   * 查詢按鈕：開新查詢視窗（連到目前視窗的伺服器與資料庫），帶入查詢包的 SQL，以參數執行。
   * 目前沒有連線時先開「連接到伺服器」；連線種類與查詢包不同時不執行。
   */
  const runPack = (
    pack: Pack,
    q: PackQuery,
    args: Record<string, string | null>,
  ) => {
    const src = activeRef.current?.model;
    const model = new QueryModel();
    addTab({ model, initialText: q.sql });
    const go = () => {
      const conn = model.getSnapshot().conn;
      if (!conn) return;
      if (conn.driver !== pack.driver) {
        setError({
          code: "packDriver",
          message: t("packs.wrongDriver", {
            pack: pack.name,
            driver: pack.driver === "mssql" ? "SQL Server" : "SQLite",
          }),
        });
        return;
      }
      model.withColumnLabels(
        q.columns ? (q.columns as Record<string, string>) : undefined,
      );
      void model.execute(q.sql, 1, args);
    };
    if (src?.getSnapshot().conn) void model.duplicateFrom(src).then(go);
    else setConnectFor({ model, then: go });
  };

  const closeDetails = useCallback(() => {
    setShowDetails(false);
    setActiveId((cur) =>
      cur === DETAILS_ID
        ? tabsRef.current[tabsRef.current.length - 1]?.model.id
        : cur,
    );
  }, []);

  /**
   * 「關閉所有文件」／「全部關閉但保留此項」（同 SSMS）：未認可的交易逐一確認後，
   * 所有未儲存的視窗列在同一個「要儲存對下列項目的變更嗎？」（是＝全部儲存、否＝全部不存、取消＝都不關），
   * 不必一個一個按。
   */
  const closeMany = useCallback(
    async (keep?: string) => {
      if (keep !== DETAILS_ID) closeDetails();
      const targets = tabsRef.current.filter((tab) => tab.model.id !== keep);
      for (const tab of targets) {
        if (!(await settleTransactions(tab))) return;
      }
      const dirty = targets.filter(
        (tab) => !tab.edit && tab.model.getSnapshot().dirty,
      );
      if (dirty.length) {
        const r = await ask(
          t("file.saveChanges"),
          dirty
            .map((tab) => tabName(tab, t("tab.untitled", { n: tab.model.number })))
            .join("\n"),
        );
        if (r === "cancel") return;
        if (r === "yes") {
          for (const tab of dirty) {
            setActiveId(tab.model.id);
            if (!(await saveForClose(tab))) return;
          }
        }
      }
      closeNow(targets);
      if (keep) setActiveId(keep);
    },
    [ask, closeDetails, closeNow, saveForClose, settleTransactions, t],
  );

  /** 頁籤列右端 ▾ 的清單：所有開啟的視窗（完整名稱），目前的打勾。 */
  const tabListItems = (): MenuItem[] => {
    const items: MenuItem[] = [];
    if (showDetails)
      items.push({
        label: `${activeId === DETAILS_ID ? "✓ " : "　 "}${t("term.objectExplorerDetails")}`,
        onClick: () => setActiveId(DETAILS_ID),
      });
    for (const tab of tabs) {
      const name = tabName(tab, t("tab.untitled", { n: tab.model.number }));
      const snap = tab.model.getSnapshot();
      const label = tab.structure
        ? `${name} - ${t("structure.menu")}`
        : tabCaption(name, snap.conn ?? undefined, snap.dirty, t("tab.notConnected")).full;
      items.push({
        label: `${tab.model.id === activeId ? "✓ " : "　 "}${label}`,
        onClick: () => setActiveId(tab.model.id),
      });
    }
    return items;
  };

  const explorerActions: ExplorerActions = {
    newQuery: (n) => void openFromExplorer(n),
    script: (n, kind: ScriptKind, target) => {
      void ExplorerService.Script(n.serverId, n.ref, kind)
        .then(async (text) => {
          if (target === "clipboard") return Clipboard.SetText(text);
          if (target === "window") return openFromExplorer(n, text);
          // 檔案...：同 SSMS，存成 .sql（UTF-8 含 BOM）
          const path = await Dialogs.SaveFile({
            Title: t("file.saveTitle"),
            Filename: `${n.ref.name || n.ref.database || "Script"}.sql`,
            Filters: [
              { DisplayName: t("file.filterSQL"), Pattern: "*.sql" },
              { DisplayName: "*.*", Pattern: "*.*" },
            ],
          });
          if (path) await AppService.WriteTextFile(path, text);
        })
        .catch((e) => setError(toUserError(e)));
    },
    selectTop: (n) => {
      void ExplorerService.Script(n.serverId, n.ref, SK.ScriptSelectTop)
        .then((text) => openFromExplorer(n, text, { filter: true }))
        .catch((e) => setError(toUserError(e)));
    },
    editTop: (n) => openEditTop(n),
    execProc: (n) => {
      void ExplorerService.Parameters(n.serverId, n.ref)
        .then((params) => setExecProc({ node: n, params: params ?? [] }))
        .catch((e) => setError(toUserError(e)));
    },
    properties: (n) => showProperties(n),
    findValue: (n) => setFindValue(n),
    design: (n) => {
      // 同 SSMS 設計工具：分頁有自己的連線，工具列與狀態列顯示所在的伺服器與資料庫
      const model = new QueryModel();
      addTab({ model, structure: n });
      void ExplorerService.OpenQuery(n.serverId, model.id, n.ref.database ?? "")
        .then((conn) => model.setConn(conn))
        .catch((e) => setError(toUserError(e)));
    },
    task: (n, kind) => {
      void ExplorerService.Servers()
        .then((list) =>
          setTask({
            node: n,
            kind,
            local:
              (list ?? []).find((x) => x.id === n.serverId)?.driver ===
              "sqlite",
          }),
        )
        .catch((e) => setError(toUserError(e)));
    },
    account: (n, mode, done) => {
      if (mode === "delete") {
        setDropAccount({ node: n, done });
        return;
      }
      const kind: AccountDialogKind =
        mode === "newLogin"
          ? "login"
          : mode === "newUser"
            ? "user"
            : mode === "newRole"
              ? "role"
              : n.ref.kind === ObjectKind.KindLogin
                ? "login"
                : n.ref.kind === ObjectKind.KindUser
                  ? "user"
                  : "role";
      void ExplorerService.Servers()
        .then((list) =>
          setAccount({
            node: n,
            kind,
            name: mode === "edit" ? (n.ref.name ?? "") : "",
            readOnly: !!(list ?? []).find((x) => x.id === n.serverId)?.readOnly,
            done,
          }),
        )
        .catch((e) => setError(toUserError(e)));
    },
    disconnect: (n) => void ExplorerService.Disconnect(n.serverId),
    register: (n) =>
      setRegisterFrom({
        driver: n.server?.driver ?? "",
        server: n.server?.server ?? "",
        user: n.server?.user ?? "",
      }),
  };

  /** 開啟檔案：SQLite 檔開新查詢視窗並連線；.sql 載入新查詢視窗。 */
  const openPaths = useCallback(
    async (paths: string[]) => {
      for (const path of paths) {
        try {
          const kind = await AppService.FileKind(path);
          if (kind === "sqlite") {
            const cur = activeRef.current;
            const reuse =
              cur && !cur.model.getSnapshot().conn ? cur.model : undefined;
            const model = reuse ?? new QueryModel();
            if (!reuse) addTab({ model });
            await model.openFile(path);
          } else {
            const text = await AppService.ReadTextFile(path);
            const src = activeRef.current?.model;
            const model = new QueryModel();
            model.loadedFile(path, text);
            addTab({ model, initialText: text });
            if (src?.getSnapshot().conn) await model.duplicateFrom(src);
          }
        } catch (e) {
          setError(toUserError(e));
        }
      }
    },
    [addTab],
  );

  const openDialog = useCallback(async () => {
    try {
      const picked = await Dialogs.OpenFile({
        Title: t("toolbar.openFile"),
        CanChooseFiles: true,
        AllowsMultipleSelection: true,
        Filters: [
          {
            DisplayName: t("file.filterSQLite"),
            Pattern: "*.db;*.sqlite;*.sqlite3;*.db3",
          },
          { DisplayName: t("file.filterSQL"), Pattern: "*.sql" },
          { DisplayName: t("file.filterAll"), Pattern: "*.*" },
        ],
      });
      const paths = (Array.isArray(picked) ? picked : [picked]).filter(Boolean);
      if (paths.length) await openPaths(paths);
    } catch (e) {
      setError(toUserError(e));
    }
  }, [openPaths, t]);

  useCommands({
    "query.new": () => void newQuery(),
    "palette.open": () => setShowPalette(true),
    "view.history": () => setShowHistory(true),
    "view.zoomIn": () => setUiZoom(nextUiZoom(getUiZoom(), 1)),
    "view.zoomOut": () => setUiZoom(nextUiZoom(getUiZoom(), -1)),
    "view.zoomReset": () => setUiZoom(100),
    "view.registeredServers": () => setShowRegistered((v) => !v),
    "view.templateExplorer": () => setShowTemplates((v) => !v),
    "view.queryButtons": () => setShowPacks((v) => !v),
    "view.details": () => {
      setShowDetails(true);
      setActiveId(DETAILS_ID);
    },
    "tab.close": () => {
      if (activeIdRef.current === DETAILS_ID) {
        closeDetails();
        return;
      }
      const id = activeRef.current?.model.id;
      if (id) void closeTab(id);
    },
    "tab.closeOthers": () => {
      const id = activeIdRef.current;
      if (id) void closeMany(id);
    },
    "tab.closeAll": () => void closeMany(),
    "help.shortcuts": () => setShowShortcuts(true),
    "file.open": () => void openDialog(),
    "server.connect": connectDialog,
    "view.properties": () => {
      const sel = document.activeElement?.closest(
        '[data-keymap-context="explorer"]',
      )
        ? explorer.current?.selection()
        : undefined;
      if (sel) showProperties(sel.node);
      else setShowProps(true);
    },
    "view.objectExplorer": () => {
      setShowExplorer(true);
      requestAnimationFrame(() => explorer.current?.focus());
    },
  });

  // 啟動：安裝快捷鍵與事件、處理啟動前收到的檔案（檔案關聯、拖曳）
  useEffect(() => {
    const uninstall = installKeymap();
    installQueryEvents();
    syncHistorySettings();
    restoreUiZoom();
    // Ctrl／Cmd + 滾輪：在查詢編輯器內只縮放編輯器字型（編輯器已處理並 preventDefault）；
    // 其他地方（物件總管、結果方格…）縮放整個介面，不交給 WebView 自己的整頁縮放。
    // 觸控板捏合會連續送出大量事件，限制每 150ms 最多一級。
    let lastWheelZoom = 0;
    const noPageZoom = (e: WheelEvent) => {
      if (!(e.ctrlKey || e.metaKey)) return;
      const handled = e.defaultPrevented;
      e.preventDefault();
      if (handled || e.deltaY === 0 || e.timeStamp - lastWheelZoom < 150) return;
      lastWheelZoom = e.timeStamp;
      setUiZoom(nextUiZoom(getUiZoom(), e.deltaY < 0 ? 1 : -1));
    };
    window.addEventListener("wheel", noPageZoom, { passive: false });
    const off = Events.On(
      "app:open-files",
      (e) => void openPaths(e.data.paths ?? []),
    );
    void (async () => {
      // 還原上次未關閉的查詢視窗（自動保存），再處理啟動前收到的檔案
      const drafts = (await HistoryService.Drafts().catch(() => null)) ?? [];
      for (const d of drafts) {
        const model = new QueryModel();
        model.draftKey = d.key;
        if (d.filePath) {
          // 已存檔：未修改的以內容為基準；有修改的以磁碟上的檔案為基準（標題顯示 *）
          const onDisk = d.dirty
            ? await AppService.ReadTextFile(d.filePath).catch(() => "")
            : d.text;
          model.loadedFile(d.filePath, onDisk);
        } else model.baseline("");
        addTab({ model, initialText: d.text }, "end");
        model.textChanged(d.text);
        if (d.driver)
          void ConnectionService.Reconnect(
            model.id,
            d.driver,
            d.server,
            d.user,
            d.database,
            d.readOnly,
          )
            .then((conn) => model.setConn(conn))
            .catch(() => undefined); // 連不上（沒記住密碼等）就保持未連線，使用者按執行時再連
      }
      const paths = await AppService.TakePendingFiles();
      if (paths?.length) void openPaths(paths);
      else if (tabsRef.current.length === 0) {
        // 啟動時沒有要開的檔案：同 SSMS 先顯示「連接到伺服器」
        const model = new QueryModel();
        addTab({ model });
        setConnectFor({ model });
      }
    })();
    return () => {
      uninstall();
      window.removeEventListener("wheel", noPageZoom);
      off();
    };
  }, [openPaths, addTab]);

  /** 頁籤右鍵選單：儲存、關閉、全部關閉但保留此項、關閉所有文件、複製完整路徑、開啟包含資料夾。 */
  const tabMenuItems = (id: string): MenuItem[] => {
    const tab = tabs.find((x) => x.model.id === id);
    const isQuery = !!tab && !tab.edit && !tab.structure;
    const path = isQuery ? tab.model.getSnapshot().filePath : "";
    const others = tabs.length + (showDetails ? 1 : 0) > 1;
    const close = () =>
      id === DETAILS_ID ? closeDetails() : void closeTab(id);
    const items: MenuItem[] = [];
    if (isQuery)
      items.push(
        {
          label: t("tab.save", {
            name: tabName(tab, t("tab.untitled", { n: tab.model.number })),
          }),
          shortcut: shortcutLabel("file.save"),
          onClick: () => {
            setActiveId(id);
            // 等該分頁成為作用中、註冊好它的「儲存」指令後再執行
            setTimeout(() => runCommand("file.save"), 30);
          },
        },
        SEPARATOR,
      );
    items.push(
      {
        label: t("tab.close"),
        shortcut: shortcutLabel("tab.close"),
        onClick: close,
      },
      {
        label: t("cmd.tab.closeOthers"),
        disabled: !others,
        onClick: () => void closeMany(id),
      },
      { label: t("cmd.tab.closeAll"), onClick: () => void closeMany() },
    );
    if (path)
      items.push(
        SEPARATOR,
        {
          label: t("tab.copyPath"),
          onClick: () => void Clipboard.SetText(path),
        },
        {
          label: t("tab.reveal"),
          onClick: () =>
            void AppService.RevealFile(path).catch((e) =>
              setError(toUserError(e)),
            ),
        },
      );
    return items;
  };

  const shownError = error ?? activeSnap?.error;
  const closeError = () => {
    setError(undefined);
    active?.model.clearError();
  };

  return (
    <div
      className="flex h-full flex-col bg-surface text-fg"
      data-file-drop-target
    >
      <Toolbar model={active?.model} snap={activeSnap} onError={setError} />
      <div className="flex min-h-0 flex-1">
        {showExplorer || showRegistered ? (
          <>
            <div
              className="flex shrink-0 flex-col"
              style={{ width: explorerWidth }}
            >
              {showRegistered ? (
                <div
                  className={showExplorer ? "shrink-0" : "min-h-0 flex-1"}
                  style={
                    showExplorer ? { height: registeredHeight } : undefined
                  }
                >
                  <RegisteredServers
                    key={registeredRev}
                    onConnect={connectRegistered}
                    onClose={() => setShowRegistered(false)}
                    onError={setError}
                  />
                </div>
              ) : null}
              {showRegistered && showExplorer ? (
                <div
                  className="h-1 shrink-0 cursor-row-resize bg-border hover:bg-accent"
                  onPointerDown={(e) => {
                    (e.target as HTMLElement).setPointerCapture(e.pointerId);
                    const startY = e.clientY;
                    const startH = registeredHeight;
                    const move = (ev: PointerEvent) =>
                      setRegisteredHeight(
                        Math.min(
                          window.innerHeight - 200,
                          Math.max(80, startH + ev.clientY - startY),
                        ),
                      );
                    const up = () => {
                      window.removeEventListener("pointermove", move);
                      window.removeEventListener("pointerup", up);
                    };
                    window.addEventListener("pointermove", move);
                    window.addEventListener("pointerup", up);
                  }}
                />
              ) : null}
              {showExplorer ? (
                <div className="min-h-0 flex-1">
                  <ObjectExplorer
                    ref={explorer}
                    onError={setError}
                    actions={explorerActions}
                    onSelect={(node, supportsAlter) =>
                      setDetailsSel({ node, supportsAlter })
                    }
                  />
                </div>
              ) : null}
            </div>
            <div
              className="w-1 shrink-0 cursor-col-resize bg-border hover:bg-accent"
              onPointerDown={(e) => {
                (e.target as HTMLElement).setPointerCapture(e.pointerId);
                const startX = e.clientX;
                const startW = explorerWidth;
                const move = (ev: PointerEvent) =>
                  setExplorerWidth(
                    Math.min(800, Math.max(160, startW + ev.clientX - startX)),
                  );
                const up = () => {
                  window.removeEventListener("pointermove", move);
                  window.removeEventListener("pointerup", up);
                };
                window.addEventListener("pointermove", move);
                window.addEventListener("pointerup", up);
              }}
            />
          </>
        ) : null}
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex min-h-7 shrink-0 items-stretch border-b border-border bg-chrome text-[12px]">
          <div
            ref={tabStrip}
            className="flex min-w-0 flex-1 items-end overflow-x-auto [scrollbar-width:none]"
            onWheel={(e) => {
              // 滑鼠滾輪在頁籤列上左右捲動
              if (e.deltaY && !e.ctrlKey && !e.metaKey) e.currentTarget.scrollLeft += e.deltaY;
            }}
          >
            {showDetails ? (
              <div
                data-tab-id={DETAILS_ID}
                className={`group flex max-w-60 shrink-0 items-center gap-1 border-r border-border px-2 py-1 ${activeId === DETAILS_ID ? "bg-surface" : "text-fg-muted hover:bg-surface-alt"}`}
                onMouseDown={(e) => {
                  if (e.button === 1) closeDetails();
                  else setActiveId(DETAILS_ID);
                }}
                onContextMenu={(e) => {
                  e.preventDefault();
                  setTabMenu({
                    items: tabMenuItems(DETAILS_ID),
                    x: e.clientX,
                    y: e.clientY,
                  });
                }}
              >
                <span className="truncate">
                  {t("term.objectExplorerDetails")}
                </span>
                <button
                  className="opacity-50 hover:opacity-100"
                  title={t("tab.close")}
                  onClick={(e) => (e.stopPropagation(), closeDetails())}
                >
                  ×
                </button>
              </div>
            ) : null}
            {tabs.map((tab) => (
              <div
                key={tab.model.id}
                data-tab-id={tab.model.id}
                className={`group flex max-w-60 shrink-0 items-center gap-1 border-r border-border px-2 py-1 ${tab.model.id === activeId ? "bg-surface" : "text-fg-muted hover:bg-surface-alt"}`}
                onMouseDown={(e) => {
                  if (e.button === 1) void closeTab(tab.model.id);
                  else setActiveId(tab.model.id);
                }}
                onContextMenu={(e) => {
                  e.preventDefault();
                  setTabMenu({
                    items: tabMenuItems(tab.model.id),
                    x: e.clientX,
                    y: e.clientY,
                  });
                }}
              >
                <TabTitle tab={tab} />
                <button
                  className="opacity-50 hover:opacity-100"
                  title={t("tab.close")}
                  onClick={(e) => (
                    e.stopPropagation(),
                    void closeTab(tab.model.id)
                  )}
                >
                  ×
                </button>
              </div>
            ))}
          </div>
            {tabs.length + (showDetails ? 1 : 0) > 0 ? (
              <button
                className="shrink-0 border-l border-border px-2 text-fg-muted hover:bg-surface-alt"
                title={t("tab.list")}
                aria-label={t("tab.list")}
                onClick={(e) => {
                  // 同 SSMS 頁籤列右端的 ▾：列出所有開啟的視窗，點一下切換過去
                  const r = e.currentTarget.getBoundingClientRect();
                  setTabMenu({ items: tabListItems(), x: r.left, y: r.bottom });
                }}
              >
                ▾
              </button>
            ) : null}
          </div>
          <div className="relative min-h-0 flex-1">
            {showDetails ? (
              <div
                className={`h-full ${activeId === DETAILS_ID ? "" : "hidden"}`}
              >
                <DetailsView
                  node={detailsSel.node}
                  supportsAlter={detailsSel.supportsAlter}
                  actions={explorerActions}
                  onError={setError}
                />
              </div>
            ) : null}
            {tabs.map((tab) =>
              tab.structure ? (
                <StructureView
                  key={tab.model.id}
                  node={tab.structure}
                  active={tab.model.id === activeId}
                  onScript={(text) =>
                    void openFromExplorer(tab.structure!, text)
                  }
                  onError={setError}
                />
              ) : tab.edit ? (
                <EditWindow
                  key={tab.model.id}
                  model={tab.model}
                  node={tab.edit}
                  active={tab.model.id === activeId}
                  onError={setError}
                />
              ) : (
                <QueryWindow
                  key={tab.model.id}
                  model={tab.model}
                  active={tab.model.id === activeId}
                  initialText={tab.initialText}
                  onNeedConnect={(then) =>
                    setConnectFor({ model: tab.model, then })
                  }
                  onError={(e) => setError(toUserError(e))}
                  onOpenReferenced={(fk, values) =>
                    void openReferenced(tab.model, fk, values)
                  }
                />
              ),
            )}
            {tabs.length === 0 && !showDetails ? (
              <div className="p-6 text-fg-muted">{t("empty.title")}</div>
            ) : null}
          </div>
        </div>
        {showPacks ? (
          <div className="w-64 shrink-0 border-l border-border">
            <PackPanel
              onRun={(pack, query) =>
                query.params?.length
                  ? setPackRun({ pack, query })
                  : runPack(pack, query, {})
              }
              onClose={() => setShowPacks(false)}
              onError={setError}
            />
          </div>
        ) : null}
        {showTemplates ? (
          <div className="w-64 shrink-0 border-l border-border">
            <TemplateBrowser
              dialect={
                activeSnap?.conn && active ? active.model.dialect : "mssql"
              }
              onOpen={(text) => void newQuery(text)}
              onClose={() => setShowTemplates(false)}
            />
          </div>
        ) : null}
        {showProps ? (
          <div className="w-72 shrink-0 border-l border-border">
            <PropertiesPanel onClose={() => setShowProps(false)} />
          </div>
        ) : null}
      </div>
      {packRun ? (
        <PackRunDialog
          query={packRun.query}
          onCancel={() => setPackRun(undefined)}
          onRun={(args) => {
            const { pack, query } = packRun;
            setPackRun(undefined);
            runPack(pack, query, args);
          }}
        />
      ) : null}
      <UndoToast />
      <UpdateNotice />
      <StatusBar snap={activeSnap} />
      <UiZoomIndicator />
      {task ? (
        <TaskDialog
          kind={task.kind}
          serverId={task.node.serverId}
          database={task.node.ref.database ?? task.node.ref.name ?? ""}
          local={task.local}
          onError={setError}
          onClose={() => setTask(undefined)}
          onScript={(text) => void openFromExplorer(task.node, text)}
        />
      ) : null}
      {account ? (
        <AccountDialog
          kind={account.kind}
          serverId={account.node.serverId}
          database={account.node.ref.database}
          name={account.name}
          readOnly={account.readOnly}
          onScript={(text) => void openFromExplorer(account.node, text)}
          onDone={() => account.done?.()}
          onClose={() => setAccount(undefined)}
        />
      ) : null}
      {dropAccount ? (
        <ConfirmDialog
          defaultNo
          message={
            dropAccount.node.ref.kind === ObjectKind.KindLogin
              ? t("sec.confirmDropLogin", {
                  name: dropAccount.node.ref.name ?? "",
                })
              : t(
                  dropAccount.node.ref.kind === ObjectKind.KindUser
                    ? "sec.confirmDropUser"
                    : "sec.confirmDropRole",
                  {
                    name: dropAccount.node.ref.name ?? "",
                    db: dropAccount.node.ref.database ?? "",
                  },
                )
          }
          detail={
            dropAccount.node.ref.kind === ObjectKind.KindLogin
              ? t("sec.dropLoginNote")
              : undefined
          }
          onNo={() => setDropAccount(undefined)}
          onYes={() => {
            const { node: n, done } = dropAccount;
            setDropAccount(undefined);
            const r = n.ref;
            const call =
              r.kind === ObjectKind.KindLogin
                ? ExplorerService.DropLogin(n.serverId, r.name ?? "")
                : r.kind === ObjectKind.KindUser
                  ? ExplorerService.DropUser(
                      n.serverId,
                      r.database ?? "",
                      r.name ?? "",
                    )
                  : ExplorerService.DropRole(
                      n.serverId,
                      r.database ?? "",
                      r.name ?? "",
                    );
            void call
              .then(() => done?.())
              .catch((e) => setError(toUserError(e)));
          }}
        />
      ) : null}
      {findValue ? (
        <FindValueDialog
          serverId={findValue.serverId}
          database={findValue.ref.database ?? findValue.ref.name ?? ""}
          onError={setError}
          onClose={() => setFindValue(undefined)}
          onOpen={(hit, value, contains) => {
            const node = findValue;
            void ExplorerService.SearchScript(
              node.serverId,
              hit.table,
              hit.column,
              value,
              contains,
            )
              .then((text) => openFromExplorer(node, text, {}))
              .catch((e) => setError(toUserError(e)));
          }}
        />
      ) : null}
      {execProc ? (
        <ExecProcDialog
          name={execProc.node.label}
          params={execProc.params}
          onCancel={() => setExecProc(undefined)}
          onOk={(args) => {
            const node = execProc.node;
            setExecProc(undefined);
            void ExplorerService.Script(
              node.serverId,
              node.ref,
              SK.ScriptExecute,
            )
              .then((text) => openFromExplorer(node, text, { args }))
              .catch((e) => setError(toUserError(e)));
          }}
        />
      ) : null}
      {connectFor ? (
        <ConnectDialog
          windowId={connectFor.model.id}
          initialConnId={connectFor.connId}
          onConnected={(conn) => {
            connectFor.model.setConn(conn);
            setConnectFor(undefined);
            connectFor.then?.();
          }}
          onCancel={() => setConnectFor(undefined)}
        />
      ) : null}
      {registerFrom ? (
        <RegisterDialog
          group=""
          match={registerFrom}
          onDone={() => {
            setRegisterFrom(undefined);
            setShowRegistered(true);
            setRegisteredRev((n) => n + 1);
          }}
          onCancel={() => setRegisterFrom(undefined)}
        />
      ) : null}
      {showPalette ? (
        <CommandPalette onClose={() => setShowPalette(false)} />
      ) : null}
      {tabMenu ? (
        <ContextMenu
          items={tabMenu.items}
          x={tabMenu.x}
          y={tabMenu.y}
          onClose={() => setTabMenu(undefined)}
        />
      ) : null}
      {showShortcuts ? (
        <ShortcutsDialog onClose={() => setShowShortcuts(false)} />
      ) : null}
      {showHistory ? (
        <HistoryDialog
          onClose={() => setShowHistory(false)}
          onOpen={openHistory}
          onError={setError}
        />
      ) : null}
      {prompt ? (
        <ConfirmDialog
          message={prompt.message}
          detail={prompt.detail}
          onYes={() => (setPrompt(undefined), prompt.resolve("yes"))}
          onNo={() => (setPrompt(undefined), prompt.resolve("no"))}
          onCancel={() => (setPrompt(undefined), prompt.resolve("cancel"))}
        />
      ) : null}
      {shownError ? (
        <ErrorDialog error={shownError} onClose={closeError} />
      ) : null}
    </div>
  );
}

/** 物件總管詳細資料分頁的 id（不是查詢視窗）。 */
const DETAILS_ID = "details";

export default function App() {
  return (
    <I18nProvider>
      <Shell />
    </I18nProvider>
  );
}
