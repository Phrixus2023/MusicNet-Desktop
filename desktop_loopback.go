//go:build desktop

package main

import (
	"log"
	"net"
	"net/http"
	"strings"
)

// startDesktopStreamServer 在桌面壳模式下额外启动一个仅监听回环地址的 HTTP 服务，
// 只暴露流式接口（共享歌单、动态）。Wails v2 的 AssetServer 在 Windows 上会等整个响应结束后
// 才交给 WebView2，无法边收边渲染；前端通过 DesktopBridge.LocalStreamBase() 拿到该地址，
// 直接请求它来绕过缓冲。
func startDesktopStreamServer(handler http.Handler) (string, func(), error) {
	mux := http.NewServeMux()
	mux.Handle("/api/network/playlists/stream", handler)
	mux.Handle("/api/activity/feed/stream", handler)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: desktopStreamCORS(mux)}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[desktop] 共享歌单流式服务退出: %v", err)
		}
	}()
	base := "http://" + ln.Addr().String()
	return base, func() { _ = srv.Close() }, nil
}

func desktopStreamCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if desktopStreamOriginAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func desktopStreamOriginAllowed(origin string) bool {
	if origin == "http://wails.localhost" || origin == "https://wails.localhost" {
		return true
	}
	return strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")
}
