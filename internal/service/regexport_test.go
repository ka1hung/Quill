package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quill/internal/secret"
	"quill/internal/store"
)

func TestRegisteredExportImport(t *testing.T) {
	secret.UseMemoryBackend()
	ctx := context.Background()
	dir := t.TempDir()
	open := func(name string) (*store.Store, *RegisteredService, *ConnectionService) {
		st, err := store.Open(ctx, filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		q := NewQueryService(newRecorder())
		t.Cleanup(func() { q.ServiceShutdown() })
		cs := NewConnectionService(st, q)
		return st, NewRegisteredService(st, cs), cs
	}

	// 來源：一個群組內有 MSSQL 連線（記住密碼），一個最上層 SQLite
	src, rs, _ := open("a.db")
	mc, err := src.SaveConnection(ctx, store.Connection{Driver: "mssql", Server: "10.0.0.5", Auth: "sql", User: "sa", Database: "ERP", Color: "#ff0000", RememberPassword: true})
	if err != nil {
		t.Fatal(err)
	}
	secret.Set(ctx, mc.ID, "p@ss")
	lc, _ := src.SaveConnection(ctx, store.Connection{Driver: "sqlite", FilePath: `C:\data\site.db`, ReadOnly: true})
	rs.AddGroup(ctx, "台北案場")
	rs.Register(ctx, store.Registration{ConnID: mc.ID, Name: "台北 ERP", Group: "台北案場"})
	rs.Register(ctx, store.Registration{ConnID: lc.ID, Name: "本機"})

	path := filepath.Join(dir, "servers.quillservers")
	n, err := rs.ExportRegistered(ctx, "", path, false)
	if err != nil || n != 2 {
		t.Fatalf("export = %d %v", n, err)
	}
	b, _ := os.ReadFile(path)
	text := string(b)
	if strings.Contains(text, "p@ss") || strings.Contains(text, `"sa"`) || strings.Contains(strings.ToLower(text), "password") {
		t.Fatalf("export leaks credentials:\n%s", text)
	}
	if !strings.Contains(text, "台北 ERP") || !strings.Contains(text, "#ff0000") {
		t.Fatalf("export = %s", text)
	}
	// 只匯出一個群組；含登入名稱
	if n, _ := rs.ExportRegistered(ctx, "台北案場", path+"2", true); n != 1 {
		t.Errorf("group export = %d", n)
	}
	b2, _ := os.ReadFile(path + "2")
	if !strings.Contains(string(b2), `"user": "sa"`) || strings.Contains(string(b2), "site.db") {
		t.Errorf("group export = %s", b2)
	}

	// 匯入到另一台：建立群組、連線與註冊
	dst, rd, _ := open("b.db")
	res, err := rd.ImportRegistered(ctx, path, "")
	if err != nil || res.Groups != 1 || res.Servers != 2 || res.Skipped != 0 {
		t.Fatalf("import = %+v %v", res, err)
	}
	tree, _ := rd.Tree(ctx)
	if len(tree.Groups) != 1 || len(tree.Servers) != 2 {
		t.Fatalf("tree = %+v", tree)
	}
	for _, s := range tree.Servers {
		if s.Name == "台北 ERP" && (s.Group != "台北案場" || s.Server != "10.0.0.5" || s.Color != "#ff0000") {
			t.Errorf("imported = %+v", s)
		}
		if s.Name == "本機" && !s.ReadOnly {
			t.Errorf("imported sqlite = %+v", s)
		}
	}
	// 再匯入一次：全部略過
	if res, err := rd.ImportRegistered(ctx, path, ""); err != nil || res.Servers != 0 || res.Skipped != 2 {
		t.Errorf("re-import = %+v %v", res, err)
	}
	// 匯入到指定群組
	if res, err := rd.ImportRegistered(ctx, path, "新竹"); err != nil || res.Groups != 1 || res.Servers != 2 {
		t.Errorf("into group = %+v %v", res, err)
	}
	// 已有的連線不被覆蓋（例如本機記住密碼的設定）
	own, _ := dst.SaveConnection(ctx, store.Connection{Driver: "mssql", Server: "10.9.9.9", Auth: "sql", User: "u", RememberPassword: true})
	os.WriteFile(path+"3", []byte(`{"format":"quill-registered-servers","version":1,"groups":[],"servers":[{"name":"x","driver":"mssql","server":"10.9.9.9","auth":"sql","user":"u"}]}`), 0o644)
	if _, err := rd.ImportRegistered(ctx, path+"3", ""); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := dst.Connection(ctx, own.ID); !c.RememberPassword {
		t.Error("existing connection was overwritten")
	}
	// 匯回原本的電腦（檔案不含登入名稱）：同群組同名略過，不重複建立連線
	before, _ := src.Connections(ctx)
	if res, err := rs.ImportRegistered(ctx, path, ""); err != nil || res.Servers != 0 || res.Skipped != 2 {
		t.Errorf("import back = %+v %v", res, err)
	}
	// 換一個群組：沿用同一台伺服器的現有連線（有登入名稱）
	if res, err := rs.ImportRegistered(ctx, path, "備份"); err != nil || res.Servers != 2 {
		t.Errorf("import other group = %+v %v", res, err)
	}
	if after, _ := src.Connections(ctx); len(after) != len(before) {
		t.Errorf("connections %d → %d", len(before), len(after))
	}
	// 不是匯出檔
	os.WriteFile(path+"4", []byte(`{"a":1}`), 0o644)
	if _, err := rd.ImportRegistered(ctx, path+"4", ""); err == nil {
		t.Error("foreign file accepted")
	}
}
