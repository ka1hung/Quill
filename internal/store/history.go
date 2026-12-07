package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// HistoryEntry 是一筆查詢歷史。
type HistoryEntry struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Driver    string    `json:"driver"`
	Server    string    `json:"server"`
	User      string    `json:"user"`
	Database  string    `json:"database"`
	SQL       string    `json:"sql"`
	ElapsedMs int64     `json:"elapsedMs"`
	Rows      int64     `json:"rows"`
	OK        bool      `json:"ok"`
}

// maxHistory 是保留的歷史筆數上限；超過時刪除最舊的。
const maxHistory = 10_000

// AddHistory 新增一筆歷史，並維持筆數上限。
func (s *Store) AddHistory(ctx context.Context, h HistoryEntry) error {
	if h.At.IsZero() {
		h.At = time.Now()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO history (at, driver, server, user, database, sql, elapsed_ms, rows, ok)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		h.At.UnixMilli(), h.Driver, h.Server, h.User, h.Database, h.SQL, h.ElapsedMs, h.Rows, h.OK)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM history WHERE id <= (SELECT id FROM history ORDER BY id DESC LIMIT 1 OFFSET ?)`, maxHistory)
	return err
}

// History 回傳最近的歷史（新的在前）。query 以空白分隔的每個詞都要出現在 SQL、伺服器或資料庫中（不分大小寫）。
func (s *Store) History(ctx context.Context, query string, offset, limit int) ([]HistoryEntry, error) {
	where := []string{"1 = 1"}
	var args []any
	for _, w := range strings.Fields(query) {
		where = append(where, `(sql LIKE ? ESCAPE '\' OR server LIKE ? ESCAPE '\' OR database LIKE ? ESCAPE '\')`)
		pat := "%" + likeEscape(w) + "%"
		args = append(args, pat, pat, pat)
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, driver, server, user, database, sql, elapsed_ms, rows, ok
		FROM history WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		var at int64
		if err := rows.Scan(&h.ID, &at, &h.Driver, &h.Server, &h.User, &h.Database, &h.SQL, &h.ElapsedMs, &h.Rows, &h.OK); err != nil {
			return nil, err
		}
		h.At = time.UnixMilli(at)
		out = append(out, h)
	}
	return out, rows.Err()
}

// ClearHistory 刪除所有歷史。
func (s *Store) ClearHistory(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM history`)
	return err
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Draft 是自動保存的查詢視窗內容（程式重新開啟時還原）。不含密碼。
type Draft struct {
	Key      string `json:"key"`
	Order    int    `json:"order"`
	FilePath string `json:"filePath"`
	Text     string `json:"text"`
	Dirty    bool   `json:"dirty"`
	Driver   string `json:"driver"`
	Server   string `json:"server"`
	User     string `json:"user"`
	Database string `json:"database"`
	ReadOnly bool   `json:"readOnly"`
}

// PutDraft 新增或更新自動保存的內容。
func (s *Store) PutDraft(ctx context.Context, d Draft) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO drafts (key, ord, file_path, text, dirty, driver, server, user, database, read_only, updated)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET ord=excluded.ord, file_path=excluded.file_path, text=excluded.text, dirty=excluded.dirty,
		driver=excluded.driver, server=excluded.server, user=excluded.user, database=excluded.database,
		read_only=excluded.read_only, updated=excluded.updated`,
		d.Key, d.Order, d.FilePath, d.Text, d.Dirty, d.Driver, d.Server, d.User, d.Database, d.ReadOnly, time.Now().UnixMilli())
	return err
}

// DeleteDraft 刪除自動保存的內容（使用者關閉查詢視窗時）。
func (s *Store) DeleteDraft(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM drafts WHERE key = ?`, key)
	return err
}

// Drafts 回傳所有自動保存的內容，依分頁順序。
func (s *Store) Drafts(ctx context.Context) ([]Draft, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, ord, file_path, text, dirty, driver, server, user, database, read_only
		FROM drafts ORDER BY ord, updated`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Draft{}
	for rows.Next() {
		var d Draft
		if err := rows.Scan(&d.Key, &d.Order, &d.FilePath, &d.Text, &d.Dirty, &d.Driver, &d.Server, &d.User, &d.Database, &d.ReadOnly); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// FindConnectionFor 找出最近使用、相同驅動程式＋伺服器（或檔案）＋登入的已存連線（還原查詢視窗時重新連線用）。
func (s *Store) FindConnectionFor(ctx context.Context, driverName, server, user string) (Connection, bool, error) {
	c, err := scanConn(s.db.QueryRowContext(ctx, `SELECT `+connCols+` FROM connections
		WHERE driver = ? AND (server = ? COLLATE NOCASE OR file_path = ?) AND (user = ? COLLATE NOCASE OR user = '')
		ORDER BY user = '', last_used DESC LIMIT 1`, driverName, server, server, user))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Connection{}, false, nil
		}
		return Connection{}, false, err
	}
	return c, true, nil
}
