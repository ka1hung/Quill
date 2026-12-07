//go:build darwin && purego

package main

import (
	"sync/atomic"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// fixMacHover 修正 Wails v3 CGO-free（purego）後端的問題：
// EnableFileDrop 會在 WKWebView 上方加一層 WailsWebviewDrag 視圖，CGO 版以
// hitTest: 回傳 nil 讓滑鼠穿透，purego 版漏了這個方法，結果滑鼠移動事件被吃掉，
// 網頁收不到 hover（右鍵子選單無法停留展開、:hover 樣式全部失效）。
// 這裡在該類別註冊後補上同樣的 hitTest:。拖放檔案靠 registerForDraggedTypes，不受影響。
func fixMacHover(win *application.WebviewWindow) {
	var done atomic.Bool
	try := func(*application.WindowEvent) {
		if done.Load() {
			return
		}
		cls := objc.GetClass("WailsWebviewDrag")
		if cls == 0 {
			return
		}
		done.Store(true)
		// - (NSView *)hitTest:(NSPoint)point { return nil; }
		// NSPoint 走浮點暫存器，這裡用不到，只接 self 與 _cmd 即可。
		imp := objc.NewIMP(func(self objc.ID, cmd objc.SEL) objc.ID { return 0 })
		cls.AddMethod(objc.RegisterName("hitTest:"), imp, "@@:{CGPoint=dd}")
	}
	win.OnWindowEvent(events.Common.WindowRuntimeReady, try)
	win.OnWindowEvent(events.Mac.WindowDidBecomeKey, try)
	win.OnWindowEvent(events.Common.WindowShow, try)
}
