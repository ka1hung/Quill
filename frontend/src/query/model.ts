import { Dialogs, Events } from "@wailsio/runtime";
import { AppService, HistoryService, QueryService } from "../../bindings/quill/internal/service";
import type { ClientStats, ConnInfo, DoneEvent, MessageEvent, ResultSetEvent, RowsEvent, TextEvent, TextLine } from "../../bindings/quill/internal/service";
import type { Column, ForeignKey, Message, ObjectRef } from "../../bindings/quill/internal/driver/models";
import type { FilterCond, FilterSort } from "../../bindings/quill/internal/service/models";
import { toUserError, type UserError } from "../app/errors";
import { RowCache, type Row } from "./rowCache";

export type RunStatus = "idle" | "running" | "succeeded" | "failed" | "canceled";
export type ResultsTab = "results" | "messages" | "clientStats";

/** 用戶端統計資料的一次試驗（最多保留 10 次，同 SSMS）。 */
export interface StatsTrial {
  at: number;
  stats: ClientStats;
}

export const MAX_TRIALS = 10;
/** 結果輸出方式：方格（Ctrl+D）、文字（Ctrl+T）、檔案（Ctrl+Shift+F）。 */
export type ResultOutput = "grid" | "text" | "file";

export interface ResultSetMeta {
  index: number;
  columns: Column[];
  available: number;
  total: number;
  done: boolean;
  cache: RowCache;
}

export interface QuerySnapshot {
  conn?: ConnInfo;
  status: RunStatus;
  runId?: string;
  resultSets: ResultSetMeta[];
  messages: Message[];
  elapsedNs: number;
  rowCount: number;
  startedAt?: number;
  showResults: boolean;
  tab: ResultsTab;
  error?: UserError;
  /** 下次執行的輸出方式（工具列切換，每個查詢視窗各自記住）。 */
  output: ResultOutput;
  /** 目前這次執行的輸出方式。 */
  runOutput: ResultOutput;
  /** 結果到文字：可取得的行數與分頁快取（文字留在 Go 端，捲動到哪裡才取哪裡）。 */
  textLines: number;
  textCache?: RowCache<TextLine>;
  /** 已存檔的路徑；未存過檔為 undefined（分頁標題顯示 SQLQueryN.sql）。 */
  filePath?: string;
  /** 內容與上次存檔（或開啟）時不同：分頁標題加 `*`。 */
  dirty: boolean;
  /** 連線上未認可的交易數（上次執行後）。 */
  tranCount: number;
  /** 「選取前 1000 個資料列」開啟的視窗：結果上方顯示篩選列（編輯器內容改過就不再顯示）。 */
  filterable: boolean;
  /** 篩選列目前套用的條件與排序，以及產生的 SQL（可展開檢視）。 */
  filter: { conds: FilterCond[]; sort: FilterSort[]; sql?: string };
  /** 包括用戶端統計資料（Shift+Alt+S，每個查詢視窗各自切換）。 */
  clientStats: boolean;
  /** 開啟後每次執行的統計資料，新的在前。 */
  trials: StatsTrial[];
  /** 結果欄位的顯示名稱（查詢包的 columns）；下次執行就清除。 */
  columnLabels?: Record<string, string>;
  /** 篩選列來源資料表的外鍵（結果方格的外鍵值可開啟被參照的資料列）。 */
  foreignKeys?: ForeignKey[];
  /** 篩選列來源資料表的欄位說明（欄名小寫 → MS_Description），欄標題的提示顯示。 */
  columnDescriptions?: Record<string, string>;
}

/** 訊息分頁最多保留的訊息數（避免大量 PRINT 撐爆記憶體）。 */
const MAX_MESSAGES = 10_000;

let windowSeq = 0;

/** 一個查詢視窗的狀態。以 subscribe／getSnapshot 供 useSyncExternalStore 使用。 */
export class QueryModel {
  readonly id: string;
  readonly number: number;
  private snap: QuerySnapshot = {
    status: "idle",
    resultSets: [],
    messages: [],
    elapsedNs: 0,
    rowCount: 0,
    showResults: false,
    tab: "results",
    output: "grid",
    runOutput: "grid",
    textLines: 0,
    dirty: false,
    tranCount: 0,
    filterable: false,
    filter: { conds: [], sort: [] },
    clientStats: false,
    trials: [],
  };
  /** 篩選列的來源物件與原始語句。 */
  private source?: { ref: ObjectRef; text: string };
  private savedText = "";
  private baselineSet = false;
  /** 查詢視窗註冊的取得編輯器內容函式（存檔、自動保存用）。 */
  textSource?: () => string;
  /** 自動保存的鍵：還原的分頁沿用上次的鍵，之後的保存覆蓋同一筆。 */
  draftKey: string;
  /** 分頁順序（自動保存還原時依此排列）。 */
  order = 0;
  private draftTimer?: ReturnType<typeof setTimeout>;
  private listeners = new Set<() => void>();
  private awaitingRun = false;

