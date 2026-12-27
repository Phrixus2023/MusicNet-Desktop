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
	procDwmSetWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

// 玻璃风格下保留原生窗口圆角：Windows 11 使用 DWM 原生抗锯齿圆角，
// 经典深色与最大化状态改用 DWM 直角，避免透明像素或窗口区域裁剪在边角留下白底/毛刺；
// 仅在系统不支持 DWM 圆角属性时回退到 SetWindowRgn 裁剪。
// 最大化 / 还原状态会定时同步，切回经典风格时恢复直角窗口。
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

// 主线已切换到 WebView2 CompositionController 透明合成壳：
// 外沿圆角由页面 CSS（玻璃/亮色 24px，经典深色 10px）负责，系统级 SetWindowRgn / DWM 圆角不再参与，
// 否则硬裁剪或 DWM 原生圆角会覆盖页面的抗锯齿圆角与透明像素。
const compositionShellEnabled = true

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
	log.Printf("[window] 记录期望圆角: %dpx（由透明合成壳 CSS 圆角接管）", radius)
	if compositionShellEnabled {
		return
	}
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
	if compositionShellEnabled {
		return
	}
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
	// 优先使用 DWM 原生抗锯齿圆角 / 直角；不透明窗口不会露出透明像素白底。
	if setDwmCornerPreference(hwnd, want > 0) {
		procSetWindowRgn.Call(hwnd, 0, 1)
		if want > 0 {
			log.Printf("[window] 使用 DWM 原生抗锯齿圆角")
		}
		return
	}
	if want <= 0 {
		// 传 0 移除窗口区域，恢复系统默认的矩形窗口。
		procSetWindowRgn.Call(hwnd, 0, 1)
		return
	}
	// 旧系统不支持 DWM 圆角偏好时，回退为窗口区域硬裁剪。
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
	if compositionShellEnabled {
		return
	}
	go func() {
		time.Sleep(360 * time.Millisecond)
		applyWindowCornerOnce(true)
	}()
}

// setDwmCornerPreference 请求 Windows 11 DWM 使用带抗锯齿的圆角 / 直角；返回 false 表示系统不支持。
func setDwmCornerPreference(hwnd uintptr, round bool) bool {
	const (
		dwmwaWindowCornerPreference = 33
		dwmwcpDoNotRound            = 1
		dwmwcpRound                 = 2
	)
	pref := int32(dwmwcpDoNotRound)
	if round {
		pref = dwmwcpRound
	}
	r, _, _ := procDwmSetWindowAttribute.Call(hwnd, uintptr(dwmwaWindowCornerPreference), uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
	return r == 0
}
