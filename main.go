package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// 前端建置結果（frontend/dist）嵌入執行檔。
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := application.New(application.Options{
		Name:        "Quill",
		Description: "SQLite + MSSQL query tool",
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
