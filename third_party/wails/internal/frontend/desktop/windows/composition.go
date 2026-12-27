//go:build windows

package windows

import (
	"fmt"
	"log"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/wails/v2/internal/frontend/desktop/windows/winc/w32"
	"golang.org/x/sys/windows"
)

// 透明合成壳所需的 Win32 消息常量（部分 w32 包未导出）。
const (
	wmCompositionEraseBkgnd = 0x0014
	wmCompositionSetCursor  = 0x0020
	wmCompositionMouseFirst = 0x0200
	wmCompositionMouseLast  = 0x020E
	wmCompositionMouseLeave = 0x02A3

	wmCompositionMouseMove       = 0x0200
	wmCompositionLeftButtonDown  = 0x0201
	wmCompositionLeftButtonUp    = 0x0202
	wmCompositionLeftButtonDbl   = 0x0203
	wmCompositionRightButtonDown = 0x0204
	wmCompositionRightButtonUp   = 0x0205
	wmCompositionRightButtonDbl  = 0x0206
	wmCompositionMiddleButtonDn  = 0x0207
	wmCompositionMiddleButtonUp  = 0x0208
	wmCompositionMiddleButtonDbl = 0x0209
	wmCompositionMouseWheel      = 0x020A
	wmCompositionXButtonDown     = 0x020B
	wmCompositionXButtonUp       = 0x020C
	wmCompositionXButtonDbl      = 0x020D
	wmCompositionMouseHWheel     = 0x020E

	tmeLeave = 0x00000002
)

var (
	procDCompositionCreateDevice = syscall.NewLazyDLL("dcomp.dll").NewProc("DCompositionCreateDevice")
	iidIDCompositionDevice       = windows.GUID{
		Data1: 0xC37EA93A,
		Data2: 0xE7AA,
		Data3: 0x450D,
		Data4: [8]byte{0xB1, 0x6F, 0x97, 0x46, 0xCB, 0x04, 0x07, 0xF3},
	}
)

// DirectComposition ABI 中需要用到的虚表槽位（从 IUnknown 起算）。
const (
	dcompVTblCommit              = 3
	dcompVTblCreateTargetForHwnd = 6
	dcompVTblCreateVisual        = 7
	dcompTargetVTblSetRoot       = 3
	dcompVisualVTblAddVisual     = 16
)

// dcompShell 管理 CompositionShell 的 DirectComposition 设备、窗口目标与视觉树：
//
//	device -> target(hwnd) -> rootVisual -> webviewVisual(交给 WebView2 挂载内容)
type dcompShell struct {
	device        uintptr
	target        uintptr
	rootVisual    uintptr
	webviewVisual uintptr
}

func comCall(obj uintptr, vtableIndex int, args ...uintptr) uintptr {
	vtable := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtable + uintptr(vtableIndex)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, obj)
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return r
}

func comHRESULT(what string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s 失败 (HRESULT=0x%08X)", what, uint32(hr))
	}
	return nil
}

func newDcompShell(hwnd uintptr) (*dcompShell, error) {
	if err := procDCompositionCreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("无法加载 DirectComposition: %w", err)
	}
	shell := &dcompShell{}
	hr, _, _ := procDCompositionCreateDevice.Call(
		0,
		uintptr(unsafe.Pointer(&iidIDCompositionDevice)),
		uintptr(unsafe.Pointer(&shell.device)),
	)
	if err := comHRESULT("DCompositionCreateDevice", hr); err != nil {
		return nil, err
	}
	if shell.device == 0 {
		return nil, fmt.Errorf("DCompositionCreateDevice 返回空设备")
	}

	// CreateTargetForHwnd(hwnd, topmost=TRUE, &target)
	hr = comCall(shell.device, dcompVTblCreateTargetForHwnd, hwnd, 1, uintptr(unsafe.Pointer(&shell.target)))
	if err := comHRESULT("CreateTargetForHwnd", hr); err != nil {
		return nil, err
	}
	// CreateVisual(&rootVisual)
	hr = comCall(shell.device, dcompVTblCreateVisual, uintptr(unsafe.Pointer(&shell.rootVisual)))
	if err := comHRESULT("CreateVisual(root)", hr); err != nil {
		return nil, err
	}
	// target.SetRoot(rootVisual)
	hr = comCall(shell.target, dcompTargetVTblSetRoot, shell.rootVisual)
	if err := comHRESULT("IDCompositionTarget::SetRoot", hr); err != nil {
		return nil, err
	}
	// CreateVisual(&webviewVisual)
	hr = comCall(shell.device, dcompVTblCreateVisual, uintptr(unsafe.Pointer(&shell.webviewVisual)))
	if err := comHRESULT("CreateVisual(webview)", hr); err != nil {
		return nil, err
	}
	// rootVisual.AddVisual(webviewVisual, insertAbove=TRUE, referenceVisual=NULL)
	hr = comCall(shell.rootVisual, dcompVisualVTblAddVisual, shell.webviewVisual, 1, 0)
	if err := comHRESULT("IDCompositionVisual::AddVisual", hr); err != nil {
		return nil, err
	}
	return shell, nil
}

func (s *dcompShell) commit() error {
	hr := comCall(s.device, dcompVTblCommit)
	return comHRESULT("IDCompositionDevice::Commit", hr)
}

