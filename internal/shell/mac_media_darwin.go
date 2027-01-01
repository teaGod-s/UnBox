//go:build darwin && !ios && !server

package shell

/*
#cgo CFLAGS: -mmacosx-version-min=12.0 -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit -mmacosx-version-min=12.0

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/message.h>
#import <objc/runtime.h>

static WKWebView* unboxFindWKWebView(NSView* view) {
	if (view == nil) {
		return nil;
	}
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView*)view;
	}
	for (NSView* subview in view.subviews) {
		WKWebView* found = unboxFindWKWebView(subview);
		if (found != nil) {
			return found;
		}
	}
	return nil;
}

// Wails 目前没有暴露 macOS WKWebView 的画中画偏好。WebKit 默认把它设为 NO，
// 但 DOM 仍暴露 webkitSetPresentationMode/requestPictureInPicture，调用会静默
// 失败。这里通过运行时选择器开启，缺失时安全返回 0，不绑定私有符号。
static int unboxEnablePictureInPicture(void* nativeWindow) {
	if (nativeWindow == NULL) {
		return 0;
	}
	NSWindow* window = (NSWindow*)nativeWindow;
	WKWebView* webView = unboxFindWKWebView(window.contentView);
	if (webView == nil) {
		return 0;
	}
	WKPreferences* preferences = webView.configuration.preferences;
	SEL setter = sel_registerName("_setAllowsPictureInPictureMediaPlayback:");
	if (![preferences respondsToSelector:setter]) {
		return 0;
	}
	((void (*)(id, SEL, BOOL))objc_msgSend)(preferences, setter, YES);
	SEL getter = sel_registerName("_allowsPictureInPictureMediaPlayback");
	if (![preferences respondsToSelector:getter]) {
		return 1;
	}
	return ((BOOL (*)(id, SEL))objc_msgSend)(preferences, getter) ? 1 : 0;
}
*/
import "C"

import (
	"log"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// enableMacMediaPlayback 在 WKWebView 建好后的导航开始与完成阶段各尝试一次开启
// 画中画偏好。开始阶段成功可让页面首次检测就拿到真实能力；完成阶段兜底，避免
// WebView 创建时序差异让开关漏掉。
func enableMacMediaPlayback(window *application.WebviewWindow) {
	if window == nil {
		return
	}
	var configured atomic.Bool
	configure := func(_ *application.WindowEvent) {
		if configured.Load() {
			return
		}
		application.InvokeSync(func() {
			if configured.Load() {
				return
			}
			nativeWindow := window.NativeWindow()
			if nativeWindow == nil || C.unboxEnablePictureInPicture(nativeWindow) == 0 {
				return
			}
			if configured.CompareAndSwap(false, true) {
				log.Printf("macOS 画中画已启用")
			}
		})
	}
	window.OnWindowEvent(events.Mac.WebViewDidStartProvisionalNavigation, configure)
	window.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, configure)
}
