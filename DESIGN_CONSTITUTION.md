# DESIGN_CONSTITUTION.md — Quill 設計憲法

任何 UI 或行為決定，依序套用以下條文；前面的條文優先。

## 第 1 條：SSMS 相容優先

用語、快捷鍵、右鍵選單、對話框欄位、執行與結果的行為，一律照 SSMS（繁中版）。
用過 SSMS 的人打開就會用，不需要學。SSMS 上方便的操作都要做。

## 第 2 條：加值只能加，不能改

SSMS 沒有的功能可以加，但不得佔用 SSMS 已有的按鍵、不得改變 SSMS 既有行為，並且要能在設定裡關閉。
例：只執行游標所在語句用 Ctrl+Shift+E，F5 仍照 SSMS 執行選取範圍或整頁。

## 第 3 條：不會 SQL 也能用

查資料、篩選、排序、匯出，只靠滑鼠、右鍵和填表就能完成。
背後產生的 SQL 永遠看得到，會的人可以接手修改。

## 第 4 條：不怕誤操作

- 連線可設唯讀，由 Go 端強制
- 自訂色彩為紅色＝正式機：狀態列染紅，編輯改為先暫存再套用
- UPDATE／DELETE 無 WHERE 要確認
- 有未認可的交易時，關閉前要詢問
- 編輯回寫偵測他人修改，衝突就回滾並說明
- 破壞性操作 5 秒內可復原

## 第 5 條：快、不卡

冷啟動到可輸入 SQL 小於 1 秒；10 萬列結果捲動不卡；長時間工作在背景執行、有進度、可取消，不卡住其他查詢視窗。

## 第 6 條：錯誤說人話

每個錯誤都附一句白話說明與建議的下一步，原始錯誤放在可展開的「詳細資料」。

## 第 7 條：Mac 與 Windows 一致

Windows 快捷鍵與 SSMS 相同；Mac 上 Cmd 版與 Ctrl 原版兩組都綁，只有和系統衝突的鍵另外指定（見 plan.md 附錄 A）。

## 第 8 條：什麼都自動存

查詢視窗內容、版面、查詢歷史自動保存；關掉再開完整還原。

## 用語表（SSMS 繁中版）

實作時以 SSMS 繁中版的實際字串校對；有出入時以 SSMS 為準並更新此表。

| 英文（SSMS） | 介面用語 |
| --- | --- |
| Object Explorer | 物件總管 |
| Object Explorer Details | 物件總管詳細資料 |
| Query window | 查詢視窗 |
| Results pane | 結果窗格 |
| Results / Messages | 結果／訊息 |
| Available Databases | 可用的資料庫 |
| New Query | 新增查詢 |
| Execute | 執行 |
| Cancel Executing Query | 取消執行查詢 |
| Results to Grid / Text / File | 結果到方格／文字／檔案 |
| Select Top 1000 Rows | 選取前 1000 個資料列 |
| Edit Top 200 Rows | 編輯前 200 個資料列 |
| Script Table as | 編寫資料表的指令碼為 |
| Modify | 修改 |
| Execute Stored Procedure | 執行預存程序 |
| Connect to Server | 連接到伺服器 |
| Use custom color | 使用自訂色彩 |
| Registered Servers | 已註冊的伺服器 |
| Template Explorer | 範本總管 |
| Specify Values for Template Parameters | 指定範本參數的值 |
| Design Query in Editor | 在編輯器中設計查詢 |
| Include Client Statistics | 包括用戶端統計資料 |
| Properties | 屬性 |
| Tasks | 工作 |
| Back Up / Restore | 備份／還原 |
| Import Data / Export Data | 匯入資料／匯出資料 |
| Generate Scripts | 產生指令碼 |
| (N rows affected) | (N 個資料列受到影響) |
