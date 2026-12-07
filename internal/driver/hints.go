package driver

// Hint 是錯誤的白話說明：前端以 i18n 鍵 `hint.<Code>` 顯示在原始錯誤訊息下方（Args 依序代入 {0}、{1}…）。
// 原始錯誤訊息（同 SSMS）照常顯示，白話說明只是額外補充，給不熟 SQL 的人看。
type Hint struct {
	Code string   `json:"code"`
	Args []string `json:"args,omitempty"`
}

// 白話說明代碼。
const (
	HintObjectNotFound = "objectNotFound" // 找不到資料表或檢視（{0}＝名稱）
	HintColumnNotFound = "columnNotFound" // 找不到資料行（{0}＝名稱）
	HintPermission     = "permission"     // 權限不足
	HintConversion     = "conversion"     // 型別轉換失敗
	HintOverflow       = "overflow"       // 數值超出範圍
	HintLockTimeout    = "lockTimeout"    // 等候鎖定逾時
	HintDeadlock       = "deadlock"       // 死結
	HintDuplicateKey   = "duplicateKey"   // 主索引鍵或唯一值重複
	HintForeignKey     = "foreignKey"     // 外鍵不符
	HintCheck          = "check"          // CHECK 條件約束
	HintNotNull        = "notNull"        // 不允許 NULL（{0}＝資料行）
	HintTruncation     = "truncation"     // 文字太長
	HintSyntax         = "syntax"         // 語法錯誤
)

// NewHint 建立白話說明；code 為空字串時回傳 nil。
func NewHint(code string, args ...string) *Hint {
	if code == "" {
		return nil
	}
	return &Hint{Code: code, Args: args}
}
