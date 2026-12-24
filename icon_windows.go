//go:build windows

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	procFindWindowW          = syscall.NewLazyDLL("user32.dll").NewProc("FindWindowW")
	procLoadIconW            = syscall.NewLazyDLL("user32.dll").NewProc("LoadIconW")
	procSendMessageW         = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageW")
	procGetModuleHandleW     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	procSetExplicitAppUserID = syscall.NewLazyDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")
	procMessageBoxW          = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
)

const (
	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1
	// Wails 通过资源 ID 3 加载窗口图标，而 rsrc 生成的图标组资源 ID 是 2，
	// 因此 Wails 自带的 SetIcon 会静默失败；这里显式按实际资源 ID 设置大小图标。
	appIconResourceID = 2
)

// prepareWindowsApp 设置任务栏使用的 AppUserModelID，避免任务栏沿用宿主
// 或旧的图标缓存身份。
func prepareWindowsApp() {
	appID, _ := syscall.UTF16PtrFromString("com.musicnet.desktop")
	if appID != nil {
		procSetExplicitAppUserID.Call(uintptr(unsafe.Pointer(appID)))
	}
}

// applyWindowIcon 在窗口创建后把 exe 内嵌图标同时设为 ICON_SMALL 与
// ICON_BIG。任务栏主要读取 ICON_BIG，缺了它会显示空白或默认图标。
func applyWindowIcon() {
	class, _ := syscall.UTF16PtrFromString("wailsWindow")
	title, _ := syscall.UTF16PtrFromString("MusicNet")
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return
	}
	hinst, _, _ := procGetModuleHandleW.Call(0)
	if hinst == 0 {
		return
	}
	icon, _, _ := procLoadIconW.Call(hinst, appIconResourceID)
	if icon == 0 {
		return
	}
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, icon)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, icon)
}

// showErrorBox 在 GUI 模式下没有控制台，用系统弹窗把启动错误展示给用户。
func showErrorBox(title, msg string) {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	msgPtr, _ := syscall.UTF16PtrFromString(msg)
	if titlePtr == nil || msgPtr == nil {
		return
	}
	const mbOK, mbIconError, mbSetForeground = 0x0, 0x10, 0x10000
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(msgPtr)), uintptr(unsafe.Pointer(titlePtr)), mbOK|mbIconError|mbSetForeground)
}

var webView2RegistryKeys = []struct {
	root registry.Key
	path string
}{
	{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
	{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
	{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
}

// webView2Available 按微软推荐的注册表方式检测是否已安装 WebView2 Runtime。
func webView2Available() bool {
	for _, item := range webView2RegistryKeys {
		k, err := registry.OpenKey(item.root, item.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pv, _, err := k.GetStringValue("pv")
		_ = k.Close()
		if err == nil && pv != "" && pv != "0.0.0.0" {
			return true
		}
	}
	return false
}

// ensureWebView2Offline 在 Wails 启动前检查 WebView2 Runtime：
// 如果随程序目录（或 redist\）放了微软官方离线安装包，则先静默安装，
// 保证便携版/离线复制版在全新机器上也能不联网运行。
func ensureWebView2Offline() {
	if webView2Available() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		log.Printf("[webview2] 无法定位程序路径: %v", err)
		return
	}
	base := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(base, "redist", "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"),
		filepath.Join(base, "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"),
	}
	for _, installer := range candidates {
		st, err := os.Stat(installer)
		if err != nil || st.IsDir() {
			continue
		}
		log.Printf("[webview2] 未检测到 WebView2 Runtime，正在运行随包离线安装包：%s", installer)
		cmd := exec.Command(installer, "/silent", "/install")
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			log.Printf("[webview2] 离线安装失败：%v %s", runErr, strings.TrimSpace(string(out)))
			continue
		}
		// 安装器退出后可能有短暂的注册表写入延迟，稍作轮询。
		for i := 0; i < 20; i++ {
			if webView2Available() {
				log.Printf("[webview2] 离线安装完成")
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		log.Printf("[webview2] 离线安装程序已退出，但仍未检测到 WebView2 Runtime")
	}
	log.Printf("[webview2] 未找到可用的随包离线安装包，将由窗口启动流程继续处理")
}
