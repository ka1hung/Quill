# Quill 開發計畫（plan.md）

> SQLite + MSSQL 跨平台查詢工具，macOS + Windows，GUI，操作照抄 SSMS。
> 完整設計規格見 Claude Doc「SQLite + MSSQL 跨平台查詢工具 設計規格」；本檔是 Claude Code 的執行清單。
> 規則：開工前讀 `CLAUDE.md` 與 `DESIGN_CONSTITUTION.md`。每完成一項就勾選並 commit。

## 已定案

| 項目 | 決定 |
| --- | --- |
| 名稱 | Quill；repo 建議 `quill-sql`（private，穩定後 MIT 開源） |
| 平台 | macOS（arm64 + amd64 Universal）、Windows x64；Linux 不做 |
| 使用者 | Kaihung、同事、案場使用者；都習慣 SSMS，部分完全不會 SQL |
| 操作基底 | 照抄 SSMS（用語、快捷鍵、右鍵選單、行為）；加值功能不得改變 SSMS 行為 |
| 資料庫 | 只做 SQLite 與 MSSQL（SQL Server 2016 以上） |
| 遠端 | VPN 或直連；不做 SSH 通道 |
| 不做 | 其他資料庫、SSH、排程備份、SQL Agent（帳號權限管理 2026-12-07 改為要做，見階段 6） |

## 技術選型

- 桌面：Wails v3（Go 後端 + WebView 前端）
- SQLite：`modernc.org/sqlite`（純 Go，禁止 CGO）
- MSSQL：`github.com/microsoft/go-mssqldb`
- 前端：React + TypeScript（strict）+ Tailwind
- SQL 編輯器：CodeMirror 6 + `@codemirror/lang-sql`（MSSQL / SQLite 方言）
- 結果方格：Glide Data Grid
- 密碼：`github.com/zalando/go-keyring`（macOS Keychain / Windows 認證管理員）
- 本機資料：內嵌 SQLite（連線、歷史、分頁內容、設定）
- xlsx：自製 sheetio（P1；P0 只做 CSV）

## 目錄結構（目標）

```text
/
├─ main.go
├─ internal/
│  ├─ driver/            # Driver / Session 介面與共用型別
│  │  ├─ sqlite/
│  │  └─ mssql/
│  ├─ splitter/          # GO 分批、分號切句、游標所在語句判斷
│  ├─ service/           # Wails 綁定：Connection / Query / Schema / Export / History / Maintenance
│  ├─ store/             # 本機 SQLite
│  ├─ secret/            # go-keyring 包裝
│  ├─ export/
│  └─ querypack/         # 查詢按鈕（P1，已移除）
├─ frontend/src/
│  ├─ app/               # 版面、視窗分割、狀態列
│  ├─ explorer/          # 物件總管
│  ├─ editor/            # CodeMirror 設定、IntelliSense
│  ├─ grid/              # Glide Data Grid 包裝、篩選列
│  ├─ keymap/            # keymap.json 與綁定
│  ├─ palette/           # 指令面板
│  ├─ dialogs/           # 連接到伺服器、維護工具對話框
│  └─ i18n/              # zh-TW、en
├─ docs/
├─ plan.md
├─ CLAUDE.md
└─ DESIGN_CONSTITUTION.md
```

## 核心介面（Go）

```go
type Driver interface {
    Name() string // "sqlite" | "mssql"
    Open(ctx context.Context, cfg ConnConfig) (Session, error)
}

type Session interface {
    ListObjects(ctx context.Context, parent ObjectRef) ([]Object, error)
    Describe(ctx context.Context, obj ObjectRef) (*TableInfo, error)
    Split(sql string) []Statement
    Execute(ctx context.Context, st Statement, sink ResultSink) error
    UseDatabase(ctx context.Context, name string) error
    CurrentDatabase(ctx context.Context) (string, error)
    OpenTranCount(ctx context.Context) (int, error)
    ReadOnly() bool
    Close() error
}

type ResultSink interface {
    BeginResultSet(cols []Column)
    Rows(batch [][]any)
    Message(m Message) // PRINT、(N 個資料列受到影響)、警告、錯誤＋行號
    EndResultSet(rowCount int64)
}
```

