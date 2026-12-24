package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"musicnet/internal/core"
)

const browserCookieName = "musicnet_auth"

type browserOptions struct {
	Addr         string
	WebDir       string
	Window       string
	NoOpen       bool
	InstallGuide bool
	DataDir      string
	Version      string
	Token        string
}

type browserSession struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	URL     string `json:"url"`
	PID     int    `json:"pid"`
	Version string `json:"version,omitempty"`
}

type browserRuntime struct {
	app  *core.App
	root http.Handler
	srv  *http.Server
	ln   net.Listener
	addr string
	port string
	// listenAddr 是启动前请求的监听地址，listen 后以 addr 为准。
	listenAddr string
	token      string
	webDir     string
	window     string
	version    string

	baseURL   string
	launchURL string

	quitCh   chan struct{}
	quitOnce sync.Once

	presMu      sync.Mutex
	presence    int
	hadPresence bool
	lastEmpty   time.Time

	dialogMu sync.Mutex
}

func browserSessionPath(dataDir string) string {
	return filepath.Join(dataDir, "browser-session.json")
}

func generateBrowserToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x%x", time.Now().UnixNano(), os.Getpid())
	}
	return hex.EncodeToString(b[:])
}

// loadOrCreateBrowserToken 使用持久化的本地访问令牌，使已安装的 PWA 在
// 程序重启后仍能凭浏览器里保存的长期 Cookie 直接打开，不需要 URL 携带 token。
func loadOrCreateBrowserToken(dataDir string) string {
	if dataDir == "" {
		return generateBrowserToken()
	}
	path := filepath.Join(dataDir, "browser-token")
	if raw, err := os.ReadFile(path); err == nil {
		tok := strings.TrimSpace(string(raw))
		if len(tok) >= 32 {
			return tok
		}
	}
	tok := generateBrowserToken()
	if err := os.WriteFile(path, []byte(tok+"\n"), 0o600); err != nil {
		log.Printf("[browser] 写入本地访问令牌失败（使用临时令牌）: %v", err)
	}
	return tok
}

func writeBrowserJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func withQueryParam(rawURL, key, value string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// checkExistingBrowserSession 读取上次会话文件并探测服务是否仍存活。
func checkExistingBrowserSession(dataDir string) *browserSession {
	raw, err := os.ReadFile(browserSessionPath(dataDir))
	if err != nil {
		return nil
	}
	var s browserSession
	if err := json.Unmarshal(raw, &s); err != nil || s.Addr == "" || s.Token == "" || s.URL == "" {
		return nil
	}
	client := &http.Client{Timeout: 900 * time.Millisecond}
	req, err := http.NewRequest(http.MethodGet, "http://"+s.Addr+"/api/browser/health", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("X-MusicNet-Token", s.Token)
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	return &s
}

func writeBrowserSession(dataDir string, s browserSession) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := browserSessionPath(dataDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}

func runBrowserMain(co core.Options, opts browserOptions) error {
	if opts.Window == "" {
		opts.Window = "auto"
	}
	if opts.Token == "" {
		opts.Token = loadOrCreateBrowserToken(opts.DataDir)
	}
	if existing := checkExistingBrowserSession(opts.DataDir); existing != nil {
		log.Printf("[browser] 检测到已有实例在运行（%s），正在打开界面", existing.Addr)
		if opts.NoOpen {
			return nil
		}
		if opts.InstallGuide {
			return openInstallGuideWindow(withQueryParam(existing.URL, "install", "1"))
		}
		return openBrowserWindow(existing.URL, opts.Window)
	}

	app, err := startCore(co)
	if err != nil {
		return err
	}
	defer app.Close()

	rt := newBrowserRuntime(app, opts)
	if err := rt.start(); err != nil {
		return err
	}
	defer func() {
		rt.shutdown()
		_ = os.Remove(browserSessionPath(opts.DataDir))
	}()

	session := browserSession{
		Addr:    rt.addr,
		Token:   rt.token,
		URL:     rt.launchURL,
		PID:     os.Getpid(),
		Version: opts.Version,
	}
	if err := writeBrowserSession(opts.DataDir, session); err != nil {
		log.Printf("[browser] 写入会话文件失败（不影响本次运行）: %v", err)
	}
	log.Printf("[browser] 本地服务已启动：%s（窗口方式：%s）", rt.baseURL, opts.Window)
	if !opts.NoOpen {
		if opts.InstallGuide {
			if err := openInstallGuideWindow(withQueryParam(rt.launchURL, "install", "1")); err != nil {
				return fmt.Errorf("无法打开桌面应用安装引导：%w", err)
			}
		} else if err := openBrowserWindow(rt.launchURL, opts.Window); err != nil {
			return fmt.Errorf("无法打开系统浏览器：%w", err)
		}
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-rt.quitCh:
		log.Printf("[browser] 收到退出请求")
	case <-sig:
		log.Printf("[browser] 收到退出信号")
	}
	return nil
}

func newBrowserRuntime(app *core.App, opts browserOptions) *browserRuntime {
	rt := &browserRuntime{
		app:     app,
		token:   opts.Token,
		webDir:  opts.WebDir,
		window:  opts.Window,
		version: opts.Version,
		quitCh:  make(chan struct{}),
	}
	if rt.token == "" {
		rt.token = generateBrowserToken()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/browser/health", rt.handleHealth)
	mux.HandleFunc("GET /api/browser/info", rt.handleInfo)
	mux.HandleFunc("POST /api/browser/install-window", rt.handleOpenInstallWindow)
	mux.HandleFunc("POST /api/browser/folder", rt.handleFolder)
	mux.HandleFunc("POST /api/browser/quit", rt.handleQuit)
	mux.HandleFunc("GET /api/browser/presence", rt.handlePresence)
	mux.Handle("/api/", app.Server.Handler())
	mux.Handle("/", rt.staticHandler())
	rt.root = mux
	rt.listenAddr = opts.Addr
	rt.srv = &http.Server{
		Handler:           rt,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return rt
}

func (b *browserRuntime) start() error {
	listenAddr := b.listenAddr
	if listenAddr == "" {
		listenAddr = "127.0.0.1:17860"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Printf("[browser] 监听 %s 失败（%v），改用随机本地端口", listenAddr, err)
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return fmt.Errorf("启动本地 HTTP 服务失败：%w", err)
		}
	}
	b.ln = ln
	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close()
		return err
	}
	b.addr = net.JoinHostPort(host, port)
	b.port = port
	b.baseURL = "http://" + b.addr + "/"
	b.launchURL = b.baseURL + "?token=" + url.QueryEscape(b.token)
	go func() {
		if err := b.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[browser] HTTP 服务异常退出：%v", err)
			b.requestQuit()
		}
	}()
	go b.watchPresence()
	return nil
}

func (b *browserRuntime) requestQuit() {
	b.quitOnce.Do(func() { close(b.quitCh) })
}

func (b *browserRuntime) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
	_ = b.srv.Close()
}

