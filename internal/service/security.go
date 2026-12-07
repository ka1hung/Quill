package service

import (
	"context"

	"quill/internal/driver"
)

// 帳號管理（物件總管 › 安全性）。只有實作 driver.Security 的資料庫支援（目前是 MSSQL）。

func (e *ExplorerService) security(ctx context.Context, serverID string) (driver.Security, error) {
	sess, err := e.sessionFor(ctx, serverID)
	if err != nil {
		return nil, err
	}
	sec, ok := sess.(driver.Security)
	if !ok {
		return nil, driver.NewError(driver.CodeQuery, "這個資料庫沒有帳號管理功能。", "", nil)
	}
	return sec, nil
}

// secCall 取得 Security 後執行 f，錯誤一律轉為使用者看得懂的訊息。
func secCall[T any](ctx context.Context, e *ExplorerService, serverID string, f func(driver.Security) (T, error)) (T, error) {
	var zero T
	sec, err := e.security(ctx, serverID)
	if err != nil {
		return zero, err
	}
	v, err := f(sec)
	if err != nil {
		return zero, driver.AsUserError(err)
	}
	return v, nil
}

// Login 讀出登入屬性；name 為空時回傳「新增登入」的預設值。
func (e *ExplorerService) Login(ctx context.Context, serverID, name string) (*driver.Login, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (*driver.Login, error) { return s.Login(ctx, name) })
}

// SaveLogin 新增或修改登入（密碼只傳給資料庫，不會記錄）。
func (e *ExplorerService) SaveLogin(ctx context.Context, serverID string, c driver.LoginChange) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.SaveLogin(ctx, c) })
	return err
}

// LoginScript 回傳登入對話框的指令碼（密碼以範本參數代替）。
func (e *ExplorerService) LoginScript(ctx context.Context, serverID string, c driver.LoginChange) (string, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (string, error) { return s.LoginScript(ctx, c) })
}

func (e *ExplorerService) DropLogin(ctx context.Context, serverID, name string) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.DropLogin(ctx, name) })
	return err
}

// User 讀出資料庫使用者；name 為空時回傳「新增使用者」的預設值。
func (e *ExplorerService) User(ctx context.Context, serverID, database, name string) (*driver.DBUser, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (*driver.DBUser, error) { return s.User(ctx, database, name) })
}

func (e *ExplorerService) SaveUser(ctx context.Context, serverID string, c driver.UserChange) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.SaveUser(ctx, c) })
	return err
}

func (e *ExplorerService) UserScript(ctx context.Context, serverID string, c driver.UserChange) (string, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (string, error) { return s.UserScript(ctx, c) })
}

func (e *ExplorerService) DropUser(ctx context.Context, serverID, database, name string) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.DropUser(ctx, database, name) })
	return err
}

// Role 讀出資料庫角色；name 為空時回傳「新增資料庫角色」的預設值。
func (e *ExplorerService) Role(ctx context.Context, serverID, database, name string) (*driver.DBRole, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (*driver.DBRole, error) { return s.Role(ctx, database, name) })
}

func (e *ExplorerService) SaveRole(ctx context.Context, serverID string, c driver.RoleChange) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.SaveRole(ctx, c) })
	return err
}

func (e *ExplorerService) RoleScript(ctx context.Context, serverID string, c driver.RoleChange) (string, error) {
	return secCall(ctx, e, serverID, func(s driver.Security) (string, error) { return s.RoleScript(ctx, c) })
}

func (e *ExplorerService) DropRole(ctx context.Context, serverID, database, name string) error {
	_, err := secCall(ctx, e, serverID, func(s driver.Security) (struct{}, error) { return struct{}{}, s.DropRole(ctx, database, name) })
	return err
}
