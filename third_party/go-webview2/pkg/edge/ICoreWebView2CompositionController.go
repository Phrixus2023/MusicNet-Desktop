//go:build windows

package edge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	CoreWebView2MouseEventKindLeave = 675
)

type _ICoreWebView2CompositionControllerVtbl struct {
	_IUnknownVtbl
	GetRootVisualTarget ComProc
	PutRootVisualTarget ComProc
	SendMouseInput      ComProc
	SendPointerInput    ComProc
	GetCursor           ComProc
	GetSystemCursorId   ComProc
	AddCursorChanged    ComProc
	RemoveCursorChanged ComProc
}

type ICoreWebView2CompositionController struct {
	vtbl *_ICoreWebView2CompositionControllerVtbl
}

func (i *ICoreWebView2CompositionController) AddRef() uintptr {
	ret, _, _ := i.vtbl.AddRef.Call(uintptr(unsafe.Pointer(i)))
	return ret
}

func (i *ICoreWebView2CompositionController) Release() uintptr {
	ret, _, _ := i.vtbl.Release.Call(uintptr(unsafe.Pointer(i)))
	return ret
}

// QueryController 获取与 composition controller 对应的 ICoreWebView2Controller。
func (i *ICoreWebView2CompositionController) QueryController() (*ICoreWebView2Controller, error) {
	var controller *ICoreWebView2Controller
	iidController := NewGUID("{4d00c0d1-9434-4eb6-8078-8697a560334f}")
	hr, _, _ := i.vtbl.QueryInterface.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(iidController)),
		uintptr(unsafe.Pointer(&controller)),
	)
	if windows.Handle(hr) != windows.S_OK || controller == nil {
		return nil, windows.Errno(hr)
	}
	return controller, nil
}

func (i *ICoreWebView2CompositionController) PutRootVisualTarget(target uintptr) error {
	hr, _, _ := i.vtbl.PutRootVisualTarget.Call(
		uintptr(unsafe.Pointer(i)),
		target,
	)
	if windows.Handle(hr) != windows.S_OK {
		return windows.Errno(hr)
	}
	return nil
}

func (i *ICoreWebView2CompositionController) SendMouseInput(eventKind int32, virtualKeys uint32, mouseData uint32, x, y int32) error {
	// POINT 是两个 int32，按 Windows x64 ABI 作为 8 字节结构值传递。
	point := uintptr(uint32(x)) | uintptr(uint32(y))<<32
	hr, _, _ := i.vtbl.SendMouseInput.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(uint32(eventKind)),
		uintptr(virtualKeys),
		uintptr(mouseData),
		point,
	)
	if windows.Handle(hr) != windows.S_OK {
		return windows.Errno(hr)
	}
	return nil
}

func (i *ICoreWebView2CompositionController) GetCursor() (uintptr, error) {
	var cursor uintptr
	hr, _, _ := i.vtbl.GetCursor.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&cursor)),
	)
	if windows.Handle(hr) != windows.S_OK {
		return 0, windows.Errno(hr)
	}
	return cursor, nil
}
