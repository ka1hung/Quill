package main

import (
	"embed"
	"encoding/json"
	"errors"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"quill/internal/driver"
	_ "quill/internal/driver/sqlite"
	"quill/internal/service"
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

	app = application.New(application.Options{
		Name:        "Quill",
		Description: "SQLite + MSSQL query tool",
		Services: []application.Service{
			application.NewService(query),
		},
		MarshalError: marshalError,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Quill",
		Width:  1280,
		Height: 800,
		URL:    "/",
		// 深淺色跟隨系統（macOS 預設即跟隨系統外觀）
		Windows: application.WindowsWindow{Theme: application.SystemDefault},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
