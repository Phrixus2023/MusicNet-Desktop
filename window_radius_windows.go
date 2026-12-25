//go:build windows

package main

import (
	"log"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procSetWindowRgn          = syscall.NewLazyDLL("user32.dll").NewProc("SetWindowRgn")
	procWinIsZoomed           = syscall.NewLazyDLL("user32.dll").NewProc("IsZoomed")
	procWinIsIconic           = syscall.NewLazyDLL("user32.dll").NewProc("IsIconic")
	procWinShowWindow         = syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow")
	procCreateRoundRectRgn    = syscall.NewLazyDLL("gdi32.dll").NewProc("CreateRoundRectRgn")
	procDeleteObject          = syscall.NewLazyDLL("gdi32.dll").NewProc("DeleteObject")
	procWinGetWindowThreadPID = syscall.NewLazyDLL("user32.dll").NewProc("GetWindowThreadProcessId")
)

// Smooth 玻璃风格下让整个原生窗口的外沿也裁成与内部三块玻璃面板一致的圆角。
// Windows 11 的 DWM 圆角固定较小，无法直接指定 24px，因此用窗口区域实现，
// 并定时跟随窗口缩放 / 最大化状态重新计算；切回经典风格时恢复矩形窗口。
type windowCornerState struct {
	mu             sync.Mutex
	radius         int
	started        bool
	animatingUntil time.Time
	hwnd           uintptr
	lastW          int32
	lastH          int32
	lastWant       int
}

var winCorner windowCornerState

func setWindowCornerRadius(radius int) {
	if radius < 0 {
		radius = 0
	}
	if radius > 64 {
		radius = 64
	}
	winCorner.mu.Lock()
	winCorner.radius = radius
	started := winCorner.started
	winCorner.started = true
	winCorner.mu.Unlock()
	log.Printf("[window] 请求窗口圆角: %dpx", radius)
	if !started {
		go windowCornerLoop()
		return
	}
	// 立即应用一次，不等下一次轮询。
	applyWindowCornerOnce(true)
}

func currentCornerRadius() int {
	winCorner.mu.Lock()
	defer winCorner.mu.Unlock()
	return winCorner.radius
}

func findOwnMainWindow() uintptr {
	class, _ := syscall.UTF16PtrFromString("wailsWindow")
	title, _ := syscall.UTF16PtrFromString("MusicNet")
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	procWinGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != uint32(windows.GetCurrentProcessId()) {
		return 0
	}
	return hwnd
}

func applyWindowCornerOnce(force bool) {
	radius := currentCornerRadius()
	winCorner.mu.Lock()
	hwnd := winCorner.hwnd
	until := winCorner.animatingUntil
	winCorner.mu.Unlock()
	if time.Now().Before(until) {
		return
	}

	if hwnd == 0 {
		hwnd = findOwnMainWindow()
		if hwnd == 0 {
			return
		}
		log.Printf("[window] 找到主窗口 hwnd=%d", hwnd)
		winCorner.mu.Lock()
		winCorner.hwnd = hwnd
		winCorner.mu.Unlock()
	}

	if iconic, _, _ := procWinIsIconic.Call(hwnd); iconic != 0 {
		return
	}
	zoomed, _, _ := procWinIsZoomed.Call(hwnd)
	// 最大化 / 贴边全屏时保持直角，避免屏幕边缘露出被裁掉的圆角。
	want := radius
	if zoomed != 0 {
		want = 0
	}

	var rect winRect
	if r, _, _ := procWinGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); r == 0 {
		winCorner.mu.Lock()
		winCorner.hwnd = 0
		winCorner.mu.Unlock()
		return
	}
	w := rect.Right - rect.Left
	h := rect.Bottom - rect.Top
	if w <= 0 || h <= 0 {
		return
	}
	winCorner.mu.Lock()
	same := !force && winCorner.lastW == w && winCorner.lastH == h && winCorner.lastWant == want
	winCorner.lastW, winCorner.lastH, winCorner.lastWant = w, h, want
	winCorner.mu.Unlock()
	if same {
		return
	}

	log.Printf("[window] 应用窗口圆角 hwnd=%d size=%dx%d radius=%d (zoomed=%d)", hwnd, w, h, want, zoomed)
	if want <= 0 {
		// 传 0 移除窗口区域，恢复系统默认的矩形窗口。
		procSetWindowRgn.Call(hwnd, 0, 1)
		return
	}
	d := uintptr(want * 2)
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(h+1), d, d)
	if rgn == 0 {
		return
	}
	if ok, _, _ := procSetWindowRgn.Call(hwnd, rgn, 1); ok == 0 {
		log.Printf("[window] SetWindowRgn 失败")
		// 失败时区域仍归调用方所有，需要释放。
		procDeleteObject.Call(rgn)
	} else {
		log.Printf("[window] 窗口圆角已应用 radius=%d size=%dx%d", want, w, h)
	}
}

func windowCornerLoop() {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		applyWindowCornerOnce(false)
	}
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

var procWinGetWindowRect = syscall.NewLazyDLL("user32.dll").NewProc("GetWindowRect")

func toggleMaximiseWindow() {
	hwnd := findOwnMainWindow()
	if hwnd == 0 {
		return
	}
	zoomed, _, _ := procWinIsZoomed.Call(hwnd)
	winCorner.mu.Lock()
	winCorner.hwnd = hwnd
	winCorner.animatingUntil = time.Now().Add(340 * time.Millisecond)
	winCorner.lastWant = -1
	winCorner.mu.Unlock()
	if currentCornerRadius() > 0 {
		procSetWindowRgn.Call(hwnd, 0, 1)
	}
	cmd := uintptr(3) // SW_MAXIMIZE
	if zoomed != 0 {
		cmd = 9 // SW_RESTORE
	}
	procWinShowWindow.Call(hwnd, cmd)
	go func() {
		time.Sleep(360 * time.Millisecond)
		applyWindowCornerOnce(true)
	}()
}
