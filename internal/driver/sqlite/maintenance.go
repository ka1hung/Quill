package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	msqlite "modernc.org/sqlite"

	"quill/internal/driver"
)

// mainFile 回傳 main 資料庫的檔案路徑（記憶體資料庫為空字串）。
func (s *Session) mainFile(ctx context.Context) string {
	var f sql.NullString
	s.db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&f)
	return f.String
}

// BackupPlan：SQLite 的備份檔在本機；不支援差異備份與壓縮。
func (s *Session) BackupPlan(ctx context.Context, database, path string) (driver.BackupPlan, error) {
	p := driver.BackupPlan{CanBackup: true, SizeBytes: -1, FreeBytes: -1}
	file := s.mainFile(ctx)
	p.CanRestore = !s.readOnly && file != ""
	if file != "" {
		base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		p.DefaultPath = filepath.Join(filepath.Dir(file), base+"_"+time.Now().Format("20060102")+".bak")
	}
	var pages, size int64
	if s.db.QueryRowContext(ctx, `SELECT page_count, page_size FROM pragma_page_count(), pragma_page_size()`).Scan(&pages, &size) == nil {
		p.SizeBytes = pages * size
	}
	target := path
	if target == "" {
		target = p.DefaultPath
	}
	if target != "" {
		p.FreeBytes = driver.DiskFree(filepath.Dir(target))
	}
	return p, nil
}

// BackupScript 回傳 VACUUM INTO 指令碼。
func (s *Session) BackupScript(o driver.BackupOptions) string {
	return "VACUUM INTO " + s.Literal(o.Path) + ";\n"
}

// Backup 以 VACUUM INTO 寫出一致的備份（路徑以參數帶入）。檔案已存在時，沒有勾選覆寫就拒絕。
func (s *Session) Backup(ctx context.Context, o driver.BackupOptions, p driver.Progress) error {
	path := strings.TrimSpace(o.Path)
	if path == "" {
		return driver.NewError(driver.CodeQuery, "請指定備份檔的位置。", "", nil)
	}
	if _, err := os.Stat(path); err == nil {
		if !o.Overwrite {
			return driver.NewError(driver.CodeQuery, "備份檔已存在："+path, "請換一個檔名，或勾選「覆寫現有的備份檔」。", nil)
		}
		if err := os.Remove(path); err != nil {
			return driver.NewError(driver.CodeQuery, "無法覆寫備份檔："+path, "請確認檔案沒有被其他程式開啟。", err)
		}
	}
	if p != nil {
		p(-1, "")
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		if ctx.Err() != nil {
			os.Remove(path)
			return driver.AsUserError(ctx.Err())
		}
		return wrapErr(err)
	}
	if p != nil {
		p(100, "")
	}
	return nil
}