---

## 階段 0：專案骨架

- [x] 用 Wails v3 的 React + TypeScript 範本建立專案（指令以當時 wails3 文件為準），加入 Tailwind
- [x] 設定 `CGO_ENABLED=0`，確認 macOS 與 Windows 都能編譯
- [x] GitHub Actions：push 時跑 `go test ./...` 與前端 lint／typecheck；打 `v*` tag 時產出 macOS Universal .app（包 .dmg）與 Windows .exe（可攜）＋ NSIS 安裝檔，上傳 Releases
- [x] 建立 `internal/driver` 介面與共用型別
- [x] 建立 i18n 骨架（zh-TW 為預設，en 為次要），用語依 `DESIGN_CONSTITUTION.md` 用語表
- [x] 深淺色主題跟隨系統

**驗收**：兩平台 CI 綠燈、產物可執行並顯示空白主視窗。

## 階段 1：SQLite 核心

- [x] `driver/sqlite`：開檔（含 `mode=ro` 唯讀）、`busy_timeout` 預設 5000 ms、外鍵 PRAGMA
- [x] `splitter`：SQLite 分號切句（略過字串、註解、CREATE TRIGGER 內的分號），附單元測試
- [x] `QueryService`：每個查詢視窗一個 goroutine + context；結果以 Wails 事件分批推送（先 1,000 列，捲動再取；上限預設 100,000 列，可設定）
- [x] 取消執行：cancel context
- [x] 前端：查詢視窗（CodeMirror，語法高亮）、結果窗格（Glide Data Grid）、訊息分頁
- [x] 拖曳 .db 檔進視窗即開；macOS / Windows 檔案關聯雙擊開啟
- [x] 型別呈現：NULL 淡黃底、decimal 以字串傳遞、BLOB 顯示前 32 bytes 十六進位＋長度

**驗收**：開 100 MB 的 SQLite 檔、跑 SELECT 10 萬列，捲動不卡；執行中可取消。

## 階段 2：MSSQL 與查詢體驗 → 內部 v0.1

- [x] `driver/mssql`：SQL 驗證、Windows 驗證（Windows 用目前身分；Mac 用 網域\帳號＋密碼）、具名執行個體 `host\SQLEXPRESS`、加密選項、信任伺服器憑證、連線逾時、應用程式名稱
- [x] 連到 2016 以前的版本時，顯示「不支援的 SQL Server 版本」而不是 TLS 錯誤
- [x] `splitter`：`GO` 分批（含 `GO 5`），單元測試涵蓋字串／註解內的 GO
- [x] 多結果集：同一個「結果」分頁內上下排列
- [x] 訊息分頁：PRINT、「(N 個資料列受到影響)」、每句耗時、錯誤＋行號（雙擊跳行）
- [x] 型別：uniqueidentifier 轉標準 GUID 字串、datetime2 含毫秒、varchar 中文依定序解碼
- [x] 「連接到伺服器」對話框（照 SSMS）：伺服器類型（Database Engine／SQLite 檔案）、伺服器名稱、驗證、登入、密碼、記住密碼；「選項 >>」：連接到資料庫、加密、信任伺服器憑證、逾時、使用自訂色彩
- [x] 測試連線的白話診斷：連不到主機、SQL Browser 沒開、TLS 失敗、未開 SQL 驗證
- [x] 密碼存 go-keyring；連線清單存本機 SQLite（不含密碼）
- [x] 整合測試：`//go:build integration`，用 Docker `mcr.microsoft.com/mssql/server`

**驗收**：能連公司內 MSSQL 與案場 SQLEXPRESS；跑含 GO 與多結果集的指令碼結果正確 → 發 v0.1，自己天天用。

## 階段 3：SSMS 操作層

