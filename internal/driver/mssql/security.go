package mssql

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"quill/internal/driver"
)

// 帳號管理（登入、資料庫使用者、資料庫角色）。
//
// CREATE LOGIN／ALTER ROLE 等 DDL 不接受參數，所以每個動作是一個 secStep：
// expr 是在伺服器端以 QUOTENAME 與參數組出語句的 T-SQL 運算式（Go 端不拼接任何名稱或密碼），
// script 是給使用者看的同義指令碼（密碼以範本參數代替，不含真正的密碼）。

var _ driver.Security = (*Session)(nil)

const passwordPlaceholder = "N'<password, sysname,>'"

type secStep struct {
	db     string // 在哪個資料庫執行；空字串＝伺服器層級
	script string
	expr   string
	args   []any
}

// pwdExpr 把 @pwd 參數變成 N'…' 常值（單引號加倍）；在伺服器端組成，密碼不經過 Go 字串拼接。
const pwdExpr = `N'N''' + REPLACE(@pwd, N'''', N'''''') + N''''`

func onOff(b bool) string {
	if b {
		return "ON"
	}
	return "OFF"
}

// dynExec 執行一個 secStep：@sql 由 expr 在伺服器端組成後以 sp_executesql 執行；
// db 不為空時用 [db].sys.sp_executesql 在該資料庫中執行。
func (s *Session) dynExec(ctx context.Context, st secStep) error {
	q := "DECLARE @sql nvarchar(max) = " + st.expr + ";\n"
	args := st.args
	if st.db == "" {
		q += "EXEC sys.sp_executesql @sql;"
	} else {
		q += "DECLARE @proc nvarchar(400) = QUOTENAME(@dbname) + N'.sys.sp_executesql';\nEXEC @proc @sql;"
		args = append(slices.Clone(args), sql.Named("dbname", st.db))
	}
	_, err := s.db.ExecContext(ctx, q, args...)
	return err
}

func (s *Session) runSteps(ctx context.Context, steps []secStep) error {
	if s.readOnly {
		return driver.ErrReadOnly
	}
	for _, st := range steps {
		if err := s.dynExec(ctx, st); err != nil {
			return s.execErr(ctx, err, driver.Statement{Text: st.script, StartLine: 1})
		}
	}
	return nil
}

// stepsScript 把步驟組成指令碼（依資料庫加上 USE，每個語句後加 GO，同 SSMS）。
func stepsScript(steps []secStep) string {
	var b strings.Builder
	cur := ""
	for i, st := range steps {
		db := st.db
		if db == "" {
			db = "master"
		}
		if i == 0 || db != cur {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString("USE " + QuoteIdent(db) + "\nGO\n\n")
			cur = db
		}
		b.WriteString(st.script + "\nGO\n")
	}
	return b.String()
}

func notFound(what string) error {
	return driver.NewError(driver.CodeQuery, "找不到這個"+what+"（可能已被刪除或改名）。", "請重新整理物件總管。", nil)
}

