package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"quill/internal/driver"
	_ "quill/internal/driver/mssql"
	_ "quill/internal/driver/sqlite"
	"quill/internal/service"
	"quill/internal/store"
)

// 前端建置結果（frontend/dist）嵌入執行檔。
//
//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// 登記事件型別，讓綁定產生器產生前端的強型別事件。
	application.RegisterEvent[service.ResultSetEvent](service.EventResultSet)
	application.RegisterEvent[service.RowsEvent](service.EventRows)
	application.RegisterEvent[service.MessageEvent](service.EventMessage)
	application.RegisterEvent[service.DoneEvent](service.EventDone)
	application.RegisterEvent[service.TextEvent](service.EventText)
	application.RegisterEvent[service.OpenFilesEvent](service.EventOpenFiles)
	application.RegisterEvent[service.ServersEvent](service.EventExplorerServers)
	application.RegisterEvent[struct{}](service.EventCloseRequested)
}

// marshalError 把服務方法回傳的錯誤轉為 {"code","message","suggestion","detail"}，
// 前端據此顯示白話訊息與「詳細資料」。
func marshalError(err error) []byte {
	var ue *driver.Error
	if !errors.As(err, &ue) {
		ue = driver.AsUserError(err)
	}
	b, jerr := json.Marshal(ue)
	if jerr != nil {
		return nil
	}
	return b
}

func main() {
	var app *application.App
	emitter := service.EmitterFunc(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	query := service.NewQueryService(emitter)
	appSvc := service.NewAppService(emitter)
	st := openStore()
	conns := service.NewConnectionService(st, query)
	history := service.NewHistoryService(st, query)
	registered := service.NewRegisteredService(st, conns)
	packs := service.NewPackService(st)
	explorer := service.NewExplorerService(emitter, query)
	maint := service.NewMaintenanceService(emitter, explorer)

	app = application.New(application.Options{
		Name:        "Quill",
		Description: "SQLite + MSSQL query tool",
		Services: []application.Service{
			application.NewService(query),
			application.NewService(appSvc),
			application.NewService(conns),
			application.NewService(explorer),
			application.NewService(history),
			application.NewService(registered),
			application.NewService(packs),
			application.NewService(maint),
		},
		// 檔案關聯：雙擊 .db 等檔案開啟（Windows 由命令列參數、macOS 由系統事件傳入）
		FileAssociations: service.SQLiteExtensions(),
		// 已開啟時再雙擊檔案：交給既有視窗開啟，不另開程式
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "tw.quill.app",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if len(data.Args) > 1 {
					appSvc.OpenFiles(data.Args[1:])
				}
				if w := app.Window.Current(); w != nil {
					w.Restore()
					w.Focus()
				}
			},
		},
		MarshalError: marshalError,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		appSvc.OpenFiles([]string{e.Context().Filename()})
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "Quill",
		Width:          1280,
		Height:         800,
		URL:            "/",
		EnableFileDrop: true,
		// 深淺色跟隨系統（macOS 預設即跟隨系統外觀）
		Windows: application.WindowsWindow{Theme: application.SystemDefault},
	})
	fixMacHover(win)
	// 拖曳檔案進視窗即開（前端根元素標示 data-file-drop-target）
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		appSvc.OpenFiles(e.Context().DroppedFiles())
	})

	// 關閉主視窗：先交給前端確認（未認可的交易），確認後才真正結束
	var allowClose atomic.Bool
	appSvc.RevealFunc = func(path string) error { return app.Env.OpenFileManager(path, true) }
	appSvc.ZoomFunc = func(factor float64) { setPageZoom(win, factor) }
	appSvc.QuitFunc = func() {
		allowClose.Store(true)
		app.Quit()
	}
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if allowClose.Load() {
			return
		}
		e.Cancel()
		app.Event.Emit(service.EventCloseRequested, struct{}{})
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openStore 開啟本機設定資料庫；使用者設定資料夾無法寫入時改用暫存資料夾（設定不會保留，但程式可用）。
func openStore() *store.Store {
	ctx := context.Background()
	if path, err := store.DefaultPath(); err == nil {
		if st, err := store.Open(ctx, path); err == nil {
			return st
		} else {
			log.Printf("本機設定資料庫無法開啟：%v", err)
		}
	}
	st, err := store.Open(ctx, filepath.Join(os.TempDir(), "Quill", "quill.db"))
	if err != nil {
		log.Fatal(err)
	}
	return st
}
