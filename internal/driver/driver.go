// Package driver 定義 Quill 與資料庫之間的共用介面與型別。
//
// 各資料庫的差異只能出現在 internal/driver/sqlite 與 internal/driver/mssql；
// 上層服務只依賴本套件的介面，不得判斷 driver 名稱。
package driver

import (
	"context"
	"time"
)

// Driver 建立連線工作階段。實作需在 init 時呼叫 Register。
type Driver interface {
	Name() string // "sqlite" | "mssql"
	Open(ctx context.Context, cfg ConnConfig) (Session, error)
}

// Session 是一條已開啟的連線。每個查詢視窗擁有自己的 Session。
type Session interface {
	ListObjects(ctx context.Context, parent ObjectRef) ([]Object, error)
	Describe(ctx context.Context, obj ObjectRef) (*TableInfo, error)
	// Details 同 ListObjects，另附資料列數與建立日期（物件總管詳細資料 F7）。
	Details(ctx context.Context, parent ObjectRef) ([]Object, error)
	// Split 依該資料庫的規則把指令碼切成語句（MSSQL：GO 分批；SQLite：分號）。
	Split(sql string) []Statement
	// UnfilteredWrites 找出指令碼中沒有 WHERE 的 UPDATE／DELETE（執行前確認）。
	UnfilteredWrites(sql string) []UnfilteredWrite
	// EstimateRows 估計資料表的資料列數（確認對話框顯示預估影響列數）；table 為名稱各段。
	EstimateRows(ctx context.Context, table []string) (int64, error)
	// StatementAt 回傳游標（位元組位移）所在的語句（Ctrl+Shift+E「只執行游標所在語句」）。
	StatementAt(sql string, offset int) (Statement, bool)
	// Execute 執行一個語句，結果透過 sink 串流回傳。ctx 取消時必須盡快中止。
	Execute(ctx context.Context, st Statement, sink ResultSink) error
	UseDatabase(ctx context.Context, name string) error
	CurrentDatabase(ctx context.Context) (string, error)
	OpenTranCount(ctx context.Context) (int, error)
	// EndTransactions 認可（commit）或回復（rollback）執行連線上所有未認可的交易（關閉查詢視窗前詢問）。
	EndTransactions(ctx context.Context, commit bool) error
	// Script 產生物件的指令碼（物件總管右鍵「編寫…的指令碼為」、「選取前 1000 個資料列」等）。
	Script(ctx context.Context, obj ObjectRef, kind ScriptKind) (string, error)
	// FilteredSelect 產生「選取前 1000 個資料列」加上篩選與排序的語句（方格篩選列）。
	// where／orderBy 由呼叫端以 QuoteIdent 與 @參數組成，不含值；空字串表示不加該子句。
	FilteredSelect(ctx context.Context, obj ObjectRef, where, orderBy string) (string, error)
	// Catalog 回傳資料庫內使用者物件與資料行，供 IntelliSense 使用（一次查完，前端快取）。
	Catalog(ctx context.Context, database string) ([]CatalogObject, error)
	// Parameters 回傳預存程序或函數的參數（「執行預存程序」對話框）。
	Parameters(ctx context.Context, obj ObjectRef) ([]Parameter, error)
	// ApplyEdit 在交易中套用「編輯前 200 個資料列」的一筆變更；影響列數 ≠ 1 時回滾並回傳 CodeConflict。
	// 新增時回傳資料庫實際存入的那一列（含 IDENTITY 與預設值），其他操作回傳 nil。
	ApplyEdit(ctx context.Context, e RowEdit) (map[string]any, error)
	// CountVerbs 估計指令碼中 SELECT／INSERT／UPDATE／DELETE 語句的數目（用戶端統計資料）。
	CountVerbs(sql string) VerbCounts
	// ApplyOptions 在執行連線上套用「查詢選項」（MSSQL 送 SET 指令；SQLite 只支援部分項目，其餘略過）。
	ApplyOptions(ctx context.Context, o QueryOptions) error
	// HasWrites 判斷語句是否會修改資料或結構（匯出時重新執行前檢查，避免重複寫入）。
	HasWrites(sql string) bool
	// QuoteIdent 以該資料庫的寫法引用識別碼（[x] 或 "x"）。
	QuoteIdent(name string) string
	// Literal 以該資料庫的常值寫法表示一個值（複製為 INSERT 用；實際執行一律參數化）。
	// v 為 Normalize 後的值（nil、bool、int64、float64、string、Blob）。
	Literal(v any) string
	// EditScript 回傳變更對應的 SQL（只供預覽顯示，值以常值呈現；實際執行一律參數化）。
	EditScript(e RowEdit) string
	// 維護工具（資料庫右鍵 › 工作），見 maintenance.go。
	// BackupPlan 檢查備份／還原的能力、權限與空間；path 不為空時以該路徑檢查可用空間。
	BackupPlan(ctx context.Context, database, path string) (BackupPlan, error)
	// BackupScript／RestoreScript 回傳對應的指令碼（對話框的「產生指令碼」；值以常值呈現，實際執行一律參數化）。
	BackupScript(o BackupOptions) string
	Backup(ctx context.Context, o BackupOptions, p Progress) error
	// ReadBackup 讀出備份檔的備份組與檔案清單；database 是要還原成的名稱（判斷是否已存在、預設檔案位置）。
	ReadBackup(ctx context.Context, path, database string, position int) (BackupHeader, error)
	RestoreScript(o RestoreOptions) string
	// Restore 還原資料庫；回傳補充說明（例如 SQLite 還原前自動備份的位置）。唯讀連線一律拒絕。
	Restore(ctx context.Context, o RestoreOptions, p Progress) (string, error)
	// InsertRows 在交易中批次寫入資料列（匯入資料）；任何一批失敗就整個回滾。唯讀連線一律拒絕。
	InsertRows(ctx context.Context, table ObjectRef, columns []string, rows [][]any, progress func(done int)) (int64, error)
	// CreateTableScript 回傳以文字欄位建立新資料表的 CREATE TABLE（匯入資料到新資料表）。
	CreateTableScript(table ObjectRef, columns []string) string

	ReadOnly() bool
	Close() error
}

