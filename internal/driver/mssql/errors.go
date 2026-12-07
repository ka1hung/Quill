package mssql

import (
	"context"
	"errors"
	"net"
	"strings"

	mssqldb "github.com/microsoft/go-mssqldb"

	"quill/internal/driver"
)

// SQL Server 錯誤號碼。
const (
	errLoginFailed       = 18456
	errUntrustedDomain   = 18452 // 伺服器只允許 Windows 驗證時，SQL 登入會收到這個
	errCannotOpenDB      = 4060
	errPasswordExpired   = 18488
	errInvalidObjectName = 208
)

// classifyConnErr 把連線失敗轉為白話診斷：連不到主機、SQL Browser 沒開、TLS 失敗、
// 未開 SQL 驗證、登入失敗、不支援的版本。原始錯誤保留在 Err。
func classifyConnErr(err error, cfg driver.ConnConfig) *driver.Error {
	if err == nil {
		return nil
	}
	var ue *driver.Error
	if errors.As(err, &ue) {
		return ue
	}
	if errors.Is(err, context.Canceled) {
		return driver.NewError(driver.CodeCanceled, "已取消連線。", "", err)
	}

	var me mssqldb.Error
	if errors.As(err, &me) {
		switch me.Number {
		case errUntrustedDomain:
			if cfg.Auth != driver.AuthWindows {
				return driver.NewError(driver.CodeSQLAuthDisabled, "伺服器沒有開啟「SQL Server 驗證」，無法用登入名稱和密碼連線。",
					"請改用 Windows 驗證，或請管理員在伺服器屬性 › 安全性中改為「SQL Server 及 Windows 驗證模式」後重新啟動服務。", err)
			}
			return driver.NewError(driver.CodeLoginFailed, "Windows 驗證失敗：這台電腦的網域不受伺服器信任。",
				`請確認已加入正確的網域；macOS 請在「登入」輸入「網域\帳號」並填入密碼。`, err)
		case errLoginFailed:
			return driver.NewError(driver.CodeLoginFailed, "登入失敗：帳號或密碼錯誤，或這個帳號沒有連線權限。",
				"請確認登入名稱與密碼；若帳號正確，也可能是伺服器沒有開啟 SQL Server 驗證（混合模式）。", err)
		case errPasswordExpired:
			return driver.NewError(driver.CodeLoginFailed, "登入失敗：密碼已過期。", "請聯絡資料庫管理員重設密碼。", err)
		case errCannotOpenDB:
			return driver.NewError(driver.CodeLoginFailed, "無法開啟指定的資料庫，可能名稱錯誤或沒有權限。",
				"請到「選項 >>」把「連接到資料庫」改為 <預設>，或確認資料庫名稱。", err)
		}
		return driver.NewError(driver.CodeQuery, me.Message, "", err)
	}

	msg := strings.ToLower(err.Error())
	host := cfg.Server
	switch {
	case strings.Contains(msg, "unsupported protocol version") || strings.Contains(msg, "protocol version not supported") ||
		strings.Contains(msg, "no supported versions satisfy"):
		return unsupportedVersion(err)

	case strings.Contains(msg, "sql server browser") || strings.Contains(msg, "no instance matching") ||
		strings.Contains(msg, "unable to get instances"):
		return driver.NewError(driver.CodeBrowserNotRunning, "找不到具名執行個體「"+host+"」。",
			`請確認伺服器上的「SQL Server Browser」服務已啟動、防火牆開放 UDP 1434；或改用「主機,連接埠」直接指定連接埠。`, err)

	case strings.Contains(msg, "tls") || strings.Contains(msg, "x509") || strings.Contains(msg, "certificate"):
		return driver.NewError(driver.CodeTLS, "無法建立加密連線（TLS 失敗）。",
			"若伺服器使用自我簽署憑證，請到「選項 >>」勾選「信任伺服器憑證」；或把「加密」改為「選用」。", err)
	}

	var ne net.Error
	var oe *net.OpError
	var de *net.DNSError
	if errors.As(err, &de) || errors.As(err, &oe) || (errors.As(err, &ne) && ne.Timeout()) ||
		strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "connectex") || strings.Contains(msg, "unable to open tcp connection") {
		return driver.NewError(driver.CodeHostUnreachable, "連不到伺服器「"+host+"」。",
			"請確認伺服器名稱正確、VPN 或網路已連上、SQL Server 服務已啟動，且防火牆開放連接埠（預設 1433）。", err)
	}
	return driver.NewError(driver.CodeUnknown, "無法連線到伺服器。", "請展開「詳細資料」查看原始訊息。", err)
}

func unsupportedVersion(err error) *driver.Error {
	return driver.NewError(driver.CodeUnsupportedServer, "不支援的 SQL Server 版本。",
		"Quill 支援 SQL Server 2016 以上；較舊的版本請使用 SSMS 連線。", err)
}

// serverMessage 把 go-mssqldb 的 Error（含 PRINT、RAISERROR）轉為訊息分頁的一則訊息。
// 行號換算為原始指令碼行號：語句起始行＋批次內行號－1。
func serverMessage(e mssqldb.Error, kind driver.MessageKind, st driver.Statement) driver.Message {
	m := driver.Message{Kind: kind, Text: e.Message, Number: e.Number, Severity: e.Class, State: e.State}
	if kind == driver.MsgError {
		m.Hint = hintFor(e.Number, e.Message)
	}
	if e.LineNo > 0 {
		m.Line = st.StartLine + int(e.LineNo) - 1
	}
	return m
}
