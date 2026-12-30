// Package store 是 Quill 自己的本機設定資料庫（使用者設定資料夾下的 quill.db）：
// 連線清單、查詢歷史、自動保存的查詢內容。密碼一律不存這裡（見 internal/secret）。
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"quill/internal/driver"
)

// Store 是本機設定資料庫。
type Store struct {
	db *sql.DB
}

// DefaultPath 回傳 <使用者設定資料夾>/Quill/quill.db。
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Quill", "quill.db"), nil
}

// migrations 依序套用；PRAGMA user_version 記錄已套用的數量。
var migrations = []string{
	`CREATE TABLE connections (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL DEFAULT '',
		driver TEXT NOT NULL,
		server TEXT NOT NULL DEFAULT '',
		file_path TEXT NOT NULL DEFAULT '',
		auth TEXT NOT NULL DEFAULT '',
		user TEXT NOT NULL DEFAULT '',
		database TEXT NOT NULL DEFAULT '',
		encrypt TEXT NOT NULL DEFAULT '',
		trust_server_certificate INTEGER NOT NULL DEFAULT 0,
		connect_timeout_sec INTEGER NOT NULL DEFAULT 0,
		color TEXT NOT NULL DEFAULT '',
		read_only INTEGER NOT NULL DEFAULT 0,
		remember_password INTEGER NOT NULL DEFAULT 0,
		last_used INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		at INTEGER NOT NULL,
		driver TEXT NOT NULL DEFAULT '',
		server TEXT NOT NULL DEFAULT '',
		user TEXT NOT NULL DEFAULT '',
		database TEXT NOT NULL DEFAULT '',
		sql TEXT NOT NULL,
		elapsed_ms INTEGER NOT NULL DEFAULT 0,
		rows INTEGER NOT NULL DEFAULT 0,
		ok INTEGER NOT NULL DEFAULT 1
	);
	CREATE INDEX history_at ON history(at);
	CREATE TABLE drafts (
		key TEXT PRIMARY KEY,
		ord INTEGER NOT NULL DEFAULT 0,
		file_path TEXT NOT NULL DEFAULT '',
		text TEXT NOT NULL DEFAULT '',
		dirty INTEGER NOT NULL DEFAULT 0,
		driver TEXT NOT NULL DEFAULT '',
		server TEXT NOT NULL DEFAULT '',
		user TEXT NOT NULL DEFAULT '',
		database TEXT NOT NULL DEFAULT '',
		read_only INTEGER NOT NULL DEFAULT 0,
		updated INTEGER NOT NULL DEFAULT 0
	)`,
	// 已註冊的伺服器（Ctrl+Alt+G）：群組與註冊（指向已儲存的連線）
	`CREATE TABLE server_groups (
		name TEXT PRIMARY KEY
	);
	CREATE TABLE registered_servers (
		id TEXT PRIMARY KEY,
		conn_id TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '',
		group_name TEXT NOT NULL DEFAULT ''
	)`,
	// 查詢選項存為連線預設（JSON；空字串＝使用 SSMS 預設）
	`ALTER TABLE connections ADD COLUMN query_options TEXT NOT NULL DEFAULT ''`,
	// 查詢包（附錄 B）：功能已移除（2026-12-30）。遷移須保持原順序所以保留；既有資料表不刪，留著無害
	`CREATE TABLE query_packs (
		name TEXT PRIMARY KEY,
		body TEXT NOT NULL,
		imported INTEGER NOT NULL DEFAULT 0
	)`,
}

// Open 開啟（必要時建立）本機設定資料庫。
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	u.RawQuery = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("本機設定資料庫 %s：%w", path, err)
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		// PRAGMA 不接受參數；i+1 是程式內的整數，不是使用者輸入
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close 關閉資料庫。
func (s *Store) Close() error { return s.db.Close() }

