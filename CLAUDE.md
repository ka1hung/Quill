# CLAUDE.md — Quill

Quill 是 SQLite + MSSQL 的跨平台（macOS + Windows）GUI 查詢工具，操作照抄 SSMS。
使用者習慣 SSMS，部分人完全不會 SQL。

## 開工順序

1. 讀 `DESIGN_CONSTITUTION.md`（UI 與行為的最高原則）
2. 讀 `plan.md`，從第一個未勾選的項目開始，依階段順序做
3. 每完成一項：跑測試 → 勾選 plan.md → 一個項目一個 commit（訊息用繁體中文，格式 `階段N: 做了什麼`）
4. 一個階段做完，確認該階段「驗收」條件後才進下一階段

## 指令

- 開發：`wails3 dev`
- Go 測試：`go test ./...`
- MSSQL 整合測試：`go test -tags integration ./...`（需要 Docker 的 `mcr.microsoft.com/mssql/server`）
- 前端：在 `frontend/` 執行 `npm run lint`、`npm run typecheck`、`npm test`
- 建置：`wails3 build`；一律 `CGO_ENABLED=0`（Taskfile 已強制；macOS 自動加 `-tags purego`，用 Wails 的 CGO-free 後端）
- macOS 上直接跑 `go test`／`go vet`／`go build` 時要加 `CGO_ENABLED=0 GOFLAGS=-tags=purego`（CI 已設定）
- 發佈：改版本號（`build/config.yml` 的 `info.version`，以及 `build/darwin/Info*.plist`、`build/windows/info.json`、`build/windows/nsis/wails_tools.nsh`、`build/windows/wails.exe.manifest`）並推送到 main，`release.yml` 會在 `v<版本>` 標籤不存在時自動建置、建立標籤與 Release（雲端工作階段不能推送標籤，所以不要手動打標籤）
- macOS Universal：`wails3 task darwin:package:universal`；Windows 安裝檔：`wails3 task windows:package`（需 NSIS）

（實際指令若與 Wails v3 當時版本不同，以官方文件為準，並更新此段）

## Go 規則

- 禁止 CGO；SQLite 只用 `modernc.org/sqlite`
- 所有 I/O 函式第一個參數是 `context.Context`，查詢必須可取消
- 一律參數化查詢，禁止字串拼接 SQL（篩選列、編輯回寫、查詢包都一樣）
- 唯讀連線在 Go 端擋下寫入，不可只靠前端停用按鈕
- driver 差異只能出現在 `internal/driver/sqlite`、`internal/driver/mssql`；上層服務不得判斷 driver 名稱
- 錯誤要包成可顯示給使用者的白話訊息，同時保留原始錯誤供「詳細資料」展開
- 密碼只經過 `internal/secret`，不得寫入本機 SQLite、log 或匯出檔

## 前端規則

- TypeScript strict；Tailwind；不加新相依套件，除非 plan.md 已列出或有明確理由（寫在 commit 訊息）
- 所有介面字串走 i18n（zh-TW 預設、en 次要），用語依 `DESIGN_CONSTITUTION.md` 用語表
- 快捷鍵只在 `keymap.json` 定義，不要散落在元件裡
- 大量資料一律虛擬捲動；不得一次把結果全部放進 React state

## 不要做

- 其他資料庫（MySQL、PostgreSQL 等）、SSH 通道、排程備份、SQL Agent
  （帳號權限管理已於 2026-12-07 由使用者解除禁止，見 plan.md 階段 6）
- 改變 SSMS 既有按鍵或行為的「改良」
- 不確定 SSMS 實際行為時自行猜測：在 plan.md 最下方「待確認」列出問題，先做其他項目

## 測試重點

- `splitter`：GO 分批、分號切句、字串與註解內的 GO／分號、游標所在語句
- 型別轉換：NULL、decimal、uniqueidentifier、datetime2、BLOB、varchar 中文（Big5 定序）
- 編輯前 200 列：衝突偵測（影響列數 ≠ 1 回滾）
- 唯讀連線：寫入語句一律被擋