func (s *dcompShell) attach(chromium *edge.Chromium) error {
	if err := chromium.SetCompositionRootVisual(s.webviewVisual); err != nil {
		return err
	}
	return s.commit()
}

// setupCompositionShell 在 WebView2 合成控制器就绪后建立 DirectComposition 视觉树并挂载 WebView。
func (w *Window) setupCompositionShell() error {
	if !w.compositionShell {
		return nil
	}
	if w.chromium == nil || !w.chromium.IsComposition() {
		log.Printf("[composition] WebView2 未进入 CompositionController 模式，跳过 DirectComposition 挂载")
		return nil
	}
	shell, err := newDcompShell(w.Handle())
	if err != nil {
		return err
	}
	if err := shell.attach(w.chromium); err != nil {
		return err
	}
	w.dcomp = shell
	log.Printf("[composition] DirectComposition 透明合成壳已挂载")
	return nil
}

func (w *Window) compositionActive() bool {
	return w.compositionShell && w.chromium != nil && w.chromium.IsComposition()
}

func (w *Window) updateCompositionCursor() {
	if cursor, err := w.chromium.GetCursor(); err == nil && cursor != 0 {
		w32.SetCursor(w32.HCURSOR(cursor))
	}
}

func (w *Window) ensureMouseLeaveTracking() {
	if w.mouseLeaveTracked {
		return
	}
	tme := w32.TRACKMOUSEEVENT{
		CbSize:    uint32(unsafe.Sizeof(w32.TRACKMOUSEEVENT{})),
		DwFlags:   tmeLeave,
		HwndTrack: w32.HWND(w.Handle()),
	}
	if w32.TrackMouseEvent(&tme) {
		w.mouseLeaveTracked = true
	}
}

func mouseLPARAMToPoint(lparam uintptr) (int32, int32) {
	x := int32(int16(uint16(lparam & 0xFFFF)))
	y := int32(int16(uint16((lparam >> 16) & 0xFFFF)))
	return x, y
}

func (w *Window) forwardCompositionMouse(msg uint32, wparam, lparam uintptr) uintptr {
	var (
		x, y       int32
		mouseData  uint32
		virtualKey = uint32(wparam & 0xFFFF)
	)

	switch msg {
	case wmCompositionMouseWheel, wmCompositionMouseHWheel:
		sx, sy := mouseLPARAMToPoint(lparam)
		if cx, cy, ok := w32.ScreenToClient(w32.HWND(w.Handle()), int(sx), int(sy)); ok {
			x, y = int32(cx), int32(cy)
		} else {
			x, y = sx, sy
		}
		mouseData = uint32(int32(int16(uint16((wparam >> 16) & 0xFFFF))))
	case wmCompositionXButtonDown, wmCompositionXButtonUp, wmCompositionXButtonDbl:
		x, y = mouseLPARAMToPoint(lparam)
		mouseData = uint32(uint16((wparam >> 16) & 0xFFFF))
	default:
		x, y = mouseLPARAMToPoint(lparam)
	}

	if msg == wmCompositionMouseMove {
		w.ensureMouseLeaveTracking()
	}

	switch msg {
	case wmCompositionLeftButtonDown, wmCompositionRightButtonDown,
		wmCompositionMiddleButtonDn, wmCompositionXButtonDown,
		wmCompositionLeftButtonDbl, wmCompositionRightButtonDbl,
		wmCompositionMiddleButtonDbl, wmCompositionXButtonDbl:
		w32.SetCapture(w32.HWND(w.Handle()))
	}

	if err := w.chromium.SendMouseInput(int32(msg), virtualKey, mouseData, x, y); err != nil {
		log.Printf("[composition] 转发鼠标消息 0x%X 失败: %v", msg, err)
	}

	switch msg {
	case wmCompositionLeftButtonUp, wmCompositionRightButtonUp,
		wmCompositionMiddleButtonUp, wmCompositionXButtonUp:
		w32.ReleaseCapture()
	}

	// 鼠标移动/按键后同步 WebView 期望的指针（链接手型、文本工字型等）。
	w.updateCompositionCursor()
	return 0
}

// handleCompositionMessage 处理合成壳需要拦截的窗口消息；返回 handled=true 时 WndProc 直接返回 result。
func (w *Window) handleCompositionMessage(msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	if !w.compositionActive() {
		return 0, false
	}

	switch {
	case msg == wmCompositionEraseBkgnd:
		// 禁止系统用类背景刷擦除背景，保持透明像素。
		return 1, true
	case msg == wmCompositionSetCursor:
		if cursor, err := w.chromium.GetCursor(); err == nil && cursor != 0 {
			w32.SetCursor(w32.HCURSOR(cursor))
			return 1, true
		}
		return 0, false
	case msg == wmCompositionMouseLeave:
		w.mouseLeaveTracked = false
		if err := w.chromium.SendMouseInput(edge.CoreWebView2MouseEventKindLeave, 0, 0, 0, 0); err != nil {
			log.Printf("[composition] 转发鼠标离开事件失败: %v", err)
		}
		return 0, true
	case msg >= wmCompositionMouseFirst && msg <= wmCompositionMouseLast:
		return w.forwardCompositionMouse(msg, wparam, lparam), true
	}
	return 0, false
}