// VerbCounts 是一段指令碼中各類語句的數目（用戶端統計資料）。
type VerbCounts struct {
	Select int `json:"select"`
	Insert int `json:"insert"`
	Update int `json:"update"`
	Delete int `json:"delete"`
}

// QueryOptions 是查詢視窗的「查詢選項」（照 SSMS：查詢 › 查詢選項 › 執行）。
type QueryOptions struct {
	// ExecTimeoutSec 是執行逾時（秒），0＝不限（SSMS 預設）。由服務層以 context 期限實作。
	ExecTimeoutSec int `json:"execTimeoutSec"`
	// RowCount 是 SET ROWCOUNT，0＝傳回全部資料列。
	RowCount int  `json:"rowCount"`
	NoCount  bool `json:"noCount"` // SET NOCOUNT：不顯示「(N 個資料列受到影響)」
	// IsolationLevel 是 SET TRANSACTION ISOLATION LEVEL，空白＝READ COMMITTED（預設）。
	IsolationLevel string `json:"isolationLevel"`
	// LockTimeoutMs 是 SET LOCK_TIMEOUT（SQLite 為 busy_timeout），-1＝無限等待（預設）。
	LockTimeoutMs  int  `json:"lockTimeoutMs"`
	StatisticsTime bool `json:"statisticsTime"` // SET STATISTICS TIME
	StatisticsIO   bool `json:"statisticsIO"`   // SET STATISTICS IO
}

// DefaultQueryOptions 回傳 SSMS 的預設查詢選項。
func DefaultQueryOptions() QueryOptions { return QueryOptions{LockTimeoutMs: -1} }

// IsolationLevels 是可選的交易隔離等級（SET TRANSACTION ISOLATION LEVEL 的關鍵字）。
var IsolationLevels = []string{"READ UNCOMMITTED", "READ COMMITTED", "REPEATABLE READ", "SNAPSHOT", "SERIALIZABLE"}

// Validate 檢查數值範圍與隔離等級（只允許清單內的關鍵字，SET 語句才能安全組成）。
func (o QueryOptions) Validate() error {
	if o.ExecTimeoutSec < 0 || o.ExecTimeoutSec > 1<<20 {
		return NewError(CodeQuery, "執行逾時必須是 0 以上的整數（0 表示不限）。", "", nil)
	}
	if o.RowCount < 0 || o.RowCount > 1<<31-1 {
		return NewError(CodeQuery, "SET ROWCOUNT 必須是 0 以上的整數（0 表示全部）。", "", nil)
	}
	if o.LockTimeoutMs < -1 || o.LockTimeoutMs > 1<<31-1 {
		return NewError(CodeQuery, "鎖定逾時必須是 -1（無限等待）或 0 以上的整數。", "", nil)
	}
	if o.IsolationLevel != "" {
		ok := false
		for _, l := range IsolationLevels {
			ok = ok || l == o.IsolationLevel
		}
		if !ok {
			return NewError(CodeQuery, "不支援的交易隔離等級。", "", nil)
		}
	}
	return nil
}

