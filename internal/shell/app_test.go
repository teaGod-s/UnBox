package shell

import (
	"os"
	"runtime"
	"testing"
)

func TestForceLinuxX11Backend(t *testing.T) {
	t.Setenv("GDK_BACKEND", "")
	forceLinuxX11Backend()
	if runtime.GOOS == "linux" {
		if got := os.Getenv("GDK_BACKEND"); got != "x11" {
			t.Fatalf("Linux 下 GDK_BACKEND = %q, 期望 x11", got)
		}
		return
	}
	if got := os.Getenv("GDK_BACKEND"); got != "" {
		t.Fatalf("非 Linux 下 GDK_BACKEND = %q, 期望保持为空", got)
	}
}

// Wails 的 macOS WebView 默认不启用元素全屏，必须显式打开；否则播放器的
// requestFullscreen/webkitRequestFullscreen 会直接缺失，全屏按钮看似无响应。
func TestMainWindowOptionsEnablesMacFullscreen(t *testing.T) {
	opts := mainWindowOptions()
	pref := opts.Mac.WebviewPreferences.FullscreenEnabled
	if !pref.IsSet() || !pref.Get() {
		t.Fatalf("macOS 主窗口 FullscreenEnabled = %#v，期望显式启用", pref)
	}
}