  constructor() {
    this.number = ++windowSeq;
    this.id = `w${this.number}-${Date.now().toString(36)}`;
    this.draftKey = this.id;
  }

  /**
   * 自動保存（內容或連線變更後 1 秒）：程式關閉或當掉後重新開啟時還原所有查詢視窗。
   * 空白且沒有檔案的視窗不保存。密碼不在其中（重新連線時用已記住的密碼）。
   */
  scheduleDraft(): void {
    if (!this.textSource) return;
    clearTimeout(this.draftTimer);
    this.draftTimer = setTimeout(() => void this.persistDraft(), 1000);
  }

  private async persistDraft(): Promise<void> {
    const text = this.textSource?.();
    if (text === undefined) return;
    const { filePath, dirty, conn } = this.snap;
    try {
      if (!text && !filePath) await HistoryService.DeleteDraft(this.draftKey);
      else
        await HistoryService.SaveDraft({
          key: this.draftKey,
          order: this.order,
          filePath: filePath ?? "",
          text,
          dirty,
          driver: conn?.driver ?? "",
          server: conn?.server ?? "",
          user: conn?.user ?? "",
          database: conn?.database ?? "",
          readOnly: conn?.readOnly ?? false,
        });
    } catch {
      /* 自動保存失敗不打斷使用者 */
    }
  }