- [x] 物件總管（F8）：伺服器 › 資料庫 › 資料表 › 資料行／索引鍵／條件約束／觸發程序／索引；檢視；可程式性 › 預存程序／函數。SQLite 套用同一棵樹
- [x] 物件總管頂端即時篩選框（加值）
- [x] 焦點在物件總管時 F5 = 重新整理
- [x] 右鍵選單：選取前 1000 個資料列、編輯前 200 個資料列、編寫資料表的指令碼為 › CREATE／SELECT／INSERT 至 › 新增查詢編輯器視窗／剪貼簿、重新整理、屬性；預存程序：修改、執行預存程序（參數對話框）；檢視／函數：編寫指令碼為 › CREATE／ALTER／DROP
- [x] 編輯前 200 個資料列：需主鍵或唯一索引；離開該列即寫回；最下方空白列新增；UPDATE 的 WHERE 帶主鍵＋原始值，影響列數 ≠ 1 就回滾並提示「資料已被其他人修改」；自訂色彩為紅色的連線改為暫存＋套用前預覽 SQL
- [x] 拖曳：資料表拖進查詢視窗帶入 `[dbo].[名稱]`；「資料行」資料夾帶入整串欄位
- [x] 方塊選取與多游標（Alt+拖曳、Shift+Alt+方向鍵）
- [x] 工具列：新增查詢、可用的資料庫下拉、執行、取消執行查詢、結果到方格／文字／檔案
- [x] 查詢視窗分頁標題：`SQLQuery1.sql - 伺服器.資料庫 (登入)`，未存檔加 `*`
- [x] 狀態列：執行狀態、伺服器、登入、資料庫、耗時、資料列數；依連線「使用自訂色彩」上色
- [x] 屬性視窗（F4）：選取物件的屬性；選到儲存格時顯示完整內容並格式化 JSON
- [x] 快捷鍵：依附錄 A 建立 `keymap.json`；Mac 上 Cmd 版與 Ctrl 原版兩組都綁（Ctrl 版在編輯器內優先於 macOS Emacs 式游標鍵，可在設定關閉）
- [x] IntelliSense：表名、欄名、別名解析（`別名.` 出欄位）、Ctrl+Shift+R 重新整理快取
- [x] 指令面板：Windows Ctrl+Q、Mac Cmd+Shift+P
- [x] Ctrl+Shift+E 只執行游標所在語句（加值，可關閉）
- [x] 自動保存所有查詢視窗內容；查詢歷史（時間、連線、耗時、列數，可搜尋、可重跑）

**驗收**：請一位習慣 SSMS 的同事不看說明完成「連線 → 找表 → 選取前 1000 列 → 改一筆 → 匯出」。

## 階段 4：防呆、篩選與匯出 → v1.0

- [x] 唯讀連線：SQLite `mode=ro`；MSSQL 在 Go 端擋下非 SELECT 語句（不能只靠前端）
- [x] UPDATE／DELETE 無 WHERE 時確認，並顯示預估影響列數
- [x] 未認可的交易：關閉查詢視窗或程式時若 `@@TRANCOUNT > 0`，詢問是否認可；狀態列顯示開著的交易數
- [x] 方格右鍵：複製、連同標頭一起複製（Ctrl+Shift+C）、全選、另存結果、複製為 › INSERT／JSON／Markdown
- [x] 方格篩選列（「選取前 1000 個資料列」結果上方）：每欄條件（等於、包含、大於、介於、是空的）＋點欄標題排序，改寫 WHERE／ORDER BY 重跑，產生的 SQL 可展開檢視
- [x] 儲存格右鍵：只看這個值、排除這個值
- [x] 匯出 CSV（重新執行查詢並串流寫檔，不受方格上限限制）
- [x] 歷史紀錄：一鍵清除；選項「不記錄含 PASSWORD 的語句」
- [x] 破壞性操作（關查詢視窗、刪連線、清歷史）5 秒內可復原
- [x] Ctrl／Cmd + 滾輪縮放字型

**驗收**：P0 全部完成 → 發 v1.0。

## 階段 5：P1

