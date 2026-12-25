//go:build desktop && windows

package main

// ToggleMaximise 在最大化/还原前先移除窗口区域并暂停区域轮询，
// 让系统窗口动画在无裁剪状态下播放，动画结束后再按当前状态恢复圆角区域。
func (b *DesktopBridge) ToggleMaximise() {
	toggleMaximiseWindow()
}
