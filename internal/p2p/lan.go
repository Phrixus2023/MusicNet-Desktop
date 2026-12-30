package p2p

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"musicnet/internal/hostcore/yaomeeting"
)

type dialEndpoint struct {
	addr  *net.UDPAddr
	local bool
}

// localSubnetSet 返回本机所有已启用、非回环、非链路本地接口所在的网段。
// 用来判断对端见面卡里的某个地址是否和本机处于同一局域网。
func localSubnetSet() []*net.IPNet {
	var nets []*net.IPNet
	ifaces, err := net.Interfaces()
	if err != nil {
		return nets
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet == nil {
				continue
			}
			ip := ipNet.IP
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
				continue
			}
			nets = append(nets, ipNet)
		}
	}
	return nets
}

func isLocalIP(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil || ip.IsLoopback() {
		// 所有节点的见面卡都会附带 127.0.0.1，不能把回环地址直接当成同局域网，
		// 否则任何远端节点都会被误判为局域网节点。
		return false
	}
	for _, n := range nets {
		if n != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

// classifyCardEndpointsWithNets 把见面卡地址分成“局域网地址”和“公网地址”，
// 局域网地址排前并保持各自原顺序。
func classifyCardEndpointsWithNets(addrs []string, nets []*net.IPNet) []dialEndpoint {
	local := make([]dialEndpoint, 0, len(addrs))
	remote := make([]dialEndpoint, 0, len(addrs))
	for _, raw := range addrs {
		host, port, err := meeting.ParseEndpoint(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		ra, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, fmt.Sprint(port)))
		if err != nil || ra.IP.IsLoopback() {
			// 回环地址对跨节点拨号没有意义（每张卡都会附带 127.0.0.1），直接忽略。
			continue
		}
		ep := dialEndpoint{addr: ra, local: isLocalIP(ra.IP, nets)}
		if ep.local {
			local = append(local, ep)
		} else {
			remote = append(remote, ep)
		}
	}
	return append(local, remote...)
}

func parseRemoteEndpointIP(raw string) net.IP {
	host, _, err := meeting.ParseEndpoint(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return nil
	}
	return ip
}

func cardHasRemoteIP(addrs []string, target net.IP) bool {
	if target == nil {
		return false
	}
	for _, raw := range addrs {
		ip := parseRemoteEndpointIP(raw)
		if ip != nil && ip.Equal(target) {
			return true
		}
	}
	return false
}

func (s *Service) peerCardAddrs(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[id]
	if p == nil {
		return nil
	}
	if p.card != nil {
		return append([]string(nil), p.card.Addrs...)
	}
	return append([]string(nil), p.addrs...)
}

func cardHasLocalEndpointWithNets(addrs []string, nets []*net.IPNet) bool {
	for _, raw := range addrs {
		host, _, err := meeting.ParseEndpoint(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		ip := net.ParseIP(host)
		if ip != nil && isLocalIP(ip, nets) {
			return true
		}
	}
	return false
}

// peerLANReachable 判断该节点的见面卡是否包含本机同网段地址。
func (s *Service) peerLANReachable(id string, nets []*net.IPNet) bool {
	s.mu.Lock()
	p := s.peers[id]
	var addrs []string
	if p != nil {
		if p.card != nil {
			addrs = append(addrs, p.card.Addrs...)
		} else if len(p.addrs) > 0 {
			addrs = append(addrs, p.addrs...)
		}
	}
	s.mu.Unlock()
	return cardHasLocalEndpointWithNets(addrs, nets)
}

// dialCard 优先尝试本机同网段地址，失败后再回退到公网地址。
// 局域网尝试使用较短超时，避免跨网段误判时卡住过久。
func (s *Service) dialCard(card *meeting.Card, timeout time.Duration) error {
	if card == nil {
		return errors.New("缺少见面卡")
	}
	if s.node.SessionState(card.NodeID) == "alive" {
		return nil
	}
	eps := classifyCardEndpointsWithNets(card.Addrs, localSubnetSet())
	if len(eps) == 0 {
		s.recordConn(card.NodeID, "fail", false, "")
		return errors.New("节点拨号失败: 见面卡没有可用地址")
	}
	localTimeout := 1200 * time.Millisecond
	if timeout > 0 && localTimeout > timeout {
		localTimeout = timeout
	}
	var lastErr error
	for _, ep := range eps {
		if !ep.local {
			continue
		}
		if err := s.node.DialWithCard(card, ep.addr, localTimeout); err == nil {
			s.recordConn(card.NodeID, "lan", true, ep.addr.String())
			return nil
		} else {
			lastErr = err
		}
	}
	// 跨网络地址：先发几轮 PUNCH 打开本端 NAT 映射，再直连握手；双方节点都会
	// 在同一 socket 上响应 PUNCH，因此只要有一方先打洞，随后握手即可互通。
	for _, ep := range eps {
		if ep.local {
			continue
		}
		before := s.node.PunchBack()
		s.node.PunchBlind(ep.addr, 4, 80*time.Millisecond)
		if err := s.node.DialWithCard(card, ep.addr, timeout); err == nil {
			if s.node.PunchBack() > before {
				s.cfg.Logf("[p2p] 打洞直连成功: %s", shortID(card.NodeID))
			}
			s.recordConn(card.NodeID, "direct", true, ep.addr.String())
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("见面卡没有可用地址")
	}
	// 直连/打洞都失败时回退到发现服务器附带的中继（Yao 中继转发，不暴露对端私钥）。
	if s.node.SessionState(card.NodeID) == "alive" {
		return nil
	}
	if relayAddr, relayID := s.relayConfig(); relayAddr != "" && relayID != "" {
		relayTimeout := 6 * time.Second
		if timeout > relayTimeout {
			relayTimeout = timeout
		}
		if _, rerr := s.node.DialViaRelay(relayAddr, card, relayTimeout); rerr == nil {
			s.cfg.Logf("[p2p] 经中继连接成功: %s（%s）", shortID(card.NodeID), relayAddr)
			s.recordConn(card.NodeID, "relay", true, relayAddr)
			return nil
		} else {
			lastErr = fmt.Errorf("直连失败(%v); 中继失败(%v)", lastErr, rerr)
		}
	}
	s.recordConn(card.NodeID, "fail", false, "")
	return fmt.Errorf("节点拨号失败: %w", lastErr)
}
