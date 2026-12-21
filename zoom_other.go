//go:build !(darwin && purego)

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// setPageZoom 設定整頁縮放：Windows 是 WebView2 的 ZoomFactor、macOS（CGO 版）是
// WKWebView.pageZoom，兩者都會重新排版（等同瀏覽器的 Ctrl + +），不是放大鏡式縮放。
func setPageZoom(win *application.WebviewWindow, factor float64) {
	win.SetZoom(factor)
}