func (b *browserRuntime) watchPresence() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-b.quitCh:
			return
		case <-ticker.C:
			b.presMu.Lock()
			shouldQuit := b.hadPresence && b.presence == 0 && !b.lastEmpty.IsZero() && time.Since(b.lastEmpty) >= 5*time.Second
			b.presMu.Unlock()
			if shouldQuit {
				log.Printf("[browser] 浏览器界面已关闭，正在退出本地服务")
				b.requestQuit()
				return
			}
		}
	}
}

func (b *browserRuntime) presenceConnect() {
	b.presMu.Lock()
	b.presence++
	b.hadPresence = true
	b.lastEmpty = time.Time{}
	b.presMu.Unlock()
}

func (b *browserRuntime) presenceDisconnect() {
	b.presMu.Lock()
	if b.presence > 0 {
		b.presence--
	}
	if b.presence == 0 {
		b.lastEmpty = time.Now()
	}
	b.presMu.Unlock()
}

func (b *browserRuntime) tokenMatch(value string) bool {
	if value == "" || b.token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(value), []byte(b.token)) == 1
}

func (b *browserRuntime) validHost(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	if port != b.port {
		return false
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func (b *browserRuntime) validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return false
	}
	return b.validHost(u.Host)
}

func (b *browserRuntime) setBrowserCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     browserCookieName,
		Value:    b.token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   10 * 365 * 24 * 3600,
		Expires:  time.Now().AddDate(10, 0, 0),
	})
}

// isTopLevelAppNavigation 判断是否是用户直接发起或 PWA 窗口发出的页面顶层导航，
// 用于在 Cookie 丢失/令牌轮换后自动补发会话 Cookie；跨站页面嵌入/弹窗仍保持拒绝。
func (b *browserRuntime) isTopLevelAppNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		return false
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
		return false
	}
	return true
}

