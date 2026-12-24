//go:build !windows

package main

// 非 Windows 平台暂不做进程级单实例限制（当前发行目标为 Windows）。
func acquireDesktopSingleInstance(dataDir string) (already bool, release func()) {
	return false, func() {}
}
