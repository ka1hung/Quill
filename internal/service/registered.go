package service

import (
	"context"
	"errors"
	"strings"

	"quill/internal/driver"
	"quill/internal/store"
)

// RegisteredService 提供「已註冊的伺服器」（Ctrl+Alt+G）：依案場把連線分群組，雙擊即連線。
type RegisteredService struct {
	store *store.Store
	conns *ConnectionService
}

// NewRegisteredService 建立服務。
func NewRegisteredService(st *store.Store, conns *ConnectionService) *RegisteredService {
	return &RegisteredService{store: st, conns: conns}
}

// RegisteredServer 是畫面顯示用的一筆註冊（含連線的伺服器、登入與色彩；不含密碼）。
type RegisteredServer struct {
	store.Registration
	Driver   string `json:"driver"`
	Server   string `json:"server"`
	User     string `json:"user"`
	Color    string `json:"color"`
	ReadOnly bool   `json:"readOnly"`
}

// RegisteredTree 是已註冊的伺服器的群組與註冊。
type RegisteredTree struct {
	Groups  []string           `json:"groups"`
	Servers []RegisteredServer `json:"servers"`
}

func groupErr(err error, name string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrGroupExists) {
		return driver.NewError(driver.CodeQuery, "已經有名為「"+name+"」的伺服器群組。", "請換一個名稱。", err)
	}
	return driver.AsUserError(err)
}

func emptyName() error {
	return driver.NewError(driver.CodeQuery, "請輸入名稱。", "", nil)
}

// Tree 回傳群組與註冊。
func (s *RegisteredService) Tree(ctx context.Context) (RegisteredTree, error) {
	groups, err := s.store.ServerGroups(ctx)
	if err != nil {
		return RegisteredTree{}, driver.AsUserError(err)
	}
	regs, err := s.store.Registrations(ctx)
	if err != nil {
		return RegisteredTree{}, driver.AsUserError(err)
	}
	conns, err := s.store.Connections(ctx)
	if err != nil {
		return RegisteredTree{}, driver.AsUserError(err)
	}
	byID := make(map[string]store.Connection, len(conns))
	for _, c := range conns {
		byID[c.ID] = c
	}
	out := RegisteredTree{Groups: groups, Servers: make([]RegisteredServer, 0, len(regs))}
	for _, r := range regs {
		c := byID[r.ConnID]
		srv := c.Server
		if srv == "" {
			srv = c.FilePath
		}
		out.Servers = append(out.Servers, RegisteredServer{Registration: r, Driver: c.Driver, Server: srv, User: c.User, Color: c.Color, ReadOnly: c.ReadOnly})
	}
	return out, nil
}

// AddGroup 新增伺服器群組。
func (s *RegisteredService) AddGroup(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return emptyName()
	}
	return groupErr(s.store.AddServerGroup(ctx, name), name)
}

// RenameGroup 重新命名伺服器群組。
func (s *RegisteredService) RenameGroup(ctx context.Context, oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return emptyName()
	}
	return groupErr(s.store.RenameServerGroup(ctx, oldName, newName), newName)
}

// DeleteGroup 刪除伺服器群組與其中的註冊（已儲存的連線保留）。
func (s *RegisteredService) DeleteGroup(ctx context.Context, name string) error {
	if err := s.store.DeleteServerGroup(ctx, name); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// Register 新增或更新註冊。名稱空白時以伺服器名稱（或檔名）代替。
func (s *RegisteredService) Register(ctx context.Context, r store.Registration) (store.Registration, error) {
	c, ok, err := s.store.Connection(ctx, r.ConnID)
	if err != nil {
		return r, driver.AsUserError(err)
	}
	if !ok {
		return r, driver.NewError(driver.CodeQuery, "找不到這個連線。", "請先用「連接」連線一次，再註冊。", nil)
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		r.Name = c.Server
		if r.Name == "" {
			r.Name = c.FilePath
		}
	}
	out, err := s.store.PutRegistration(ctx, r)
	if err != nil {
		return r, driver.AsUserError(err)
	}
	return out, nil
}

// Unregister 移除註冊。
func (s *RegisteredService) Unregister(ctx context.Context, id string) error {
	if err := s.store.DeleteRegistration(ctx, id); err != nil {
		return driver.AsUserError(err)
	}
	return nil
}

// Connect 以註冊的連線設定為查詢視窗連線（雙擊已註冊的伺服器）。使用已記住的密碼；
// 沒有密碼時回傳錯誤，前端改開「連接到伺服器」對話框。
func (s *RegisteredService) Connect(ctx context.Context, windowID, id string) (ConnInfo, error) {
	r, ok, err := s.store.Registration(ctx, id)
	if err != nil {
		return ConnInfo{}, driver.AsUserError(err)
	}
	if !ok {
		return ConnInfo{}, driver.NewError(driver.CodeQuery, "這個註冊已不存在。", "", nil)
	}
	c, ok, err := s.store.Connection(ctx, r.ConnID)
	if err != nil {
		return ConnInfo{}, driver.AsUserError(err)
	}
	if !ok {
		return ConnInfo{}, driver.NewError(driver.CodeQuery, "找不到這個連線。", "請重新註冊。", nil)
	}
	return s.conns.Connect(ctx, windowID, c, "")
}