- [x] 已註冊的伺服器（Ctrl+Alt+G）：連線分群組（依案場）
- [x] 範本總管（Ctrl+Alt+T）＋ 指定範本參數值（Ctrl+Shift+M）
- [x] 物件總管詳細資料（F7）：物件、資料列數、建立日期
- [x] 書籤（Ctrl+K, Ctrl+K／Ctrl+K, Ctrl+N）
- [x] 包括用戶端統計資料（Shift+Alt+S）
- [x] 查詢選項（SET NOCOUNT、交易隔離等級、逾時），可存為連線預設
- [x] 分割查詢視窗
- [x] ~~查詢按鈕：載入查詢包（格式見附錄 B），使用者填表即執行；依系統打包~~（2026-12-30 使用者決定移除：要手寫 JSON 太難用）
- [x] 查詢設計工具（Ctrl+Shift+Q）：加入資料表、勾欄位、拖線建關聯，產生 SELECT
- [x] 找這個值在哪裡：搜尋整個資料庫的文字欄位，大資料庫先警告
- [x] 外鍵跳轉：點外鍵值開啟被參照的列
- [x] 欄位中文說明：MSSQL 讀 MS_Description（SQLite 原本從查詢包讀，已隨查詢按鈕移除）
- [x] 白話錯誤訊息（無效的物件名稱、權限不足、型別轉換失敗、逾時）
- [x] 維護工具（資料庫右鍵 › 工作）：備份（完整／差異、僅複本、進度；Express 隱藏壓縮）、還原（列出備份內檔案、改名與位置、覆蓋需二次確認）、匯入資料（CSV／xlsx，欄位對應、bulk copy）、匯出資料、產生指令碼；路徑標明「伺服器上」；先檢查權限與空間；背景執行可取消；唯讀連線只開放備份／匯出／產生指令碼；每個對話框有「產生指令碼」按鈕。SQLite 備份用 `VACUUM INTO`，還原前自動備份目前檔案
- [x] 匯出 xlsx（sheetio）、JSON
- [x] 表結構檢視（欄位、索引、外鍵、觸發程序）
- [x] 連線設定匯出／匯入（不含密碼）
- [x] 自動更新檢查（GitHub Releases）

## 階段 6：取代 SSMS（使用者 Mac 實測回饋）

- [x] 右鍵子選單停留自動展開、斜向移動不誤關
- [x] 編寫為指令碼補齊（同 SSMS）：CREATE OR ALTER、DROP 和 CREATE、UPDATE、DELETE、EXECUTE 至；資料庫的 CREATE／DROP；輸出到檔案
- [x] 伺服器 › 安全性 › 登入：列出（停用標示）、編寫為 CREATE／DROP、屬性
- [x] 新增／修改登入：SQL 驗證／Windows 驗證、密碼與原則、預設資料庫、啟用／停用、伺服器角色、使用者對應
- [x] 資料庫 › 安全性 › 使用者、資料庫角色：列出、新增使用者（對應登入）、角色成員、編寫為
- [x] 刪除登入／使用者（需確認；擁有結構描述時提示）
- [x] Mac 上滑鼠 hover 無效（Wails purego 後端拖放層未讓滑鼠穿透）→ 補 hitTest:，右鍵子選單可停留展開
- [x] 鍵盤快速鍵說明頁（F1；Mac ⌘?；工具列 ⌨ 按鈕；可搜尋，依生效範圍分組）
- [x] 頁籤右鍵選單（同 SSMS）：儲存、關閉、全部關閉但保留此項、關閉所有文件、複製完整路徑、開啟包含資料夾
- [x] 開查詢視窗（例如「選取前 1000 個資料列」）時，物件總管已收合的伺服器不再全部被重新展開；只有新連線的伺服器自動展開
- [x] 介面縮放（加值）：整個視窗一起放大縮小（50%～300%，記住上次比例）；Ctrl+滾輪在編輯器外縮放介面、在編輯器內仍只縮放編輯器
- [x] 關閉所有文件：未儲存的視窗合併成一個「要儲存對下列項目的變更嗎？」（同 SSMS），關閉後只出現一個「已關閉 N 個查詢視窗」提示、一次復原；提示移到右下角且不蓋住對話框
- [x] 頁籤（同 SSMS）：新查詢視窗放在最左邊、切換到的頁籤自動捲進畫面、頁籤列右端 ▾ 列出所有開啟的視窗；頁籤只顯示「檔名 - 資料庫」，完整的伺服器與登入在滑鼠停留提示與狀態列
- [x] 移除查詢按鈕／查詢包（使用者決定：太雞肋）

**驗收**：不開 SSMS，能完成「新增 SQL 登入 → 對應到某資料庫並給 db_datareader → 用新帳號連線只能讀」。

