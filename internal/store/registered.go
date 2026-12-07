package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Registration 是「已註冊的伺服器」中的一筆：指向一個已儲存的連線，另有顯示名稱與所屬群組。
type Registration struct {
	ID     string `json:"id"`
	ConnID string `json:"connId"`
	Name   string `json:"name"`
	Group  string `json:"group"` // 空字串＝最上層
}

// ErrGroupExists 表示已有同名的伺服器群組。
var ErrGroupExists = errors.New("server group exists")

// ServerGroups 回傳伺服器群組（依名稱排序）。
func (s *Store) ServerGroups(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM server_groups ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// AddServerGroup 新增伺服器群組；同名（不分大小寫）時回傳 ErrGroupExists。
func (s *Store) AddServerGroup(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM server_groups WHERE name = ? COLLATE NOCASE`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrGroupExists
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO server_groups(name) VALUES (?)`, name)
	return err
}

// RenameServerGroup 重新命名群組，群組內的註冊一併移過去。
func (s *Store) RenameServerGroup(ctx context.Context, oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if strings.EqualFold(oldName, newName) && oldName == newName {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM server_groups WHERE name = ? COLLATE NOCASE AND name <> ?`, newName, oldName).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrGroupExists
	}
	if _, err := tx.ExecContext(ctx, `UPDATE server_groups SET name = ? WHERE name = ?`, newName, oldName); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE registered_servers SET group_name = ? WHERE group_name = ?`, newName, oldName); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteServerGroup 刪除群組與其中的註冊（同 SSMS）。已儲存的連線本身不刪除。
func (s *Store) DeleteServerGroup(ctx context.Context, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM registered_servers WHERE group_name = ?`, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM server_groups WHERE name = ?`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// Registrations 回傳所有註冊（已刪除的連線不列出），依群組與名稱排序。
func (s *Store) Registrations(ctx context.Context) ([]Registration, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.conn_id, r.name, r.group_name FROM registered_servers r
		JOIN connections c ON c.id = r.conn_id ORDER BY r.group_name COLLATE NOCASE, r.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Registration{}
	for rows.Next() {
		var r Registration
		if err := rows.Scan(&r.ID, &r.ConnID, &r.Name, &r.Group); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Registration 依 ID 讀取一筆註冊。
func (s *Store) Registration(ctx context.Context, id string) (Registration, bool, error) {
	var r Registration
	err := s.db.QueryRowContext(ctx, `SELECT id, conn_id, name, group_name FROM registered_servers WHERE id = ?`, id).
		Scan(&r.ID, &r.ConnID, &r.Name, &r.Group)
	if err == sql.ErrNoRows {
		return r, false, nil
	}
	return r, err == nil, err
}

// PutRegistration 新增或更新註冊；ID 空白時產生新 ID。群組不存在時一併建立。
func (s *Store) PutRegistration(ctx context.Context, r Registration) (Registration, error) {
	if r.ID == "" {
		r.ID = newID()
	}
	r.Group = strings.TrimSpace(r.Group)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if r.Group != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO server_groups(name) SELECT ? WHERE NOT EXISTS
			(SELECT 1 FROM server_groups WHERE name = ? COLLATE NOCASE)`, r.Group, r.Group); err != nil {
			return r, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO registered_servers(id, conn_id, name, group_name) VALUES (?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET conn_id = excluded.conn_id, name = excluded.name, group_name = excluded.group_name`,
		r.ID, r.ConnID, r.Name, r.Group); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

// DeleteRegistration 移除註冊（已儲存的連線本身不刪除）。
func (s *Store) DeleteRegistration(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM registered_servers WHERE id = ?`, id)
	return err
}