func scanRoles(rows *sql.Rows) ([]driver.RoleMembership, error) {
	defer rows.Close()
	out := []driver.RoleMembership{}
	for rows.Next() {
		var r driver.RoleMembership
		if err := rows.Scan(&r.Name, &r.Member); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func members(rs []driver.RoleMembership) []string {
	var out []string
	for _, r := range rs {
		if r.Member {
			out = append(out, r.Name)
		}
	}
	return out
}

// diff 回傳要加入與要移除的項目（public 一律略過：每個登入／使用者都是成員，不能變更）。
func diff(cur, want []string) (add, drop []string) {
	for _, w := range want {
		if w != "public" && !slices.Contains(cur, w) {
			add = append(add, w)
		}
	}
	for _, c := range cur {
		if c != "public" && !slices.Contains(want, c) {
			drop = append(drop, c)
		}
	}
	return add, drop
}

// ---------- 登入 ----------

func loginType(t string) string {
	switch strings.TrimSpace(t) {
	case "S":
		return driver.LoginSQL
	case "U":
		return driver.LoginWindows
	case "G":
		return driver.LoginWindowsGroup
	}
	return driver.LoginOther
}

// Login 讀出登入的設定、伺服器角色與各資料庫的使用者對應；name 為空時回傳新增登入的預設值。
func (s *Session) Login(ctx context.Context, name string) (*driver.Login, error) {
	l := &driver.Login{Name: name, Type: driver.LoginWindows, DefaultDatabase: "master", CheckPolicy: true}
	if name != "" {
		var typ string
		err := s.db.QueryRowContext(ctx, `SELECT p.type, p.is_disabled, ISNULL(p.default_database_name, N'master'),
			ISNULL(l.is_policy_checked, 0), ISNULL(l.is_expiration_checked, 0)
			FROM sys.server_principals p LEFT JOIN sys.sql_logins l ON l.principal_id = p.principal_id
			WHERE p.name = @name AND p.type IN ('S', 'U', 'G', 'C', 'K')`, sql.Named("name", name)).
			Scan(&typ, &l.Disabled, &l.DefaultDatabase, &l.CheckPolicy, &l.CheckExpiration)
		if err == sql.ErrNoRows {
			return nil, notFound("登入")
		}
		if err != nil {
			return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		l.Type = loginType(typ)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.name, CAST(CASE WHEN r.name = N'public' OR EXISTS (
			SELECT 1 FROM sys.server_role_members m JOIN sys.server_principals mp ON mp.principal_id = m.member_principal_id
			WHERE m.role_principal_id = r.principal_id AND mp.name = @name) THEN 1 ELSE 0 END AS bit)
		FROM sys.server_principals r WHERE r.type = 'R' ORDER BY r.name`, sql.Named("name", name))
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if l.ServerRoles, err = scanRoles(rows); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	dbs, err := s.onlineDatabases(ctx)
	if err != nil {
		return nil, err
	}
	l.Mappings = []driver.LoginMapping{}
	for _, db := range dbs {
		m, err := s.loginMapping(ctx, db, name)
		if err != nil {
			continue // 沒有權限讀取的資料庫略過（同 SSMS 只列出可存取的資料庫）
		}
		l.Mappings = append(l.Mappings, m)
	}
	return l, nil
}

func (s *Session) onlineDatabases(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sys.databases WHERE state = 0 AND HAS_DBACCESS(name) = 1 ORDER BY name`)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	dbs, err := scanStrings(rows)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return dbs, nil
}

// loginMapping 讀出登入在一個資料庫的使用者與角色（資料庫名稱只能以識別碼引用；登入名稱走參數）。
func (s *Session) loginMapping(ctx context.Context, db, login string) (driver.LoginMapping, error) {
	m := driver.LoginMapping{Database: db}
	rows, err := s.db.QueryContext(ctx, `DECLARE @uid int, @uname sysname, @schema sysname;
		SELECT @uid = principal_id, @uname = name, @schema = default_schema_name
		  FROM `+cat(db)+`database_principals WHERE sid = SUSER_SID(@login) AND type IN ('S', 'U', 'G');
		SELECT ISNULL(@uname, N''), ISNULL(@schema, N''), r.name,
		       CAST(CASE WHEN m.member_principal_id IS NULL THEN 0 ELSE 1 END AS bit)
		  FROM `+cat(db)+`database_principals r
		  LEFT JOIN `+cat(db)+`database_role_members m ON m.role_principal_id = r.principal_id AND m.member_principal_id = @uid
		 WHERE r.type = 'R' ORDER BY r.name`, sql.Named("login", login))
	if err != nil {
		return m, err
	}
	defer rows.Close()
	m.Roles = []driver.RoleMembership{}
	for rows.Next() {
		var r driver.RoleMembership
		if err := rows.Scan(&m.User, &m.DefaultSchema, &r.Name, &r.Member); err != nil {
			return m, err
		}
		m.Roles = append(m.Roles, r)
	}
	m.Mapped = m.User != ""
	for i := range m.Roles {
		if m.Roles[i].Name == "public" {
			m.Roles[i].Member = m.Mapped
		}
	}
	return m, rows.Err()
}

func (s *Session) loginSteps(ctx context.Context, c driver.LoginChange) ([]secStep, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, driver.NewError(driver.CodeQuery, "請輸入登入名稱。", "", nil)
	}
	if c.New && c.Type == "" {
		c.Type = driver.LoginSQL
	}
	cur := &driver.Login{Type: c.Type}
	if !c.New {
		var err error
		if cur, err = s.Login(ctx, c.Name); err != nil {
			return nil, err
		}
	}
	isSQL := cur.Type == driver.LoginSQL
	if isSQL {
		if c.CheckExpiration && !c.CheckPolicy {
			return nil, driver.NewError(driver.CodeQuery, "「強制執行密碼逾期」需要同時勾選「強制執行密碼原則」。", "", nil)
		}
		if c.MustChange && !c.CheckExpiration {
			return nil, driver.NewError(driver.CodeQuery, "「使用者必須在下次登入時變更密碼」需要同時勾選「強制執行密碼原則」與「強制執行密碼逾期」。", "", nil)
		}
	}
	if c.DefaultDatabase == "" {
		c.DefaultDatabase = "master"
	}
	name := QuoteIdent(c.Name)
	nameArg := sql.Named("name", c.Name)
	dbArg := sql.Named("db", c.DefaultDatabase)
	var steps []secStep
	mustScript, mustExpr := "", `N''`
	if c.MustChange {
		mustScript, mustExpr = " MUST_CHANGE", `N' MUST_CHANGE'`
	}
	optsScript := ", DEFAULT_DATABASE=" + QuoteIdent(c.DefaultDatabase) + ", CHECK_EXPIRATION=" + onOff(c.CheckExpiration) + ", CHECK_POLICY=" + onOff(c.CheckPolicy)
	optsExpr := `N', DEFAULT_DATABASE = ' + QUOTENAME(@db) + N', CHECK_EXPIRATION = ' + @exp + N', CHECK_POLICY = ' + @pol`
	optArgs := []any{nameArg, dbArg, sql.Named("exp", onOff(c.CheckExpiration)), sql.Named("pol", onOff(c.CheckPolicy))}

	switch {
	case c.New && isSQL:
		if c.Password == "" {
			return nil, driver.NewError(driver.CodeQuery, "請輸入密碼。", "", nil)
		}
		steps = append(steps, secStep{
			script: "CREATE LOGIN " + name + " WITH PASSWORD=" + passwordPlaceholder + mustScript + optsScript,
			expr:   `N'CREATE LOGIN ' + QUOTENAME(@name) + N' WITH PASSWORD = ' + ` + pwdExpr + ` + ` + mustExpr + ` + ` + optsExpr,
			args:   append(optArgs, sql.Named("pwd", c.Password)),
		})
	case c.New:
		steps = append(steps, secStep{
			script: "CREATE LOGIN " + name + " FROM WINDOWS WITH DEFAULT_DATABASE=" + QuoteIdent(c.DefaultDatabase),
			expr:   `N'CREATE LOGIN ' + QUOTENAME(@name) + N' FROM WINDOWS WITH DEFAULT_DATABASE = ' + QUOTENAME(@db)`,
			args:   []any{nameArg, dbArg},
		})
	default:
		if isSQL {
			// 關閉原則時先關逾期；開啟時先開原則（CHECK_EXPIRATION 不能在 CHECK_POLICY 關閉時開啟）
			if c.CheckPolicy != cur.CheckPolicy || c.CheckExpiration != cur.CheckExpiration || c.DefaultDatabase != cur.DefaultDatabase {
				steps = append(steps, secStep{
					script: "ALTER LOGIN " + name + " WITH " + strings.TrimPrefix(optsScript, ", "),
					expr:   `N'ALTER LOGIN ' + QUOTENAME(@name) + N' WITH ' + STUFF(` + optsExpr + `, 1, 2, N'')`,
					args:   optArgs,
				})
			}
			if c.SetPassword {
				steps = append(steps, secStep{
					script: "ALTER LOGIN " + name + " WITH PASSWORD=" + passwordPlaceholder + mustScript,
					expr:   `N'ALTER LOGIN ' + QUOTENAME(@name) + N' WITH PASSWORD = ' + ` + pwdExpr + ` + ` + mustExpr,
					args:   []any{nameArg, sql.Named("pwd", c.Password)},
				})
			}
		} else if c.DefaultDatabase != cur.DefaultDatabase {
			steps = append(steps, secStep{
				script: "ALTER LOGIN " + name + " WITH DEFAULT_DATABASE=" + QuoteIdent(c.DefaultDatabase),
				expr:   `N'ALTER LOGIN ' + QUOTENAME(@name) + N' WITH DEFAULT_DATABASE = ' + QUOTENAME(@db)`,
				args:   []any{nameArg, dbArg},
			})
		}
	}
	if c.Disabled != cur.Disabled || (c.New && c.Disabled) {
		word := "ENABLE"
		if c.Disabled {
			word = "DISABLE"
		}
		steps = append(steps, secStep{
			script: "ALTER LOGIN " + name + " " + word,
			expr:   `N'ALTER LOGIN ' + QUOTENAME(@name) + N' ` + word + `'`,
			args:   []any{nameArg},
		})
	}
	add, drop := diff(members(cur.ServerRoles), c.ServerRoles)
	for _, r := range add {
		steps = append(steps, roleMemberStep("", "SERVER ROLE", r, c.Name, true))
	}
	for _, r := range drop {
		steps = append(steps, roleMemberStep("", "SERVER ROLE", r, c.Name, false))
	}
	for _, want := range c.Mappings {
		var was driver.LoginMapping
		for _, m := range cur.Mappings {
			if m.Database == want.Database {
				was = m
			}
		}
		steps = append(steps, mappingSteps(c.Name, was, want)...)
	}
	return steps, nil
}

// roleMemberStep 產生 ALTER [SERVER] ROLE [r] ADD|DROP MEMBER [m]。
func roleMemberStep(db, word, role, member string, add bool) secStep {
	verb := "DROP"
	if add {
		verb = "ADD"
	}
	return secStep{
		db:     db,
		script: "ALTER " + word + " " + QuoteIdent(role) + " " + verb + " MEMBER " + QuoteIdent(member),
		expr:   `N'ALTER ` + word + ` ' + QUOTENAME(@role) + N' ` + verb + ` MEMBER ' + QUOTENAME(@member)`,
		args:   []any{sql.Named("role", role), sql.Named("member", member)},
	}
}

// schemaClause 是可省略的 WITH DEFAULT_SCHEMA。
func schemaClause(schema string) (script, expr string) {
	if schema == "" {
		return "", `N''`
	}
	return " WITH DEFAULT_SCHEMA=" + QuoteIdent(schema), `N' WITH DEFAULT_SCHEMA = ' + QUOTENAME(@schema)`
}

// mappingSteps 比對登入在一個資料庫的對應：建立／刪除／改名使用者、預設結構描述、角色成員。
func mappingSteps(login string, was, want driver.LoginMapping) []secStep {
	db := want.Database
	user := want.User
	if user == "" {
		user = login
	}
	var steps []secStep
	switch {
	case !want.Mapped && was.Mapped:
		if was.User != "dbo" {
			steps = append(steps, secStep{db: db, script: "DROP USER " + QuoteIdent(was.User),
				expr: `N'DROP USER ' + QUOTENAME(@user)`, args: []any{sql.Named("user", was.User)}})
		}
		return steps
	case !want.Mapped:
		return nil
	case !was.Mapped:
		sc, se := schemaClause(want.DefaultSchema)
		steps = append(steps, secStep{db: db,
			script: "CREATE USER " + QuoteIdent(user) + " FOR LOGIN " + QuoteIdent(login) + sc,
			expr:   `N'CREATE USER ' + QUOTENAME(@user) + N' FOR LOGIN ' + QUOTENAME(@login) + ` + se,
			args:   []any{sql.Named("user", user), sql.Named("login", login), sql.Named("schema", want.DefaultSchema)}})
	case was.User == "dbo":
		return nil // 資料庫擁有者（例如 sa）：不能改名、改結構描述或角色
	default:
		if user != was.User {
			steps = append(steps, secStep{db: db,
				script: "ALTER USER " + QuoteIdent(was.User) + " WITH NAME=" + QuoteIdent(user),
				expr:   `N'ALTER USER ' + QUOTENAME(@old) + N' WITH NAME = ' + QUOTENAME(@user)`,
				args:   []any{sql.Named("old", was.User), sql.Named("user", user)}})
		}
		if want.DefaultSchema != was.DefaultSchema && want.DefaultSchema != "" {
			steps = append(steps, secStep{db: db,
				script: "ALTER USER " + QuoteIdent(user) + " WITH DEFAULT_SCHEMA=" + QuoteIdent(want.DefaultSchema),
				expr:   `N'ALTER USER ' + QUOTENAME(@user) + N' WITH DEFAULT_SCHEMA = ' + QUOTENAME(@schema)`,
				args:   []any{sql.Named("user", user), sql.Named("schema", want.DefaultSchema)}})
		}
	}
	add, drop := diff(members(was.Roles), members(want.Roles))
	for _, r := range add {
		steps = append(steps, roleMemberStep(db, "ROLE", r, user, true))
	}
	for _, r := range drop {
		steps = append(steps, roleMemberStep(db, "ROLE", r, user, false))
	}
	return steps
}

func (s *Session) SaveLogin(ctx context.Context, c driver.LoginChange) error {
	if s.readOnly {
		return driver.ErrReadOnly
	}
	steps, err := s.loginSteps(ctx, c)
	if err != nil {
		return err
	}
	return s.runSteps(ctx, steps)
}

func (s *Session) LoginScript(ctx context.Context, c driver.LoginChange) (string, error) {
	steps, err := s.loginSteps(ctx, c)
	if err != nil {
		return "", err
	}
	return stepsScript(steps), nil
}

func (s *Session) DropLogin(ctx context.Context, name string) error {
	return s.runSteps(ctx, []secStep{{script: "DROP LOGIN " + QuoteIdent(name),
		expr: `N'DROP LOGIN ' + QUOTENAME(@name)`, args: []any{sql.Named("name", name)}}})
}

// ---------- 資料庫使用者 ----------

var specialUsers = []string{"dbo", "guest", "sys", "INFORMATION_SCHEMA"}

func (s *Session) User(ctx context.Context, database, name string) (*driver.DBUser, error) {
	u := &driver.DBUser{Database: database, Name: name, Type: driver.UserWithLogin, DefaultSchema: "dbo"}
	uid := sql.NullInt64{}
	if name != "" {
		var typ string
		err := s.db.QueryRowContext(ctx, `SELECT p.principal_id, p.type, ISNULL(sp.name, N''), ISNULL(p.default_schema_name, N'')
			FROM `+cat(database)+`database_principals p LEFT JOIN sys.server_principals sp ON sp.sid = p.sid
			WHERE p.name = @name AND p.type NOT IN ('R', 'A')`, sql.Named("name", name)).Scan(&uid, &typ, &u.Login, &u.DefaultSchema)
		if err == sql.ErrNoRows {
			return nil, notFound("使用者")
		}
		if err != nil {
			return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
		switch {
		case slices.Contains(specialUsers, name):
			u.Type = driver.UserOther
		case typ == "U" || typ == "G":
			u.Type = driver.UserWindows
		case typ == "S" && u.Login == "":
			u.Type = driver.UserWithoutLogin
		case typ == "S":
			u.Type = driver.UserWithLogin
		default:
			u.Type = driver.UserOther
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.name, CAST(CASE WHEN r.name = N'public' AND @uid IS NOT NULL THEN 1
			WHEN m.member_principal_id IS NULL THEN 0 ELSE 1 END AS bit)
		FROM `+cat(database)+`database_principals r
		LEFT JOIN `+cat(database)+`database_role_members m ON m.role_principal_id = r.principal_id AND m.member_principal_id = @uid
		WHERE r.type = 'R' ORDER BY r.name`, sql.Named("uid", uid))
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if u.Roles, err = scanRoles(rows); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	rows, err = s.db.QueryContext(ctx, `SELECT name FROM sys.server_principals WHERE type IN ('S', 'U', 'G') AND name NOT LIKE N'##%' ORDER BY name`)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if u.Logins, err = scanStrings(rows); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	rows, err = s.db.QueryContext(ctx, `SELECT name FROM `+cat(database)+`schemas ORDER BY name`)
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if u.Schemas, err = scanStrings(rows); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return u, nil
}

func (s *Session) userSteps(ctx context.Context, c driver.UserChange) ([]secStep, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, driver.NewError(driver.CodeQuery, "請輸入使用者名稱。", "", nil)
	}
	db := c.Database
	userArg := sql.Named("user", c.Name)
	var steps []secStep
	cur := &driver.DBUser{}
	if c.New {
		sc, se := schemaClause(c.DefaultSchema)
		switch c.Type {
		case driver.UserWithoutLogin:
			steps = append(steps, secStep{db: db, script: "CREATE USER " + QuoteIdent(c.Name) + " WITHOUT LOGIN" + sc,
				expr: `N'CREATE USER ' + QUOTENAME(@user) + N' WITHOUT LOGIN' + ` + se,
				args: []any{userArg, sql.Named("schema", c.DefaultSchema)}})
		default:
			if c.Login == "" {
				return nil, driver.NewError(driver.CodeQuery, "請選擇要對應的登入。", "", nil)
			}
			steps = append(steps, secStep{db: db, script: "CREATE USER " + QuoteIdent(c.Name) + " FOR LOGIN " + QuoteIdent(c.Login) + sc,
				expr: `N'CREATE USER ' + QUOTENAME(@user) + N' FOR LOGIN ' + QUOTENAME(@login) + ` + se,
				args: []any{userArg, sql.Named("login", c.Login), sql.Named("schema", c.DefaultSchema)}})
		}
	} else {
		var err error
		if cur, err = s.User(ctx, db, c.Name); err != nil {
			return nil, err
		}
		if cur.Type == driver.UserOther {
			return nil, driver.NewError(driver.CodeQuery, "這是特殊使用者，不能修改。", "", nil)
		}
		if c.DefaultSchema != cur.DefaultSchema && c.DefaultSchema != "" {
			steps = append(steps, secStep{db: db, script: "ALTER USER " + QuoteIdent(c.Name) + " WITH DEFAULT_SCHEMA=" + QuoteIdent(c.DefaultSchema),
				expr: `N'ALTER USER ' + QUOTENAME(@user) + N' WITH DEFAULT_SCHEMA = ' + QUOTENAME(@schema)`,
				args: []any{userArg, sql.Named("schema", c.DefaultSchema)}})
		}
	}
	add, drop := diff(members(cur.Roles), c.Roles)
	for _, r := range add {
		steps = append(steps, roleMemberStep(db, "ROLE", r, c.Name, true))
	}
	for _, r := range drop {
		steps = append(steps, roleMemberStep(db, "ROLE", r, c.Name, false))
	}
	return steps, nil
}

func (s *Session) SaveUser(ctx context.Context, c driver.UserChange) error {
	if s.readOnly {
		return driver.ErrReadOnly
	}
	steps, err := s.userSteps(ctx, c)
	if err != nil {
		return err
	}
	return s.runSteps(ctx, steps)
}

func (s *Session) UserScript(ctx context.Context, c driver.UserChange) (string, error) {
	steps, err := s.userSteps(ctx, c)
	if err != nil {
		return "", err
	}
	return stepsScript(steps), nil
}

func (s *Session) DropUser(ctx context.Context, database, name string) error {
	if slices.Contains(specialUsers, name) {
		return driver.NewError(driver.CodeQuery, "這是特殊使用者，不能刪除。", "", nil)
	}
	// 同 SSMS（錯誤 15138）：使用者擁有結構描述時無法刪除，先告訴使用者是哪些結構描述
	rows, err := s.db.QueryContext(ctx, `SELECT sc.name FROM `+cat(database)+`schemas sc
		JOIN `+cat(database)+`database_principals p ON p.principal_id = sc.principal_id WHERE p.name = @name ORDER BY sc.name`,
		sql.Named("name", name))
	if err != nil {
		return s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	var owned []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		owned = append(owned, n)
	}
	rows.Close()
	if len(owned) > 0 {
		return driver.NewError(driver.CodeQuery,
			"這個使用者擁有結構描述（"+strings.Join(owned, "、")+"），無法刪除。",
			"請先把這些結構描述的擁有者改成其他使用者（例如 dbo），再刪除。", nil)
	}
	return s.runSteps(ctx, []secStep{{db: database, script: "DROP USER " + QuoteIdent(name),
		expr: `N'DROP USER ' + QUOTENAME(@user)`, args: []any{sql.Named("user", name)}}})
}

// ---------- 資料庫角色 ----------

func (s *Session) Role(ctx context.Context, database, name string) (*driver.DBRole, error) {
	r := &driver.DBRole{Database: database, Name: name, Owner: "dbo"}
	rid := sql.NullInt64{}
	if name != "" {
		err := s.db.QueryRowContext(ctx, `SELECT r.principal_id, r.is_fixed_role, ISNULL(o.name, N'')
			FROM `+cat(database)+`database_principals r LEFT JOIN `+cat(database)+`database_principals o ON o.principal_id = r.owning_principal_id
			WHERE r.name = @name AND r.type = 'R'`, sql.Named("name", name)).Scan(&rid, &r.Fixed, &r.Owner)
		if err == sql.ErrNoRows {
			return nil, notFound("角色")
		}
		if err != nil {
			return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
		}
	}
	// 可加入的成員：使用者與其他角色（不含 public 與特殊結構描述使用者）
	rows, err := s.db.QueryContext(ctx, `SELECT p.name, CAST(CASE WHEN m.member_principal_id IS NULL THEN 0 ELSE 1 END AS bit)
		FROM `+cat(database)+`database_principals p
		LEFT JOIN `+cat(database)+`database_role_members m ON m.member_principal_id = p.principal_id AND m.role_principal_id = @rid
		WHERE p.type IN ('S', 'U', 'G', 'R', 'C', 'K', 'E', 'X') AND p.name NOT IN (N'public', N'sys', N'INFORMATION_SCHEMA', N'guest')
		  AND p.name <> @name AND p.is_fixed_role = 0
		ORDER BY p.type DESC, p.name`, sql.Named("rid", rid), sql.Named("name", name))
	if err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	if r.Members, err = scanRoles(rows); err != nil {
		return nil, s.execErr(ctx, err, driver.Statement{StartLine: 1})
	}
	return r, nil
}

func (s *Session) roleSteps(ctx context.Context, c driver.RoleChange) ([]secStep, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, driver.NewError(driver.CodeQuery, "請輸入角色名稱。", "", nil)
	}
	if c.Owner == "" {
		c.Owner = "dbo"
	}
	db := c.Database
	roleArg := sql.Named("role", c.Name)
	var steps []secStep
	cur := &driver.DBRole{}
	if c.New {
		steps = append(steps, secStep{db: db, script: "CREATE ROLE " + QuoteIdent(c.Name) + " AUTHORIZATION " + QuoteIdent(c.Owner),
			expr: `N'CREATE ROLE ' + QUOTENAME(@role) + N' AUTHORIZATION ' + QUOTENAME(@owner)`,
			args: []any{roleArg, sql.Named("owner", c.Owner)}})
	} else {
		var err error
		if cur, err = s.Role(ctx, db, c.Name); err != nil {
			return nil, err
		}
		if !cur.Fixed && c.Owner != cur.Owner {
			steps = append(steps, secStep{db: db, script: "ALTER AUTHORIZATION ON ROLE::" + QuoteIdent(c.Name) + " TO " + QuoteIdent(c.Owner),
				expr: `N'ALTER AUTHORIZATION ON ROLE::' + QUOTENAME(@role) + N' TO ' + QUOTENAME(@owner)`,
				args: []any{roleArg, sql.Named("owner", c.Owner)}})
		}
	}
	add, drop := diff(members(cur.Members), c.Members)
	for _, m := range add {
		steps = append(steps, roleMemberStep(db, "ROLE", c.Name, m, true))
	}
	for _, m := range drop {
		steps = append(steps, roleMemberStep(db, "ROLE", c.Name, m, false))
	}
	return steps, nil
}

func (s *Session) SaveRole(ctx context.Context, c driver.RoleChange) error {
	if s.readOnly {
		return driver.ErrReadOnly
	}
	steps, err := s.roleSteps(ctx, c)
	if err != nil {
		return err
	}
	return s.runSteps(ctx, steps)
}

func (s *Session) RoleScript(ctx context.Context, c driver.RoleChange) (string, error) {
	steps, err := s.roleSteps(ctx, c)
	if err != nil {
		return "", err
	}
	return stepsScript(steps), nil
}

func (s *Session) DropRole(ctx context.Context, database, name string) error {
	return s.runSteps(ctx, []secStep{{db: database, script: "DROP ROLE " + QuoteIdent(name),
		expr: `N'DROP ROLE ' + QUOTENAME(@role)`, args: []any{sql.Named("role", name)}}})
}

// ---------- 編寫為 ----------

// securityScript 處理登入／使用者／角色的「編寫為」CREATE、DROP、DROP 和 CREATE（依目前設定產生）。
func (s *Session) securityScript(ctx context.Context, obj driver.ObjectRef, kind driver.ScriptKind) (string, error) {
	db := obj.Database
	var drop secStep
	var create func() (string, error)
	switch obj.Kind {
	case driver.KindLogin:
		drop = secStep{script: "DROP LOGIN " + QuoteIdent(obj.Name)}
		create = func() (string, error) {
			l, err := s.Login(ctx, obj.Name)
			if err != nil {
				return "", err
			}
			c := driver.LoginChange{New: true, Name: l.Name, Type: l.Type, Password: "x", CheckPolicy: l.CheckPolicy,
				CheckExpiration: l.CheckExpiration, DefaultDatabase: l.DefaultDatabase, Disabled: l.Disabled, ServerRoles: members(l.ServerRoles)}
			return s.LoginScript(ctx, c)
		}
	case driver.KindUser:
		drop = secStep{db: db, script: "DROP USER " + QuoteIdent(obj.Name)}
		create = func() (string, error) {
			u, err := s.User(ctx, db, obj.Name)
			if err != nil {
				return "", err
			}
			return s.UserScript(ctx, driver.UserChange{Database: db, New: true, Name: u.Name, Type: u.Type, Login: u.Login,
				DefaultSchema: u.DefaultSchema, Roles: members(u.Roles)})
		}
	case driver.KindRole:
		drop = secStep{db: db, script: "DROP ROLE " + QuoteIdent(obj.Name)}
		create = func() (string, error) {
			r, err := s.Role(ctx, db, obj.Name)
			if err != nil {
				return "", err
			}
			return s.RoleScript(ctx, driver.RoleChange{Database: db, New: true, Name: r.Name, Owner: r.Owner, Members: members(r.Members)})
		}
	}
	switch kind {
	case driver.ScriptDrop:
		return stepsScript([]secStep{drop}), nil
	case driver.ScriptCreate:
		return create()
	case driver.ScriptDropCreate:
		c, err := create()
		if err != nil {
			return "", err
		}
		d := stepsScript([]secStep{drop})
		use := d[:strings.Index(d, "\n\n")+2]
		return d + "\n" + strings.TrimPrefix(c, use), nil
	}
	return "", driver.NewError(driver.CodeQuery, "不支援的指令碼種類。", "", nil)
}
