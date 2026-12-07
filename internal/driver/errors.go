package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrorCode 是可供前端翻譯的錯誤代碼。前端以 `error.<code>` 查 i18n 字串，
// 查不到時改用 Error.Message。
type ErrorCode string

const (
	CodeUnknown           ErrorCode = "unknown"
	CodeCanceled          ErrorCode = "canceled"
	CodeReadOnly          ErrorCode = "readOnly"
	CodeUnknownDriver     ErrorCode = "unknownDriver"
	CodeHostUnreachable   ErrorCode = "hostUnreachable"
	CodeBrowserNotRunning ErrorCode = "sqlBrowserNotRunning"
	CodeTLS               ErrorCode = "tls"
	CodeLoginFailed       ErrorCode = "loginFailed"
	CodeSQLAuthDisabled   ErrorCode = "sqlAuthDisabled"
	CodeUnsupportedServer ErrorCode = "unsupportedServerVersion"
	CodeFileNotFound      ErrorCode = "fileNotFound"
	CodeNotADatabase      ErrorCode = "notADatabase"
	CodeSyntax            ErrorCode = "syntax"
	CodeQuery             ErrorCode = "query"
	CodeConflict          ErrorCode = "conflict"
	CodeNoKey             ErrorCode = "noKey"
)

// Error 是可直接顯示給使用者的錯誤：一句白話說明＋建議的下一步，
// 原始錯誤保留在 Err，供介面的「詳細資料」展開。
type Error struct {
	Code       ErrorCode
	Message    string // 白話說明（zh-TW）
	Suggestion string // 建議的下一步（zh-TW），可為空
	Err        error  // 原始錯誤
	Line       int    // 錯誤所在的原始指令碼行號，0 表示未知
	Hint       *Hint  // 白話說明（前端翻譯），沒有時為 nil
}

// MarshalJSON 讓 Wails 綁定把錯誤以結構化 JSON 傳給前端：
// {"code","message","suggestion","detail","line"}。
func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Code       ErrorCode `json:"code"`
		Message    string    `json:"message"`
		Suggestion string    `json:"suggestion,omitempty"`
		Detail     string    `json:"detail,omitempty"`
		Line       int       `json:"line,omitempty"`
		Hint       *Hint     `json:"hint,omitempty"`
	}{e.Code, e.Message, e.Suggestion, e.Detail(), e.Line, e.Hint})
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return fmt.Sprintf("%s: %v", e.Message, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Detail 回傳原始錯誤字串，供「詳細資料」使用。
func (e *Error) Detail() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

// NewError 建立使用者錯誤。
func NewError(code ErrorCode, message, suggestion string, err error) *Error {
	return &Error{Code: code, Message: message, Suggestion: suggestion, Err: err}
}

// ErrReadOnly 是唯讀連線擋下寫入時回傳的錯誤。
var ErrReadOnly = &Error{
	Code:       CodeReadOnly,
	Message:    "這是唯讀連線，不能執行會修改資料的語句。",
	Suggestion: "如需修改資料，請在連線設定中取消「唯讀」後重新連線。",
}

// AsUserError 把任意錯誤轉為 *Error；已是 *Error 則原樣回傳。
// context 取消轉為 CodeCanceled，其餘未知錯誤包成 CodeUnknown。
func AsUserError(err error) *Error {
	if err == nil {
		return nil
	}
	var ue *Error
	if errors.As(err, &ue) {
		return ue
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Code: CodeCanceled, Message: "查詢已取消。", Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{
			Code:       CodeCanceled,
			Message:    "執行逾時，查詢已中止。",
			Suggestion: "可在查詢選項中調高逾時，或縮小查詢範圍。",
			Err:        err,
		}
	}
	return &Error{Code: CodeUnknown, Message: "發生未預期的錯誤。", Suggestion: "請展開「詳細資料」查看原始訊息。", Err: err}
}

// ErrConflict：編輯回寫時影響列數 ≠ 1，表示資料已被其他人修改或刪除。
func ErrConflict(affected int64) *Error {
	return NewError(CodeConflict, "資料已被其他人修改，這筆變更沒有寫入。",
		fmt.Sprintf("預期影響 1 列，實際為 %d 列，已回滾。請重新整理後再修改。", affected), nil)
}
