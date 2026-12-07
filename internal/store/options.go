package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"quill/internal/driver"
)

// QueryOptions 讀取已儲存連線的預設查詢選項；沒有存過時 ok 為 false。
func (s *Store) QueryOptions(ctx context.Context, connID string) (driver.QueryOptions, bool, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT query_options FROM connections WHERE id = ?`, connID).Scan(&raw); err != nil || raw == "" {
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return driver.DefaultQueryOptions(), false, err
	}
	o := driver.DefaultQueryOptions()
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		return driver.DefaultQueryOptions(), false, nil // 內容損毀就當作沒存過
	}
	return o, true, nil
}

// SetQueryOptions 把查詢選項存為連線預設；o 為 nil 時清除（回到 SSMS 預設）。
func (s *Store) SetQueryOptions(ctx context.Context, connID string, o *driver.QueryOptions) error {
	raw := ""
	if o != nil {
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE connections SET query_options = ? WHERE id = ?`, raw, connID)
	return err
}