// ScriptKind 是指令碼的種類。
type ScriptKind string

const (
	ScriptCreate    ScriptKind = "create"
	ScriptAlter     ScriptKind = "alter"
	ScriptDrop      ScriptKind = "drop"
	ScriptSelect    ScriptKind = "select"
	ScriptInsert    ScriptKind = "insert"
	ScriptSelectTop ScriptKind = "selectTop" // 選取前 1000 個資料列
	ScriptEditTop   ScriptKind = "editTop"   // 編輯前 200 個資料列
	ScriptExecute   ScriptKind = "execute"   // 執行預存程序：輸入參數以 @名稱 參數化帶入
	// 以下同 SSMS「編寫…的指令碼為」
	ScriptCreateOrAlter ScriptKind = "createOrAlter" // CREATE OR ALTER 至（檢視、預存程序、函數、觸發程序）
	ScriptDropCreate    ScriptKind = "dropCreate"    // DROP 和 CREATE 至
	ScriptUpdate        ScriptKind = "update"        // UPDATE 至（範本參數 <欄位, 型別,>）
	ScriptDelete        ScriptKind = "delete"        // DELETE 至
	ScriptExecuteTo     ScriptKind = "executeTo"     // EXECUTE 至（預存程序呼叫範本）
)

// Parameter 是預存程序或函數的參數。
type Parameter struct {
	Name   string `json:"name"` // 含 @
	Type   string `json:"type"`
	Output bool   `json:"output"`
}

// EditOp 是資料列變更的種類。
type EditOp string

const (
	EditUpdate EditOp = "update"
	EditInsert EditOp = "insert"
	EditDelete EditOp = "delete"
)

// RowEdit 是「編輯前 200 個資料列」的一筆變更。值為 nil 表示 NULL。
type RowEdit struct {
	Table ObjectRef `json:"table"`
	Op    EditOp    `json:"op"`
	// Key 是主鍵（或唯一索引）欄位的原始值，作為 WHERE 條件。
	Key map[string]any `json:"key,omitempty"`
	// Original 是被修改欄位的原始值，一併放進 WHERE，用來偵測他人已修改。
	Original map[string]any `json:"original,omitempty"`
	// Values 是新值（UPDATE 的 SET、INSERT 的欄位）。
	Values map[string]any `json:"values,omitempty"`
}

// ResultSink 接收執行結果。同一個 Execute 內可能有多個結果集。
type ResultSink interface {
	BeginResultSet(cols []Column)
	// Rows 接收一批資料列；batch 在呼叫返回後不得再被 sink 以外的人修改。
	Rows(batch [][]any)
	// Message 接收 PRINT、(N 個資料列受到影響)、警告、錯誤＋行號。
	Message(m Message)
	EndResultSet(rowCount int64)
}

// AuthMethod 是 MSSQL 的驗證方式。
type AuthMethod string

const (
	AuthSQL     AuthMethod = "sql"     // SQL Server 驗證
	AuthWindows AuthMethod = "windows" // Windows 驗證（Windows 用目前身分；Mac 用 網域\帳號＋密碼）
)

// EncryptMode 對應 SSMS「加密」選項。
type EncryptMode string

const (
	EncryptOptional  EncryptMode = "optional"
	EncryptMandatory EncryptMode = "mandatory"
	EncryptStrict    EncryptMode = "strict"
)

// ConnConfig 是開啟連線所需的設定。
//
// Password 只在記憶體中傳遞（來源為 internal/secret 或使用者當場輸入），
// 不得序列化寫入本機 SQLite、log 或匯出檔，因此不加 json 標籤。
type ConnConfig struct {
	Driver string `json:"driver"` // "sqlite" | "mssql"

	// SQLite
	FilePath string `json:"filePath,omitempty"`

	// MSSQL
	Server                 string        `json:"server,omitempty"` // host、host,port、host\INSTANCE
	Auth                   AuthMethod    `json:"auth,omitempty"`
	User                   string        `json:"user,omitempty"`
	Password               string        `json:"-"`
	Database               string        `json:"database,omitempty"` // 連接到資料庫；空白＝預設
	Encrypt                EncryptMode   `json:"encrypt,omitempty"`
	TrustServerCertificate bool          `json:"trustServerCertificate,omitempty"`
	ConnectTimeout         time.Duration `json:"connectTimeout,omitempty"`
	AppName                string        `json:"appName,omitempty"`

	// 共用
	ReadOnly bool `json:"readOnly,omitempty"`
	// BusyTimeout 是 SQLite 的 busy_timeout；0 表示使用 driver 預設值。
	BusyTimeout time.Duration `json:"busyTimeout,omitempty"`
}

