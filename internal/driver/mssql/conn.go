// Package mssql 是 SQL Server 的 driver 實作（github.com/microsoft/go-mssqldb，純 Go）。
//
// 支援 SQL Server 2016（13.x）以上。驗證方式：
//   - SQL Server 驗證：登入＋密碼
//   - Windows 驗證：Windows 上使用目前身分（SSPI）；macOS 以「網域\帳號」＋密碼（NTLM）
package mssql

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"quill/internal/driver"
)

// DefaultConnectTimeout 與 SSMS 預設的連線逾時相同（15 秒）。
const DefaultConnectTimeout = 15 * time.Second

// DefaultAppName 是送給伺服器的應用程式名稱（sys.dm_exec_sessions.program_name）。
const DefaultAppName = "Quill"

// serverAddr 是解析後的伺服器名稱。
type serverAddr struct {
	Host     string
	Instance string
	Port     int
}

// parseServer 解析 SSMS 的伺服器名稱寫法：
// host、host\INSTANCE、host,1433、tcp:host,1433、.、(local)、(localdb) 以外的本機別名。
func parseServer(s string) (serverAddr, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 4 && strings.EqualFold(s[:4], "tcp:") {
		s = s[4:]
	}
	var a serverAddr
	if i := strings.LastIndex(s, ","); i >= 0 {
		port, err := strconv.Atoi(strings.TrimSpace(s[i+1:]))
		if err != nil || port <= 0 || port > 65535 {
			return a, fmt.Errorf("連接埠不正確：%q", s[i+1:])
		}
		a.Port = port
		s = s[:i]
	}
	if i := strings.Index(s, `\`); i >= 0 {
		a.Instance = strings.TrimSpace(s[i+1:])
		s = s[:i]
	}
	a.Host = strings.TrimSpace(s)
	switch strings.ToLower(a.Host) {
	case ".", "(local)", "":
		a.Host = "localhost"
	}
	return a, nil
}

// encryptValue 把 SSMS 的「加密」選項轉為 go-mssqldb 的 encrypt 參數。
func encryptValue(m driver.EncryptMode) string {
	switch m {
	case driver.EncryptOptional:
		return "optional"
	case driver.EncryptStrict:
		return "strict"
	default:
		return "mandatory" // SSMS 20 起的預設
	}
}

// ConnString 組出 go-mssqldb 的 sqlserver:// 連線字串。密碼只存在記憶體中的字串，不寫入任何檔案或 log。
func ConnString(cfg driver.ConnConfig) (string, error) {
	addr, err := parseServer(cfg.Server)
	if err != nil {
		return "", driver.NewError(driver.CodeHostUnreachable, "伺服器名稱格式不正確。",
			`請輸入「主機」、「主機\執行個體」或「主機,連接埠」。`, err)
	}
	u := url.URL{Scheme: "sqlserver", Host: addr.Host}
	if addr.Port > 0 {
		u.Host = fmt.Sprintf("%s:%d", addr.Host, addr.Port)
	}
	if addr.Instance != "" && addr.Port == 0 {
		u.Path = "/" + addr.Instance
	}

	switch cfg.Auth {
	case driver.AuthWindows:
		// Windows 上帳號留空即使用目前登入者（SSPI）；macOS 需「網域\帳號」＋密碼（NTLM）
		if cfg.User != "" {
			u.User = url.UserPassword(cfg.User, cfg.Password)
		}
	default:
		u.User = url.UserPassword(cfg.User, cfg.Password)
	}

	q := url.Values{}
	if cfg.Database != "" {
		q.Set("database", cfg.Database)
	}
	q.Set("encrypt", encryptValue(cfg.Encrypt))
	if cfg.TrustServerCertificate {
		q.Set("TrustServerCertificate", "true")
	}
	timeout := cfg.ConnectTimeout
	if timeout <= 0 {
		timeout = DefaultConnectTimeout
	}
	secs := strconv.Itoa(int(timeout.Seconds()))
	q.Set("connection timeout", secs)
	q.Set("dial timeout", secs)
	app := cfg.AppName
	if app == "" {
		app = DefaultAppName
	}
	q.Set("app name", app)
	// ApplicationIntent=ReadOnly 只影響 AlwaysOn 的唯讀路由，且驅動程式要求一定要指定資料庫；
	// 真正的唯讀保護在 Execute 中擋下寫入語句。
	if cfg.ReadOnly && cfg.Database != "" {
		q.Set("ApplicationIntent", "ReadOnly")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
