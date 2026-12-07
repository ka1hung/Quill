import { Dialogs, Events } from "@wailsio/runtime";
import { QueryService } from "../../bindings/quill/internal/service";
import type { ConnInfo, DoneEvent, MessageEvent, ResultSetEvent, RowsEvent, TextEvent, TextLine } from "../../bindings/quill/internal/service";
import type { Column, Message } from "../../bindings/quill/internal/driver/models";
import { toUserError, type UserError } from "../app/errors";
import { RowCache, type Row } from "./rowCache";

export type RunStatus = "idle" | "running" | "succeeded" | "failed" | "canceled";
export type ResultsTab = "results" | "messages";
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
  };
  private listeners = new Set<() => void>();
  private awaitingRun = false;

  constructor() {
    this.number = ++windowSeq;
    this.id = `w${this.number}-${Date.now().toString(36)}`;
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
  async execute(text: string, baseLine: number, args?: Record<string, string | null>, saveTitle = ""): Promise<void> {
    if (this.snap.status === "running") return;
    if (args) this.boundArgs = args;
    args = this.boundArgs;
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
    });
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
    this.set({ status, elapsedNs: ev.elapsed, rowCount: ev.rowCount, tab });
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
