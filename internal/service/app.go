package service

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"

	"quill/internal/driver"
	"quill/internal/update"
)

// EventOpenFiles 通知前端開啟檔案（拖曳、檔案關聯、第二個執行個體）。
const EventOpenFiles = "app:open-files"

// OpenFilesEvent 是 EventOpenFiles 的資料。
type OpenFilesEvent struct {
	Paths []string `json:"paths"`
}

// sqliteExts 是視為 SQLite 資料庫的副檔名（也用於檔案關聯）。
var sqliteExts = []string{".db", ".sqlite", ".sqlite3", ".db3"}

// SQLiteExtensions 回傳 SQLite 檔案副檔名（含點）。
func SQLiteExtensions() []string { return append([]string(nil), sqliteExts...) }

// AppService 處理與查詢無關的應用程式層功能。
type AppService struct {
	emit Emitter
	// QuitFunc 真正結束程式（main 中設定；不是前端可呼叫的方法）。
	QuitFunc func() `json:"-"`
	// RevealFunc 在檔案總管／Finder 顯示檔案（main 中設定，service 不直接相依 Wails 視窗層）。
	RevealFunc func(path string) error `json:"-"`
	// ZoomFunc 設定整個視窗的介面縮放（main 中設定；各平台實作不同）。
	ZoomFunc func(factor float64) `json:"-"`

	mu      sync.Mutex
	ready   bool     // 前端已呼叫 TakePendingFiles
	pending []string // 前端就緒前收到的檔案
}

// NewAppService 建立服務。
func NewAppService(emit Emitter) *AppService { return &AppService{emit: emit} }

// EventCloseRequested：使用者要關閉主視窗；前端確認（未認可的交易等）後呼叫 ConfirmQuit。
const EventCloseRequested = "app:close-requested"

// ConfirmQuit 前端確認完畢後結束程式。
func (a *AppService) ConfirmQuit() {
	if a.QuitFunc != nil {
		a.QuitFunc()
	}
}

// 介面縮放範圍（1 = 100%）。
const (
	MinZoom = 0.5
	MaxZoom = 3.0
)

// ClampZoom 把縮放比例限制在 MinZoom～MaxZoom；無效值視為 100%。
func ClampZoom(factor float64) float64 {
	if factor != factor || factor <= 0 { // NaN 或非正數
		return 1
	}
	return min(MaxZoom, max(MinZoom, factor))
}

// SetZoom 設定整個視窗的介面縮放（物件總管、結果方格、選單等一起放大縮小；1 = 100%）。
// 與查詢編輯器自己的縮放（Ctrl+滾輪）各自獨立。
func (a *AppService) SetZoom(factor float64) {
	if a.ZoomFunc != nil {
		a.ZoomFunc(ClampZoom(factor))
	}
}

// OpenFiles 由 Go 端（拖曳、檔案關聯）呼叫：前端就緒時送事件，否則暫存。
func (a *AppService) OpenFiles(paths []string) {
	var keep []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		return
	}
	a.mu.Lock()
	if !a.ready {
		a.pending = append(a.pending, keep...)
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	a.emit.Emit(EventOpenFiles, OpenFilesEvent{Paths: keep})
}

// TakePendingFiles 由前端啟動完成後呼叫，取回啟動前收到的檔案；之後的檔案改以事件送達。
func (a *AppService) TakePendingFiles() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ready = true
	out := a.pending
	a.pending = nil
	return out
}

// FileKind 回傳 "sqlite"、"sql" 或 ""，前端據此決定開啟方式。
func (a *AppService) FileKind(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	for _, e := range sqliteExts {
		if ext == e {
			return "sqlite"
		}
	}
	if ext == ".sql" {
		return "sql"
	}
	// 沒有副檔名或其他副檔名：看檔頭
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 16)
	if n, _ := f.Read(head); n == 16 && string(head) == "SQLite format 3\x00" {
		return "sqlite"
	}
	return "sql"
}

// ReadTextFile 讀取 .sql 指令碼，依 BOM 判斷 UTF-8／UTF-16；
// 無 BOM 且不是合法 UTF-8 時視為 Big5（SSMS 在繁中 Windows 以 ANSI 存檔的情況）。
func (a *AppService) ReadTextFile(ctx context.Context, path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", driver.NewError(driver.CodeFileNotFound, "無法讀取檔案："+path, "請確認檔案存在且有讀取權限。", err)
	}
	return DecodeText(b), nil
}

// RevealFile 在檔案總管／Finder 開啟檔案所在資料夾並選取該檔（頁籤右鍵「開啟包含資料夾」）。
func (a *AppService) RevealFile(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return driver.NewError(driver.CodeFileNotFound, "找不到檔案："+path, "檔案可能已被移動或刪除。", err)
	}
	if a.RevealFunc == nil {
		return driver.NewError(driver.CodeFileNotFound, "無法開啟資料夾："+filepath.Dir(path), "", nil)
	}
	if err := a.RevealFunc(path); err != nil {
		return driver.NewError(driver.CodeFileNotFound, "無法開啟資料夾："+filepath.Dir(path), "", err)
	}
	return nil
}

// WriteTextFile 儲存 .sql 指令碼：UTF-8 含 BOM、CRLF 換行（SSMS 可直接開啟，中文不會變亂碼）。
// 先寫暫存檔再改名，避免寫到一半失敗時毀掉原檔。
func (a *AppService) WriteTextFile(ctx context.Context, path, text string) error {
	if path == "" {
		return driver.NewError(driver.CodeFileNotFound, "請指定要儲存的檔案。", "", nil)
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	tmp := path + ".quill-tmp"
	if err := os.WriteFile(tmp, append([]byte("\xef\xbb\xbf"), text...), 0o644); err != nil {
		return driver.NewError(driver.CodeFileNotFound, "無法儲存檔案："+path, "請確認資料夾存在且有寫入權限。", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return driver.NewError(driver.CodeFileNotFound, "無法儲存檔案："+path, "檔案可能被其他程式開啟或設為唯讀。", err)
	}
	return nil
}

// DecodeText 把檔案內容轉為字串（見 ReadTextFile）。
func DecodeText(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:])
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		if s, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(b); err == nil {
			return string(s)
		}
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		if s, err := unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewDecoder().Bytes(b); err == nil {
			return string(s)
		}
	}
	if utf8.Valid(b) {
		return string(b)
	}
	if s, err := traditionalchinese.Big5.NewDecoder().Bytes(b); err == nil {
		return string(s)
	}
	return string(b)
}

// AppVersion 回傳目前的版本（開發建置為 dev）。
func (a *AppService) AppVersion() string { return update.Version }

// CheckUpdate 向 GitHub Releases 查詢是否有新版本（只查詢，不下載）。開發建置回傳 Enabled=false。
func (a *AppService) CheckUpdate(ctx context.Context) (update.Info, error) {
	info, err := update.Check(ctx)
	if err != nil {
		return info, driver.NewError(driver.CodeUnknown, "無法檢查更新。", "請確認可以連上網際網路（github.com），稍後再試。", err)
	}
	return info, nil
}
