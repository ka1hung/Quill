//go:build integration

package mssql

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"quill/internal/driver"
)

// 帳號管理驗收：新增 SQL 登入 → 對應到資料庫並給 db_datareader → 用新帳號連線只能讀。
func TestIntegrationSecurity(t *testing.T) {
	cfg := testConfig(t)
	s := open(t, cfg)
	ctx := context.Background()
	const login = "QuillSecTest"
	// 名稱含 ] 與單引號、密碼含單引號：確認伺服器端組語句的跳脫正確
	const user = "Quill]User'"
	const pwd = "Qu!ll'Pass#2026"
	cleanup := func() {
		run(t, s, `IF DB_ID('QuillTest') IS NULL CREATE DATABASE QuillTest
GO
USE QuillTest
IF USER_ID(N'Quill]User''') IS NOT NULL DROP USER [Quill]]User']
IF DATABASE_PRINCIPAL_ID(N'QuillRole') IS NOT NULL DROP ROLE QuillRole
IF OBJECT_ID('dbo.sec_t') IS NULL CREATE TABLE dbo.sec_t (id int)
USE master
IF SUSER_ID(N'QuillSecTest') IS NOT NULL DROP LOGIN QuillSecTest`)
	}
	cleanup()
	t.Cleanup(cleanup)

	def, err := s.Login(ctx, "")
	if err != nil || def.Type != driver.LoginWindows || !slices.ContainsFunc(def.Mappings, func(m driver.LoginMapping) bool { return m.Database == "QuillTest" }) {
		t.Fatalf("new login defaults = %+v %v", def, err)
	}
	change := driver.LoginChange{
		New: true, Name: login, Type: driver.LoginSQL, Password: pwd, CheckPolicy: true, DefaultDatabase: "QuillTest",
		ServerRoles: []string{"public"},
		Mappings: []driver.LoginMapping{{Database: "QuillTest", Mapped: true, User: user, DefaultSchema: "dbo",
			Roles: []driver.RoleMembership{{Name: "db_datareader", Member: true}}}},
	}
	script, err := s.LoginScript(ctx, change)
	if err != nil || strings.Contains(script, pwd) || !strings.Contains(script, "CREATE LOGIN [QuillSecTest] WITH PASSWORD="+passwordPlaceholder) ||
		!strings.Contains(script, "USE [QuillTest]\nGO\n\nCREATE USER [Quill]]User'] FOR LOGIN [QuillSecTest] WITH DEFAULT_SCHEMA=[dbo]") ||
		!strings.Contains(script, "ALTER ROLE [db_datareader] ADD MEMBER [Quill]]User']") {
		t.Fatalf("login script = %q %v", script, err)
	}
	if err := s.SaveLogin(ctx, change); err != nil {
		t.Fatal(err)
	}

	// 用新帳號連線：能讀、不能寫
	other := open(t, driver.ConnConfig{Driver: "mssql", Server: cfg.Server, User: login, Password: pwd, TrustServerCertificate: true})
	if db, err := other.CurrentDatabase(ctx); err != nil || db != "QuillTest" {
		t.Fatalf("default database = %q %v", db, err)
	}
	if out := run(t, other, "SELECT COUNT(*) FROM dbo.sec_t"); len(out.rows) != 1 {
		t.Errorf("read as new login: %+v", out.msgs)
	}
	if out := run(t, other, "INSERT dbo.sec_t VALUES (1)"); !slices.ContainsFunc(out.msgs, func(m driver.Message) bool { return m.Kind == "error" }) {
		t.Errorf("write as db_datareader should fail: %+v", out.msgs)
	}
	other.Close()

	// 讀回設定
	got, err := s.Login(ctx, login)
	if err != nil || got.DefaultDatabase != "QuillTest" || !got.CheckPolicy || got.Disabled {
		t.Fatalf("login = %+v %v", got, err)
	}
	var mapping driver.LoginMapping
	for _, m := range got.Mappings {
		if m.Database == "QuillTest" {
			mapping = m
		}
	}
	if !mapping.Mapped || mapping.User != user || !slices.Contains(members(mapping.Roles), "db_datareader") || !slices.Contains(members(mapping.Roles), "public") {
		t.Fatalf("mapping = %+v", mapping)
	}

	// 修改：改密碼、停用、加 dbcreator、改成 db_datawriter
	mapping.Roles = []driver.RoleMembership{{Name: "db_datawriter", Member: true}}
	upd := driver.LoginChange{Name: login, SetPassword: true, Password: "N3w'Pass#2026", CheckPolicy: true, DefaultDatabase: "QuillTest",
		Disabled: true, ServerRoles: []string{"public", "dbcreator"}, Mappings: []driver.LoginMapping{mapping}}
	if err := s.SaveLogin(ctx, upd); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Login(ctx, login)
	for _, m := range got.Mappings {
		if m.Database == "QuillTest" {
			mapping = m
		}
	}
	if !got.Disabled || !slices.Contains(members(got.ServerRoles), "dbcreator") || slices.Contains(members(mapping.Roles), "db_datareader") ||
		!slices.Contains(members(mapping.Roles), "db_datawriter") {
		t.Fatalf("after update = %+v / %+v", got, mapping)
	}
	// 物件總管：停用的登入有標示
	logins, err := s.ListObjects(ctx, driver.ObjectRef{Kind: driver.KindFolder, Folder: driver.FolderLogins})
	if err != nil || !slices.ContainsFunc(logins, func(o driver.Object) bool { return o.Label == login && o.Disabled && o.Ref.Kind == driver.KindLogin }) {
		t.Fatalf("logins = %+v %v", logins, err)
	}

	// 資料庫角色：新增並加入成員
	if err := s.SaveRole(ctx, driver.RoleChange{Database: "QuillTest", New: true, Name: "QuillRole", Members: []string{user}}); err != nil {
		t.Fatal(err)
	}
	role, err := s.Role(ctx, "QuillTest", "QuillRole")
	if err != nil || role.Owner != "dbo" || !slices.Contains(members(role.Members), user) {
		t.Fatalf("role = %+v %v", role, err)
	}
	u, err := s.User(ctx, "QuillTest", user)
	if err != nil || u.Type != driver.UserWithLogin || u.Login != login || !slices.Contains(members(u.Roles), "QuillRole") {
		t.Fatalf("user = %+v %v", u, err)
	}
	// 使用者對話框：移除所有角色
	if err := s.SaveUser(ctx, driver.UserChange{Database: "QuillTest", Name: user, DefaultSchema: "dbo"}); err != nil {
		t.Fatal(err)
	}
	if u, _ = s.User(ctx, "QuillTest", user); len(members(u.Roles)) != 1 { // 只剩 public
		t.Fatalf("roles after clear = %+v", u.Roles)
	}

	// 編寫為：產生的指令碼可執行（先刪再用指令碼重建）
	us, err := s.Script(ctx, driver.ObjectRef{Kind: driver.KindUser, Database: "QuillTest", Name: user}, driver.ScriptDropCreate)
	if err != nil || strings.Count(us, "USE [QuillTest]") != 1 || !strings.Contains(us, "DROP USER [Quill]]User']") {
		t.Fatalf("user drop and create = %q %v", us, err)
	}
	runOK(t, s, us)
	ls, err := s.Script(ctx, driver.ObjectRef{Kind: driver.KindLogin, Name: "sa"}, driver.ScriptCreate)
	if err != nil || !strings.Contains(ls, "CREATE LOGIN [sa] WITH PASSWORD="+passwordPlaceholder) {
		t.Fatalf("sa create script = %q %v", ls, err)
	}

	// 規則檢查與唯讀
	if err := s.SaveLogin(ctx, driver.LoginChange{New: true, Name: "x", Password: "x", MustChange: true}); err == nil {
		t.Error("MUST_CHANGE without policy should be rejected")
	}
	ro := open(t, driver.ConnConfig{Driver: "mssql", Server: cfg.Server, User: cfg.User, Password: cfg.Password, TrustServerCertificate: true, ReadOnly: true})
	var ue *driver.Error
	if err := ro.DropLogin(ctx, login); !errors.As(err, &ue) || ue.Code != driver.CodeReadOnly {
		t.Errorf("read-only drop login: %v", err)
	}
	ro.Close()

	// 刪除
	if err := s.DropRole(ctx, "QuillTest", "QuillRole"); err != nil {
		t.Fatal(err)
	}
	// 擁有結構描述的使用者不能刪：白話訊息列出結構描述
	runOK(t, s, "USE [QuillTest];\nGO\nCREATE SCHEMA [QuillOwned] AUTHORIZATION [Quill]]User'];\nGO\nUSE [master];")
	if err := s.DropUser(ctx, "QuillTest", user); !errors.As(err, &ue) || !strings.Contains(ue.Message, "QuillOwned") {
		t.Errorf("drop schema owner: %v", err)
	}
	runOK(t, s, "USE [QuillTest];\nGO\nDROP SCHEMA [QuillOwned];\nGO\nUSE [master];")
	if err := s.DropUser(ctx, "QuillTest", user); err != nil {
		t.Fatal(err)
	}
	if err := s.DropLogin(ctx, login); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, login); err == nil {
		t.Error("login should be gone")
	}
}
