// Package node 是 MusicNet 侧对统一 Yao-Core 共享节点的本地客户端：
// 节点监听/UDP 会话/打洞/中继/事件流全部由宿主承担，本包只做 HTTP 代理。
package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"musicnet/internal/hostcore"
	yaoidentity "musicnet/internal/hostcore/yaoidentity"
	yaomeeting "musicnet/internal/hostcore/yaomeeting"
	yaostun "musicnet/internal/hostcore/yaostun"
)

type Config struct {
	ListenPort int
}

type Event struct {
	Type    string
	NodeID  string
	Addr    string
	Message []byte
}

type Node struct {
	id        *yaoidentity.Identity
	host      *hostcore.Client
	cfg       Config
	port      int
	events    chan Event
	cancel    context.CancelFunc
	rawMu     sync.Mutex
	rawSrv    *http.Server
	rawLn     net.Listener
	closeOnce sync.Once
	peerMu    sync.Mutex
	peers     map[string]struct{}
	dead      map[string]bool
}

func New(id *yaoidentity.Identity, cfg Config) *Node {
	return &Node{id: id, host: id.HostClient(), cfg: cfg, peers: map[string]struct{}{}, dead: map[string]bool{}}
}

func (n *Node) noteEvent(ev Event) {
	if n == nil || ev.NodeID == "" {
		return
	}
	if ev.Type != "session_open" && ev.Type != "message" {
		return
	}
	id := strings.ToLower(ev.NodeID)
	n.peerMu.Lock()
	delete(n.dead, id)
	n.peers[id] = struct{}{}
	n.peerMu.Unlock()
}

// PeerIDs 返回自本进程启动以来观察到活跃会话的节点（以宿主事件流为准）。
func (n *Node) PeerIDs() []string {
	if n == nil {
		return nil
	}
	n.peerMu.Lock()
	out := make([]string, 0, len(n.peers))
	for id := range n.peers {
		out = append(out, id)
	}
	n.peerMu.Unlock()
	sort.Strings(out)
	return out
}

// MarkSessionDead 在本地把对端标记为失活：后续 SessionState 先看这里，
// 直到宿主事件流再次报告该对端有会话/消息为止。宿主侧会话由重新拨号替换。
func (n *Node) MarkSessionDead(peer string) {
	if n == nil || peer == "" {
		return
	}
	id := strings.ToLower(peer)
	n.peerMu.Lock()
	n.dead[id] = true
	delete(n.peers, id)
	n.peerMu.Unlock()
}

func (n *Node) Listen() error {
	if n == nil || n.host == nil {
		return errors.New("node: 缺少统一宿主")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	info, err := n.host.NodeInfo(ctx)
	cancel()
	if err != nil {
		return fmt.Errorf("读取宿主节点信息失败: %w", err)
	}
	n.port = info.UDPPort
	ctx, n.cancel = context.WithCancel(context.Background())
	stream, err := n.host.SubscribeNodeEvents(ctx)
	if err != nil {
		n.cancel()
		return err
	}
	n.events = make(chan Event, 256)
	go func() {
		defer close(n.events)
		for ev := range stream {
			le := Event{Type: ev.Type, NodeID: ev.NodeID, Addr: ev.Addr, Message: ev.Message}
			n.noteEvent(le)
			select {
			case n.events <- le:
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}

func (n *Node) LocalPort() int {
	if n == nil {
		return 0
	}
	return n.port
}

func (n *Node) NodeIDHex() string {
	if n == nil || n.id == nil {
		return ""
	}
	return n.id.NodeIDHex()
}

func (n *Node) Events() <-chan Event {
	if n == nil {
		return nil
	}
	return n.events
}

func (n *Node) Close() {
	if n == nil {
		return
	}
	n.closeOnce.Do(func() {
		if n.cancel != nil {
			n.cancel()
		}
		n.rawMu.Lock()
		if n.rawSrv != nil {
			_ = n.rawSrv.Close()
			n.rawSrv = nil
		}
		n.rawMu.Unlock()
	})
}

func (n *Node) Send(nodeIDHex string, msg []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return n.host.NodeSend(ctx, nodeIDHex, msg)
}

func (n *Node) Card(addrs []string, name, note string) (*yaomeeting.Card, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	text, err := n.host.NodeCard(ctx, addrs, name, note)
	if err != nil {
		return nil, err
	}
	return yaomeeting.DecodeCard(text)
}

func (n *Node) Dial(card *yaomeeting.Card, timeout time.Duration) (string, error) {
	text, err := card.Encode()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	if err := n.host.NodeDial(ctx, text, "", timeout); err != nil {
		return "", err
	}
	return card.NodeID, nil
}

func (n *Node) DialWithCard(card *yaomeeting.Card, ra *net.UDPAddr, timeout time.Duration) error {
	text, err := card.Encode()
	if err != nil {
		return err
	}
	addr := ""
	if ra != nil {
		addr = ra.String()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	return n.host.NodeDial(ctx, text, addr, timeout)
}

func (n *Node) DialViaRelay(relayAddr string, card *yaomeeting.Card, timeout time.Duration) (string, error) {
	text, err := card.Encode()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	return n.host.DialRelay(ctx, relayAddr, text, timeout)
}

func (n *Node) SessionState(peer string) string {
	if n == nil || n.host == nil {
		return "dead"
	}
	id := strings.ToLower(peer)
	n.peerMu.Lock()
	dead := n.dead[id]
	n.peerMu.Unlock()
	if dead {
		return "dead"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return n.host.NodeSession(ctx, peer)
}

func (n *Node) AnnounceRelay(addr, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return n.host.AnnounceRelay(ctx, addr, id)
}

func (n *Node) PunchBlind(ra *net.UDPAddr, rounds int, gap time.Duration) int {
	if ra == nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(rounds+1)*gap+2*time.Second)
	defer cancel()
	sent, err := n.host.PunchBlind(ctx, ra.String(), rounds, gap)
	if err != nil {
		return 0
	}
	return sent
}

func (n *Node) PunchBack() uint64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	v, _ := n.host.PunchBack(ctx)
	return v
}

func (n *Node) ProbeExternal(server string, timeout time.Duration) (*yaostun.ExternalAddr, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	ipStr, port, err := n.host.ProbeExternal(ctx, server, timeout)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return nil, errors.New("node: 宿主返回的公网 IP 非法")
	}
	return &yaostun.ExternalAddr{IP: ip, Port: port}, nil
}

func (n *Node) EnableRelay(_ any) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = n.host.EnableRelay(ctx)
}

type rawHookReq struct {
	Data []byte `json:"data"`
	From string `json:"from"`
}

// SetRawPacketHook 在本机开一个回环 HTTP 回调，把宿主原始 UDP 包转给 hook。
func (n *Node) SetRawPacketHook(hook func(pkt []byte, from *net.UDPAddr) []byte) {
	n.rawMu.Lock()
	defer n.rawMu.Unlock()
	if n.rawSrv != nil {
		_ = n.rawSrv.Close()
		n.rawSrv = nil
	}
	if hook == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = n.host.ClearRawHook(ctx)
		cancel()
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/raw", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var req rawHookReq
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		var from *net.UDPAddr
		if a, err := net.ResolveUDPAddr("udp", req.From); err == nil {
			from = a
		}
		reply := hook(req.Data, from)
		_ = json.NewEncoder(w).Encode(map[string]any{"reply": reply})
	})
	srv := &http.Server{Handler: mux}
	n.rawLn = ln
	n.rawSrv = srv
	go func() { _ = srv.Serve(ln) }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = n.host.SetRawHook(ctx, "http://"+ln.Addr().String()+"/raw")
}