// ReadBackup 確認檔案是 SQLite 資料庫，列出唯一的一個檔案。
func (s *Session) ReadBackup(ctx context.Context, path, database string, position int) (driver.BackupHeader, error) {
	h := driver.BackupHeader{Position: 1, Exists: true}
	st, err := os.Stat(path)
	if err != nil {
		return h, driver.NewError(driver.CodeFileNotFound, "找不到備份檔："+path, "", err)
	}
	db, err := sql.Open("sqlite", DSN(path, true, 0))
	if err != nil {
		return h, wrapErr(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema`).Scan(&n); err != nil {
		return h, driver.NewError(driver.CodeNotADatabase, "這個檔案不是 SQLite 資料庫，或已損毀。", "請確認選擇的是正確的備份檔。", err)
	}
	h.Sets = []driver.BackupSet{{Position: 1, Database: "main", Finished: st.ModTime().Format(time.RFC3339), Kind: "full"}}
	h.Files = []driver.BackupFile{{Logical: "main", Physical: s.mainFile(ctx), Type: "data", Size: st.Size()}}
	return h, nil
}

// RestoreScript：SQLite 沒有 RESTORE 語法；以註解說明還原方式。
func (s *Session) RestoreScript(o driver.RestoreOptions) string {
	return "-- SQLite 沒有 RESTORE 指令；Quill 以線上備份 API 把下列檔案的內容複製到目前的資料庫：\n-- " + o.Path + "\n"
}

// restorer 是 modernc.org/sqlite 連線提供的線上還原（sqlite3_backup，來源→目前連線的 main）。
type restorer interface {
	NewRestore(srcURI string) (*msqlite.Backup, error)
}

// Restore 先以 VACUUM INTO 自動備份目前的檔案，再用線上備份 API 把備份檔內容複製進來；回傳自動備份的位置。
func (s *Session) Restore(ctx context.Context, o driver.RestoreOptions, p driver.Progress) (string, error) {
	if s.readOnly {
		e := *driver.ErrReadOnly
		e.Err = errors.New("唯讀連線不能還原資料庫")
		return "", &e
	}
	file := s.mainFile(ctx)
	if file == "" {
		return "", driver.NewError(driver.CodeQuery, "記憶體資料庫不能還原。", "", nil)
	}
	src, err := filepath.Abs(o.Path)
	if err != nil || strings.EqualFold(filepath.Clean(src), filepath.Clean(file)) {
		return "", driver.NewError(driver.CodeQuery, "備份檔不能是目前開啟的資料庫本身。", "", err)
	}
	if _, err := s.ReadBackup(ctx, src, "", 1); err != nil {
		return "", err
	}
	if p != nil {
		p(-1, "")
	}
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	safety := filepath.Join(filepath.Dir(file), base+".before-restore-"+time.Now().Format("20060102-150405")+".db")
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, safety); err != nil {
		return "", driver.NewError(driver.CodeQuery, "還原前自動備份目前的資料庫失敗，沒有還原。", "請確認資料夾可以寫入且空間足夠。", err)
	}
	err = s.conn.Raw(func(dc any) error {
		r, ok := dc.(restorer)
		if !ok {
			return errors.New("這個 SQLite 驅動程式不支援線上還原")
		}
		b, err := r.NewRestore(src)
		if err != nil {
			return err
		}
		for {
			more, err := b.Step(1024)
			if err != nil {
				b.Finish()
				return err
			}
			if !more {
				break
			}
			if ctx.Err() != nil {
				b.Finish()
				return ctx.Err()
			}
		}
		return b.Finish()
	})
	if err != nil {
		if ctx.Err() != nil {
			return safety, driver.AsUserError(ctx.Err())
		}
		return safety, driver.NewError(driver.CodeQuery, "還原失敗；目前的資料庫已先備份在："+safety, "", err)
	}
	if p != nil {
		p(100, "")
	}
	return safety, nil
}

// InsertRows 在交易中以參數化多列 INSERT 寫入。
func (s *Session) InsertRows(ctx context.Context, table driver.ObjectRef, columns []string, rows [][]any, progress func(done int)) (int64, error) {
	if s.readOnly {
		e := *driver.ErrReadOnly
		e.Err = errors.New("唯讀連線不能匯入資料")
		return 0, &e
	}
	db := table.Database
	if db == "" {
		db = "main"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, wrapErr(err)
	}
	n, err := driver.InsertBatches(ctx, tx, quoteIdent, quoteIdent(db)+"."+quoteIdent(table.Name), columns, rows, 30000, 500, progress)
	if err != nil {
		tx.Rollback()
		return 0, wrapErr(err)
	}
	if err := tx.Commit(); err != nil {
		return 0, wrapErr(err)
	}
	return n, nil
}

// CreateTableScript 以 TEXT 欄位建立新資料表（匯入資料到新資料表）。
func (s *Session) CreateTableScript(table driver.ObjectRef, columns []string) string {
	db := table.Database
	if db == "" {
		db = "main"
	}
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = "    " + quoteIdent(c) + " TEXT"
	}
	return "CREATE TABLE " + quoteIdent(db) + "." + quoteIdent(table.Name) + " (\n" + strings.Join(cols, ",\n") + "\n)"
}
