//go:build darwin && purego

package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// setPageZoom 設定整頁縮放。Wails v3 的 CGO-free（purego）後端 SetZoom 用的是
// WKWebView 的 magnification（放大鏡式：畫面變大但不重新排版，右邊與下面會被切掉），
// CGO 版則用 pageZoom（重新排版，同 Safari 的 ⌘+）。這裡直接找出 WKWebView 設定 pageZoom
// （macOS 11 起才有；更舊的系統退回 Wails 的 SetZoom）。
func setPageZoom(win *application.WebviewWindow, factor float64) {
	nsWindow := win.NativeWindow()
	if nsWindow == nil {
		return
	}
	application.InvokeSync(func() {
		wk := findWKWebView(objc.ID(nsWindow).Send(objc.RegisterName("contentView")))
		if wk == 0 || !objc.Send[bool](wk, objc.RegisterName("respondsToSelector:"), objc.RegisterName("setPageZoom:")) {
			go win.SetZoom(factor)
			return
		}
		wk.Send(objc.RegisterName("setMagnification:"), float64(1)) // 清掉可能殘留的放大鏡縮放
		wk.Send(objc.RegisterName("setPageZoom:"), factor)
	})
}

// findWKWebView 在視圖樹中找出 WKWebView（Wails 把它加在 contentView 底下）。
func findWKWebView(view objc.ID) objc.ID {
	if view == 0 {
		return 0
	}
	cls := objc.GetClass("WKWebView")
	if cls == 0 {
		return 0
	}
	if objc.Send[bool](view, objc.RegisterName("isKindOfClass:"), cls) {
		return view
	}
	subviews := view.Send(objc.RegisterName("subviews"))
	n := objc.Send[uint](subviews, objc.RegisterName("count"))
	for i := uint(0); i < n; i++ {
		if wk := findWKWebView(subviews.Send(objc.RegisterName("objectAtIndex:"), i)); wk != 0 {
			return wk
		}
	}
	return 0
}
