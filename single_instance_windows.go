//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procIsIconic            = syscall.NewLazyDLL("user32.dll").NewProc("IsIconic")
	procShowWindow          = syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow")
	procSetForegroundWindow = syscall.NewLazyDLL("user32.dll").NewProc("SetForegroundWindow")
	procBringWindowToTop    = syscall.NewLazyDLL("user32.dll").NewProc("BringWindowToTop")
	procSwitchToThisWindow  = syscall.NewLazyDLL("user32.dll").NewProc("SwitchToThisWindow")
	singleInstanceMutex     windows.Handle
)

// acquireDesktopSingleInstance 使用按数据目录区分的命名互斥量保证同一份数据只运行一个桌面实例。
// 返回 already=true 表示已有实例在运行，调用方应直接退出。
func acquireDesktopSingleInstance(dataDir string) (already bool, release func()) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		abs = dataDir
	}
	key := strings.ToLower(filepath.Clean(abs))
	sum := sha256.Sum256([]byte("musicnet-desktop:" + key))
	name := `Local\MusicNetDesktop-` + hex.EncodeToString(sum[:12])
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false, func() {}
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			activateExistingDesktopWindow()
			return true, func() {}
		}
		// 无法创建互斥量时不阻止启动，避免系统策略限制导致程序打不开。
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return false, func() {}
	}
	singleInstanceMutex = h
	return false, func() {
		if singleInstanceMutex != 0 {
			_ = windows.CloseHandle(singleInstanceMutex)
			singleInstanceMutex = 0
		}
	}
}

// activateExistingDesktopWindow 找到已有 Wails 窗口并还原/置前。
// 刚启动时窗口可能还没创建完，短暂等待后再放弃。
func activateExistingDesktopWindow() {
	class, _ := syscall.UTF16PtrFromString("wailsWindow")
	title, _ := syscall.UTF16PtrFromString("MusicNet")
	for i := 0; i < 15; i++ {
		hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
		if hwnd != 0 {
			const swShow = 5
			if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
				procShowWindow.Call(hwnd, 9) // SW_RESTORE
			} else {
				procShowWindow.Call(hwnd, swShow)
			}
			procBringWindowToTop.Call(hwnd)
			procSetForegroundWindow.Call(hwnd)
			procSwitchToThisWindow.Call(hwnd, 1)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
