package store

import (
	"context"
	"time"
)

// PackBodies 回傳所有查詢包的原始 JSON，依名稱排序。
func (s *Store) PackBodies(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT body FROM query_packs ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// PutPack 新增或取代同名的查詢包。
func (s *Store) PutPack(ctx context.Context, name, body string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO query_packs (name, body, imported) VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET body = excluded.body, imported = excluded.imported`,
		name, body, time.Now().UnixMilli())
	return err
}

// DeletePack 刪除查詢包。
func (s *Store) DeletePack(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM query_packs WHERE name = ?`, name)
	return err
}