// Connection 是一筆已儲存的連線（不含密碼）。
type Connection struct {
	ID                     string             `json:"id"`
	Name                   string             `json:"name"`
	Driver                 string             `json:"driver"`
	Server                 string             `json:"server"`
	FilePath               string             `json:"filePath"`
	Auth                   driver.AuthMethod  `json:"auth"`
	User                   string             `json:"user"`
	Database               string             `json:"database"`
	Encrypt                driver.EncryptMode `json:"encrypt"`
	TrustServerCertificate bool               `json:"trustServerCertificate"`
	ConnectTimeoutSec      int                `json:"connectTimeoutSec"`
	Color                  string             `json:"color"` // 「使用自訂色彩」，空字串表示不用
	ReadOnly               bool               `json:"readOnly"`
	RememberPassword       bool               `json:"rememberPassword"`
	LastUsed               time.Time          `json:"lastUsed"`
}

// Config 轉為 driver 的連線設定（密碼另外給）。
func (c Connection) Config(password string) driver.ConnConfig {
	return driver.ConnConfig{
		Driver: c.Driver, FilePath: c.FilePath, Server: c.Server, Auth: c.Auth, User: c.User, Password: password,
		Database: c.Database, Encrypt: c.Encrypt, TrustServerCertificate: c.TrustServerCertificate,
		ConnectTimeout: time.Duration(c.ConnectTimeoutSec) * time.Second, ReadOnly: c.ReadOnly,
	}
}

const connCols = `id, name, driver, server, file_path, auth, user, database, encrypt,
	trust_server_certificate, connect_timeout_sec, color, read_only, remember_password, last_used`

func scanConn(r interface{ Scan(...any) error }) (Connection, error) {
	var c Connection
	var last int64
	err := r.Scan(&c.ID, &c.Name, &c.Driver, &c.Server, &c.FilePath, &c.Auth, &c.User, &c.Database, &c.Encrypt,
		&c.TrustServerCertificate, &c.ConnectTimeoutSec, &c.Color, &c.ReadOnly, &c.RememberPassword, &last)
	if last > 0 {
		c.LastUsed = time.UnixMilli(last)
	}
	return c, err
}

// Connections 回傳所有已儲存的連線，最近使用的在前（「伺服器名稱」下拉清單的順序）。
func (s *Store) Connections(ctx context.Context) ([]Connection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connCols+` FROM connections ORDER BY last_used DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Connection{}
	for rows.Next() {
		c, err := scanConn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Connection 依 ID 讀取一筆連線。
func (s *Store) Connection(ctx context.Context, id string) (Connection, bool, error) {
	c, err := scanConn(s.db.QueryRowContext(ctx, `SELECT `+connCols+` FROM connections WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return Connection{}, false, nil
	}
	return c, err == nil, err
}

// SaveConnection 新增或更新連線並更新最近使用時間。ID 空白時，若已有相同
// 伺服器（或檔案）＋驗證＋登入的連線就沿用其 ID（同 SSMS 的最近使用清單），否則產生新 ID。
func (s *Store) SaveConnection(ctx context.Context, c Connection) (Connection, error) {
	if c.ID == "" {
		id, err := s.FindConnection(ctx, c)
		if err != nil {
			return c, err
		}
		c.ID = id
		if c.ID == "" {
			c.ID = newID()
		}
	}
	c.LastUsed = time.Now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO connections (`+connCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, driver=excluded.driver, server=excluded.server,
		file_path=excluded.file_path, auth=excluded.auth, user=excluded.user, database=excluded.database,
		encrypt=excluded.encrypt, trust_server_certificate=excluded.trust_server_certificate,
		connect_timeout_sec=excluded.connect_timeout_sec, color=excluded.color, read_only=excluded.read_only,
		remember_password=excluded.remember_password, last_used=excluded.last_used`,
		c.ID, c.Name, c.Driver, c.Server, c.FilePath, c.Auth, c.User, c.Database, c.Encrypt,
		c.TrustServerCertificate, c.ConnectTimeoutSec, c.Color, c.ReadOnly, c.RememberPassword, c.LastUsed.UnixMilli())
	return c, err
}

// FindConnection 找出相同伺服器（或檔案）＋驗證＋登入的已存連線 ID；沒有時回傳空字串。
func (s *Store) FindConnection(ctx context.Context, c Connection) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM connections WHERE driver = ? AND server = ? COLLATE NOCASE AND file_path = ? AND auth = ? AND user = ? COLLATE NOCASE`,
		c.Driver, c.Server, c.FilePath, c.Auth, c.User).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// DeleteConnection 刪除連線（密碼需另外從 secret 刪除）。
func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM connections WHERE id = ?`, id)
	return err
}

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