// Statement 是切句後的一段可執行 SQL。
type Statement struct {
	Text string `json:"text"`
	// Repeat 是執行次數（MSSQL 的 `GO 5`）；0 或 1 都表示執行一次。
	Repeat int `json:"repeat,omitempty"`
	// StartLine 是 Text 在原始指令碼中的起始行（從 1 起算），用來把錯誤行號換算回編輯器行號。
	StartLine int `json:"startLine"`
	// Start、End 是 Text 在原始指令碼中的位元組位移 [Start, End)。
	Start int `json:"start"`
	End   int `json:"end"`
	// Args 是具名參數（@名稱 → 值），例如「執行預存程序」對話框的輸入值。
	Args map[string]any `json:"args,omitempty"`
}

// Column 描述結果集的一個欄位。
type Column struct {
	Name     string `json:"name"`
	DBType   string `json:"dbType"` // 資料庫回報的型別名稱，例如 NVARCHAR、DECIMAL
	Nullable bool   `json:"nullable"`
	Length   int64  `json:"length,omitempty"`
	Prec     int64  `json:"precision,omitempty"`
	Scale    int64  `json:"scale,omitempty"`
}

// MessageKind 區分訊息分頁中的訊息種類。
type MessageKind string

const (
	MsgInfo         MessageKind = "info"         // PRINT、RAISERROR 低嚴重性
	MsgRowsAffected MessageKind = "rowsAffected" // (N 個資料列受到影響)
	MsgWarning      MessageKind = "warning"
	MsgError        MessageKind = "error"
)

// Message 是訊息分頁中的一則訊息。
type Message struct {
	Kind MessageKind `json:"kind"`
	Text string      `json:"text"`
	// Code 不為空時，前端以 i18n 鍵 `msg.<Code>` 顯示（Args 依序代入 {0}、{1}…），Text 為 zh-TW 備援。
	Code string   `json:"code,omitempty"`
	Args []string `json:"args,omitempty"`
	// Detail 是原始錯誤訊息（與 Text 不同時才提供），供「詳細資料」展開。
	Detail string `json:"detail,omitempty"`
	// RowsAffected 僅在 Kind == MsgRowsAffected 時有意義。
	RowsAffected int64 `json:"rowsAffected,omitempty"`
	// Line 是錯誤在原始指令碼中的行號（已加上 Statement.StartLine 換算），0 表示未知。
	Line     int           `json:"line,omitempty"`
	Number   int32         `json:"number,omitempty"`   // MSSQL 錯誤號碼
	Severity uint8         `json:"severity,omitempty"` // MSSQL 嚴重性（層級）
	State    uint8         `json:"state,omitempty"`    // MSSQL 狀態
	Elapsed  time.Duration `json:"elapsed,omitempty"`  // 語句耗時
	// Hint 是錯誤的白話說明（顯示在原始訊息下方），沒有時為 nil。
	Hint *Hint `json:"hint,omitempty"`
}

// ObjectKind 是物件總管節點的種類。
type ObjectKind string

const (
	KindServer     ObjectKind = "server"
	KindDatabase   ObjectKind = "database"
	KindFolder     ObjectKind = "folder" // 資料表、檢視、可程式性、資料行、索引鍵……等資料夾
	KindTable      ObjectKind = "table"
	KindView       ObjectKind = "view"
	KindColumn     ObjectKind = "column"
	KindKey        ObjectKind = "key"
	KindConstraint ObjectKind = "constraint"
	KindTrigger    ObjectKind = "trigger"
	KindIndex      ObjectKind = "index"
	KindProcedure  ObjectKind = "procedure"
	KindFunction   ObjectKind = "function"
)

// FolderKind 標示資料夾節點的內容。
type FolderKind string

const (
	FolderDatabases       FolderKind = "databases"
	FolderSystemDatabases FolderKind = "systemDatabases"
	FolderTables          FolderKind = "tables"
	FolderViews           FolderKind = "views"
	FolderProgrammability FolderKind = "programmability"
	FolderProcedures      FolderKind = "procedures"
	FolderFunctions       FolderKind = "functions"
	FolderColumns         FolderKind = "columns"
	FolderKeys            FolderKind = "keys"
	FolderConstraints     FolderKind = "constraints"
	FolderTriggers        FolderKind = "triggers"
	FolderIndexes         FolderKind = "indexes"
)

