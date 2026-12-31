//go:build desktop

package main

import (
	"context"
	"log"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsWindows "github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"musicnet/internal/core"
)

const desktopShellAvailable = true

var errWindowNotReady = &windowNotReadyError{}

type windowNotReadyError struct{}

func (*windowNotReadyError) Error() string { return "窗口尚未就绪，请稍后再试" }

// DesktopBridge 只暴露桌面端 Wails 壳需要的系统能力给前端（文件夹选择等）。
// 浏览器模式下不暴露这个绑定，前端会改走本地 HTTP 接口。
// 注意：Wails v2 不会自动给绑定方法注入 context.Context，因此不能把 ctx 写成
// 方法参数（那样会被当成第一个前端入参），改为在 OnStartup 时记下应用上下文。
type DesktopBridge struct {
	mu        sync.RWMutex
	ctx       context.Context
	localBase string
	prevW     int
	prevH     int
}

func (b *DesktopBridge) setContext(ctx context.Context) {
	b.mu.Lock()
	b.ctx = ctx
	b.mu.Unlock()
}

func (b *DesktopBridge) context() context.Context {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.ctx
}

// LocalStreamBase 返回桌面壳内部回环流式服务的地址；前端用它直接流式读取共享歌单。
func (b *DesktopBridge) LocalStreamBase() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.localBase
}

// SetWindowCornerRadius 让原生窗口外沿跟随界面风格使用圆角（玻璃风格用系统原生圆角，经典深色为直角）。
func (b *DesktopBridge) SetWindowCornerRadius(radius int) {
	setWindowCornerRadius(radius)
}

// SetMiniMode 在桌面端切换「迷你 / 桌面歌词」模式：缩成置顶小窗只显示底栏播放器与当前歌词，
// 关闭时恢复原来的窗口尺寸与最小尺寸限制。
func (b *DesktopBridge) SetMiniMode(on bool) {
	ctx := b.context()
	if ctx == nil {
		return
	}
	if on {
		w, h := wailsruntime.WindowGetSize(ctx)
		if w > 700 && h > 320 {
			b.mu.Lock()
			b.prevW, b.prevH = w, h
			b.mu.Unlock()
		}
		wailsruntime.WindowSetMaxSize(ctx, 0, 0)
		wailsruntime.WindowSetMinSize(ctx, 360, 120)
		wailsruntime.WindowSetSize(ctx, 520, 136)
		wailsruntime.WindowSetAlwaysOnTop(ctx, true)
		return
	}
	wailsruntime.WindowSetAlwaysOnTop(ctx, false)
	wailsruntime.WindowSetMinSize(ctx, 1000, 640)
	b.mu.RLock()
	w, h := b.prevW, b.prevH
	b.mu.RUnlock()
	if w > 0 && h > 0 {
		wailsruntime.WindowSetSize(ctx, w, h)
	} else {
		wailsruntime.WindowSetSize(ctx, 1240, 800)
	}
}

// SetMiniPinned 设置迷你窗口是否始终置顶（由前端偏好控制）。
func (b *DesktopBridge) SetMiniPinned(on bool) {
	ctx := b.context()
	if ctx == nil {
		return
	}
	wailsruntime.WindowSetAlwaysOnTop(ctx, on)
}

// ChooseFolder 弹出系统文件夹选择框，返回用户选择的目录（取消时返回空字符串）。
func (b *DesktopBridge) ChooseFolder(title, current string) (string, error) {
	ctx := b.context()
	if ctx == nil {
		return "", errWindowNotReady
	}
	if title == "" {
		title = "选择文件夹"
	}
	opts := wailsruntime.OpenDialogOptions{Title: title}
	if current != "" {
		opts.DefaultDirectory = current
	}
	return wailsruntime.OpenDirectoryDialog(ctx, opts)
}

// runDesktop 使用 Wails 内嵌 WebView 窗口启动（旧桌面壳，需 -tags desktop 构建）。
func runDesktop(app *core.App) error {
	ensureWebView2Offline()
	streamBase, closeStream, err := startDesktopStreamServer(app.Server.Handler())
	if err != nil {
		log.Printf("[desktop] 启动共享歌单流式服务失败，将回退为普通请求: %v", err)
	} else {
		log.Printf("[desktop] 共享歌单流式服务已启动 %s", streamBase)
		defer closeStream()
	}
	bridge := &DesktopBridge{localBase: streamBase}
	return wails.Run(&options.App{
		Title: "MusicNet",
		// 去掉系统原生标题栏（顶栏），改由前端在主界面右上角提供最小化/最大化/关闭按钮；
		// 无边框模式下 Wails 仍保留窗口阴影、圆角与边缘缩放。
		Frameless:        true,
		Width:            1240,
		Height:           800,
		MinWidth:         1000,
		MinHeight:        640,
		BackgroundColour: &options.RGBA{R: 15, G: 16, B: 22, A: 255},
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: app.Server.Handler(),
		},
		Bind: []interface{}{bridge},
		Windows: &wailsWindows.Options{
			// 透明合成窗口壳：WebView2 CompositionController + DirectComposition，
			// 由页面自绘 24px 抗锯齿圆角，圆角外侧真正透明。
			CompositionShell: true,
			Messages: &wailsWindows.Messages{
				InstallationRequired: "MusicNet 需要 Microsoft Edge WebView2 Runtime 才能显示界面。\n\n是否现在自动下载并安装？（需要联网）",
				UpdateRequired:       "MusicNet 需要更新 Microsoft Edge WebView2 Runtime 才能正常显示界面。\n\n是否现在自动更新？（需要联网）",
				MissingRequirements:  "缺少运行所需的系统组件",
				Webview2NotInstalled: "未安装 Microsoft Edge WebView2 Runtime，MusicNet 无法启动。请重新运行 MusicNet 安装程序，或手动安装 WebView2 Runtime 后重试。",
				Error:                "安装失败",
				FailedToInstall:      "Microsoft Edge WebView2 Runtime 安装失败。请检查网络连接，或从 Microsoft 官网下载安装后重试。",
				DownloadPage:         "下载页面",
				PressOKToInstall:     "\n\n点击“确定”开始自动安装（需要联网）。",
				ContactAdmin:         "如果无法安装，请联系系统管理员。",
				InvalidFixedWebview2: "指定的 WebView2 运行时路径无效。",
				WebView2ProcessCrash: "WebView2 渲染进程异常退出。",
			},
		},
		OnStartup: func(ctx context.Context) {
			bridge.setContext(ctx)
			applyWindowIcon()
		},
		OnBeforeClose: func(ctx context.Context) (prevent bool) {
			app.Close()
			return false
		},
	})
}
