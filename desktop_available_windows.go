//go:build windows

package main

// desktopShellUsable 在 Windows 上仅当构建包含 Wails 桌面壳且系统已有 WebView2 Runtime 时启用原生窗口；
// 否则回退到浏览器独立窗口，避免新机因缺少 WebView2 直接启动失败。
func desktopShellUsable() bool {
	return desktopShellAvailable && webView2Available()
}
