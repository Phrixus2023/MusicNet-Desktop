package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"musicnet/internal/discovery"
)

type seedOptions struct {
	Listen         string
	STUNListen     string
	STUNAdvertise  string
	RelayAdvertise string
	RelayPort      int
	RelayID        string
	TTL            time.Duration
	MaxPeers       int
}

// udpPortFromAddr 从中继/STUN 监听地址（如 ":3478" 或 "0.0.0.0:3478"）提取 UDP 端口。
func udpPortFromAddr(listen string) (int, error) {
	_, portStr, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return 0, fmt.Errorf("解析监听地址 %q 失败: %w", listen, err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("监听端口非法: %q", portStr)
	}
	return port, nil
}

// startSeedDiscovery 在 MusicNet 主进程内启动公网发现 HTTP 服务与 STUN UDP 服务。
// 这样公网服务器只需运行一个 musicnet 进程，无需额外部署 musicnet-discovery。
func startSeedDiscovery(o seedOptions) (func(), error) {
	srv := discovery.NewServer(discovery.Options{
		TTL:            o.TTL,
		MaxPeers:       o.MaxPeers,
		STUNAdvertise:  o.STUNAdvertise,
		RelayAdvertise: o.RelayAdvertise,
		RelayPort:      o.RelayPort,
		RelayID:        o.RelayID,
		Logf:           log.Printf,
	})

	var stunConn *net.UDPConn
	if addr := strings.TrimSpace(o.STUNListen); addr != "" {
		ua, err := net.ResolveUDPAddr("udp", addr)
		if err != nil {
			return nil, err
		}
		stunConn, err = net.ListenUDP("udp", ua)
		if err != nil {
			return nil, err
		}
		log.Printf("[seed] STUN 已监听 %s", stunConn.LocalAddr())
		go func() {
			if err := discovery.ServeSTUN(stunConn); err != nil && !errors.Is(err, net.ErrClosed) {
				log.Printf("[seed] STUN 监听退出: %v", err)
			}
		}()
	}

	ln, err := net.Listen("tcp", o.Listen)
	if err != nil {
		if stunConn != nil {
			_ = stunConn.Close()
		}
		return nil, err
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("[seed] 发现服务 HTTP 已监听 %s（TTL %s，最多 %d 节点）", ln.Addr(), o.TTL, o.MaxPeers)
	if o.RelayID != "" {
		rid := o.RelayID
		if len(rid) > 12 {
			rid = rid[:12]
		}
		log.Printf("[seed] Yao 中继已随发现服务启用（node=%s，UDP %d，与 STUN 共用端口）", rid, o.RelayPort)
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[seed] 发现服务退出: %v", err)
		}
	}()

	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		if stunConn != nil {
			_ = stunConn.Close()
		}
	}
	return cleanup, nil
}

// seedLocalDiscoveryURL 把种子模式的 HTTP 监听地址转成本机可访问的 URL，
// 供同一进程内的 MusicNet 节点向自己登记。
func seedLocalDiscoveryURL(listen string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