// ObjectRef 定位物件總管中的一個節點。根節點（伺服器）為零值。
type ObjectRef struct {
	Kind     ObjectKind `json:"kind,omitempty"`
	Folder   FolderKind `json:"folder,omitempty"` // Kind == KindFolder 時使用
	Database string     `json:"database,omitempty"`
	Schema   string     `json:"schema,omitempty"`
	// Table 是子物件（資料行、索引、觸發程序…）所屬的資料表或檢視。
	Table string `json:"table,omitempty"`
	Name  string `json:"name,omitempty"`
}

// UnfilteredWrite 是一個沒有 WHERE 條件的 UPDATE／DELETE（會影響整個資料表）。
type UnfilteredWrite struct {
	Verb  string   `json:"verb"`  // UPDATE 或 DELETE
	Table []string `json:"table"` // 目標物件名稱各段（已去掉引號）；取不到時為空
	Start int      `json:"start"` // 在 sql 中的位元組位移
}

// CatalogObject 是 IntelliSense 用的物件摘要。
type CatalogObject struct {
	Schema  string          `json:"schema,omitempty"`
	Name    string          `json:"name"`
	Kind    ObjectKind      `json:"kind"` // table、view、procedure、function
	Columns []CatalogColumn `json:"columns,omitempty"`
}

// CatalogColumn 是 IntelliSense 用的資料行摘要。
type CatalogColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Text 表示可用 LIKE 搜尋的文字欄位（「找這個值在哪裡」）。
	Text bool `json:"text,omitempty"`
	// Description 是欄位說明（MSSQL MS_Description），IntelliSense 顯示。
	Description string `json:"description,omitempty"`
}

// Object 是物件總管中的一個節點。資料夾節點的顯示文字由前端依 Ref.Folder 翻譯。
type Object struct {
	Ref         ObjectRef `json:"ref"`
	Label       string    `json:"label"` // 顯示名稱，例如 `dbo.Orders`、`Id`
	HasChildren bool      `json:"hasChildren"`
	// Column 只在資料行節點提供，前端據此組出 `Id (PK, int, 非 Null)`。
	Column *ColumnBrief `json:"column,omitempty"`
	// Unique 只在索引節點提供。
	Unique bool `json:"unique,omitempty"`
	// Disabled 標示已停用的登入（同 SSMS 圖示上的紅色向下箭頭）。
	Disabled bool `json:"disabled,omitempty"`
	// Rows 是資料表的資料列數（只在 Details 提供；nil＝不適用或未知）。
	Rows *int64 `json:"rows,omitempty"`
	// Created 是建立日期（RFC 3339；只在 Details 提供，資料庫不記錄時為空）。
	Created string `json:"created,omitempty"`
}

// ColumnBrief 是物件總管資料行節點的摘要。
type ColumnBrief struct {
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	PK       bool   `json:"pk,omitempty"`
	FK       bool   `json:"fk,omitempty"`
	// Description 是欄位說明（MSSQL MS_Description）。
	Description string `json:"description,omitempty"`
}

// TableInfo 描述資料表或檢視的結構，供編輯前 200 列、指令碼產生與 IntelliSense 使用。
type TableInfo struct {
	Ref         ObjectRef    `json:"ref"`
	Columns     []ColumnInfo `json:"columns"`
	PrimaryKey  []string     `json:"primaryKey,omitempty"`
	UniqueKeys  [][]string   `json:"uniqueKeys,omitempty"`
	ForeignKeys []ForeignKey `json:"foreignKeys,omitempty"`
	Indexes     []IndexInfo  `json:"indexes,omitempty"`
	Triggers    []string     `json:"triggers,omitempty"`
}

// ColumnInfo 是資料表欄位的結構資訊。
type ColumnInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // 完整型別，例如 nvarchar(50)、decimal(18,2)
	Nullable    bool   `json:"nullable"`
	Default     string `json:"default,omitempty"`
	Identity    bool   `json:"identity,omitempty"`
	Computed    bool   `json:"computed,omitempty"`
	Description string `json:"description,omitempty"` // MSSQL MS_Description
}

// ForeignKey 是一個外鍵條件約束。
type ForeignKey struct {
	Name       string    `json:"name"`
	Columns    []string  `json:"columns"`
	RefTable   ObjectRef `json:"refTable"`
	RefColumns []string  `json:"refColumns"`
}

// IndexInfo 是一個索引。
type IndexInfo struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
	Primary bool     `json:"primary"`
}
