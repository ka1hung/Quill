package driver

import "context"

// 帳號管理（伺服器 › 安全性 › 登入；資料庫 › 安全性 › 使用者／角色），同 SSMS 的對話框。
// 只有 MSSQL 實作 Security；服務層以型別斷言判斷，不比對 driver 名稱。

// 物件總管的安全性節點。
const (
	KindLogin      ObjectKind = "login"      // 伺服器登入
	KindServerRole ObjectKind = "serverRole" // 伺服器角色
	KindUser       ObjectKind = "user"       // 資料庫使用者
	KindRole       ObjectKind = "role"       // 資料庫角色

	FolderSecurity      FolderKind = "security"      // 安全性（伺服器層級或資料庫層級，Database 是否為空區分）
	FolderLogins        FolderKind = "logins"        // 登入
	FolderServerRoles   FolderKind = "serverRoles"   // 伺服器角色
	FolderUsers         FolderKind = "users"         // 使用者
	FolderRoles         FolderKind = "roles"         // 角色
	FolderDatabaseRoles FolderKind = "databaseRoles" // 資料庫角色
)

// 登入的驗證方式。
const (
	LoginSQL          = "sql"          // SQL Server 驗證
	LoginWindows      = "windows"      // Windows 驗證（使用者）
	LoginWindowsGroup = "windowsGroup" // Windows 群組
	LoginOther        = "other"        // 憑證、非對稱金鑰等（只能檢視）
)

// 資料庫使用者的類型。
const (
	UserWithLogin    = "withLogin"    // 對應到登入的 SQL 使用者
	UserWithoutLogin = "withoutLogin" // 不含登入的 SQL 使用者
	UserWindows      = "windows"      // Windows 使用者或群組
	UserOther        = "other"        // 其他（dbo、guest、sys 等特殊使用者）
)

// Login 是「登入屬性」對話框的內容；Name 為空時是「新增登入」的預設值與選項。
type Login struct {
	Name            string `json:"name"`
	Type            string `json:"type"`
	Disabled        bool   `json:"disabled"`
	DefaultDatabase string `json:"defaultDatabase"`
	CheckPolicy     bool   `json:"checkPolicy"`
	CheckExpiration bool   `json:"checkExpiration"`
	// ServerRoles 是伺服器角色與是否為成員（public 一律是成員且不能取消）。
	ServerRoles []RoleMembership `json:"serverRoles"`
	// Mappings 是每個資料庫的使用者對應（含未對應的資料庫）。
	Mappings []LoginMapping `json:"mappings"`
}

// RoleMembership 是一個角色與是否為成員。
type RoleMembership struct {
	Name   string `json:"name"`
	Member bool   `json:"member"`
}

// LoginMapping 是登入在一個資料庫中的使用者對應與角色成員資格。
type LoginMapping struct {
	Database      string           `json:"database"`
	Mapped        bool             `json:"mapped"`
	User          string           `json:"user"`
	DefaultSchema string           `json:"defaultSchema"`
	Roles         []RoleMembership `json:"roles"`
}

// LoginChange 是要套用的登入設定（新增或修改）；ServerRoles、Mappings 為完整的目標狀態。
type LoginChange struct {
	New  bool   `json:"new"`
	Name string `json:"name"`
	Type string `json:"type"` // LoginSQL 或 LoginWindows（新增時）
	// Password 只在新增 SQL 登入或 SetPassword 時使用；不會寫入任何記錄或指令碼。
	Password        string         `json:"password"`
	SetPassword     bool           `json:"setPassword"`
	MustChange      bool           `json:"mustChange"`
	CheckPolicy     bool           `json:"checkPolicy"`
	CheckExpiration bool           `json:"checkExpiration"`
	DefaultDatabase string         `json:"defaultDatabase"`
	Disabled        bool           `json:"disabled"`
	ServerRoles     []string       `json:"serverRoles"`
	Mappings        []LoginMapping `json:"mappings"`
}

// DBUser 是「資料庫使用者」對話框的內容；Name 為空時是新增的預設值與選項。
type DBUser struct {
	Database      string           `json:"database"`
	Name          string           `json:"name"`
	Type          string           `json:"type"`
	Login         string           `json:"login"`
	DefaultSchema string           `json:"defaultSchema"`
	Roles         []RoleMembership `json:"roles"`
	// Logins 是可對應的登入（新增時選擇）；Schemas 是資料庫中的結構描述。
	Logins  []string `json:"logins"`
	Schemas []string `json:"schemas"`
}

// UserChange 是要套用的資料庫使用者設定；Roles 為完整的目標成員資格。
type UserChange struct {
	Database      string   `json:"database"`
	New           bool     `json:"new"`
	Name          string   `json:"name"`
	Type          string   `json:"type"` // UserWithLogin、UserWithoutLogin 或 UserWindows（新增時）
	Login         string   `json:"login"`
	DefaultSchema string   `json:"defaultSchema"`
	Roles         []string `json:"roles"`
}

// DBRole 是「資料庫角色」對話框的內容。
type DBRole struct {
	Database string `json:"database"`
	Name     string `json:"name"`
	Owner    string `json:"owner"`
	// Fixed 是固定資料庫角色（db_owner 等）：不能改名或刪除。
	Fixed bool `json:"fixed"`
	// Members 是可加入的使用者與角色，以及是否為成員。
	Members []RoleMembership `json:"members"`
}

// RoleChange 是要套用的資料庫角色設定；Members 為完整的目標成員。
type RoleChange struct {
	Database string   `json:"database"`
	New      bool     `json:"new"`
	Name     string   `json:"name"`
	Owner    string   `json:"owner"`
	Members  []string `json:"members"`
}

// Security 是帳號管理。所有寫入都在 Go 端擋唯讀連線，名稱與密碼一律以參數傳到伺服器端組語句。
// *Script 回傳對應的指令碼（對話框的「指令碼」按鈕），密碼以範本參數 <password, sysname,> 代替。
type Security interface {
	Login(ctx context.Context, name string) (*Login, error)
	SaveLogin(ctx context.Context, c LoginChange) error
	LoginScript(ctx context.Context, c LoginChange) (string, error)
	DropLogin(ctx context.Context, name string) error

	User(ctx context.Context, database, name string) (*DBUser, error)
	SaveUser(ctx context.Context, c UserChange) error
	UserScript(ctx context.Context, c UserChange) (string, error)
	DropUser(ctx context.Context, database, name string) error

	Role(ctx context.Context, database, name string) (*DBRole, error)
	SaveRole(ctx context.Context, c RoleChange) error
	RoleScript(ctx context.Context, c RoleChange) (string, error)
	DropRole(ctx context.Context, database, name string) error
}
