package mssql

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	mssqldb "github.com/microsoft/go-mssqldb"

	"quill/internal/driver"
)

func TestParseServer(t *testing.T) {
	cases := []struct {
		in   string
		want serverAddr
	}{
		{"db01", serverAddr{Host: "db01"}},
		{`db01\SQLEXPRESS`, serverAddr{Host: "db01", Instance: "SQLEXPRESS"}},
		{"db01,1444", serverAddr{Host: "db01", Port: 1444}},
		{"tcp:db01,1444", serverAddr{Host: "db01", Port: 1444}},
		{".", serverAddr{Host: "localhost"}},
		{`(local)\SQL2019`, serverAddr{Host: "localhost", Instance: "SQL2019"}},
		{" 10.0.0.5 , 1433 ", serverAddr{Host: "10.0.0.5", Port: 1433}},
	}
	for _, c := range cases {
		got, err := parseServer(c.in)
		if err != nil || got != c.want {
			t.Errorf("parseServer(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	if _, err := parseServer("db01,abc"); err == nil {
		t.Error("bad port should fail")
	}
}

func TestConnString(t *testing.T) {
	s, err := ConnString(driver.ConnConfig{
		Server: `db01\SQLEXPRESS`, User: "sa", Password: "p@ss:w/rd", Database: "銷售",
		TrustServerCertificate: true, ReadOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "db01" || u.Path != "/SQLEXPRESS" {
		t.Errorf("host/path = %q %q", u.Host, u.Path)
	}
	if pw, _ := u.User.Password(); pw != "p@ss:w/rd" || u.User.Username() != "sa" {
		t.Errorf("user = %v", u.User)
	}
	q := u.Query()
	want := map[string]string{
		"database": "銷售", "encrypt": "mandatory", "TrustServerCertificate": "true",
		"connection timeout": "15", "app name": "Quill", "ApplicationIntent": "ReadOnly",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}

	// Windows 驗證、帳號空白 → 不帶帳密（SSPI）
	s, _ = ConnString(driver.ConnConfig{Server: "db01,1500", Auth: driver.AuthWindows, Encrypt: driver.EncryptOptional, ConnectTimeout: 30 * time.Second})
	u, _ = url.Parse(s)
	if u.User != nil || u.Host != "db01:1500" || u.Query().Get("encrypt") != "optional" || u.Query().Get("connection timeout") != "30" {
		t.Errorf("windows auth conn string = %s", s)
	}
	if _, err := ConnString(driver.ConnConfig{Server: "x,0"}); err == nil {
		t.Error("bad server should fail")
	}
}

func code(err *driver.Error) driver.ErrorCode {
	if err == nil {
		return ""
	}
	return err.Code
}

func TestClassifyConnErr(t *testing.T) {
	sqlAuth := driver.ConnConfig{Server: "db01", Auth: driver.AuthSQL}
	cases := []struct {
		name string
		err  error
		cfg  driver.ConnConfig
		want driver.ErrorCode
	}{
		{"login", mssqldb.Error{Number: 18456}, sqlAuth, driver.CodeLoginFailed},
		{"sqlAuthDisabled", mssqldb.Error{Number: 18452}, sqlAuth, driver.CodeSQLAuthDisabled},
		{"untrustedDomain", mssqldb.Error{Number: 18452}, driver.ConnConfig{Auth: driver.AuthWindows}, driver.CodeLoginFailed},
		{"dns", &net.DNSError{Err: "no such host", Name: "db01"}, sqlAuth, driver.CodeHostUnreachable},
		{"refused", errors.New("unable to open tcp connection with host 'db01:1433': dial tcp: connectex: refused"), sqlAuth, driver.CodeHostUnreachable},
		{"tls", errors.New("TLS Handshake failed: x509: certificate signed by unknown authority"), sqlAuth, driver.CodeTLS},
		{"browser", errors.New("no instance matching 'SQLEXPRESS' returned from host 'db01'"), sqlAuth, driver.CodeBrowserNotRunning},
		{"canceled", context.Canceled, sqlAuth, driver.CodeCanceled},
		{"other", errors.New("boom"), sqlAuth, driver.CodeUnknown},
	}
	for _, c := range cases {
		got := classifyConnErr(c.err, c.cfg)
		if code(got) != c.want {
			t.Errorf("%s: code = %q, want %q", c.name, code(got), c.want)
		}
		if got != nil && got.Err == nil && c.want != driver.CodeUnknown {
			t.Errorf("%s: raw error not kept", c.name)
		}
	}
}

func TestServerMessageLine(t *testing.T) {
	m := serverMessage(mssqldb.Error{Number: 208, Class: 16, State: 1, LineNo: 3, Message: "Invalid object name 'x'."},
		driver.MsgError, driver.Statement{StartLine: 10})
	if m.Line != 12 || m.Number != 208 || m.Severity != 16 || m.State != 1 {
		t.Errorf("message = %+v", m)
	}
}

func TestConvert(t *testing.T) {
	guid := []byte{0x67, 0x45, 0x23, 0x01, 0xAB, 0x89, 0xEF, 0xCD, 0x01, 0x23, 0x45, 0x67, 0x89, 0xAB, 0xCD, 0xEF}
	if got := convert(guid, classify("UNIQUEIDENTIFIER", 0), "UNIQUEIDENTIFIER"); got != "01234567-89AB-CDEF-0123-456789ABCDEF" {
		t.Errorf("guid = %v", got)
	}
	if got := convert([]byte("12345678901234567890.123456"), classify("DECIMAL", 6), "DECIMAL"); got != "12345678901234567890.123456" {
		t.Errorf("decimal = %v", got)
	}
	if got := convert(nil, classify("INT", 0), "INT"); got != nil {
		t.Errorf("null = %v", got)
	}
	if got := convert("中文測試", classify("VARCHAR", 0), "VARCHAR"); got != "中文測試" {
		t.Errorf("varchar = %v", got)
	}
	ts := time.Date(2024, 3, 5, 13, 4, 5, 123456700, time.FixedZone("", 8*3600))
	cases := map[string]struct {
		typ   string
		scale int64
		want  string
	}{
		"date":     {"DATE", 0, "2024-03-05"},
		"datetime": {"DATETIME", 3, "2024-03-05 13:04:05.123"},
		"dt2_7":    {"DATETIME2", 7, "2024-03-05 13:04:05.1234567"},
		"dt2_0":    {"DATETIME2", 0, "2024-03-05 13:04:05"},
		"time3":    {"TIME", 3, "13:04:05.123"},
		"small":    {"SMALLDATETIME", 0, "2024-03-05 13:04:05"},
		"offset":   {"DATETIMEOFFSET", 7, "2024-03-05 13:04:05.1234567 +08:00"},
	}
	for name, c := range cases {
		if got := convert(ts, classify(c.typ, c.scale), c.typ); got != c.want {
			t.Errorf("%s = %v, want %s", name, got, c.want)
		}
	}
	if b, ok := convert([]byte{1, 2}, classify("VARBINARY", 0), "VARBINARY").(driver.Blob); !ok || b.Len != 2 {
		t.Errorf("blob not normalized")
	}
}

func TestTypeStringAndQuote(t *testing.T) {
	cases := map[string]string{
		TypeString("nvarchar", 100, 0, 0): "nvarchar(50)",
		TypeString("nvarchar", -1, 0, 0):  "nvarchar(max)",
		TypeString("varchar", 20, 0, 0):   "varchar(20)",
		TypeString("decimal", 9, 18, 2):   "decimal(18,2)",
		TypeString("datetime2", 8, 27, 7): "datetime2(7)",
		TypeString("int", 4, 10, 0):       "int",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("TypeString = %q, want %q", got, want)
		}
	}
	if q := QuoteIdent("a]b"); q != "[a]]b]" {
		t.Errorf("QuoteIdent = %q", q)
	}
	if !strings.HasPrefix(fullName(driver.ObjectRef{Database: "d"}, "t"), "[d].[dbo].[t]") {
		t.Error("fullName default schema")
	}
}