func (b *browserRuntime) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if !b.validHost(r.Host) {
		http.Error(w, "仅允许从本机访问 MusicNet", http.StatusForbidden)
		return
	}
	// manifest / Service Worker / 应用图标是浏览器安装 PWA 时公开获取的静态资源，
	// 浏览器请求 manifest 时不会带 Cookie；这些资源不含用户数据，允许匿名读取。
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if path := r.URL.Path; path == "/manifest.webmanifest" || path == "/sw.js" || path == "/favicon-32.png" ||
			(strings.HasPrefix(path, "/icon-") && strings.HasSuffix(path, ".png") && !strings.Contains(path, "..")) {
			b.root.ServeHTTP(w, r)
			return
		}
	}
	if r.URL.Path == "/api/browser/health" {
		if b.tokenMatch(r.Header.Get("X-MusicNet-Token")) {
			b.root.ServeHTTP(w, r)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	// 首次打开带 token 的地址：写入会话 Cookie 后跳转到干净地址，避免 token 留在地址栏/历史里。
	if tok := r.URL.Query().Get("token"); tok != "" {
		if !b.tokenMatch(tok) {
			http.Error(w, "访问令牌无效，请重新从 MusicNet 启动界面", http.StatusForbidden)
			return
		}
		b.setBrowserCookie(w)
		target := r.URL.Path
		if target == "" {
			target = "/"
		}
		q := r.URL.Query()
		q.Del("token")
		if enc := q.Encode(); enc != "" {
			target += "?" + enc
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	cookie, err := r.Cookie(browserCookieName)
	if err != nil || !b.tokenMatch(cookie.Value) {
		// PWA 独立窗口启动时直接访问 start_url（可能是旧的 "/" 或书签），
		// 或浏览器清理了 Cookie，都会走到这里。对于同源/用户直接发起的顶层页面导航，
		// 自动补发当前会话 Cookie 并刷新页面，避免卡在“缺少访问令牌”的白页。
		if b.isTopLevelAppNavigation(r) {
			b.setBrowserCookie(w)
			target := r.URL.Path
			if target == "" {
				target = "/"
			}
			if enc := r.URL.Query().Encode(); enc != "" {
				target += "?" + enc
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeBrowserJSON(w, http.StatusUnauthorized, map[string]any{"error": "未授权的本地访问，请从 MusicNet 启动的窗口打开"})
		} else {
			http.Error(w, "请从 MusicNet 启动的窗口打开（缺少访问令牌）", http.StatusForbidden)
		}
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if origin := r.Header.Get("Origin"); origin != "" && !b.validOrigin(origin) {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
	}
	b.root.ServeHTTP(w, r)
}

func (b *browserRuntime) staticHandler() http.Handler {
	var fileServer http.Handler
	embedded := false
	if b.webDir != "" {
		if st, err := os.Stat(b.webDir); err == nil && st.IsDir() {
			fileServer = http.FileServer(http.Dir(b.webDir))
		} else {
			log.Printf("[browser] 静态目录 %s 不存在，改用内嵌前端", b.webDir)
		}
	}
	if fileServer == nil {
		sub, err := fs.Sub(assets, "frontend/dist")
		if err != nil {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "内嵌前端资源不可用", http.StatusInternalServerError)
			})
		}
		fileServer = http.FileServer(http.FS(sub))
		embedded = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case strings.HasSuffix(strings.ToLower(path), ".webmanifest"):
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		case path == "/sw.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Service-Worker-Allowed", "/")
		}
		if embedded {
			if path != "/" && strings.HasSuffix(path, "/") {
				http.NotFound(w, r)
				return
			}
			if path == "/" || path == "/index.html" {
				w.Header().Set("Cache-Control", "no-store")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

func (b *browserRuntime) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeBrowserJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"name":    "MusicNet Desktop",
		"version": b.version,
		"mode":    "browser",
	})
}

func (b *browserRuntime) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeBrowserJSON(w, http.StatusOK, map[string]any{
		"mode":          "browser",
		"base_url":      b.baseURL,
		"app_window":    b.window != "tab",
		"version":       b.version,
		"pwa_origin":    b.baseURL,
		"pwa_origin_ok": b.addr == "127.0.0.1:17860",
	})
}

func (b *browserRuntime) handleOpenInstallWindow(w http.ResponseWriter, r *http.Request) {
	target := withQueryParam(b.launchURL, "install", "1")
	if err := openInstallGuideWindow(target); err != nil {
		writeBrowserJSON(w, http.StatusInternalServerError, map[string]any{"error": "无法打开浏览器安装窗口：" + err.Error()})
		return
	}
	writeBrowserJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (b *browserRuntime) handleFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string `json:"title"`
		Current string `json:"current"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeBrowserJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	b.dialogMu.Lock()
	defer b.dialogMu.Unlock()
	path, err := chooseNativeFolder(strings.TrimSpace(req.Title), strings.TrimSpace(req.Current))
	if err != nil {
		writeBrowserJSON(w, http.StatusInternalServerError, map[string]any{"error": "无法打开系统文件夹选择框：" + err.Error()})
		return
	}
	writeBrowserJSON(w, http.StatusOK, map[string]any{"path": path})
}

func (b *browserRuntime) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeBrowserJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		time.Sleep(300 * time.Millisecond)
		b.requestQuit()
	}()
}

func (b *browserRuntime) handlePresence(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	b.presenceConnect()
	defer b.presenceDisconnect()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-b.quitCh:
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
