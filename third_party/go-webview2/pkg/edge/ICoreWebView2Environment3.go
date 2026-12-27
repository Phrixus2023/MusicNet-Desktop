//go:build windows

package edge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type _ICoreWebView2Environment3Vtbl struct {
	_IUnknownVtbl
	CreateCoreWebView2Controller            ComProc
	CreateWebResourceResponse               ComProc
	GetBrowserVersionString                 ComProc
	AddNewBrowserVersionAvailable           ComProc
	RemoveNewBrowserVersionAvailable        ComProc
	CreateWebResourceRequest                ComProc
	CreateCoreWebView2CompositionController ComProc
	CreateCoreWebView2PointerInfo           ComProc
}

type ICoreWebView2Environment3 struct {
	vtbl *_ICoreWebView2Environment3Vtbl
}

func (i *ICoreWebView2Environment3) Release() uintptr {
	ret, _, _ := i.vtbl.Release.Call(
		uintptr(unsafe.Pointer(i)),
	)
	return ret
}

func (i *ICoreWebView2Environment3) CreateCoreWebView2CompositionController(parentWindow uintptr, handler *iCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler) error {
	hr, _, _ := i.vtbl.CreateCoreWebView2CompositionController.Call(
		uintptr(unsafe.Pointer(i)),
		parentWindow,
		uintptr(unsafe.Pointer(handler)),
	)
	if windows.Handle(hr) != windows.S_OK {
		return windows.Errno(hr)
	}
	return nil
}

func (e *ICoreWebView2Environment) GetICoreWebView2Environment3() *ICoreWebView2Environment3 {
	var result *ICoreWebView2Environment3
	iidEnvironment3 := NewGUID("{80a22ae3-be7c-4ce2-afe1-5a50056cdeeb}")
	hr, _, _ := e.vtbl.QueryInterface.Call(
		uintptr(unsafe.Pointer(e)),
		uintptr(unsafe.Pointer(iidEnvironment3)),
		uintptr(unsafe.Pointer(&result)),
	)
	if int32(hr) < 0 {
		return nil
	}
	return result
}
