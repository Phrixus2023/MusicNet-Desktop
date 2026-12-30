//go:build windows

package server

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type processMemoryCounters struct {
	Size                       uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var procGetProcessMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func processMemoryBytes() (rss int64, commit int64) {
	h, err := windows.GetCurrentProcess()
	if err != nil {
		return 0, 0
	}
	var pmc processMemoryCounters
	pmc.Size = uint32(unsafe.Sizeof(pmc))
	if r1, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Size)); r1 == 0 {
		return 0, 0
	}
	return int64(pmc.WorkingSetSize), int64(pmc.PagefileUsage)
}

func processCPUSeconds() float64 {
	h, err := windows.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return 0
	}
	total := uint64(kernel.HighDateTime)<<32 | uint64(kernel.LowDateTime)
	total += uint64(user.HighDateTime)<<32 | uint64(user.LowDateTime)
	return float64(total) / 1e7
}
