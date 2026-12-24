// Command musicnet-discovery 是 MusicNet 的轻量公网节点发现服务器。
//
// 它只做三件事：接收并校验节点的签名见面卡、按 TTL 保存在线节点列表、在同一进程
// 提供一个最小 STUN UDP 监听（默认 :3478）用于探测节点的公网 UDP 映射地址。
// 不保存音乐、不转发音频、不需要数据库，可直接部署到任意有公网 IP 的服务器。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"musicnet/internal/discovery"
)

func main() {
	listen := flag.String("listen", ":8787", "HTTP 监听地址")
	stunListen := flag.String("stun-listen", ":3478", "STUN UDP 监听地址（留空关闭 STUN）")
	stunAdvertise := flag.String("stun-advertise", "", "返回给客户端的 STUN 地址（如 musicnet.example.com:3478；留空按请求 Host 推导）")
	ttl := flag.Duration("ttl", discovery.DefaultTTL, "节点登记过期时间")
	maxPeers := flag.Int("max-peers", discovery.MaxPeers, "最多保存的节点数")
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	srv := discovery.NewServer(discovery.Options{
		TTL:           *ttl,
		MaxPeers:      *maxPeers,
		STUNAdvertise: *stunAdvertise,
		Logf:          log.Printf,
	})

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	var stunConn *net.UDPConn
	if *stunListen != "" {
		addr, err := net.ResolveUDPAddr("udp", *stunListen)
		if err != nil {
			log.Fatalf("[discovery] 解析 STUN 监听地址失败: %v", err)
		}
		stunConn, err = net.ListenUDP("udp", addr)
		if err != nil {
			log.Fatalf("[discovery] STUN UDP 监听失败: %v", err)
		}
		log.Printf("[discovery] STUN 已监听 %s", stunConn.LocalAddr())
		go func() {
			if err := discovery.ServeSTUN(stunConn); err != nil {
				log.Printf("[discovery] STUN 监听退出: %v", err)
			}
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[discovery] HTTP 已监听 %s（TTL %s，最多 %d 节点）", *listen, *ttl, *maxPeers)
		errCh <- httpSrv.ListenAndServe()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		log.Printf("[discovery] 收到信号 %v，正在关闭", sig)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[discovery] HTTP 服务异常退出: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	if stunConn != nil {
		_ = stunConn.Close()
	}
}
