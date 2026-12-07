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
} as const;

export default zhTW;
