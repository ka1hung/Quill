//go:build !(darwin && purego)

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// fixMacHover 只有 macOS 的 CGO-free 後端需要（見 machover_darwin_purego.go）。
func fixMacHover(*application.WebviewWindow) {}
