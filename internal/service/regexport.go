package service

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"quill/internal/driver"
	"quill/internal/store"
)

// 已註冊的伺服器匯出／匯入（同 SSMS 已註冊的伺服器 › 工作 › 匯出／匯入）：
// 把群組與連線設定寫成檔案，帶到另一台電腦或分享給同事。檔案一律不含密碼；
// 預設也不含登入名稱（同 SSMS「不要在匯出檔中包含使用者名稱與密碼」預設勾選）。

// RegisteredFileFormat 是匯出檔的格式識別。
const RegisteredFileFormat = "quill-registered-servers"

// RegisteredFile 是匯出檔的內容。
type RegisteredFile struct {
	Format  string                 `json:"format"`
	Version int                    `json:"version"`
	Groups  []string               `json:"groups"`
	Servers []RegisteredFileServer `json:"servers"`
}

// RegisteredFileServer 是匯出檔中的一筆註冊與其連線設定（不含密碼）。
type RegisteredFileServer struct {
	Name                   string             `json:"name"`
	Group                  string             `json:"group,omitempty"`
	Driver                 string             `json:"driver"`
	Server                 string             `json:"server,omitempty"`
	FilePath               string             `json:"filePath,omitempty"`
	Auth                   driver.AuthMethod  `json:"auth,omitempty"`
	User                   string             `json:"user,omitempty"`
	Database               string             `json:"database,omitempty"`
	Encrypt                driver.EncryptMode `json:"encrypt,omitempty"`
	TrustServerCertificate bool               `json:"trustServerCertificate,omitempty"`
	ConnectTimeoutSec      int                `json:"connectTimeoutSec,omitempty"`
	Color                  string             `json:"color,omitempty"`
	ReadOnly               bool               `json:"readOnly,omitempty"`
}

// RegisteredImportResult 是匯入的結果。
type RegisteredImportResult struct {
	Groups  int `json:"groups"`  // 新增的群組數
	Servers int `json:"servers"` // 新增的註冊數
	Skipped int `json:"skipped"` // 已存在而略過的註冊數
}

// inGroup 判斷群組 g 是否在 root 之下（root 空白＝全部）。
func inGroup(g, root string) bool {
	return root == "" || strings.EqualFold(g, root)
}

