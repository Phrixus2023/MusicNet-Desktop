//go:build !windows

package main

// setWindowCornerRadius 只在 Windows 原生桌面壳上启用，其他平台无需处理。
func setWindowCornerRadius(radius int) {}