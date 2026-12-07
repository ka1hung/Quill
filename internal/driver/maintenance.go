package driver

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// 維護工具（資料庫右鍵 › 工作）：備份、還原、匯入資料。
//
// MSSQL 的備份檔路徑在「伺服器上」；SQLite 是本機路徑（ServerSide 區分，介面據此標示）。

// BackupOptions 是「備份資料庫」對話框的選項。
type BackupOptions struct {
	Database     string `json:"database"`
	Path         string `json:"path"`
	Differential bool   `json:"differential"` // 差異備份（SQLite 不支援）
	CopyOnly     bool   `json:"copyOnly"`     // 僅複製備份
	Compression  bool   `json:"compression"`  // 壓縮備份（Express 不支援）
	Overwrite    bool   `json:"overwrite"`    // 覆寫現有的備份檔（MSSQL INIT；預設附加）
}

// BackupPlan 是開啟備份／還原對話框時先檢查的能力、權限與空間。
type BackupPlan struct {
	ServerSide      bool   `json:"serverSide"` // 路徑在伺服器上（MSSQL）；false＝本機（SQLite）
	DefaultPath     string `json:"defaultPath"`
	CanCompress     bool   `json:"canCompress"`
	CanDifferential bool   `json:"canDifferential"`
	CanBackup       bool   `json:"canBackup"`  // 目前登入有備份權限
	CanRestore      bool   `json:"canRestore"` // 目前登入有還原權限（唯讀連線一律 false）
	SizeBytes       int64  `json:"sizeBytes"`  // 估計的備份大小；-1＝未知
	FreeBytes       int64  `json:"freeBytes"`  // 備份位置所在磁碟的可用空間；-1＝未知
	Edition         string `json:"edition,omitempty"`
}

// BackupFile 是備份檔內的一個資料庫檔案（還原時可改名與位置）。
type BackupFile struct {
	Logical  string `json:"logical"`
	Physical string `json:"physical"` // 備份時的位置；還原時可改
	Type     string `json:"type"`     // data、log
	Size     int64  `json:"size"`
}

// BackupSet 是備份檔中的一個備份組（同一個檔案可附加多次備份）。
type BackupSet struct {
	Position int    `json:"position"`
	Database string `json:"database"` // 備份的資料庫名稱
	Finished string `json:"finished"` // 備份完成時間（RFC 3339）
	Kind     string `json:"kind"`     // full、differential、log
	Name     string `json:"name,omitempty"`
}

// BackupHeader 是備份檔的內容摘要（還原對話框列出）。
type BackupHeader struct {
	Sets []BackupSet `json:"sets"`
	// Position 是預設要還原的備份組（最新的完整或差異備份）。
	Position int `json:"position"`
	// Files 是該備份組的檔案；Physical 已換成建議的還原位置。
	Files []BackupFile `json:"files"`
	// Exists 表示目標資料庫已存在（還原會覆蓋，需二次確認）。
	Exists bool `json:"exists"`
}

// RestoreOptions 是「還原資料庫」對話框的選項。
type RestoreOptions struct {
	Database string `json:"database"` // 還原成的資料庫名稱
	Path     string `json:"path"`
	// Position 是要還原的備份組；差異備份會先自動還原同檔案中它之前最新的完整備份。
	Position int `json:"position"`
	// Move 是邏輯檔名 → 新的實體路徑（MSSQL WITH MOVE）。
	Move map[string]string `json:"move,omitempty"`
	// Replace 允許覆蓋現有的資料庫（使用者已二次確認）。
	Replace bool `json:"replace"`
	// CloseConnections 先關閉目標資料庫的現有連線（SINGLE_USER WITH ROLLBACK IMMEDIATE）。
	CloseConnections bool `json:"closeConnections"`
}

// Progress 回報長時間工作的進度：percent 為 0–100，-1 表示無法得知；text 為補充說明。
type Progress func(percent int, text string)

// InsertBatches 以參數化的多列 INSERT 寫入資料（匯入資料）：識別碼經 quote，值以 @p1、@p2… 帶入。
// maxParams 是一次語句的參數上限；maxRows 是一次語句的列數上限。回傳寫入的列數。
func InsertBatches(ctx context.Context, tx *sql.Tx, quote func(string) string, table string, columns []string,
	rows [][]any, maxParams, maxRows int, progress func(done int)) (int64, error) {
	if len(columns) == 0 || len(rows) == 0 {
		return 0, nil
	}
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = quote(c)
	}
	head := "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES "
	per := maxParams / len(columns)
	if per > maxRows {
		per = maxRows
	}
	if per < 1 {
		per = 1
	}
	var done int64
	for start := 0; start < len(rows); start += per {
		end := min(start+per, len(rows))
		var b strings.Builder
		b.WriteString(head)
		args := make([]any, 0, (end-start)*len(columns))
		n := 0
		for r := start; r < end; r++ {
			if r > start {
				b.WriteString(", ")
			}
			b.WriteByte('(')
			for c := range columns {
				if c > 0 {
					b.WriteString(", ")
				}
				n++
				name := "p" + strconv.Itoa(n)
				b.WriteString("@" + name)
				var v any
				if c < len(rows[r]) {
					v = rows[r][c]
				}
				args = append(args, sql.Named(name, v))
			}
			b.WriteByte(')')
		}
		res, err := tx.ExecContext(ctx, b.String(), args...)
		if err != nil {
			return done, err
		}
		if k, err := res.RowsAffected(); err == nil {
			done += k
		} else {
			done += int64(end - start)
		}
		if progress != nil {
			progress(end)
		}
	}
	return done, nil
}