// ExportRegistered 把群組 group（空白＝全部）中的註冊寫到 path。includeUser 為 false 時不寫登入名稱。
func (s *RegisteredService) ExportRegistered(ctx context.Context, group, path string, includeUser bool) (int, error) {
	groups, err := s.store.ServerGroups(ctx)
	if err != nil {
		return 0, driver.AsUserError(err)
	}
	regs, err := s.store.Registrations(ctx)
	if err != nil {
		return 0, driver.AsUserError(err)
	}
	conns, err := s.store.Connections(ctx)
	if err != nil {
		return 0, driver.AsUserError(err)
	}
	byID := make(map[string]store.Connection, len(conns))
	for _, c := range conns {
		byID[c.ID] = c
	}
	f := RegisteredFile{Format: RegisteredFileFormat, Version: 1, Groups: []string{}, Servers: []RegisteredFileServer{}}
	for _, g := range groups {
		if inGroup(g, group) {
			f.Groups = append(f.Groups, g)
		}
	}
	for _, r := range regs {
		c, ok := byID[r.ConnID]
		if !ok || !inGroup(r.Group, group) || (group != "" && r.Group == "") {
			continue
		}
		e := RegisteredFileServer{
			Name: r.Name, Group: r.Group, Driver: c.Driver, Server: c.Server, FilePath: c.FilePath, Auth: c.Auth,
			Database: c.Database, Encrypt: c.Encrypt, TrustServerCertificate: c.TrustServerCertificate,
			ConnectTimeoutSec: c.ConnectTimeoutSec, Color: c.Color, ReadOnly: c.ReadOnly,
		}
		if includeUser {
			e.User = c.User
		}
		f.Servers = append(f.Servers, e)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return 0, driver.AsUserError(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return 0, driver.NewError(driver.CodeFileNotFound, "無法寫入檔案："+path, "請確認資料夾存在且有寫入權限。", err)
	}
	return len(f.Servers), nil
}

// ImportRegistered 從 path 匯入群組與註冊，放到 intoGroup 之下（空白＝依檔案中的群組）。
// 已有相同伺服器＋驗證＋登入的連線時沿用（不覆蓋本機的設定與記住的密碼）；同群組已有同名註冊時略過。
func (s *RegisteredService) ImportRegistered(ctx context.Context, path, intoGroup string) (RegisteredImportResult, error) {
	var res RegisteredImportResult
	b, err := os.ReadFile(path)
	if err != nil {
		return res, driver.NewError(driver.CodeFileNotFound, "無法讀取檔案："+path, "", err)
	}
	var f RegisteredFile
	if err := json.Unmarshal(b, &f); err != nil || f.Format != RegisteredFileFormat {
		return res, driver.NewError(driver.CodeQuery, "這不是 Quill 匯出的已註冊伺服器檔案。", "請選擇以「匯出」產生的 .quillservers 檔案。", err)
	}
	if f.Version > 1 {
		return res, driver.NewError(driver.CodeQuery, "這個檔案是較新版本的 Quill 匯出的。", "請先更新 Quill 再匯入。", nil)
	}
	groups, err := s.store.ServerGroups(ctx)
	if err != nil {
		return res, driver.AsUserError(err)
	}
	have := map[string]string{} // 小寫 → 實際名稱
	for _, g := range groups {
		have[strings.ToLower(g)] = g
	}
	ensure := func(g string) (string, error) {
		g = strings.TrimSpace(g)
		if g == "" {
			return "", nil
		}
		if n, ok := have[strings.ToLower(g)]; ok {
			return n, nil
		}
		if err := s.store.AddServerGroup(ctx, g); err != nil {
			return "", err
		}
		have[strings.ToLower(g)] = g
		res.Groups++
		return g, nil
	}
	target := func(g string) string {
		if intoGroup != "" {
			return intoGroup
		}
		return g
	}
	for _, g := range f.Groups {
		if _, err := ensure(target(g)); err != nil {
			return res, groupErr(err, g)
		}
	}
	regs, err := s.store.Registrations(ctx)
	if err != nil {
		return res, driver.AsUserError(err)
	}
	for _, e := range f.Servers {
		if e.Driver != "sqlite" && e.Driver != "mssql" {
			continue
		}
		g, err := ensure(target(e.Group))
		if err != nil {
			return res, groupErr(err, e.Group)
		}
		// 同群組已有同名的註冊：略過（不重複建立）
		dup := false
		for _, r := range regs {
			if strings.EqualFold(r.Group, g) && r.Name == e.Name {
				dup = true
				break
			}
		}
		if dup {
			res.Skipped++
			continue
		}
		c := store.Connection{
			Name: e.Name, Driver: e.Driver, Server: e.Server, FilePath: e.FilePath, Auth: e.Auth, User: e.User,
			Database: e.Database, Encrypt: e.Encrypt, TrustServerCertificate: e.TrustServerCertificate,
			ConnectTimeoutSec: e.ConnectTimeoutSec, Color: e.Color, ReadOnly: e.ReadOnly,
		}
		id, err := s.store.FindConnection(ctx, c)
		if err != nil {
			return res, driver.AsUserError(err)
		}
		if id == "" && c.User == "" {
			// 匯出檔不含登入名稱：沿用本機連到同一台伺服器的連線（已有登入與記住的密碼）
			conns, err := s.store.Connections(ctx)
			if err != nil {
				return res, driver.AsUserError(err)
			}
			for _, x := range conns {
				if x.Driver == c.Driver && x.Auth == c.Auth && strings.EqualFold(x.Server, c.Server) && strings.EqualFold(x.FilePath, c.FilePath) {
					id = x.ID
					break
				}
			}
		}
		if id == "" {
			saved, err := s.store.SaveConnection(ctx, c)
			if err != nil {
				return res, driver.AsUserError(err)
			}
			id = saved.ID
		}
		r, err := s.store.PutRegistration(ctx, store.Registration{ConnID: id, Name: e.Name, Group: g})
		if err != nil {
			return res, driver.AsUserError(err)
		}
		regs = append(regs, r)
		res.Servers++
	}
	return res, nil
}