  /** 使用者關閉查詢視窗：刪除自動保存的內容。 */
  discardDraft(): void {
    clearTimeout(this.draftTimer);
    this.textSource = undefined;
    void HistoryService.DeleteDraft(this.draftKey).catch(() => undefined);
  }

  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };

  getSnapshot = (): QuerySnapshot => this.snap;

  private set(patch: Partial<QuerySnapshot>): void {
    this.snap = { ...this.snap, ...patch };
    this.listeners.forEach((fn) => fn());
  }

  get dialect(): "sqlite" | "mssql" {
    return this.snap.conn?.driver === "mssql" ? "mssql" : "sqlite";
  }

  /** 以 SQLite 檔案連線。 */
  async openFile(path: string, readOnly = false): Promise<void> {
    try {
      const conn = await QueryService.OpenFile(this.id, path, readOnly);
      this.set({ conn, error: undefined });
    } catch (e) {
      const error = toUserError(e);
      this.set({ error });
      throw error;
    }
  }

  /** 沿用另一個查詢視窗的連線與目前資料庫（新增查詢）。 */
  async duplicateFrom(src: QueryModel): Promise<void> {
    try {
      const conn = await QueryService.Duplicate(src.id, this.id);
      this.set({ conn, error: undefined });
    } catch (e) {
      this.set({ error: toUserError(e) });
    }
  }

  setConn(conn: ConnInfo): void {
    this.set({ conn });
    this.scheduleDraft();
    this.loadForeignKeys();
  }

  /** 讀取篩選列來源資料表的外鍵；需要連線與來源都已就緒。讀不到不影響其他功能。 */
  private loadForeignKeys(): void {
    const src = this.source;
    if (!src || !this.snap.conn) return;
    void QueryService.Describe(this.id, src.ref)
      .then((info) => {
        if (this.source !== src) return;
        const columnDescriptions: Record<string, string> = {};
        for (const c of info?.columns ?? []) if (c.description) columnDescriptions[c.name.toLowerCase()] = c.description;
        this.set({ foreignKeys: info?.foreignKeys ?? [], columnDescriptions });
      })
      .catch(() => undefined);
  }

  /** 開啟 .sql 檔後：記住路徑與原始內容。 */
  loadedFile(path: string, text: string): void {
    this.baseline(text);
    this.set({ filePath: path, dirty: false });
  }

  /** 「選取前 1000 個資料列」：記住來源物件，結果上方顯示篩選列。 */
  setFilterSource(ref: ObjectRef, text: string): void {
    this.source = { ref, text: text.replace(/\r\n?/g, "\n") };
    this.set({ filterable: true, filter: { conds: [], sort: [] }, foreignKeys: undefined, columnDescriptions: undefined });
    this.loadForeignKeys();
  }

  /**
   * 篩選列套用：由 Go 端改寫 WHERE／ORDER BY（值一律參數化），再執行；編輯器內容不變。
   * 沒有條件也沒有排序時執行原始語句。
   */
  async applyFilter(conds: FilterCond[], sort: FilterSort[]): Promise<void> {
    const src = this.source;
    if (!src || this.snap.status === "running") return;
    if (conds.length === 0 && sort.length === 0) {
      await this.execute(src.text, 1, {}, "", true);
      this.set({ filter: { conds, sort } });
      return;
    }
    const q = await QueryService.FilterQuery(this.id, { object: src.ref, conds, sort });
    await this.execute(q.sql, 1, (q.args ?? {}) as Record<string, string>, "", true);
    // 展開檢視時一併列出參數值（只供閱讀；執行時值以參數傳入）
    const params = Object.entries(q.args ?? {}).map(([k, v]) => `-- @${k} = ${String(v)}`);
    this.set({ filter: { conds, sort, sql: [q.sql, ...params].join(String.fromCharCode(10)) } });
  }

  /** 設定「未變更」的基準內容（編輯器以 \n 換行，CRLF 先統一）。 */
  baseline(text: string): void {
    this.savedText = text.replace(/\r\n?/g, "\n");
    this.baselineSet = true;
  }

  /** 查詢視窗掛載時：尚未指定基準（開檔、還原）才以初始內容為基準。 */
  initBaseline(text: string): void {
    if (!this.baselineSet) this.baseline(text);
  }

  /** 編輯器內容變更時呼叫，更新未存檔標記。 */
  textChanged(text: string): void {
    const dirty = text !== this.savedText;
    if (dirty !== this.snap.dirty) this.set({ dirty });
    if (this.source && text !== this.source.text) {
      this.source = undefined;
      this.set({ filterable: false, filter: { conds: [], sort: [] }, foreignKeys: undefined, columnDescriptions: undefined });
    }
    this.scheduleDraft();
  }

  /**
   * 儲存（Ctrl+S）。未存過檔或 saveAs 時先問檔名（同 SSMS）。
   * 使用者在對話框按取消時回傳 false。
   */
  async save(title: string, untitledName: string, filterName: string, saveAs = false): Promise<boolean> {
    const text = this.textSource?.() ?? "";
    let path = this.snap.filePath;
    if (!path || saveAs) {
      const picked = await Dialogs.SaveFile({
        Title: title,
        Filename: path ? (path.split(/[\\/]/).pop() ?? path) : untitledName,
        Filters: [
          { DisplayName: filterName, Pattern: "*.sql" },
          { DisplayName: "*.*", Pattern: "*.*" },
        ],
      });
      if (!picked) return false;
      path = picked;
    }
    await AppService.WriteTextFile(path, text);
    this.baseline(text);
    this.set({ filePath: path, dirty: false });
    this.scheduleDraft();
    return true;
  }

  clearError(): void {
    this.set({ error: undefined });
  }

  /**
   * 「執行預存程序」對話框填入的參數值：以參數方式傳給伺服器（不拼進 SQL），
   * 並留在這個查詢視窗，之後在同一視窗按 F5 重新執行時沿用（只傳 SQL 內有用到的）。
   */
  private boundArgs?: Record<string, string | null>;

  setOutput(output: ResultOutput): void {
    this.set({ output });
  }

  /** 執行 SQL。baseLine 是 text 在編輯器中的起始行。 */
  /** 下一次執行的結果欄位顯示名稱（查詢按鈕）。 */
  private nextLabels?: Record<string, string>;
  withColumnLabels(labels?: Record<string, string>): void {
    this.nextLabels = labels;
  }

  async execute(text: string, baseLine: number, args?: Record<string, string | null>, saveTitle = "", transient = false): Promise<void> {
    if (this.snap.status === "running") return;
    // transient：Alt+F1 等內建指令的參數只用這一次，不覆蓋「執行預存程序」留下的值
    if (!transient) {
      if (args) this.boundArgs = args;
      args = this.boundArgs;
    }
    const output = this.snap.output;
    let filePath = "";
    if (output === "file") {
      // 結果到檔案：每次執行前選擇檔案（同 SSMS）；取消就不執行
      filePath = await Dialogs.SaveFile({
        Title: saveTitle,
        Filename: `SQLQuery${this.number}.rpt`,
        Filters: [
          { DisplayName: "Report (*.rpt)", Pattern: "*.rpt" },
          { DisplayName: "Text (*.txt)", Pattern: "*.txt" },
          { DisplayName: "*.*", Pattern: "*.*" },
        ],
      });
      if (!filePath) return;
    }
    this.awaitingRun = true;
    this.set({
      status: "running",
      runId: undefined,
      resultSets: [],
      messages: [],
      elapsedNs: 0,
      rowCount: 0,
      startedAt: Date.now(),
      showResults: true,
      tab: output === "file" ? "messages" : "results",
      error: undefined,
      runOutput: output,
      textLines: 0,
      textCache: undefined,
      filter: { conds: [], sort: [] },
      columnLabels: this.nextLabels,
    });
    this.nextLabels = undefined;
    try {
      const runId = await QueryService.Run(this.id, text, baseLine, { args, output, filePath });
      if (this.awaitingRun) {
        this.awaitingRun = false;
        this.set({ runId });
      }
    } catch (e) {
      this.awaitingRun = false;
      this.set({ status: "idle", error: toUserError(e) });
    }
  }

  cancel(): void {
    if (this.snap.status === "running") void QueryService.Cancel(this.id);
  }

  toggleClientStats(): void {
    this.set({ clientStats: !this.snap.clientStats });
  }

  /** 重設用戶端統計資料：清除已記錄的試驗。 */
  resetClientStats(): void {
    this.set({ trials: [] });
  }

  setTab(tab: ResultsTab): void {
    this.set({ tab });
  }

  toggleResults(): void {
    this.set({ showResults: !this.snap.showResults });
  }

  dispose(): void {
    void QueryService.Disconnect(this.id);
    this.listeners.clear();
  }

  // ---- 事件處理 ----

  /** 判斷事件是否屬於目前的執行；Execute 尚未回傳時採用第一個收到的 runId。 */
  private accept(runId: string): boolean {
    if (this.snap.runId === runId) return true;
    if (this.awaitingRun) {
      this.awaitingRun = false;
      this.snap = { ...this.snap, runId };
      return true;
    }
    return false;
  }

  onResultSet(ev: ResultSetEvent): void {
    if (!this.accept(ev.runId)) return;
    const runId = ev.runId;
    const index = ev.index;
    const meta: ResultSetMeta = {
      index,
      columns: ev.columns ?? [],
      available: 0,
      total: 0,
      done: false,
      cache: new RowCache(
        async (offset, limit) => ((await QueryService.FetchRows(this.id, runId, index, offset, limit)) ?? []) as Row[],
      ),
    };
    this.set({ resultSets: [...this.snap.resultSets, meta] });
  }

  onRows(ev: RowsEvent): void {
    if (!this.accept(ev.runId)) return;
    const resultSets = this.snap.resultSets.map((rs) => {
      if (rs.index !== ev.index) return rs;
      rs.cache.setAvailable(ev.available);
      return { ...rs, available: ev.available, total: ev.total, done: ev.done };
    });
    this.set({ resultSets });
  }

  onText(ev: TextEvent): void {
    if (!this.accept(ev.runId)) return;
    let cache = this.snap.textCache;
    if (!cache) {
      const runId = ev.runId;
      cache = new RowCache<TextLine>(async (offset, limit) => (await QueryService.FetchText(this.id, runId, offset, limit)) ?? []);
    }
    cache.setAvailable(ev.lines);
    this.set({ textLines: ev.lines, textCache: cache });
  }

  onMessage(ev: MessageEvent): void {
    if (!this.accept(ev.runId)) return;
    if (this.snap.messages.length >= MAX_MESSAGES) return;
    this.set({ messages: [...this.snap.messages, ev.message] });
  }

  onDone(ev: DoneEvent): void {
    if (!this.accept(ev.runId)) return;
    const status: RunStatus = ev.canceled ? "canceled" : ev.hasErrors ? "failed" : "succeeded";
    // 同 SSMS：有結果集時顯示「結果」，否則顯示「訊息」
    const hasResults = this.snap.runOutput === "text" ? this.snap.textLines > 0 : this.snap.resultSets.length > 0;
    const tab: ResultsTab = hasResults ? "results" : "messages";
    // 指令碼中的 USE 會切換目前資料庫（同 SSMS：可用的資料庫下拉跟著變）
    const conn = ev.database && this.snap.conn && ev.database !== this.snap.conn.database ? { ...this.snap.conn, database: ev.database } : this.snap.conn;
    const trials = this.snap.clientStats ? [{ at: Date.now(), stats: ev.stats }, ...this.snap.trials].slice(0, MAX_TRIALS) : this.snap.trials;
    this.set({ status, elapsedNs: ev.elapsed, rowCount: ev.rowCount, tab, conn, tranCount: ev.tranCount, trials });
    if (conn !== this.snap.conn) this.scheduleDraft();
  }
}

const models = new Map<string, QueryModel>();

export function registerModel(m: QueryModel): void {
  models.set(m.id, m);
}

export function unregisterModel(m: QueryModel): void {
  models.delete(m.id);
}

let installed = false;

/** 訂閱 Go 端的查詢事件並分派給對應的查詢視窗。只需呼叫一次。 */
export function installQueryEvents(): void {
  if (installed) return;
  installed = true;
  Events.On("query:resultset", (e) => models.get(e.data.windowId)?.onResultSet(e.data));
  Events.On("query:rows", (e) => models.get(e.data.windowId)?.onRows(e.data));
  Events.On("query:message", (e) => models.get(e.data.windowId)?.onMessage(e.data));
  Events.On("query:done", (e) => models.get(e.data.windowId)?.onDone(e.data));
  Events.On("query:text", (e) => models.get(e.data.windowId)?.onText(e.data));
}
