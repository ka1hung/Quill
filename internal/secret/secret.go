// Package secret 是密碼唯一的存取點：存在作業系統的認證管理員
// （Windows 認證管理員、macOS 鑰匙圈），不寫入本機 SQLite、log 或匯出檔。
package secret

import (
	"context"
	"errors"

	"github.com/zalando/go-keyring"

	"quill/internal/driver"
)

// service 是鑰匙圈中的服務名稱。
const service = "Quill"

// Set 儲存密碼。key 通常是連線的 ID。
func Set(ctx context.Context, key, password string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := keyring.Set(service, key, password); err != nil {
		return driver.NewError(driver.CodeUnknown, "無法把密碼存到系統的認證管理員。",
			"連線仍可使用，但下次需要重新輸入密碼。", err)
	}
	return nil
}

// Get 讀取密碼；沒有存過時 ok 為 false。
func Get(ctx context.Context, key string) (password string, ok bool, err error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	pw, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, driver.NewError(driver.CodeUnknown, "無法從系統的認證管理員讀取密碼。", "請重新輸入密碼。", err)
	}
	return pw, true, nil
}

// Delete 刪除密碼；本來就沒有時不算錯誤。
func Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := keyring.Delete(service, key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return driver.NewError(driver.CodeUnknown, "無法刪除系統認證管理員中的密碼。", "", err)
	}
	return nil
}

// UseMemoryBackend 改用記憶體中的儲存區（測試用）。
func UseMemoryBackend() { keyring.MockInit() }