## 之後再評估（P2）

對整組已註冊伺服器查詢、活動監視器、圖形化執行計畫（Ctrl+L／Ctrl+M）、ER 圖、資料比對、MSSQL ↔ SQLite 複製資料表、DBCC CHECKDB／integrity_check、本機 Ollama 用中文產生 SQL（先顯示 SQL、預設只允許 SELECT）。

---

## 附錄 A：快捷鍵（keymap.json 依此建立）

| 動作 | Windows（＝SSMS） | Mac（另外 Ctrl 原版也綁） |
| --- | --- | --- |
| 執行 | F5／Ctrl+E | F5／Cmd+E |
| 取消執行中的查詢 | Alt+Break | Cmd+. |
| 新增查詢 | Ctrl+N | Cmd+N |
| 顯示／隱藏結果窗格 | Ctrl+R | Cmd+R |
| 結果到方格／文字／檔案 | Ctrl+D／Ctrl+T／Ctrl+Shift+F | Cmd+D／Cmd+T／Cmd+Shift+F |
| 註解／取消註解 | Ctrl+K, Ctrl+C／Ctrl+K, Ctrl+U | Cmd+K, Cmd+C／Cmd+K, Cmd+U |
| 設書籤／下一個書籤 | Ctrl+K, Ctrl+K／Ctrl+K, Ctrl+N | Cmd+K, Cmd+K／Cmd+K, Cmd+N |
| sp_help（選取物件） | Alt+F1 | Option+F1 |
| sp_who／sp_lock（MSSQL） | Ctrl+1／Ctrl+2 | Cmd+1／Cmd+2 |
| 重新整理 IntelliSense | Ctrl+Shift+R | Cmd+Shift+R |
| 指定範本參數值 | Ctrl+Shift+M | Cmd+Shift+M |
| 轉大寫／轉小寫 | Ctrl+Shift+U／Ctrl+Shift+L | Cmd+Shift+U／Cmd+Shift+L |
| 方塊選取 | Alt+拖曳／Shift+Alt+方向鍵 | Option+拖曳／Shift+Option+方向鍵 |
| 尋找／取代 | Ctrl+F／Ctrl+H | Cmd+F／Cmd+Option+F |
| 物件總管／詳細資料／屬性 | F8／F7／F4 | F8／F7／F4 |
| 已註冊的伺服器 | Ctrl+Alt+G | Cmd+Option+G |
| 範本總管 | Ctrl+Alt+T | Cmd+Option+T |
| 在編輯器中設計查詢 | Ctrl+Shift+Q | Ctrl+Shift+Q（Cmd+Shift+Q 是系統登出） |
| 包括用戶端統計資料 | Shift+Alt+S | Shift+Option+S |
| 方格連同標頭一起複製 | Ctrl+Shift+C | Cmd+Shift+C |
| 關閉查詢視窗 | Ctrl+F4 | Cmd+W |
| 指令面板（加值） | Ctrl+Q | Cmd+Shift+P |
| 放大／縮小／重設介面（加值） | Ctrl+=／Ctrl+-／Ctrl+0（Ctrl+- 取代 SSMS 的「向後巡覽」，使用者決定；結果編輯方格內 Ctrl+0 仍是設為 NULL） | Cmd+=／Cmd+-／Cmd+0 |
| 只執行游標所在語句（加值） | Ctrl+Shift+E | Cmd+Shift+E |
| 估計／實際執行計畫（P2） | Ctrl+L／Ctrl+M | Cmd+L／Ctrl+M |

註：Mac 上 Cmd+H（隱藏）、Cmd+M（最小化）、Cmd+Q（結束）、Cmd+Shift+Q（登出）保留給系統。

## 附錄 B：查詢包格式（P1，草案；功能已於 2026-12-30 移除，僅留作紀錄）

```json
{
  "name": "VAM 常用查詢",
  "driver": "mssql",
  "queries": [
    {
      "id": "card-today",
      "title": "查某張卡今天的刷卡紀錄",
      "params": [
        { "name": "CardNo", "label": "卡號", "type": "string", "required": true },
        { "name": "Day", "label": "日期", "type": "date", "default": "today" }
      ],
      "sql": "SELECT ... WHERE CardNo = @CardNo AND ...",
      "columns": { "CardNo": "卡號" }
    }
  ]
}
```

