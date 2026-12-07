package service

import (
	"context"

	"quill/internal/driver"
	"quill/internal/secret"
	"quill/internal/store"
)

// SavedConnection 是「連接到伺服器」下拉清單中的一筆連線。
type SavedConnection struct {
	store.Connection
	// HasPassword 表示系統認證管理員中存有密碼（對話框顯示「●●●●」，不回傳密碼本身）。
	HasPassword bool `json:"hasPassword"`
}

// ConnectionService 管理已儲存的連線：清單在本機設定資料庫，密碼在系統認證管理員。
type ConnectionService struct {
	store *store.Store
	query *QueryService
}

// NewConnectionService 建立服務。
func NewConnectionService(st *store.Store, q *QueryService) *ConnectionService {
	s := &ConnectionService{store: st, query: q}
	q.defaultOptions = s.defaultOptions
	return s
}

// savedFor 找出連線設定對應的已儲存連線（伺服器或檔案＋登入）。
func (s *ConnectionService) savedFor(ctx context.Context, cfg driver.ConnConfig) (store.Connection, bool) {
	server := cfg.Server
	if server == "" {
		server = cfg.FilePath
	}
	c, ok, err := s.store.FindConnectionFor(ctx, cfg.Driver, server, cfg.User)
	return c, ok && err == nil
}

func (s *ConnectionService) defaultOptions(ctx context.Context, cfg driver.ConnConfig) (driver.QueryOptions, bool) {
	c, ok := s.savedFor(ctx, cfg)
	if !ok {
		return driver.QueryOptions{}, false
	}
	o, ok, err := s.store.QueryOptions(ctx, c.ID)
	return o, ok && err == nil
}

// SaveDefaultQueryOptions 把查詢選項存為這個查詢視窗所用連線的預設值（之後連到這個連線時自動套用）；
// reset 為 true 時清除，回到預設值。
func (s *ConnectionService) SaveDefaultQueryOptions(ctx context.Context, windowID string, o driver.QueryOptions, reset bool) error {
	if err := o.Validate(); err != nil {
		return err
	}
	w, err := s.query.window(windowID)
	if err != nil {
		return err
	}
	w.mu.Lock()
	cfg := w.cfg
	w.mu.Unlock()
	c, ok := s.savedFor(ctx, cfg)
	if !ok {
		return driver.NewError(driver.CodeQuery, "這個連線不在已儲存的連線清單中，無法存為預設值。", "請從「連接到伺服器」重新連線一次，連線會加入清單。", nil)
	}
	var p *driver.QueryOptions
	if !reset {
		p = &o
	}
	if err := s.store.SetQueryOptions(ctx, c.ID, p); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// List 回傳已儲存的連線，最近使用的在前。
func (s *ConnectionService) List(ctx context.Context) ([]SavedConnection, error) {
	conns, err := s.store.Connections(ctx)
	if err != nil {
		return nil, driver.AsUserError(err)
	}
	out := make([]SavedConnection, len(conns))
	for i, c := range conns {
		out[i] = SavedConnection{Connection: c}
		if c.RememberPassword {
			_, ok, _ := secret.Get(ctx, c.ID)
			out[i].HasPassword = ok
		}
	}
	return out, nil
}

// Connect 依對話框的設定為查詢視窗連線。password 空白且勾選「記住密碼」時使用已存的密碼。
// 連線成功才儲存設定；「記住密碼」未勾選時刪除已存的密碼。
func (s *ConnectionService) Connect(ctx context.Context, windowID string, c store.Connection, password string) (ConnInfo, error) {
	if c.ID == "" {
		if existing, err := s.store.FindConnection(ctx, c); err == nil {
			c.ID = existing
		}
	}
	if password == "" && c.RememberPassword && c.ID != "" {
		if pw, ok, err := secret.Get(ctx, c.ID); err == nil && ok {
			password = pw
		}
	}
	info, err := s.query.connect(ctx, windowID, c.Config(password), c.Color)
	if err != nil {
		return ConnInfo{}, err
	}
	saved, err := s.store.SaveConnection(ctx, c)
	if err != nil {
		return info, nil // 連線已成功；清單存不進去不影響使用
	}
	if c.RememberPassword && password != "" {
		_ = secret.Set(ctx, saved.ID, password)
	} else if !c.RememberPassword {
		_ = secret.Delete(ctx, saved.ID)
	}
	return info, nil
}

// Reconnect 還原查詢視窗時重新連線：SQLite 直接開檔；MSSQL 找相同伺服器＋登入的已存連線，
// 用已記住的密碼（或 Windows 驗證）連線，再切到原本的資料庫。沒有可用的密碼時回傳錯誤，查詢視窗保持未連線。
func (s *ConnectionService) Reconnect(ctx context.Context, windowID, driverName, server, user, database string, readOnly bool) (ConnInfo, error) {
	c, ok, err := s.store.FindConnectionFor(ctx, driverName, server, user)
	if err != nil {
		return ConnInfo{}, driver.AsUserError(err)
	}
	var info ConnInfo
	switch {
	case ok:
		password := ""
		if c.RememberPassword {
			if pw, found, err := secret.Get(ctx, c.ID); err == nil && found {
				password = pw
			}
		}
		if c.Auth == driver.AuthSQL && password == "" {
			return ConnInfo{}, driver.NewError(driver.CodeLoginFailed, "沒有記住這個連線的密碼，請重新連線。", "", nil)
		}
		cfg := c.Config(password)
		cfg.ReadOnly = cfg.ReadOnly || readOnly
		info, err = s.query.connect(ctx, windowID, cfg, c.Color)
	case driverName == "sqlite":
		info, err = s.query.OpenFile(ctx, windowID, server, readOnly)
	default:
		return ConnInfo{}, driver.NewError(driver.CodeLoginFailed, "找不到這個連線的設定，請重新連線。", "", nil)
	}
	if err != nil {
		return ConnInfo{}, err
	}
	if database != "" && database != info.Database {
		if i, err := s.query.UseDatabase(ctx, windowID, database); err == nil {
			info = i
		}
	}
	return info, nil
}

// Delete 從清單移除連線並刪除其密碼。
func (s *ConnectionService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteConnection(ctx, id); err != nil {
		return driver.AsUserError(err)
	}
	return secret.Delete(ctx, id)
}

// ServiceShutdown 關閉本機設定資料庫（Wails 在程式結束時呼叫）。
func (s *ConnectionService) ServiceShutdown() error { return s.store.Close() }
