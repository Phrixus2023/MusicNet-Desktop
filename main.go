// MusicNet Desktop —— 本地优先、P2P 共享缓存的桌面音乐播放器。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"musicnet/internal/config"
	"musicnet/internal/core"
	"musicnet/internal/discovery"
	"musicnet/internal/logrotate"
	"musicnet/internal/p2p"
)

// version 可在构建时通过 -ldflags "-X main.version=x.y.z" 注入，或直接修改此处。
var version = "0.1.106"

func main() {
	// 自动更新助手模式：复用当前 exe 等待旧进程退出并运行安装包，不启动任何服务。
	if p2p.RunUpdateHelper(os.Args) {
		return
	}
	prepareWindowsApp()
	dataDir := flag.String("data", "", "数据目录（默认 %APPDATA%\\MusicNet，可用环境变量 MUSICNET_DATA 覆盖）")
	headless := flag.Bool("headless", false, "只启动本地 HTTP 服务，不打开浏览器窗口（调试 / 双实例测试）")
	desktopMode := flag.Bool("desktop", false, "使用内嵌 WebView 窗口启动（仅 -tags desktop 构建可用）")
	addr := flag.String("addr", "127.0.0.1:17860", "浏览器/headless 模式本地监听地址（浏览器模式端口冲突时自动改用随机端口）")
	browserWindow := flag.String("browser-window", "auto", "浏览器模式窗口方式：auto=优先已安装的 PWA，未安装时用 Chrome/Edge 独立应用窗口打开；app=强制独立应用窗口；tab=默认浏览器标签页")
	noOpen := flag.Bool("no-open", false, "浏览器模式启动本地服务但不自动打开浏览器（测试/调试用）")
	installGuide := flag.Bool("install-guide", false, "启动后打开桌面应用（PWA）安装引导窗口")
	udpPort := flag.Int("udp-port", 0, "Yao 节点 UDP 端口（0=随机）")
	yaoRuntime := flag.String("yao-runtime", "", "统一 Yao-Core 宿主的 runtime.json 路径（空=按 YAO_RUNTIME 环境变量、当前目录 runtime.json 发现）")
	name := flag.String("name", "", "节点显示名（写进见面卡，默认取主机名）")
	noMDNS := flag.Bool("no-mdns", false, "关闭局域网 mDNS 自发现")
	discoveryURL := flag.String("discovery-url", "", "公网发现服务器地址（如 https://musicnet.example.com；也可用环境变量 MUSICNET_DISCOVERY_URL 或设置文件）")
	discoverySTUN := flag.String("discovery-stun", "", "STUN 服务器地址（host:port，默认使用发现服务器下发的地址）")
	noP2P := flag.Bool("no-p2p", false, "关闭 P2P 节点（纯本地播放器）")
	seed := flag.Bool("seed", false, "公网种子模式：无窗口运行，并在同一进程内启动公网发现 HTTP 与 STUN 服务")
	seedRelay := flag.Bool("seed-relay", false, "种子模式兼任 Yao 中继（与 STUN 共用 -stun-listen 的 UDP 端口，直连失败时转发加密流量）")
	seedRelayAdvertise := flag.String("seed-relay-advertise", "", "种子模式返回给客户端的中继地址（host:port；留空时沿用 STUN 地址或按请求 Host+UDP 端口推导）")
	seedListen := flag.String("seed-listen", ":8787", "种子模式发现服务 HTTP 监听地址")
	stunListen := flag.String("stun-listen", ":3478", "种子模式 STUN UDP 监听地址（留空关闭 STUN）")
	stunAdvertise := flag.String("stun-advertise", "", "种子模式返回给客户端的 STUN 地址（如 110.41.133.112:3478；留空按请求 Host 推导）")
	seedTTL := flag.Duration("seed-ttl", discovery.DefaultTTL, "种子模式节点登记过期时间")
	seedMaxPeers := flag.Int("seed-max-peers", discovery.MaxPeers, "种子模式最多保存的节点数")
	webDir := flag.String("web", "", "浏览器/headless 模式静态文件目录（默认使用内嵌 frontend/dist；headless 仍可用磁盘目录）")
	flag.Parse()

	if *seed {
		*headless = true
		*noOpen = true
		// 种子节点（无论是否兼任中继）都登记到同进程的发现服务，让客户端能直接发现它并拉取更新包。
		if *discoveryURL == "" && os.Getenv("MUSICNET_DISCOVERY_URL") == "" {
			*discoveryURL = seedLocalDiscoveryURL(*seedListen)
		}
		if *seedRelay {
			// 中继节点需要真实的 Yao UDP 节点，并与 STUN 共用同一端口（复用已放行的 UDP 端口）。
			*noP2P = false
			*noMDNS = true
			port, err := udpPortFromAddr(*stunListen)
			if err != nil {
				showErrorBox("MusicNet 启动失败", fmt.Sprintf("种子中继需要有效的 -stun-listen 端口：%v", err))
				os.Exit(1)
			}
			*udpPort = port
		}
	}
	advertiseAddr := ""
	if *seed && *seedRelay {
		advertiseAddr = strings.TrimSpace(*seedRelayAdvertise)
		if advertiseAddr == "" {
			advertiseAddr = strings.TrimSpace(*stunAdvertise)
		}
	}

	dir := *dataDir
	if dir == "" {
		dir = config.DefaultDataDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		msg := fmt.Sprintf("创建数据目录失败：%v\n\n请确认目录 %s 有写入权限，或通过 -data 指定其它可写目录。", err, dir)
		fmt.Fprintln(os.Stderr, msg)
		showErrorBox("MusicNet 启动失败", msg)
		os.Exit(1)
	}
	// 日志双写：GUI 模式没有控制台，落一份文件保底；按大小轮转，避免长期运行占满磁盘。
	lf, err := logrotate.New(filepath.Join(dir, "musicnet.log"), logrotate.DefaultMaxBytes, logrotate.DefaultBackups)
	// 先写文件再写 stderr：GUI 模式（-H windowsgui）没有控制台，写 stderr 会失败，
	// 若把 stderr 放前面，MultiWriter 遇错即停会导致日志文件什么都收不到。
	if err == nil {
		defer lf.Close()
		log.SetOutput(io.MultiWriter(lf, os.Stderr))
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.Printf("MusicNet v%s 启动，数据目录 %s", version, dir)

	coreOpts := core.Options{
		DataDir:       dir,
		UDPPort:       *udpPort,
		Name:          *name,
		NoMDNS:        *noMDNS,
		NoP2P:         *noP2P,
		Version:       version,
		DiscoveryURL:  *discoveryURL,
		DiscoverySTUN: *discoverySTUN,
		RelayOnly:     *seed && *seedRelay,
		AdvertiseAddr: advertiseAddr,
		HostRuntime:   *yaoRuntime,
		Logf:          log.Printf,
	}

	if *desktopMode && !desktopShellAvailable {
		showErrorBox("MusicNet 窗口无法启动", "当前构建未包含内嵌 WebView 桌面壳，请使用默认发行版或浏览器模式。")
		return
	}
	useDesktop := *desktopMode
	if !*desktopMode && !*headless && !*noOpen && *browserWindow == "auto" && os.Getenv("MUSICNET_FORCE_BROWSER") == "" {
		useDesktop = desktopShellUsable()
	}
	if useDesktop {
		already, release := acquireDesktopSingleInstance(dir)
		if already {
			log.Printf("检测到已有 MusicNet 桌面实例在运行，已唤醒现有窗口")
			return
		}
		defer release()
		app, err := startCore(coreOpts)
		if err != nil {
			showStartupError(dir, err)
		}
		if err := runDesktop(app); err != nil {
			log.Printf("窗口退出: %v", err)
			showErrorBox("MusicNet 窗口无法启动", fmt.Sprintf("启动桌面窗口失败：%v\n\n可尝试使用 -browser-window app 以浏览器独立窗口运行。", err))
		}
		app.Close()
		return
	}

	if *headless {
		app, err := startCore(coreOpts)
		if err != nil {
			showStartupError(dir, err)
		}
		if *seed {
			opts := seedOptions{
				Listen:        *seedListen,
				STUNListen:    *stunListen,
				STUNAdvertise: *stunAdvertise,
				TTL:           *seedTTL,
				MaxPeers:      *seedMaxPeers,
			}
			if *seedRelay {
				if app.P2P == nil {
					showStartupError(dir, fmt.Errorf("种子中继启动失败：P2P 节点未启用"))
				}
				// 中继节点在同一 UDP 端口上内置响应 STUN，不再另起独立 STUN 监听。
				opts.STUNListen = ""
				opts.RelayPort = app.P2P.LocalPort()
				opts.RelayID = app.P2P.NodeID()
				opts.RelayAdvertise = *seedRelayAdvertise
				if opts.RelayAdvertise == "" {
					opts.RelayAdvertise = *stunAdvertise
				}
				app.P2P.EnableEmbeddedSTUN()
			}
			cleanup, err := startSeedDiscovery(opts)
			if err != nil {
				showStartupError(dir, fmt.Errorf("启动种子发现服务失败: %w", err))
			}
			defer cleanup()
		}
		runHeadless(app, *addr, *webDir)
		return
	}

	if err := runBrowserMain(coreOpts, browserOptions{
		Addr:         *addr,
		WebDir:       *webDir,
		Window:       *browserWindow,
		NoOpen:       *noOpen,
		InstallGuide: *installGuide,
		DataDir:      dir,
		Version:      version,
	}); err != nil {
		showStartupError(dir, err)
	}
}

func startCore(o core.Options) (*core.App, error) {
	return core.Start(o)
}

func showStartupError(dir string, err error) {
	msg := fmt.Sprintf("启动失败：%v\n\n请检查数据目录 %s 的读写权限后重试。", err, dir)
	log.Printf("启动失败: %v", err)
	fmt.Fprintln(os.Stderr, msg)
	showErrorBox("MusicNet 启动失败", msg)
	os.Exit(1)
}

func runHeadless(app *core.App, addr, webDir string) {
	if webDir == "" {
		webDir = "frontend/dist"
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", app.Server.Handler())
	if st, err := os.Stat(webDir); err == nil && st.IsDir() {
		mux.Handle("/", http.FileServer(http.Dir(webDir)))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "frontend/dist 不存在，请先构建前端（或用 -web 指定目录）", http.StatusNotFound)
		})
	}
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		log.Printf("[http] 本地服务 http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("[http] 监听失败: %v", err)
			os.Exit(1)
		}
	}()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	app.Close()
}
