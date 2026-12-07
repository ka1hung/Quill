// 介面字串（zh-TW，預設語言）。用語依 DESIGN_CONSTITUTION.md 用語表，與 SSMS 繁中版一致。
const zhTW = {
  "app.name": "Quill",

  // SSMS 用語表
  "term.objectExplorer": "物件總管",
  "term.objectExplorerDetails": "物件總管詳細資料",
  "term.queryWindow": "查詢視窗",
  "term.resultsPane": "結果窗格",
  "term.results": "結果",
  "term.messages": "訊息",
  "term.availableDatabases": "可用的資料庫",
  "term.newQuery": "新增查詢",
  "term.execute": "執行",
  "term.cancelExecutingQuery": "取消執行查詢",
  "term.resultsToGrid": "結果到方格",
  "term.resultsToText": "結果到文字",
  "term.resultsToFile": "結果到檔案",
  "term.selectTop1000Rows": "選取前 1000 個資料列",
  "term.editTop200Rows": "編輯前 200 個資料列",
  "term.scriptTableAs": "編寫資料表的指令碼為",
  "term.modify": "修改",
  "term.executeStoredProcedure": "執行預存程序",
  "term.connectToServer": "連接到伺服器",
  "term.useCustomColor": "使用自訂色彩",
  "term.registeredServers": "已註冊的伺服器",
  "term.templateExplorer": "範本總管",
  "term.specifyTemplateParameters": "指定範本參數的值",
  "term.designQueryInEditor": "在編輯器中設計查詢",
  "term.includeClientStatistics": "包括用戶端統計資料",
  "term.properties": "屬性",
  "term.tasks": "工作",
  "term.backUp": "備份",
  "term.restore": "還原",
  "term.importData": "匯入資料",
  "term.exportData": "匯出資料",
  "term.generateScripts": "產生指令碼",
  "term.rowsAffected": "({count} 個資料列受到影響)",

  // 錯誤（代碼對應 internal/driver/errors.go 的 ErrorCode）
  "error.details": "詳細資料",
  "error.unknown": "發生未預期的錯誤。",
  "error.canceled": "查詢已取消。",
  "error.readOnly": "這是唯讀連線，不能執行會修改資料的語句。",
  // 工具列、分頁、狀態列
  "toolbar.openFile": "開啟檔案",
  "toolbar.execute": "執行",
  "tab.untitled": "SQLQuery{n}.sql",
  "tab.notConnected": "未連線",
  "tab.close": "關閉",
  "status.ready": "就緒",
  "status.executing": "正在執行查詢...",
  "status.succeeded": "查詢已成功執行。",
  "status.failed": "查詢已完成，但發生錯誤。",
  "status.canceled": "已取消查詢。",
  "status.rows": "{n} 個資料列",
  "status.readOnly": "唯讀",
  "status.notConnected": "未連線。請開啟 SQLite 檔案或連接到伺服器。",

  // 結果窗格
  "results.bytes": "({n} 位元組)",
  "results.line": "第 {n} 行",
  "results.serverError": "訊息 {number}，層級 {severity}，狀態 {state}，行 {line}",
  "results.serverErrorNoLine": "訊息 {number}，層級 {severity}，狀態 {state}",
  "results.elapsed": "耗時 {t}",
  "results.showDetails": "詳細資料",
  "results.hideDetails": "隱藏詳細資料",
  "results.noColumnName": "沒有資料行名稱",
  "results.noResults": "沒有結果集。",

  // 開檔
  "file.filterSQLite": "SQLite 資料庫",
  "file.filterSQL": "SQL 指令碼",
  "file.filterAll": "所有檔案",
  "file.dropHint": "把 SQLite 檔案拖曳到這裡即可開啟",
  "empty.title": "開啟 SQLite 檔案或連接到伺服器即可開始查詢",

  // 對話框
  "dialog.ok": "確定",
  "dialog.error": "錯誤",

  // Go 端訊息代碼（driver.Message.Code）；{0}、{1} 依序代入參數
  "msg.commandsCompleted": "命令已順利完成。",
  "msg.canceledByUser": "使用者已取消查詢。",
  "msg.completionTime": "完成時間: {0}",
  "msg.loopBegin": "開始執行迴圈",
  "msg.loopDone": "批次執行已完成 {0} 次。",
  "msg.rowCap": "結果超過 {0} 列的顯示上限，只保留前 {0} 列。如需全部資料請使用匯出。",
} as const;

export default zhTW;