- 參數一律用 `@名稱`，以參數化方式執行（SQLite 與 MSSQL 都支援 `@` 前綴）
- `columns` 提供欄位中文名稱，也作為 SQLite 的欄位說明來源
- 查詢包內的 SQL 若含非 SELECT 語句，在唯讀連線下不可執行

## 待確認

以下是 SSMS 繁體中文版的實際字串或行為，目前依推測實作，請對照 SSMS 確認：

1. 訊息分頁錯誤標頭：目前為「訊息 208，層級 16，狀態 1，行 3」（英文版為 `Msg 208, Level 16, State 1, Line 3`），標點是全形逗號還是半形？
2. 訊息分頁：「命令已順利完成。」、「完成時間: …」、`GO 5` 時的「開始執行迴圈」／「批次執行已完成 5 次。」是否與 SSMS 中文版一致？
3. 狀態列：「查詢已成功執行。」、「查詢已取消。」、「查詢完成，但發生錯誤。」的確切字樣。
4. SSMS 不會顯示每句耗時；目前在「(N 個資料列受到影響)」後面以灰字附加耗時（plan.md 要求），是否保留？
5. 物件總管資料行節點的文字：「(PK, int, 非 Null)」中的「非 Null」與「Null」用語。
6. 物件總管索引節點：SSMS 顯示「IX_x (非唯一, 非叢集)」；目前只顯示「(唯一)／(非唯一)」，叢集資訊是否需要？
7. F8 在 SSMS 是「顯示並聚焦物件總管」；目前同樣不做切換隱藏，是否需要能關閉物件總管面板？
8. 「選取前 1000 個資料列」產生的註解：英文版為 `/****** Script for SelectTopNRows command from SSMS  ******/`，中文版是否翻譯？目前沿用英文。
9. 編輯前 200 個資料列：刪除確認目前為「您即將刪除 N 個資料列。」＋「是／否」，確切字樣待對照；新增列時游標停在第一欄（即使是 IDENTITY 不可編輯），SSMS 是否會跳到第一個可編輯欄？
10. 執行預存程序：SSMS 把參數值直接寫進產生的指令碼（`@a = 2`）；依「一律參數化」規則，目前指令碼為 `@a = @a`，值以參數傳送，並保留在該查詢視窗供 F5 重跑。是否可接受？
11. 結果到檔案：SSMS 預設以 Unicode（UTF-16）寫 .rpt；目前寫 UTF-8（含 BOM），記事本與 Excel 都能正確開啟。是否需要改成 UTF-16？
12. 結果到文字：欄寬依型別（nvarchar(128) 就是 128 格）同 SSMS；SQLite 沒有宣告長度的欄位改以第一批資料的最大寬度為準。中文字以 2 格計算對齊（SSMS 以字元數計算，中文會錯位）。
13. 儲存 .sql：目前一律寫 UTF-8（含 BOM）＋CRLF；SSMS 依開檔時的編碼回存（ANSI／UTF-16）。是否要記住原檔編碼？
14. 關閉程式：SSMS 會對每個未存檔的視窗問「要儲存對下列項目的變更嗎？」；目前因所有查詢視窗會自動保存並在下次開啟時還原，結束時只詢問未認可的交易，不問存檔。是否需要照 SSMS 也詢問？
15. 唯讀連線（MSSQL）：EXEC 只放行 sp_help、sp_who 等唯讀系統程序；一般預存程序一律擋下（無法得知是否會寫入）。是否可接受？
16. 資料表「設計」：SSMS 開啟可編輯的資料表設計工具；Quill 目前是唯讀的表結構檢視（資料行、索引、外鍵、觸發程序），修改要編寫 CREATE 指令碼。是否需要做成可編輯（產生 ALTER TABLE 並預覽後執行）？
17. 頁籤文字：SSMS 預設顯示「檔名 - 伺服器.資料庫 (登入)」，可在選項關掉伺服器／登入名稱；Quill 依使用者回饋預設只顯示「檔名 - 資料庫」（完整文字在滑鼠停留提示）。是否需要做成可切換的設定？
