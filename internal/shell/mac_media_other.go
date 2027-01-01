//go:build !darwin || ios || server

package shell

import "github.com/wailsapp/wails/v3/pkg/application"

// enableMacMediaPlayback 只在 macOS 原生桌面构建中执行。
func enableMacMediaPlayback(_ *application.WebviewWindow) {}
